package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/provider/mock"
	"github.com/farid/factuflow/internal/repository"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func testLadder() Ladder {
	return Ladder{
		Topics:  [3]string{"cpe.retry.1m", "cpe.retry.5m", "cpe.retry.30m"},
		Delays:  [3]time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute},
		DLQ:     "cpe.dlq",
		MaxPoll: 24 * time.Hour,
	}
}

// fakeStore imita repository.Repo en memoria, incluida la verificación de estados de lockEstado.
type fakeStore struct {
	c                              domain.Comprobante
	fileName                       string
	notas                          []byte
	faults                         []byte
	intentos                       []repository.Intento
	lease                          time.Time // lease_until; el reloj del fake es t0
	liberados                      int
	caidasAbiertas, caidasCerradas int
}

func (s *fakeStore) AbrirCaida(context.Context, time.Time) error  { s.caidasAbiertas++; return nil }
func (s *fakeStore) CerrarCaida(context.Context, time.Time) error { s.caidasCerradas++; return nil }

func newFakeStore(estado domain.Estado) *fakeStore {
	return &fakeStore{
		c:        domain.Comprobante{ID: "c1", Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 7, Estado: estado},
		fileName: "20123456789-01-F001-00000007",
	}
}

func (s *fakeStore) Obtener(_ context.Context, id string) (domain.Comprobante, domain.Totales, error) {
	if id != s.c.ID {
		return domain.Comprobante{}, domain.Totales{}, domain.ErrNoEncontrado
	}
	return s.c, domain.Totales{}, nil
}

func (s *fakeStore) DocumentBody(_ context.Context, id string) (string, []byte, error) {
	return s.fileName, []byte(`{}`), nil
}

func (s *fakeStore) Reclamar(_ context.Context, _ string, lease time.Duration) (bool, error) {
	if (s.c.Estado != domain.EstadoEncolado && s.c.Estado != domain.EstadoEnviando) || s.lease.After(t0) {
		return false, nil
	}
	s.c.Estado, s.lease = domain.EstadoEnviando, t0.Add(lease)
	return true, nil
}

func (s *fakeStore) Transicionar(_ context.Context, _ string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) error {
	cur := s.c.Estado
	if (cur == domain.EstadoAceptado || cur == domain.EstadoRechazado) && a != cur {
		return fmt.Errorf("final: %w", domain.ErrEstadoInvalido)
	}
	if !slices.Contains(desde, cur) {
		return fmt.Errorf("estado %s: %w", cur, domain.ErrEstadoInvalido)
	}
	s.c.Estado, s.lease = a, time.Time{}
	if set.ProviderDocumentID != nil {
		s.c.ProviderDocumentID = *set.ProviderDocumentID
	}
	if set.XMLURL != nil {
		s.c.XMLURL = *set.XMLURL
	}
	if set.CDRURL != nil {
		s.c.CDRURL = *set.CDRURL
	}
	if set.ArchivosEstado != nil {
		s.c.ArchivosEstado = *set.ArchivosEstado
	}
	if set.Notas != nil {
		s.notas = set.Notas
	}
	if set.Faults != nil {
		s.faults = set.Faults
	}
	s.intentos = append(s.intentos, in)
	return nil
}

func (s *fakeStore) Liberar(_ context.Context, _ string) error {
	s.liberados++
	if s.c.Estado == domain.EstadoEnviando {
		s.lease = time.Time{}
	}
	return nil
}

// spy cuenta las llamadas a FindBySerieNumero sobre el mock.
type spy struct {
	*mock.Mock
	finds int
}

func (s *spy) FindBySerieNumero(ctx context.Context, tipo, serie string, n int) (*provider.Documento, error) {
	s.finds++
	return s.Mock.FindBySerieNumero(ctx, tipo, serie, n)
}

func newProcessor(st Store, pv provider.InvoicingProvider) (*Processor, *[]Evento) {
	var evs []Evento
	return &Processor{Store: st, Provider: pv, Ladder: testLadder(), Now: func() time.Time { return t0 },
		Notify: func(e Evento) { evs = append(evs, e) }}, &evs
}

func sendEnv() Envelope { return Envelope{ComprobanteID: "c1", Op: "send"} }

func TestLadderAfter(t *testing.T) {
	l := testLadder()
	hace := func(d time.Duration) *time.Time { x := t0.Add(-d); return &x }
	cases := []struct {
		name      string
		env       Envelope
		topic     string
		notBefore time.Time
		attempt   int
	}{
		{"send attempt 0", Envelope{Op: "send", Attempt: 0}, "cpe.retry.1m", t0.Add(time.Minute), 1},
		{"send attempt 1", Envelope{Op: "send", Attempt: 1}, "cpe.retry.5m", t0.Add(5 * time.Minute), 2},
		{"send attempt 2", Envelope{Op: "send", Attempt: 2}, "cpe.retry.30m", t0.Add(30 * time.Minute), 3},
		{"send attempt 3", Envelope{Op: "send", Attempt: 3}, "cpe.dlq", time.Time{}, 3},
		{"poll 25h", Envelope{Op: "poll", Attempt: 1, FirstPollAt: hace(25 * time.Hour)}, "cpe.dlq", time.Time{}, 1},
		{"poll 2h attempt 5", Envelope{Op: "poll", Attempt: 5, FirstPollAt: hace(2 * time.Hour)}, "cpe.retry.30m", t0.Add(30 * time.Minute), 6},
		{"poll attempt 0", Envelope{Op: "poll", Attempt: 0, FirstPollAt: hace(time.Minute)}, "cpe.retry.5m", t0.Add(5 * time.Minute), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := l.After(tc.env, t0, "boom")
			if n.Topic != tc.topic {
				t.Fatalf("topic = %q, want %q", n.Topic, tc.topic)
			}
			if n.Env.LastError != "boom" {
				t.Errorf("LastError = %q", n.Env.LastError)
			}
			if tc.topic == "cpe.dlq" {
				return
			}
			if !n.Env.NotBefore.Equal(tc.notBefore) || n.Env.Attempt != tc.attempt {
				t.Errorf("NotBefore=%v Attempt=%d, want %v %d", n.Env.NotBefore, n.Env.Attempt, tc.notBefore, tc.attempt)
			}
		})
	}
}

func TestProcessorSendOK(t *testing.T) {
	st, pv := newFakeStore(domain.EstadoEncolado), mock.New()
	p, evs := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if st.c.Estado != domain.EstadoPendiente || st.c.ProviderDocumentID != "mock-1" {
		t.Fatalf("estado=%s docID=%q", st.c.Estado, st.c.ProviderDocumentID)
	}
	if n.Topic != "cpe.retry.1m" || n.Env.Op != "poll" || n.Env.Attempt != 0 || !n.Env.NotBefore.Equal(t0.Add(time.Minute)) ||
		n.Env.FirstPollAt == nil || !n.Env.FirstPollAt.Equal(t0) {
		t.Fatalf("next = %+v", n)
	}
	last := st.intentos[len(st.intentos)-1]
	if last.Op != "send" || last.Nivel != "emit" || last.Resultado != "ok" {
		t.Errorf("intento = %+v", last)
	}
	if len(*evs) == 0 || (*evs)[len(*evs)-1].Estado != domain.EstadoPendiente || (*evs)[0].FileName != st.fileName {
		t.Errorf("eventos = %+v", *evs)
	}
}

func TestProcessorSendRechazado(t *testing.T) {
	st, pv := newFakeStore(domain.EstadoEncolado), mock.New()
	pv.FailSendN, pv.SendErr = 1, &provider.RejectedError{HTTPStatus: 400, Detail: "RUC del cliente inválido"}
	p, _ := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if n != (Next{}) || st.c.Estado != domain.EstadoError {
		t.Fatalf("next=%+v estado=%s", n, st.c.Estado)
	}
	var faults []string
	if err := json.Unmarshal(st.faults, &faults); err != nil || len(faults) != 1 || !strings.Contains(faults[0], "RUC del cliente inválido") {
		t.Fatalf("faults=%s err=%v", st.faults, err)
	}
}

func TestProcessorSendTransitorioHastaDLQ(t *testing.T) {
	st, pv := newFakeStore(domain.EstadoEncolado), mock.New()
	pv.FailSendN = 10
	p, evs := newProcessor(st, pv)
	env := sendEnv()
	var n Next
	for i := 0; i < 4; i++ {
		var err error
		if n, err = p.Handle(context.Background(), env); err != nil {
			t.Fatal(err)
		}
		env = n.Env
	}
	if st.c.Estado != domain.EstadoDLQ || len(pv.Sends) != 4 || n.Topic != "cpe.dlq" || n.Env.LastError == "" {
		t.Fatalf("estado=%s sends=%d next=%+v", st.c.Estado, len(pv.Sends), n)
	}
	var niveles []string
	for _, in := range st.intentos {
		niveles = append(niveles, in.Nivel+":"+in.Resultado)
	}
	want := []string{"emit:transitorio", "1m:transitorio", "5m:transitorio", "30m:dlq"}
	if !slices.Equal(niveles, want) {
		t.Errorf("intentos = %v, want %v", niveles, want)
	}
	if (*evs)[len(*evs)-1].Estado != domain.EstadoDLQ {
		t.Errorf("último evento = %+v", (*evs)[len(*evs)-1])
	}
}

func TestProcessorSendAmbiguoAdoptaDocumentoExistente(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	m.AmbiguousSendN = 1
	pv := &spy{Mock: m}
	p, _ := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if st.c.Estado != domain.EstadoEnviando || n.Topic != "cpe.retry.1m" || !n.Env.Ambiguo || n.Env.Attempt != 1 {
		t.Fatalf("tras 1er Handle: estado=%s next=%+v", st.c.Estado, n)
	}
	n, err = p.Handle(context.Background(), n.Env)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 1 || pv.finds != 2 { // búsqueda antes de cada Send; el 2º Handle adopta sin enviar
		t.Fatalf("sends=%d finds=%d", len(m.Sends), pv.finds)
	}
	if st.c.Estado != domain.EstadoPendiente || st.c.ProviderDocumentID != "mock-1" || n.Topic != "cpe.retry.1m" || n.Env.Op != "poll" {
		t.Fatalf("estado=%s docID=%q next=%+v", st.c.Estado, st.c.ProviderDocumentID, n)
	}
	if last := st.intentos[len(st.intentos)-1]; last.Resultado != "adoptado" {
		t.Errorf("intento = %+v, se esperaba adoptado", last)
	}
}

// Caída entre Send OK y el commit: el mensaje se reentrega con Attempt 0 y el CPE sigue ENVIANDO.
func TestProcessorReentregaEnEnviandoNoReenvia(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEnviando), mock.New()
	m.Docs["mock-1"] = provider.Documento{ID: "mock-1", Status: provider.Pendiente, FileName: "20123456789-01-F001-00000007"}
	p, _ := newProcessor(st, m)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 0 || st.c.Estado != domain.EstadoPendiente || n.Env.Op != "poll" {
		t.Fatalf("sends=%d estado=%s next=%+v", len(m.Sends), st.c.Estado, n)
	}
}

func TestProcessorReenvioTrasExcepcionEnviaDeNuevo(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	m.Docs["exc-1"] = provider.Documento{ID: "exc-1", Status: provider.Excepcion, FileName: st.fileName}
	p, _ := newProcessor(st, m)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 1 || st.c.Estado != domain.EstadoPendiente || st.c.ProviderDocumentID == "exc-1" || n.Env.Op != "poll" {
		t.Fatalf("sends=%d estado=%s docID=%q next=%+v", len(m.Sends), st.c.Estado, st.c.ProviderDocumentID, n)
	}
}

func TestProcessorReenvioDesdeDLQNoDuplica(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	m.Docs["mock-1"] = provider.Documento{ID: "mock-1", Status: provider.Pendiente, FileName: st.fileName}
	p, _ := newProcessor(st, m)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 0 || st.c.Estado != domain.EstadoPendiente || st.c.ProviderDocumentID != "mock-1" || n.Topic != "cpe.retry.1m" {
		t.Fatalf("sends=%d estado=%s docID=%q next=%+v", len(m.Sends), st.c.Estado, st.c.ProviderDocumentID, n)
	}
	if st.intentos[0].Resultado != "adoptado" {
		t.Errorf("intento = %+v, se esperaba adoptado", st.intentos[0])
	}
}

// Si la búsqueda previa falla, APISUNAT está caída: el registro se retiene (error) sin enviar, sin gastar intento
// y con el lease liberado para que el reintento del mismo registro pueda reclamar.
func TestProcessorBusquedaTransitoriaNoEnvia(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	p, evs := newProcessor(st, &findFalla{Mock: m})
	p.Salud = &Salud{}
	n, err := p.Handle(context.Background(), sendEnv())
	if !errors.Is(err, ErrProveedorCaido) {
		t.Fatalf("err = %v, want ErrProveedorCaido", err)
	}
	if len(m.Sends) != 0 || st.c.Estado != domain.EstadoEnviando || n != (Next{}) || len(st.intentos) != 0 {
		t.Fatalf("sends=%d estado=%s next=%+v intentos=%d", len(m.Sends), st.c.Estado, n, len(st.intentos))
	}
	if st.liberados != 1 || !st.lease.IsZero() {
		t.Fatalf("lease no liberado: liberados=%d lease=%v", st.liberados, st.lease)
	}
	if p.Salud.CaidaDesde() == nil || !hayEvento(*evs, "apisunat_caida") {
		t.Fatalf("salud=%v eventos=%+v", p.Salud.CaidaDesde(), *evs)
	}
	// Reintento del mismo registro con APISUNAT aún caída: no vuelve a notificar la caída.
	if _, err := p.Handle(context.Background(), sendEnv()); !errors.Is(err, ErrProveedorCaido) {
		t.Fatalf("2º intento err = %v", err)
	}
	if contarEventos(*evs, "apisunat_caida") != 1 {
		t.Fatalf("eventos de caída = %d, want 1", contarEventos(*evs, "apisunat_caida"))
	}
}

func hayEvento(evs []Evento, detalle string) bool { return contarEventos(evs, detalle) > 0 }

func contarEventos(evs []Evento, detalle string) int {
	n := 0
	for _, e := range evs {
		if e.Detalle == detalle {
			n++
		}
	}
	return n
}

func TestProcessorPollCaidoNoRegistraIntento(t *testing.T) {
	st, m, p := pollSetup(provider.Pendiente)
	p.Salud = &Salud{}
	m.Caido = true
	first := t0
	n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll", FirstPollAt: &first})
	if !errors.Is(err, ErrProveedorCaido) {
		t.Fatalf("err = %v, want ErrProveedorCaido", err)
	}
	if n != (Next{}) || len(st.intentos) != 0 || st.c.Estado != domain.EstadoPendiente {
		t.Fatalf("next=%+v intentos=%d estado=%s", n, len(st.intentos), st.c.Estado)
	}
}

func TestProcessorSaludSeRecupera(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	p, evs := newProcessor(st, m)
	p.Salud = &Salud{}
	m.Caido = true
	if _, err := p.Handle(context.Background(), sendEnv()); !errors.Is(err, ErrProveedorCaido) {
		t.Fatalf("err = %v", err)
	}
	m.Caido = false
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if n.Env.Op != "poll" || st.c.Estado != domain.EstadoPendiente || p.Salud.CaidaDesde() != nil {
		t.Fatalf("next=%+v estado=%s salud=%v", n, st.c.Estado, p.Salud.CaidaDesde())
	}
	if contarEventos(*evs, "apisunat_ok") != 1 {
		t.Fatalf("eventos = %+v", *evs)
	}
}

// Un Send que se corta sigue por la escalera; si al reintentar APISUNAT está caída, se retiene sin reenviar.
func TestProcessorSendCortadoLuegoCaido(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	m.FailSendN = 1
	p, _ := newProcessor(st, m)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if n.Topic != "cpe.retry.1m" || n.Env.Attempt != 1 {
		t.Fatalf("next = %+v", n)
	}
	m.Caido = true
	if _, err := p.Handle(context.Background(), n.Env); !errors.Is(err, ErrProveedorCaido) {
		t.Fatalf("err = %v, want ErrProveedorCaido", err)
	}
	if len(m.Sends) != 1 {
		t.Fatalf("sends = %d, want 1", len(m.Sends))
	}
}

type findFalla struct{ *mock.Mock }

func (findFalla) FindBySerieNumero(context.Context, string, string, int) (*provider.Documento, error) {
	return nil, &provider.TransientError{HTTPStatus: 503, Err: fmt.Errorf("getAll caído")}
}

// Otro handler (rebalanceo, cadena duplicada) tiene el envío en curso: no se busca ni se envía,
// pero el mensaje se difiere un lease para no perder el CPE si ese handler murió.
func TestProcessorEnviandoConLeaseVigenteNoReenvia(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEnviando), mock.New()
	st.lease = t0.Add(10 * time.Second)
	pv := &spy{Mock: m}
	p, _ := newProcessor(st, pv)
	env := Envelope{ComprobanteID: "c1", Op: "send", Attempt: 2}
	n, err := p.Handle(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 0 || pv.finds != 0 || len(st.intentos) != 0 || st.c.Estado != domain.EstadoEnviando {
		t.Fatalf("sends=%d finds=%d intentos=%v estado=%s", len(m.Sends), pv.finds, st.intentos, st.c.Estado)
	}
	if n.Topic != "cpe.retry.1m" || n.Env.Attempt != 2 || !n.Env.NotBefore.Equal(t0.Add(defaultLease+time.Minute)) {
		t.Fatalf("next = %+v, se esperaba diferido un lease sin consumir intento", n)
	}
}

func TestProcessorLeaseVencidoReclama(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEnviando), mock.New()
	st.lease = t0.Add(-time.Second)
	pv := &spy{Mock: m}
	p, _ := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "send", Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if pv.finds != 1 || len(m.Sends) != 1 || st.c.Estado != domain.EstadoPendiente || n.Env.Op != "poll" || !st.lease.IsZero() {
		t.Fatalf("finds=%d sends=%d estado=%s lease=%v next=%+v", pv.finds, len(m.Sends), st.c.Estado, st.lease, n)
	}
}

func TestProcessorConDocumentIDNoReenvia(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	st.c.ProviderDocumentID = "mock-9"
	p, _ := newProcessor(st, m)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 0 || st.c.Estado != domain.EstadoPendiente || n.Topic != "cpe.retry.1m" || n.Env.Op != "poll" {
		t.Fatalf("sends=%d estado=%s next=%+v", len(m.Sends), st.c.Estado, n)
	}
}

func TestProcessorIgnoraMensajeDuplicado(t *testing.T) {
	for _, e := range []domain.Estado{domain.EstadoAceptado, domain.EstadoRechazado, domain.EstadoError} { // PENDIENTE reprograma el poll: ver TestProcessorSendSobrePendienteReprogramaPoll
		t.Run(string(e), func(t *testing.T) {
			st, pv := newFakeStore(e), mock.New()
			p, _ := newProcessor(st, pv)
			n, err := p.Handle(context.Background(), sendEnv())
			if err != nil {
				t.Fatal(err)
			}
			if len(pv.Sends) != 0 || n != (Next{}) || st.c.Estado != e || len(st.intentos) != 0 {
				t.Fatalf("sends=%d next=%+v estado=%s intentos=%v", len(pv.Sends), n, st.c.Estado, st.intentos)
			}
		})
	}
	t.Run("poll sobre ACEPTADO", func(t *testing.T) {
		st, pv := newFakeStore(domain.EstadoAceptado), mock.New()
		p, _ := newProcessor(st, pv)
		n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll"})
		if err != nil || n != (Next{}) || len(st.intentos) != 0 {
			t.Fatalf("err=%v next=%+v intentos=%v", err, n, st.intentos)
		}
	})
}

func pollSetup(seq ...provider.Status) (*fakeStore, *mock.Mock, *Processor) {
	st, m := newFakeStore(domain.EstadoPendiente), mock.New()
	st.c.ProviderDocumentID = "mock-1"
	m.Docs["mock-1"] = provider.Documento{ID: "mock-1", FileName: st.fileName, XMLURL: "https://x/xml", CDRURL: "https://x/cdr",
		Notes: []string{"nota 1"}, Faults: []string{"fault 1"}}
	m.StatusSeq = seq
	p, _ := newProcessor(st, m)
	return st, m, p
}

func TestProcessorPollFinal(t *testing.T) {
	st, _, p := pollSetup(provider.Pendiente, provider.Aceptado)
	first := t0
	env := Envelope{ComprobanteID: "c1", Op: "poll", FirstPollAt: &first}
	n, err := p.Handle(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	if n.Topic != "cpe.retry.5m" || n.Env.Op != "poll" || n.Env.Attempt != 1 || st.c.Estado != domain.EstadoPendiente {
		t.Fatalf("1er poll: next=%+v estado=%s", n, st.c.Estado)
	}
	n, err = p.Handle(context.Background(), n.Env)
	if err != nil {
		t.Fatal(err)
	}
	if n != (Next{}) || st.c.Estado != domain.EstadoAceptado || st.c.XMLURL != "https://x/xml" || st.c.CDRURL != "https://x/cdr" {
		t.Fatalf("2º poll: next=%+v c=%+v", n, st.c)
	}
	if string(st.notas) != `["nota 1"]` {
		t.Errorf("notas = %s", st.notas)
	}
	got := []string{st.intentos[0].Nivel + ":" + st.intentos[0].Resultado, st.intentos[1].Nivel + ":" + st.intentos[1].Resultado}
	if !slices.Equal(got, []string{"1m:pendiente", "5m:aceptado"}) {
		t.Errorf("intentos = %v", got)
	}
}

func TestProcessorPollExcepcion(t *testing.T) {
	st, _, p := pollSetup(provider.Excepcion)
	n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll"})
	if err != nil {
		t.Fatal(err)
	}
	if n != (Next{}) || st.c.Estado != domain.EstadoExcepcion || string(st.faults) != `["fault 1"]` {
		t.Fatalf("next=%+v estado=%s faults=%s", n, st.c.Estado, st.faults)
	}
}

func TestProcessorPollVenceADLQ(t *testing.T) {
	st, _, p := pollSetup(provider.Pendiente)
	first := t0.Add(-25 * time.Hour)
	n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll", Attempt: 40, FirstPollAt: &first})
	if err != nil {
		t.Fatal(err)
	}
	if n.Topic != "cpe.dlq" || st.c.Estado != domain.EstadoDLQ {
		t.Fatalf("next=%+v estado=%s", n, st.c.Estado)
	}
}

// numRepetida simula APISUNAT: el documento ya existe pero getAll aún no lo listaba en la búsqueda previa al Send,
// y el Send responde 400 "1033" (numeración repetida). indexado=false: getAll nunca lo encuentra.
type numRepetida struct {
	*mock.Mock
	indexado bool
	finds    int
}

func (s *numRepetida) FindBySerieNumero(_ context.Context, _, serie string, _ int) (*provider.Documento, error) {
	s.finds++
	if s.finds == 1 || !s.indexado {
		return nil, nil
	}
	return &provider.Documento{ID: "prev-1", Status: provider.Pendiente, FileName: "20123456789-01-" + serie + "-00000007"}, nil
}

func TestProcessorRechazo1033Adopta(t *testing.T) {
	for _, detail := range []string{
		`{"code":"1033","message":"Numeración repetida. El documento con número 'F001-00000007' ya existe."}`,
		`{"code":1033,"message":"Numeración repetida"}`,
	} {
		t.Run("encontrado tras 1033: adopta "+detail[:14], func(t *testing.T) {
			st, m := newFakeStore(domain.EstadoEncolado), mock.New()
			m.FailSendN, m.SendErr = 1, &provider.RejectedError{HTTPStatus: 400, Detail: detail}
			pv := &numRepetida{Mock: m, indexado: true}
			p, _ := newProcessor(st, pv)
			n, err := p.Handle(context.Background(), sendEnv())
			if err != nil {
				t.Fatal(err)
			}
			if st.c.Estado != domain.EstadoPendiente || st.c.ProviderDocumentID != "prev-1" || n.Topic != "cpe.retry.1m" || n.Env.Op != "poll" {
				t.Fatalf("estado=%s docID=%q next=%+v", st.c.Estado, st.c.ProviderDocumentID, n)
			}
			if len(m.Sends) != 1 || pv.finds != 2 {
				t.Fatalf("sends=%d finds=%d", len(m.Sends), pv.finds)
			}
			if last := st.intentos[len(st.intentos)-1]; last.Resultado != "adoptado" || last.HTTPStatus != 0 {
				t.Errorf("intento = %+v, se esperaba adoptado", last)
			}
		})
	}
	t.Run("no encontrado tras 1033: transitorio", func(t *testing.T) {
		st, m := newFakeStore(domain.EstadoEncolado), mock.New()
		m.FailSendN, m.SendErr = 1, &provider.RejectedError{HTTPStatus: 400, Detail: `{"code":"1033","message":"Numeración repetida"}`}
		p, _ := newProcessor(st, &numRepetida{Mock: m})
		n, err := p.Handle(context.Background(), sendEnv())
		if err != nil {
			t.Fatal(err)
		}
		if st.c.Estado != domain.EstadoEnviando || n.Topic != "cpe.retry.1m" || n.Env.Attempt != 1 || !n.Env.Ambiguo {
			t.Fatalf("estado=%s next=%+v", st.c.Estado, n)
		}
		if last := st.intentos[len(st.intentos)-1]; last.Resultado == "rechazado" || !strings.Contains(last.Error, "1033") {
			t.Fatalf("intento = %+v", last)
		}
	})
	t.Run("otro código con 1033 en el mensaje: ERROR", func(t *testing.T) {
		st, m := newFakeStore(domain.EstadoEncolado), mock.New()
		m.FailSendN, m.SendErr = 1, &provider.RejectedError{HTTPStatus: 400, Detail: `{"code":"2017","message":"El RUC 20100331033 no está habilitado"}`}
		pv := &numRepetida{Mock: m, indexado: true}
		p, _ := newProcessor(st, pv)
		n, err := p.Handle(context.Background(), sendEnv())
		if err != nil {
			t.Fatal(err)
		}
		if st.c.Estado != domain.EstadoError || n != (Next{}) || pv.finds != 1 {
			t.Fatalf("estado=%s next=%+v finds=%d", st.c.Estado, n, pv.finds)
		}
	})
}

// Reentrega del send tras caer entre Handle (ya PENDIENTE) y publicar el poll: sin reprogramar, nadie haría poll.
func TestProcessorSendSobrePendienteReprogramaPoll(t *testing.T) {
	st, m := newFakeStore(domain.EstadoPendiente), mock.New()
	st.c.ProviderDocumentID = "mock-1"
	pv := &spy{Mock: m}
	p, _ := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sends) != 0 || pv.finds != 0 || len(st.intentos) != 0 || st.c.Estado != domain.EstadoPendiente {
		t.Fatalf("sends=%d finds=%d intentos=%v estado=%s", len(m.Sends), pv.finds, st.intentos, st.c.Estado)
	}
	if n.Topic != "cpe.retry.1m" || n.Env.Op != "poll" || n.Env.Attempt != 0 || n.Env.ComprobanteID != "c1" ||
		!n.Env.NotBefore.Equal(t0.Add(time.Minute)) || n.Env.FirstPollAt == nil || !n.Env.FirstPollAt.Equal(t0) {
		t.Fatalf("next = %+v", n)
	}
}

// lento bloquea FindBySerieNumero o Send hasta que vence el ctx (o 1 s, para que el test no cuelgue sin el arreglo).
type lento struct {
	*mock.Mock
	enFind bool
}

func bloquear(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Second):
		return fmt.Errorf("lento: sin deadline")
	}
}

func (l *lento) FindBySerieNumero(ctx context.Context, tipo, serie string, n int) (*provider.Documento, error) {
	if l.enFind {
		return nil, bloquear(ctx)
	}
	return l.Mock.FindBySerieNumero(ctx, tipo, serie, n)
}

func (l *lento) Send(ctx context.Context, fileName string, body []byte, email string) (string, error) {
	if !l.enFind {
		return "", bloquear(ctx)
	}
	return l.Mock.Send(ctx, fileName, body, email)
}

// Las llamadas al proveedor quedan acotadas al lease: si vence, otro handler podría reclamar y enviar en paralelo.
func TestProcessorProveedorLentoAcotadoAlLease(t *testing.T) {
	const lease = 100 * time.Millisecond
	for _, tc := range []struct {
		name      string
		enFind    bool
		resultado string
		ambiguo   bool
	}{
		{"send lento: ambiguo", false, "ambiguo", true},
		{"find lento: transitorio sin enviar", true, "transitorio", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, m := newFakeStore(domain.EstadoEncolado), mock.New()
			p, _ := newProcessor(st, &lento{Mock: m, enFind: tc.enFind})
			p.Lease = lease
			start := time.Now()
			n, err := p.Handle(context.Background(), sendEnv())
			if err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d >= lease {
				t.Fatalf("Handle tardó %v, más que el lease %v", d, lease)
			}
			last := st.intentos[len(st.intentos)-1]
			if st.c.Estado != domain.EstadoEnviando || n.Topic != "cpe.retry.1m" || n.Env.Ambiguo != tc.ambiguo || last.Resultado != tc.resultado || len(m.Sends) != 0 {
				t.Fatalf("estado=%s next=%+v intento=%+v sends=%d", st.c.Estado, n, last, len(m.Sends))
			}
		})
	}
}

// Un 401/403/404 de getAll o getById no es una caída: pausar por él bloquearía el tópico entero para siempre.
type findStatus struct {
	*mock.Mock
	status int
}

func (f findStatus) FindBySerieNumero(context.Context, string, string, int) (*provider.Documento, error) {
	return nil, &provider.TransientError{HTTPStatus: f.status, Err: fmt.Errorf("respuesta inesperada")}
}

func TestProcessorErrorAjenoACaidaUsaEscalera(t *testing.T) {
	for _, status := range []int{401, 403, 404} {
		st, m := newFakeStore(domain.EstadoEncolado), mock.New()
		p, _ := newProcessor(st, findStatus{Mock: m, status: status})
		p.Salud = &Salud{}
		n, err := p.Handle(context.Background(), sendEnv())
		if err != nil {
			t.Fatalf("status %d: err = %v, want escalera", status, err)
		}
		if n.Topic != p.Ladder.Topics[0] || len(st.intentos) != 1 || p.Salud.CaidaDesde() != nil {
			t.Fatalf("status %d: next=%+v intentos=%d caida=%v", status, n, len(st.intentos), p.Salud.CaidaDesde())
		}
	}
}

// Tras muchos sondeos sobre el mismo registro el consumidor pide la escalera: un registro envenenado termina en
// DLQ en vez de retener el tópico indefinidamente.
func TestProcessorConEscaleraNoPausa(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	p, _ := newProcessor(st, &findFalla{Mock: m})
	n, err := p.Handle(conEscalera(context.Background()), sendEnv())
	if err != nil || n.Topic != p.Ladder.Topics[0] || len(m.Sends) != 0 {
		t.Fatalf("send: next=%+v err=%v sends=%d", n, err, len(m.Sends))
	}

	st2, m2, p2 := pollSetup(provider.Pendiente)
	m2.Caido = true
	first := t0
	n, err = p2.Handle(conEscalera(context.Background()), Envelope{ComprobanteID: "c1", Op: "poll", FirstPollAt: &first})
	if err != nil || n.Topic == "" || n.Topic == p2.Ladder.DLQ || len(st2.intentos) != 1 {
		t.Fatalf("poll: next=%+v err=%v intentos=%d", n, err, len(st2.intentos))
	}
}

func TestProcessorRechazoGuardaCodigo(t *testing.T) {
	st, pv := newFakeStore(domain.EstadoEncolado), mock.New()
	pv.FailSendN, pv.SendErr = 1, &provider.RejectedError{HTTPStatus: 400, Detail: `{"code":"2017","message":"RUC"}`}
	p, _ := newProcessor(st, pv)
	if _, err := p.Handle(context.Background(), sendEnv()); err != nil {
		t.Fatal(err)
	}
	u := st.intentos[len(st.intentos)-1]
	if !slices.Equal(u.Codigos, []string{"2017"}) || !strings.Contains(string(u.SUNAT), "2017") {
		t.Fatalf("intento = %+v sunat=%s", u, u.SUNAT)
	}
}

func TestProcessorPollExcepcionGuardaCodigos(t *testing.T) {
	st, m, p := pollSetup(provider.Pendiente, provider.Excepcion)
	m.Docs["mock-1"] = provider.Documento{ID: "mock-1", FileName: st.fileName, Faults: []string{"3105: x"}, Notes: []string{"4252: y"}}
	first := t0
	n, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll", FirstPollAt: &first})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.intentos[0].Codigos) != 0 || st.intentos[0].SUNAT != nil { // poll pendiente: sin códigos
		t.Fatalf("pendiente = %+v", st.intentos[0])
	}
	if _, err := p.Handle(context.Background(), n.Env); err != nil {
		t.Fatal(err)
	}
	u := st.intentos[len(st.intentos)-1]
	var s struct{ Faults, Notas []string }
	if err := json.Unmarshal(u.SUNAT, &s); err != nil || !slices.Equal(u.Codigos, []string{"3105", "4252"}) ||
		!slices.Equal(s.Faults, []string{"3105: x"}) || !slices.Equal(s.Notas, []string{"4252: y"}) {
		t.Fatalf("intento = %+v sunat=%s err=%v", u, u.SUNAT, err)
	}
}

func TestProcessorCaidaRegistraUnaVez(t *testing.T) {
	st, m := newFakeStore(domain.EstadoEncolado), mock.New()
	p, _ := newProcessor(st, m)
	p.Salud = &Salud{}
	m.Caido = true
	for range 2 {
		if _, err := p.Handle(context.Background(), sendEnv()); !errors.Is(err, ErrProveedorCaido) {
			t.Fatalf("err = %v", err)
		}
	}
	if st.caidasAbiertas != 1 || st.caidasCerradas != 0 {
		t.Fatalf("abiertas=%d cerradas=%d", st.caidasAbiertas, st.caidasCerradas)
	}
	m.Caido = false
	if _, err := p.Handle(context.Background(), sendEnv()); err != nil {
		t.Fatal(err)
	}
	if st.caidasCerradas != 1 {
		t.Fatalf("cerradas = %d", st.caidasCerradas)
	}
}

func TestProcessorPlazoVencidoBloqueaSendPeroAdoptaExistente(t *testing.T) {
	st, pv := newFakeStore(domain.EstadoEncolado), mock.New()
	st.c.FechaEmision = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) // >3 días antes de t0 (2026-12-09)
	p, _ := newProcessor(st, pv)
	n, err := p.Handle(context.Background(), sendEnv())
	if err != nil || n.Topic != "" || st.c.Estado != domain.EstadoError || len(pv.Sends) != 0 {
		t.Fatalf("vencido debe pasar a ERROR sin Send: next=%+v estado=%s sends=%d err=%v", n, st.c.Estado, len(pv.Sends), err)
	}
	u := st.intentos[len(st.intentos)-1]
	if u.Resultado != "plazo_vencido" || !slices.Equal(u.Codigos, []string{"2108"}) {
		t.Fatalf("intento = %+v", u)
	}

	// Si ya existía en APISUNAT aunque venciera, FindBySerieNumero lo adopta y sigue el poll.
	st2, pv2 := newFakeStore(domain.EstadoEncolado), mock.New()
	st2.c.FechaEmision = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pv2.Docs["doc-prev"] = provider.Documento{ID: "doc-prev", Status: provider.Pendiente, FileName: "20123456789-01-F001-00000007"}
	p2, _ := newProcessor(st2, pv2)
	n2, err := p2.Handle(context.Background(), sendEnv())
	if err != nil || n2.Env.Op != "poll" || st2.c.Estado != domain.EstadoPendiente || st2.c.ProviderDocumentID != "doc-prev" {
		t.Fatalf("adopción falló: next=%+v estado=%s prov=%s err=%v", n2, st2.c.Estado, st2.c.ProviderDocumentID, err)
	}
}

func TestProcessorPollMarcaArchivosPendientesYDisparaOnFinal(t *testing.T) {
	st, _, p := pollSetup(provider.Aceptado)
	var triggered []string
	p.OnFinal = func(id string) { triggered = append(triggered, id) }
	first := t0
	if _, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "poll", FirstPollAt: &first}); err != nil {
		t.Fatal(err)
	}
	if st.c.ArchivosEstado != "PENDIENTE" || !slices.Equal(triggered, []string{"c1"}) {
		t.Fatalf("archivosEstado=%q triggered=%v", st.c.ArchivosEstado, triggered)
	}
}

// fakeBajas imita repository.Repo para la tabla bajas.
type fakeBajas struct {
	b        *repository.Baja
	intentos []repository.Intento
}

func (f *fakeBajas) ObtenerBaja(context.Context, string) (*repository.Baja, error) {
	if f.b == nil {
		return nil, nil
	}
	b := *f.b
	return &b, nil
}

func (f *fakeBajas) ReclamarBaja(context.Context, string, time.Duration) (bool, error) {
	if f.b.Estado != domain.EstadoEncolado && f.b.Estado != domain.EstadoEnviando {
		return false, nil
	}
	f.b.Estado = domain.EstadoEnviando
	return true, nil
}

func (f *fakeBajas) LiberarBaja(context.Context, string) error { return nil }

func (f *fakeBajas) TransicionarBaja(_ context.Context, _ string, desde []domain.Estado, a domain.Estado, set repository.Cambios, in repository.Intento) error {
	if !slices.Contains(desde, f.b.Estado) {
		return fmt.Errorf("baja %s: %w", f.b.Estado, domain.ErrEstadoInvalido)
	}
	f.b.Estado = a
	if set.ProviderDocumentID != nil {
		f.b.ProviderDocumentID = *set.ProviderDocumentID
	}
	if set.FileName != nil {
		f.b.FileName = *set.FileName
	}
	if set.XMLURL != nil {
		f.b.XMLURL = *set.XMLURL
	}
	f.intentos = append(f.intentos, in)
	return nil
}

// voidFalla hace fallar Void con err sin tocar el resto del mock.
type voidFalla struct {
	*mock.Mock
	err   error
	voids int
}

func (v *voidFalla) Void(ctx context.Context, id, motivo string) (string, error) {
	v.voids++
	if v.err != nil {
		return "", v.err
	}
	return v.Mock.Void(ctx, id, motivo)
}

func bajaSetup(pv provider.InvoicingProvider, m *mock.Mock) (*Processor, *fakeBajas, *[]Evento, *[]string) {
	st := newFakeStore(domain.EstadoAceptado)
	st.c.ProviderDocumentID = "orig"
	m.Docs["orig"] = provider.Documento{ID: "orig", Status: provider.Aceptado, FileName: st.fileName}
	fb := &fakeBajas{b: &repository.Baja{ComprobanteID: "c1", Motivo: "Error en el precio", Estado: domain.EstadoEncolado}}
	p, evs := newProcessor(st, pv)
	p.Bajas = fb
	var finales []string
	p.OnFinal = func(id string) { finales = append(finales, id) }
	return p, fb, evs, &finales
}

func TestBajaEnviaYSondeaHastaAceptado(t *testing.T) {
	m := mock.New()
	p, fb, evs, finales := bajaSetup(m, m)
	next, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "void_send"})
	if err != nil || fb.b.Estado != domain.EstadoPendiente || next.Env.Op != "void_poll" || next.Topic != "cpe.retry.1m" {
		t.Fatalf("void_send: next=%+v baja=%+v err=%v", next, fb.b, err)
	}
	if m.Docs["orig"].Status != provider.Baja {
		t.Fatalf("el original debe quedar BAJA en el proveedor")
	}
	ra := m.Docs[fb.b.ProviderDocumentID]
	ra.Status, ra.XMLURL, ra.FileName = provider.Aceptado, "https://x.apisunat.com/ra.xml", "20123456789-RA-20261209-00001"
	m.Docs[ra.ID] = ra
	if next, err = p.Handle(context.Background(), next.Env); err != nil || next.Topic != "" {
		t.Fatalf("void_poll: %+v %v", next, err)
	}
	if fb.b.Estado != domain.EstadoAceptado || fb.b.FileName != ra.FileName || len(*finales) != 1 {
		t.Fatalf("baja = %+v, finales = %v", fb.b, *finales)
	}
	for _, e := range *evs {
		if e.Estado != domain.EstadoAceptado || !strings.HasPrefix(e.Detalle, "baja ") {
			t.Fatalf("los eventos de baja conservan el estado del CPE: %+v", e)
		}
	}
	if ops := []string{fb.intentos[0].Op, fb.intentos[1].Op}; ops[0] != "baja" || ops[1] != "baja_poll" {
		t.Fatalf("intentos = %v", ops)
	}
}

func TestBajaRechazadaPorAPISUNATQuedaEnError(t *testing.T) {
	m := mock.New()
	pv := &voidFalla{Mock: m, err: &provider.RejectedError{HTTPStatus: 400, Detail: "fuera de plazo"}}
	p, fb, _, _ := bajaSetup(pv, m)
	if next, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "void_send"}); err != nil || next.Topic != "" {
		t.Fatalf("%+v %v", next, err)
	}
	if fb.b.Estado != domain.EstadoError || fb.intentos[0].Resultado != "rechazado" {
		t.Fatalf("baja = %+v intentos=%+v", fb.b, fb.intentos)
	}
}

func TestBajaTransitoriaReintentaYAdoptaSiYaFigura(t *testing.T) {
	m := mock.New()
	pv := &voidFalla{Mock: m, err: &provider.TransientError{Err: errors.New("timeout"), Ambiguo: true}}
	p, fb, _, _ := bajaSetup(pv, m)
	next, err := p.Handle(context.Background(), Envelope{ComprobanteID: "c1", Op: "void_send"})
	if err != nil || next.Topic != "cpe.retry.1m" || !next.Env.Ambiguo || fb.b.Estado != domain.EstadoEnviando {
		t.Fatalf("reintento: %+v baja=%+v %v", next, fb.b, err)
	}
	// El voidBill ambiguo sí llegó: el original ya figura BAJA y no se vuelve a pedir.
	o := m.Docs["orig"]
	o.Status = provider.Baja
	m.Docs["orig"] = o
	if _, err := p.Handle(context.Background(), next.Env); err != nil {
		t.Fatal(err)
	}
	if fb.b.Estado != domain.EstadoAceptado || pv.voids != 1 || fb.intentos[len(fb.intentos)-1].Resultado != "adoptado" {
		t.Fatalf("baja = %+v voids=%d", fb.b, pv.voids)
	}
}
