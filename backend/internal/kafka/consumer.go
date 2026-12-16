package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// backoff entre reintentos de Handle (error de BD) o de publicación del siguiente mensaje.
var backoff = 5 * time.Second

// sondeo entre reintentos del mismo registro mientras APISUNAT no responde (ErrProveedorCaido).
var sondeo = 30 * time.Second

// maxPausas acota cuántas veces se sondea el mismo registro (~5 min con sondeo de 30 s): después va a la escalera,
// así un documento que siempre falla no retiene el tópico. En una caída larga cada cabeza de tópico gasta su escalera
// y puede terminar en DLQ, que se recupera con el reenvío masivo.
var maxPausas = 10

// Consumer consume un tópico con su propio grupo. Por registro: duerme hasta env.NotBefore, Handle,
// publica Next y recién entonces hace commit del offset (at-least-once). Proc nil → solo registra (DLQ).
//
// Cada partición asignada tiene su propio worker: dentro de una partición los registros se procesan en orden,
// uno a la vez (en un tópico de nivel todos llevan el mismo delay, así que llegan ordenados por NotBefore), y
// un NotBefore lejano en una partición no retrasa a las demás. Mientras un worker tiene registros en cola su
// partición queda pausada: franz-go descarta lo que tenga en buffer sin avanzar el offset y lo vuelve a traer
// al reanudar. franz-go envía heartbeats en segundo plano y no tiene max.poll.interval, así que dormir 30 min
// no saca al miembro del grupo; si un rebalanceo revoca la partición, su worker abandona el registro en curso
// sin commit (el nuevo dueño lo reprocesa; el lease y el estado del Processor evitan doble envío).
type Consumer struct {
	Brokers      []string
	Group, Topic string
	Proc         *Processor
	Producer     *kgo.Client // de NewProducer
}

// Consumidores arma un Consumer por cola (por defecto Colas); el de la DLQ (última) solo registra.
func Consumidores(brokers []string, proc *Processor, producer *kgo.Client, colas ...Cola) []*Consumer {
	if len(colas) == 0 {
		colas = Colas
	}
	out := make([]*Consumer, len(colas))
	for i, c := range colas {
		out[i] = &Consumer{Brokers: brokers, Group: c.Group, Topic: c.Topic, Proc: proc, Producer: producer}
	}
	out[len(out)-1].Proc = nil
	return out
}

// partWorker procesa en orden los registros de una partición.
type partWorker struct {
	mu     sync.Mutex
	queue  []*kgo.Record
	wake   chan struct{} // capacidad 1: avisa que llegaron registros
	cancel context.CancelFunc
	done   chan struct{}
}

// Run consume hasta que ctx se cancele. Solo devuelve error si no puede crear el cliente.
func (c *Consumer) Run(ctx context.Context) error {
	var mu sync.Mutex
	workers := map[int32]*partWorker{}
	parts := func(ps ...int32) map[string][]int32 { return map[string][]int32{c.Topic: ps} }

	asignar := func(_ context.Context, cl *kgo.Client, m map[string][]int32) {
		// Una partición que vuelve a este cliente no debe quedar pausada por su worker anterior.
		cl.ResumeFetchPartitions(parts(m[c.Topic]...))
		mu.Lock()
		defer mu.Unlock()
		for _, p := range m[c.Topic] {
			if workers[p] == nil {
				workers[p] = c.iniciar(ctx, cl, p)
			}
		}
	}
	// revocar no vuelve hasta que los workers de esas particiones paran: ningún commit llega después del rebalanceo.
	revocar := func(_ context.Context, cl *kgo.Client, m map[string][]int32) {
		var parar []*partWorker
		mu.Lock()
		for _, p := range m[c.Topic] {
			if w := workers[p]; w != nil {
				w.cancel()
				parar = append(parar, w)
				delete(workers, p)
			}
		}
		mu.Unlock()
		for _, w := range parar {
			<-w.done
		}
		cl.ResumeFetchPartitions(parts(m[c.Topic]...))
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(c.Brokers...), kgo.ConsumerGroup(c.Group), kgo.ConsumeTopics(c.Topic),
		kgo.DisableAutoCommit(), kgo.OnPartitionsAssigned(asignar), kgo.OnPartitionsRevoked(revocar), kgo.OnPartitionsLost(revocar))
	if err != nil {
		return fmt.Errorf("cliente kafka %s: %w", c.Group, err)
	}
	defer cl.Close()
	defer func() { // antes de Close: ningún worker hace commit con el cliente cerrado
		mu.Lock()
		ws := workers
		workers = map[int32]*partWorker{}
		mu.Unlock()
		for _, w := range ws {
			w.cancel()
			<-w.done
		}
	}()
	for {
		fs := cl.PollRecords(ctx, 100)
		if ctx.Err() != nil || fs.IsClientClosed() {
			return nil
		}
		fs.EachError(func(t string, p int32, err error) {
			slog.Error("fetch kafka", "group", c.Group, "topic", t, "partition", p, "err", err)
		})
		fs.EachPartition(func(fp kgo.FetchTopicPartition) {
			if len(fp.Records) == 0 {
				return
			}
			mu.Lock()
			w := workers[fp.Partition]
			mu.Unlock()
			if w == nil { // revocada entre el poll y aquí: sin commit, el nuevo dueño la relee
				return
			}
			w.mu.Lock()
			w.queue = append(w.queue, fp.Records...)
			cl.PauseFetchPartitions(parts(fp.Partition))
			w.mu.Unlock()
			select {
			case w.wake <- struct{}{}:
			default:
			}
		})
	}
}

// iniciar arranca el worker de la partición p.
func (c *Consumer) iniciar(ctx context.Context, cl *kgo.Client, p int32) *partWorker {
	wctx, cancel := context.WithCancel(ctx)
	w := &partWorker{wake: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for {
			w.mu.Lock()
			if len(w.queue) == 0 {
				// Pausa y reanudación bajo w.mu: el poll no puede encolar entre "cola vacía" y "reanudar".
				if wctx.Err() == nil {
					cl.ResumeFetchPartitions(map[string][]int32{c.Topic: {p}})
				}
				w.mu.Unlock()
				select {
				case <-w.wake:
					continue
				case <-wctx.Done():
					return
				}
			}
			r := w.queue[0]
			w.queue = w.queue[1:]
			w.mu.Unlock()
			// Un registro abandonado (ctx cancelado) corta la partición: procesar el siguiente y hacer commit
			// dejaría atrás al abandonado.
			if !c.procesar(wctx, cl, r) {
				return
			}
		}
	}()
	return w
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// procesar maneja un registro; false si lo abandonó sin commit porque ctx se canceló (apagado o partición revocada):
// la reentrega vuelve a ejecutar Handle, que es idempotente por estado y lease.
func (c *Consumer) procesar(ctx context.Context, cl *kgo.Client, r *kgo.Record) bool {
	var env Envelope
	err := json.Unmarshal(r.Value, &env)
	if err == nil && (!uuidRe.MatchString(env.ComprobanteID) || !slices.Contains([]string{"send", "poll", "void_send", "void_poll"}, env.Op)) {
		err = fmt.Errorf("comprobante_id %q u op %q inválidos", env.ComprobanteID, env.Op)
	}
	if err != nil { // reintentarlo bloquearía el tópico entero: se descarta
		slog.Error("mensaje inválido; se descarta", "topic", r.Topic, "offset", r.Offset, "err", err)
		c.commit(ctx, cl, r)
		return true
	}
	log := slog.With("topic", r.Topic, "key", string(r.Key), "comprobante_id", env.ComprobanteID, "op", env.Op, "attempt", env.Attempt)
	if c.Proc == nil {
		log.Warn("comprobante en DLQ: requiere reenvío manual", "last_error", env.LastError)
		c.commit(ctx, cl, r)
		return true
	}
	if !esperar(ctx, time.Until(env.NotBefore)) {
		return false
	}
	var next Next
	hctx, pausas := ctx, 0
	for {
		n, err := c.Proc.Handle(hctx, env)
		// Con ctx cancelado el cliente APISUNAT reporta un TransientError: no se actúa sobre ese resultado.
		if ctx.Err() != nil {
			return false
		}
		if err == nil {
			next = n
			break
		}
		espera := backoff
		if errors.Is(err, ErrProveedorCaido) { // el Processor ya avisó la caída; el registro queda en cabeza
			espera = sondeo
			if pausas++; pausas >= maxPausas {
				log.Warn("registro retenido demasiado tiempo; pasa a la escalera de reintentos", "pausas", pausas, "err", err)
				hctx = conEscalera(ctx)
			} else {
				log.Debug("APISUNAT no responde; se reintenta el mismo registro", "err", err)
			}
		} else {
			log.Error("handle falló; se reintenta el mismo registro", "err", err)
		}
		if !esperar(ctx, espera) {
			return false
		}
	}
	if next.Topic != "" {
		val, _ := json.Marshal(next.Env) // Envelope siempre serializa
		// Solo se reintenta la publicación: Handle ya aplicó la transición. Si el proceso muere antes de publicar,
		// la reentrega vuelve a ejecutar Handle.
		for {
			err := c.Producer.ProduceSync(ctx, &kgo.Record{Topic: next.Topic, Key: r.Key, Value: val}).FirstErr()
			if err == nil {
				break
			}
			log.Error("publicar siguiente falló; se reintenta", "next_topic", next.Topic, "err", err)
			if !esperar(ctx, backoff) {
				return false
			}
		}
	}
	c.commit(ctx, cl, r)
	return true
}

func (c *Consumer) commit(ctx context.Context, cl *kgo.Client, r *kgo.Record) {
	if err := cl.CommitRecords(ctx, r); err != nil && ctx.Err() == nil {
		slog.Error("commit de offset falló; el registro se reprocesará", "topic", r.Topic, "offset", r.Offset, "err", err)
	}
}

// esperar duerme d; false si ctx se canceló antes.
func esperar(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
