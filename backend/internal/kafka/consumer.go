package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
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
// Los registros se procesan en orden, uno a la vez: en un tópico de nivel todos llevan el mismo delay, así que
// llegan ordenados por NotBefore. franz-go envía heartbeats en segundo plano y no tiene max.poll.interval, así
// que dormir 30 min no saca al miembro del grupo; si un rebalanceo revoca la partición en curso, el registro se
// abandona sin commit (el nuevo dueño lo reprocesa; el lease y el estado del Processor evitan doble envío).
// shortcut: un solo registro a la vez por tópico (un NotBefore lejano en una partición retrasa a las demás);
// basta para un RUC, pasar a una goroutine por partición si crece el volumen.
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

// DLQConsumer consume cpe.dlq solo para registrar: el Processor ya dejó el CPE en estado DLQ.
func DLQConsumer(brokers []string) *Consumer {
	return &Consumer{Brokers: brokers, Group: Colas[4].Group, Topic: Colas[4].Topic}
}

// Run consume hasta que ctx se cancele. Solo devuelve error si no puede crear el cliente.
func (c *Consumer) Run(ctx context.Context) error {
	var mu sync.Mutex
	revocadas := map[int32]bool{}
	var actual struct {
		part   int32
		cancel context.CancelFunc
	}
	revocar := func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
		mu.Lock()
		defer mu.Unlock()
		for _, p := range m[c.Topic] {
			revocadas[p] = true
			if actual.cancel != nil && actual.part == p {
				actual.cancel()
			}
		}
	}
	asignar := func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
		mu.Lock()
		defer mu.Unlock()
		for _, p := range m[c.Topic] {
			delete(revocadas, p)
		}
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(c.Brokers...), kgo.ConsumerGroup(c.Group), kgo.ConsumeTopics(c.Topic),
		kgo.DisableAutoCommit(), kgo.OnPartitionsAssigned(asignar), kgo.OnPartitionsRevoked(revocar), kgo.OnPartitionsLost(revocar))
	if err != nil {
		return fmt.Errorf("cliente kafka %s: %w", c.Group, err)
	}
	defer cl.Close()
	for {
		fs := cl.PollRecords(ctx, 10)
		if ctx.Err() != nil || fs.IsClientClosed() {
			return nil
		}
		fs.EachError(func(t string, p int32, err error) {
			slog.Error("fetch kafka", "group", c.Group, "topic", t, "partition", p, "err", err)
		})
		// Una partición con un registro abandonado no avanza más en este lote, aunque un callback la reasigne:
		// procesar N+1 y hacer commit dejaría atrás a N.
		abandonadas := map[int32]bool{}
		for _, r := range fs.Records() {
			mu.Lock()
			if abandonadas[r.Partition] || revocadas[r.Partition] {
				abandonadas[r.Partition] = true
				mu.Unlock()
				continue
			}
			rctx, cancel := context.WithCancel(ctx)
			actual.part, actual.cancel = r.Partition, cancel
			mu.Unlock()
			if !c.procesar(rctx, cl, r) {
				abandonadas[r.Partition] = true
			}
			mu.Lock()
			actual.cancel = nil
			mu.Unlock()
			cancel()
			if ctx.Err() != nil {
				return nil
			}
		}
	}
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// procesar maneja un registro; false si lo abandonó sin commit porque ctx se canceló (apagado o partición revocada):
// la reentrega vuelve a ejecutar Handle, que es idempotente por estado y lease.
func (c *Consumer) procesar(ctx context.Context, cl *kgo.Client, r *kgo.Record) bool {
	var env Envelope
	err := json.Unmarshal(r.Value, &env)
	if err == nil && (!uuidRe.MatchString(env.ComprobanteID) || (env.Op != "send" && env.Op != "poll")) {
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
