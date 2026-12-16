package handler

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/provider/mock"
	"github.com/farid/factuflow/internal/repository"
)

// testRepo devuelve un Repo sobre un schema aleatorio ya migrado, con las series F001 y B001.

func testRepo(t *testing.T) *repository.Repo {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no definida")
	}
	ctx := context.Background()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	schema := "t_" + hex.EncodeToString(b)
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
	for _, s := range []struct {
		t domain.TipoComprobante
		s string
	}{{domain.TipoFactura, "F001"}, {domain.TipoBoleta, "B001"}} {
		id, _, err := r.UpsertSerie(ctx, s.t, s.s)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.ReconciliarSerie(ctx, id, 0); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func nuevoServer(t *testing.T) (*Server, *mock.Mock) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("secreta"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		AdminUser: "admin", AdminPasswordHash: string(hash), SessionSecret: strings.Repeat("k", 32),
		EmisorRUC: "20123456789", EmisorRazonSocial: "EMISOR SAC", EmisorDireccion: "AV. LIMA 123", EmisorUbigeo: "150101",
		IGVTasa: decimal.RequireFromString("0.18"), APISUNATEnv: "DESARROLLO", APISUNATBaseURL: "https://back.apisunat.com",
		ArchiveDir: t.TempDir(),
	}
	m := mock.New()
	s := New(cfg, testRepo(t), m, &Hub{}, nil)
	s.Hoy = func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, lima) }
	return s, m
}

func do(t *testing.T, s *Server, method, path, body string, ck *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	if ck != nil {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	return rec
}

func sesion(t *testing.T, s *Server) *http.Cookie {
	t.Helper()
	rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"admin","clave":"secreta"}`, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "ff_session" {
			return c
		}
	}
	t.Fatal("login sin cookie ff_session")
	return nil
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("json %q: %v", rec.Body, err)
	}
}

const factura = `{"tipo":"01","serie":"F001","fecha_emision":"2026-12-09","moneda":"PEN","forma_pago":"Contado",
	"cliente":{"tipo_doc":"6","num_doc":"20100070970","nombre":"ACME SAC"},
	"items":[{"descripcion":"Servicio","unidad":"ZZ","cantidad":"2","valor_unitario":"125.00","afectacion":"10"}]}`

func crearCPE(t *testing.T, s *Server, ck *http.Cookie) string {
	t.Helper()
	rec := do(t, s, http.MethodPost, "/api/cpe", factura, ck)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	var out struct{ ID string }
	decode(t, rec, &out)
	return out.ID
}

func serieID(t *testing.T, s *Server, serie string) repository.Serie {
	t.Helper()
	ss, err := s.Repo.Series(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ss {
		if x.Serie == serie {
			return x
		}
	}
	t.Fatalf("serie %s no existe", serie)
	return repository.Serie{}
}

func TestSinSesion401(t *testing.T) {
	s, _ := nuevoServer(t)
	if rec := do(t, s, http.MethodGet, "/healthz", "", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("healthz: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("sin cookie: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"admin","clave":"mala"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("clave mala: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"otro","clave":"secreta"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("usuario malo: %d", rec.Code)
	}
	ck := sesion(t, s)
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode || ck.Path != "/" || ck.Secure {
		t.Errorf("cookie = %+v", ck)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe", "", ck); rec.Code != http.StatusOK {
		t.Errorf("con cookie: %d %s", rec.Code, rec.Body)
	}
	rec := do(t, s, http.MethodGet, "/api/me", "", ck)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"usuario":"admin"`) || !strings.Contains(rec.Body.String(), `"ambiente":"DESARROLLO"`) {
		t.Errorf("me: %d %s", rec.Code, rec.Body)
	}
	alterada := *ck
	alterada.Value = strings.Replace(ck.Value, ck.Value[:4], "AAAA", 1)
	if rec := do(t, s, http.MethodGet, "/api/cpe", "", &alterada); rec.Code != http.StatusUnauthorized {
		t.Errorf("cookie alterada: %d", rec.Code)
	}
	vencida := http.Cookie{Name: "ff_session", Value: s.firmar("admin", time.Now().Add(-time.Minute))}
	if rec := do(t, s, http.MethodGet, "/api/cpe", "", &vencida); rec.Code != http.StatusUnauthorized {
		t.Errorf("cookie vencida: %d", rec.Code)
	}
	rec = do(t, s, http.MethodPost, "/api/logout", "", ck)
	if rec.Code != http.StatusNoContent || len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Errorf("logout: %d %v", rec.Code, rec.Result().Cookies())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"usuario":"admin","clave":"secreta"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	if c := rec.Result().Cookies(); len(c) != 1 || !c[0].Secure {
		t.Errorf("tras https la cookie debe ser Secure: %v", c)
	}
}

func TestLoginThrottle(t *testing.T) {
	s, _ := nuevoServer(t)
	for i := 1; i <= 5; i++ {
		if rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"admin","clave":"mala"}`, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("intento %d: %d", i, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"admin","clave":"mala"}`, nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("6.º intento: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodPost, "/api/login", `{"usuario":"admin","clave":"secreta"}`, nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("clave buena durante el bloqueo: %d", rec.Code)
	}
}

// Ráfaga concurrente desde una IP: el intento se reserva antes de bcrypt, así que solo 5 llegan a verificar la clave.
func TestLoginThrottleConcurrente(t *testing.T) {
	s, _ := nuevoServer(t)
	h := s.Routes()
	const n = 20
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"usuario":"admin","clave":"mala"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			codes <- rec.Code
		}()
	}
	wg.Wait()
	close(codes)
	cuenta := map[int]int{}
	for c := range codes {
		cuenta[c]++
	}
	if cuenta[http.StatusUnauthorized] > maxFallos || cuenta[http.StatusUnauthorized]+cuenta[http.StatusTooManyRequests] != n {
		t.Errorf("respuestas = %v; se esperaba a lo más %d × 401 y el resto 429", cuenta, maxFallos)
	}
}

func TestContentTypeRequerido415(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	for _, path := range []string{"/api/cpe", "/api/login"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(factura))
		req.Header.Set("Content-Type", "text/plain")
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		s.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodPost, "/api/cpe", `{"tipo":"01","desconocido":1}`, ck); rec.Code != http.StatusBadRequest {
		t.Errorf("campo desconocido: %d", rec.Code)
	}
}

func TestSSERecibeEvento(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ts := httptest.NewServer(s.Routes())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", resp.StatusCode)
	}

	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	req.AddCookie(ck)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("headers = %v", resp.Header)
	}
	// Los headers llegan después de Subscribe: el evento ya tiene destinatario.
	s.Hub.Publish(kafka.Evento{ComprobanteID: "c1", FileName: "F", Estado: domain.EstadoAceptado, At: time.Now()})
	sc := bufio.NewScanner(resp.Body)
	var evento, data string
	for sc.Scan() && data == "" {
		switch l := sc.Text(); {
		case strings.HasPrefix(l, "event: "):
			evento = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			data = strings.TrimPrefix(l, "data: ")
		}
	}
	var e map[string]any
	if err := json.Unmarshal([]byte(data), &e); err != nil || evento != "cpe" || e["comprobante_id"] != "c1" || e["estado"] != "ACEPTADO" {
		t.Errorf("evento %q %q: %v", evento, data, err)
	}
	cancel()
	resp.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for s.Hub.suscriptores() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := s.Hub.suscriptores(); n != 0 {
		t.Errorf("suscriptores tras desconectar = %d", n)
	}
}

func TestHubDescartaSiLleno(t *testing.T) {
	var h Hub
	ch, unsub := h.Subscribe()
	defer unsub()
	for i := 0; i < 40; i++ {
		h.Publish(kafka.Evento{ComprobanteID: "x"}) // no bloquea aunque nadie lea
	}
	if len(ch) != 32 {
		t.Errorf("buffer = %d", len(ch))
	}
}

func TestThrottleVentana(t *testing.T) {
	var th throttle
	t0 := time.Now()
	for i := 0; i < maxFallos; i++ {
		if !th.reservar("ip", t0) {
			t.Fatalf("intento %d rechazado", i+1)
		}
	}
	if th.reservar("ip", t0.Add(ventanaFallos-time.Second)) || !th.reservar("otra", t0) {
		t.Error("el bloqueo debe ser por IP y durar la ventana")
	}
	if !th.reservar("ip", t0.Add(ventanaFallos)) {
		t.Error("tras el bloqueo la IP vuelve a tener intentos")
	}
	th.reservar("x", t0)
	if !th.reservar("x", t0.Add(ventanaFallos+time.Second)) || th.m["x"].n != 1 {
		t.Error("los intentos fuera de la ventana no se acumulan")
	}
	th.exito("ip")
	if _, ok := th.m["ip"]; ok {
		t.Error("el éxito debe borrar el registro")
	}
}

func TestResilienciaInformaCaidaAPISUNAT(t *testing.T) {
	s, m := nuevoServer(t)
	ck := sesion(t, s)
	var out struct {
		CaidaDesde  *time.Time        `json:"apisunat_caida_desde"`
		Recurrentes []json.RawMessage `json:"recurrentes"`
	}
	decode(t, do(t, s, http.MethodGet, "/api/resiliencia", "", ck), &out)
	if out.CaidaDesde != nil || out.Recurrentes == nil {
		t.Fatalf("sin caída: %+v", out)
	}

	s.Salud = &kafka.Salud{}
	m.Caido = true
	id := crearCPE(t, s, ck)
	proc := &kafka.Processor{Store: s.Repo, Provider: m, Ladder: kafka.NewLadder([]time.Duration{time.Minute, time.Minute, time.Minute}), Now: s.hoy, Salud: s.Salud}
	if _, err := proc.Handle(context.Background(), kafka.Envelope{ComprobanteID: id, Op: "send"}); !errors.Is(err, kafka.ErrProveedorCaido) {
		t.Fatalf("handle: %v", err)
	}
	decode(t, do(t, s, http.MethodGet, "/api/resiliencia", "", ck), &out)
	if out.CaidaDesde == nil {
		t.Fatal("apisunat_caida_desde = null con APISUNAT caída")
	}
}

func TestBandejasHTTP(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	crearCPE(t, s, ck)
	rec := do(t, s, http.MethodGet, "/api/cpe?estado=ERROR,FOO", "", ck)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"campo":"estado"`) {
		t.Fatalf("estado inválido: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, s, http.MethodGet, "/api/cpe?estado=ENCOLADO,ENVIANDO", "", ck)
	var lista struct{ Total int }
	decode(t, rec, &lista)
	if rec.Code != http.StatusOK || lista.Total != 1 {
		t.Fatalf("listar: %d %s", rec.Code, rec.Body)
	}
	rec = do(t, s, http.MethodGet, "/api/cpe/conteo", "", ck)
	var conteo map[string]int
	decode(t, rec, &conteo)
	if rec.Code != http.StatusOK || conteo["ENCOLADO"] != 1 || len(conteo) != 1 {
		t.Fatalf("conteo: %d %s", rec.Code, rec.Body)
	}
}

func TestReenviarDLQMasivo(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	var ids []string
	for range 3 {
		id := crearCPE(t, s, ck)
		if err := s.Repo.Transicionar(ctx, id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoDLQ, repository.Cambios{}, repository.Intento{Op: "send", Resultado: "dlq"}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	var out struct{ Reencolados, Fallidos int }
	rec := do(t, s, http.MethodPost, "/api/cpe/reenviar-dlq", "{}", ck)
	decode(t, rec, &out)
	if rec.Code != http.StatusAccepted || out.Reencolados != 3 || out.Fallidos != 0 {
		t.Fatalf("reenviar: %d %s", rec.Code, rec.Body)
	}
	for _, id := range ids {
		c, _, err := s.Repo.Obtener(ctx, id)
		if err != nil || c.Estado != domain.EstadoEncolado {
			t.Fatalf("%s: estado %s, %v", id, c.Estado, err)
		}
	}
	rec = do(t, s, http.MethodPost, "/api/cpe/reenviar-dlq", "{}", ck)
	decode(t, rec, &out)
	if out.Reencolados != 0 {
		t.Fatalf("2ª llamada: %s", rec.Body)
	}
}

// El monitor muestra la espera real de cada nivel (RETRY_DELAYS), no la del nombre histórico del tópico.
func TestColasDTO(t *testing.T) {
	qs := []kafka.QueueStats{{Topic: "cpe.emit", Lag: 2}, {Topic: "cpe.retry.1m"}, {Topic: "cpe.retry.5m"}, {Topic: "cpe.retry.30m"}, {Topic: "cpe.dlq"}}
	got := colasDTO(qs, []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute})
	want := []struct {
		nombre string
		espera int64
	}{{"Emisión", 0}, {"Reintento 1", 60}, {"Reintento 2", 120}, {"Reintento 3", 300}, {"DLQ", 0}}
	if len(got) != len(want) {
		t.Fatalf("colas = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Nombre != w.nombre || got[i].EsperaSeg != w.espera || got[i].Topic != qs[i].Topic {
			t.Errorf("cola %d = %+v, want %s espera %d", i, got[i], w.nombre, w.espera)
		}
	}
	if got[0].Lag != 2 {
		t.Errorf("lag de emit = %d, want 2", got[0].Lag)
	}
}

// Un proxy (Vite en desarrollo, Node/nginx delante) no reenvía los headers hasta el primer byte del cuerpo: sin un
// comentario inicial el navegador esperaba al primer ping (15 s) para abrir el EventSource y la UI decía "Inactivo".
func TestSSEEnviaUnByteAlConectar(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ts := httptest.NewServer(s.Routes())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	req.AddCookie(ck)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b := make([]byte, 1)
	if _, err := resp.Body.Read(b); err != nil || b[0] != ':' {
		t.Fatalf("primer byte = %q, err = %v; want un comentario SSE inmediato", b, err)
	}
}

// La sesión vence tras 12 h sin uso, no 12 h después del login: cada petición (como mucho cada 5 min) la renueva.
func TestSesionSeRenuevaConElUso(t *testing.T) {
	s, _ := nuevoServer(t)
	vieja := &http.Cookie{Name: "ff_session", Value: s.firmar("admin", time.Now().Add(time.Hour))} // emitida hace 11 h
	rec := do(t, s, http.MethodGet, "/api/me", "", vieja)
	cs := rec.Result().Cookies()
	if rec.Code != 200 || len(cs) != 1 || cs[0].Name != "ff_session" || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("renovación: %d %v", rec.Code, cs)
	}
	if _, exp, ok := s.verificar(cs[0].Value, time.Now()); !ok || time.Until(exp) < duracionSesion-time.Minute {
		t.Errorf("la renovada vence en %v; want ≈ %v", time.Until(exp), duracionSesion)
	}
	if cs[0].MaxAge != int(duracionSesion/time.Second) {
		t.Errorf("MaxAge = %d", cs[0].MaxAge)
	}

	nueva := &http.Cookie{Name: "ff_session", Value: s.firmar("admin", time.Now().Add(duracionSesion))}
	if rec := do(t, s, http.MethodGet, "/api/me", "", nueva); rec.Code != 200 || len(rec.Result().Cookies()) != 0 {
		t.Errorf("recién emitida no se renueva: %d %v", rec.Code, rec.Result().Cookies())
	}

	// Cerrar sesión con una cookie vieja no debe renovarla: la única Set-Cookie es la que la borra.
	rec = do(t, s, http.MethodPost, "/api/logout", "", vieja)
	if cs := rec.Result().Cookies(); rec.Code != http.StatusNoContent || len(cs) != 1 || cs[0].MaxAge >= 0 {
		t.Errorf("logout con cookie vieja: %d %v", rec.Code, cs)
	}
}
