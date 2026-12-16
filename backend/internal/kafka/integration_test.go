package kafka

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/provider/mock"
	"github.com/farid/factuflow/internal/repository"
)

func token() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// testRepo devuelve un Repo sobre un schema aleatorio ya migrado (mismo patrón que repository.testPool).
func testRepo(t *testing.T) *repository.Repo {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no definida")
	}
	ctx := context.Background()
	schema := "t_" + token()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET search_path TO "+schema+", public")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	if err := repository.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	r := &repository.Repo{Pool: pool}
	id, _, err := r.UpsertSerie(ctx, domain.TipoFactura, "F001")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ReconciliarSerie(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	return r
}

func testBrokers(t *testing.T) []string {
	t.Helper()
	b := os.Getenv("TEST_KAFKA_BROKERS")
	if b == "" {
		t.Skip("TEST_KAFKA_BROKERS no definida")
	}
	return strings.Split(b, ",")
}

// testColas crea las 5 colas con un sufijo aleatorio para que una nueva corrida no lea registros viejos.
func testColas(t *testing.T, brokers []string) ([]Cola, *kadm.Client) {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		t.Fatal(err)
	}
	adm := kadm.NewClient(cl)
	t.Cleanup(adm.Close)
	s := token()
	colas := make([]Cola, len(Colas))
	var topics []string
	for i, c := range Colas {
		colas[i] = Cola{Group: c.Group + "-" + s, Topic: c.Topic + "-" + s}
		topics = append(topics, colas[i].Topic)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := EnsureTopics(ctx, adm, topics...); err != nil {
		t.Fatal(err)
	}
	if err := EnsureTopics(ctx, adm, topics...); err != nil { // idempotente
		t.Fatalf("segunda llamada: %v", err)
	}
	return colas, adm
}

func crearCPE(t *testing.T, r *repository.Repo, topic string) domain.Comprobante {
	t.Helper()
	d := decimal.RequireFromString
	it := domain.Item{Descripcion: "Servicio", Unidad: "ZZ", Cantidad: d("1"), ValorUnitario: d("100"), Afectacion: domain.AfectacionGravado}
	c := domain.Comprobante{
		Tipo: domain.TipoFactura, Serie: "F001", FechaEmision: time.Now().UTC().Truncate(24 * time.Hour), Moneda: "PEN",
		Cliente:   domain.Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC"},
		Items:     []domain.Item{it},
		FormaPago: "Contado",
	}
	tot := domain.Totales{
		Lineas:  []domain.Linea{{Item: it, ValorVenta: d("100"), IGV: d("18"), PrecioUnitario: d("118"), Total: d("118")}},
		Gravada: d("100"), IGV: d("18"), Total: d("118"), NetoPendiente: d("118"), TotalConPercepcion: d("118"),
	}
	out, err := r.CrearComprobante(context.Background(), c, tot, "20123456789",
		func(domain.Comprobante) ([]byte, error) { return []byte(`{}`), nil }, topic, PayloadEnvio)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func noPublicados(t *testing.T, r *repository.Repo) int {
	t.Helper()
	var n int
	if err := r.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFlujoCompletoConMock(t *testing.T) {
	repo, brokers := testRepo(t), testBrokers(t)
	colas, adm := testColas(t, brokers)
	ladder := NewLadder([]time.Duration{time.Second, 2 * time.Second, 3 * time.Second})
	ladder.Topics = [3]string{colas[1].Topic, colas[2].Topic, colas[3].Topic}
	ladder.DLQ = colas[4].Topic

	prod, err := NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	pv := mock.New()
	pv.FailSendN, pv.StatusSeq = 2, []provider.Status{provider.Pendiente, provider.Aceptado}
	proc := &Processor{Store: repo, Provider: pv, Ladder: ladder}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	wg.Add(1)
	go func() { defer wg.Done(); (&Relay{Repo: repo, Client: prod}).Run(ctx) }()
	for _, c := range Consumidores(brokers, proc, prod, colas...) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Run(ctx); err != nil {
				t.Error(err)
			}
		}()
	}

	cpe := crearCPE(t, repo, colas[0].Topic)
	deadline := time.Now().Add(20 * time.Second)
	var estado domain.Estado
	for time.Now().Before(deadline) {
		c, _, err := repo.Obtener(ctx, cpe.ID)
		if err != nil {
			t.Fatal(err)
		}
		if estado = c.Estado; estado == domain.EstadoAceptado {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if estado != domain.EstadoAceptado {
		t.Fatalf("estado = %s tras 20 s", estado)
	}

	ins, err := repo.Intentos(ctx, cpe.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sends, fallidos, polls int
	for _, in := range ins {
		switch in.Op {
		case "send":
			sends++
			if in.Resultado != "ok" {
				fallidos++
			}
		case "poll":
			polls++
		}
	}
	if sends != 3 || fallidos != 2 || polls != 2 {
		t.Fatalf("sends=%d fallidos=%d polls=%d intentos=%+v", sends, fallidos, polls, ins)
	}

	st, err := Stats(ctx, adm, colas...)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("stats = %+v", st)
	if len(st) != len(colas) || st[0].Topic != colas[0].Topic {
		t.Fatalf("stats = %+v", st)
	}
}

func TestOutboxSobreviveKafkaCaido(t *testing.T) {
	repo, brokers := testRepo(t), testBrokers(t)
	colas, _ := testColas(t, brokers)
	cpe := crearCPE(t, repo, colas[0].Topic)

	caido, err := NewProducer([]string{"127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer caido.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	(&Relay{Repo: repo, Client: caido, Interval: 100 * time.Millisecond}).Run(ctx)
	cancel()
	if n := noPublicados(t, repo); n != 1 {
		t.Fatalf("no publicados con Kafka caído = %d, want 1", n)
	}

	prod, err := NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	ctx, cancel = context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); (&Relay{Repo: repo, Client: prod}).Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for noPublicados(t, repo) != 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	<-done
	if n := noPublicados(t, repo); n != 0 {
		t.Fatalf("no publicados con Kafka arriba = %d", n)
	}

	cl, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.ConsumeTopics(colas[0].Topic))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	pctx, pcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer pcancel()
	fs := cl.PollRecords(pctx, 1)
	recs := fs.Records()
	if len(recs) != 1 {
		t.Fatalf("registros = %d, errs = %v", len(recs), fs.Errors())
	}
	var env Envelope
	if err := json.Unmarshal(recs[0].Value, &env); err != nil {
		t.Fatal(err)
	}
	fileName := domain.FileName("20123456789", cpe.Tipo, cpe.Serie, cpe.Correlativo)
	if string(recs[0].Key) != fileName || env.ComprobanteID != cpe.ID || env.Op != "send" || env.Attempt != 0 {
		t.Fatalf("key=%s env=%+v", recs[0].Key, env)
	}
}

// pgStore falla como Postgres ante un id que no es UUID (22P02), no con ErrNoEncontrado.
type pgStore struct{ *fakeStore }

func (s pgStore) Obtener(ctx context.Context, id string) (domain.Comprobante, domain.Totales, error) {
	if id != s.c.ID {
		return domain.Comprobante{}, domain.Totales{}, errors.New(`invalid input syntax for type uuid (SQLSTATE 22P02)`)
	}
	return s.fakeStore.Obtener(ctx, id)
}

// Un mensaje inválido se descarta con commit y no bloquea el tópico: el registro válido siguiente se procesa.
func TestConsumerDescartaMensajeInvalido(t *testing.T) {
	brokers := testBrokers(t)
	viejo := backoff
	backoff = 100 * time.Millisecond
	t.Cleanup(func() { backoff = viejo })
	const id = "7f1c2a9e-3b4d-4e5f-8a6b-1c2d3e4f5a6b"
	for _, tc := range []struct{ name, value string }{
		{"vacío", `{}`},
		{"id no uuid", `{"comprobante_id":"x","op":"send"}`},
		{"json inválido", `{no es json`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			colas, adm := testColas(t, brokers)
			ladder := NewLadder([]time.Duration{time.Second, 2 * time.Second, 3 * time.Second})
			ladder.Topics = [3]string{colas[1].Topic, colas[2].Topic, colas[3].Topic}
			st := newFakeStore(domain.EstadoEncolado)
			st.c.ID = id
			store := pgStore{st}
			procesado := make(chan struct{}, 1)
			proc := &Processor{Store: store, Provider: mock.New(), Ladder: ladder, Notify: func(e Evento) {
				if e.Estado == domain.EstadoPendiente {
					procesado <- struct{}{}
				}
			}}
			prod, err := NewProducer(brokers)
			if err != nil {
				t.Fatal(err)
			}
			defer prod.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			k := []byte(st.fileName) // misma key → misma partición, en orden
			if err := prod.ProduceSync(ctx,
				&kgo.Record{Topic: colas[0].Topic, Key: k, Value: []byte(tc.value)},
				&kgo.Record{Topic: colas[0].Topic, Key: k, Value: PayloadEnvio(id, "")},
			).FirstErr(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				done <- (&Consumer{Brokers: brokers, Group: colas[0].Group, Topic: colas[0].Topic, Proc: proc, Producer: prod}).Run(ctx)
			}()
			select {
			case <-procesado:
			case <-time.After(15 * time.Second):
				t.Fatal("el registro válido no se procesó")
			}
			var commit int64
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
				offs, err := adm.FetchOffsets(ctx, colas[0].Group)
				if err != nil {
					t.Fatal(err)
				}
				commit = 0
				offs.Each(func(o kadm.OffsetResponse) { commit += max(o.At, 0) })
				if commit == 2 {
					break
				}
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if commit != 2 || st.c.Estado != domain.EstadoPendiente {
				t.Fatalf("offset confirmado = %d, want 2; estado = %s", commit, st.c.Estado)
			}
		})
	}
}

// Con APISUNAT caída los CPE quedan retenidos en la cola (sin envíos, sin DLQ, sin intentos gastados) y salen
// todos, una sola vez cada uno, cuando vuelve. El orden global no se afirma: Kafka solo ordena por partición.
func TestCaidaRetieneSinGastarIntentos(t *testing.T) {
	repo, brokers := testRepo(t), testBrokers(t)
	colas, _ := testColas(t, brokers)
	ladder := NewLadder([]time.Duration{time.Second, 2 * time.Second, 3 * time.Second})
	ladder.Topics = [3]string{colas[1].Topic, colas[2].Topic, colas[3].Topic}
	ladder.DLQ = colas[4].Topic
	// Una caída corta: el tope de sondeos (maxPausas) no debe alcanzarse aquí; lo prueba TestCaidaPersistenteNoRetieneElTopico.
	vs, vm := sondeo, maxPausas
	sondeo, maxPausas = 50*time.Millisecond, 1000
	t.Cleanup(func() { sondeo, maxPausas = vs, vm })

	prod, err := NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	pv := mock.New()
	pv.Caido = true
	salud := &Salud{}
	proc := &Processor{Store: repo, Provider: pv, Ladder: ladder, Salud: salud}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	wg.Add(1)
	go func() { defer wg.Done(); (&Relay{Repo: repo, Client: prod}).Run(ctx) }()
	for _, c := range Consumidores(brokers, proc, prod, colas...) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Run(ctx); err != nil {
				t.Error(err)
			}
		}()
	}

	var ids []string
	for range 5 {
		ids = append(ids, crearCPE(t, repo, colas[0].Topic).ID)
	}
	deadline := time.Now().Add(15 * time.Second)
	for salud.CaidaDesde() == nil && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if salud.CaidaDesde() == nil {
		t.Fatal("la caída no se detectó")
	}
	time.Sleep(time.Second)
	if n := pv.NumSends(); n != 0 {
		t.Fatalf("hubo %d envíos con APISUNAT caída", n)
	}

	pv.SetCaido(false)
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		listos := 0
		for _, id := range ids {
			c, _, err := repo.Obtener(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if c.Estado == domain.EstadoDLQ {
				t.Fatalf("CPE %s terminó en DLQ", id)
			}
			if c.Estado == domain.EstadoPendiente || c.Estado == domain.EstadoAceptado {
				listos++
			}
		}
		if listos == len(ids) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if pv.NumSends() != len(ids) {
		t.Fatalf("envíos = %d, want %d (uno por CPE)", pv.NumSends(), len(ids))
	}
	if salud.CaidaDesde() != nil {
		t.Fatal("salud sigue caída tras la recuperación")
	}
	for _, id := range ids {
		ins, err := repo.Intentos(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range ins {
			if in.Op == "send" && in.Resultado != "ok" {
				t.Fatalf("CPE %s gastó un intento fallido: %+v", id, in)
			}
		}
	}
}

// Un registro que falla con "caída" más de maxPausas veces pasa a la escalera: no retiene el tópico para siempre.
func TestCaidaPersistenteNoRetieneElTopico(t *testing.T) {
	repo, brokers := testRepo(t), testBrokers(t)
	colas, _ := testColas(t, brokers)
	ladder := NewLadder([]time.Duration{time.Second, 2 * time.Second, 3 * time.Second})
	ladder.Topics = [3]string{colas[1].Topic, colas[2].Topic, colas[3].Topic}
	ladder.DLQ = colas[4].Topic
	vs, vm := sondeo, maxPausas
	sondeo, maxPausas = 50*time.Millisecond, 3
	t.Cleanup(func() { sondeo, maxPausas = vs, vm })

	prod, err := NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	pv := mock.New()
	pv.Caido = true
	proc := &Processor{Store: repo, Provider: pv, Ladder: ladder, Salud: &Salud{}}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	wg.Add(1)
	go func() { defer wg.Done(); (&Relay{Repo: repo, Client: prod}).Run(ctx) }()
	for _, c := range Consumidores(brokers, proc, prod, colas...) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := c.Run(ctx); err != nil {
				t.Error(err)
			}
		}()
	}

	id := crearCPE(t, repo, colas[0].Topic).ID
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		ins, err := repo.Intentos(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range ins {
			if in.Op == "send" && in.Resultado == "transitorio" {
				return // pasó a la escalera
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("el registro sigue retenido: no pasó a la escalera tras maxPausas sondeos")
}

// Un NotBefore lejano en una partición no retrasa a las demás: cada partición tiene su propio worker.
func TestConcurrenciaPorParticion(t *testing.T) {
	repo, brokers := testRepo(t), testBrokers(t)
	colas, _ := testColas(t, brokers)
	ladder := NewLadder([]time.Duration{time.Second, 2 * time.Second, 3 * time.Second})
	ladder.Topics = [3]string{colas[1].Topic, colas[2].Topic, colas[3].Topic}
	lejano, cercano := crearCPE(t, repo, colas[0].Topic), crearCPE(t, repo, colas[0].Topic)

	enviados := make(chan string, 2)
	proc := &Processor{Store: repo, Provider: mock.New(), Ladder: ladder, Notify: func(e Evento) {
		if e.Estado == domain.EstadoPendiente {
			enviados <- e.ComprobanteID
		}
	}}
	prod, err := NewProducer(brokers)
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	manual, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer manual.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := func(id string, nb time.Time) []byte {
		b, _ := json.Marshal(Envelope{ComprobanteID: id, Op: "send", NotBefore: nb})
		return b
	}
	// Holgado: unirse al grupo puede tardar varios segundos (rebalanceo inicial).
	limite := time.Now().Add(10 * time.Second)
	if err := manual.ProduceSync(ctx,
		&kgo.Record{Topic: colas[0].Topic, Partition: 0, Value: env(lejano.ID, limite)},
		&kgo.Record{Topic: colas[0].Topic, Partition: 1, Value: env(cercano.ID, time.Now())},
	).FirstErr(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- (&Consumer{Brokers: brokers, Group: colas[0].Group, Topic: colas[0].Topic, Proc: proc, Producer: prod}).Run(ctx)
	}()
	select {
	case id := <-enviados:
		if id != cercano.ID {
			t.Fatalf("primero se envió %s; want el de NotBefore inmediato %s", id, cercano.ID)
		}
		if time.Now().After(limite) {
			t.Fatal("el registro inmediato esperó al lejano")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("el registro inmediato no se procesó")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
