package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// doKey es do() autenticado con una API key en vez de la cookie de sesión.
func doKey(t *testing.T, s *Server, method, path, body, key string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	return rec
}

func crearKey(t *testing.T, s *Server, ck *http.Cookie, nombre string) (id int64, key string) {
	t.Helper()
	rec := do(t, s, http.MethodPost, "/api/integraciones", `{"nombre":"`+nombre+`"}`, ck)
	var out struct {
		ID  int64
		Key string
	}
	decode(t, rec, &out)
	if rec.Code != http.StatusCreated {
		t.Fatalf("crear key: %d %s", rec.Code, rec.Body)
	}
	return out.ID, out.Key
}

func TestAPIKeyCicloDeVida(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	id, key := crearKey(t, s, ck, "pos-caja1")
	if !strings.HasPrefix(key, "fy_") || len(key) != 46 {
		t.Fatalf("key = %q", key)
	}
	rec := do(t, s, http.MethodGet, "/api/integraciones", "", ck)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), key) || strings.Contains(rec.Body.String(), `"hash"`) ||
		!strings.Contains(rec.Body.String(), key[:7]) {
		t.Fatalf("listar: %d %s", rec.Code, rec.Body)
	}
	rec = doKey(t, s, http.MethodPost, "/api/cpe", factura, key)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("emitir con key: %d %s", rec.Code, rec.Body)
	}
	var cpe struct{ ID string }
	decode(t, rec, &cpe)
	for _, p := range []string{"/api/cpe/" + cpe.ID, "/api/cpe/" + cpe.ID + "/impresion"} {
		if rec := doKey(t, s, http.MethodGet, p, "", key); rec.Code != http.StatusOK {
			t.Fatalf("GET %s con key: %d", p, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodPost, "/api/integraciones/"+itoa(id)+"/revocar", "{}", ck); rec.Code != http.StatusNoContent {
		t.Fatalf("revocar: %d %s", rec.Code, rec.Body)
	}
	if rec := doKey(t, s, http.MethodPost, "/api/cpe", factura, key); rec.Code != http.StatusUnauthorized {
		t.Fatalf("key revocada: %d", rec.Code)
	}
	if rec := doKey(t, s, http.MethodGet, "/api/cpe/"+cpe.ID, "", "fy_inventada"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("key inventada: %d", rec.Code)
	}
}

func TestAPIKeyRutaProhibida(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	_, key := crearKey(t, s, ck, "pos-caja1")
	id := crearCPE(t, s, ck)
	for _, r := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/integraciones", ""},
		{http.MethodPost, "/api/integraciones", `{"nombre":"otra"}`},
		{http.MethodPost, "/api/cpe/reenviar-dlq", "{}"},
		{http.MethodPut, "/api/cpe/" + id, factura},
		{http.MethodGet, "/api/cpe", ""},
		{http.MethodGet, "/api/cpe/conteo", ""},
		{http.MethodGet, "/api/resiliencia", ""},
	} {
		if rec := doKey(t, s, r.method, r.path, r.body, key); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s con key: %d, want 403", r.method, r.path, rec.Code)
		}
	}
}

func TestAPIKeyNombreInvalido(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	for _, n := range []string{"", "ui", "Con Espacio", strings.Repeat("a", 41)} {
		if rec := do(t, s, http.MethodPost, "/api/integraciones", `{"nombre":"`+n+`"}`, ck); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("nombre %q: %d", n, rec.Code)
		}
	}
}

func ultimoCorrelativo(t *testing.T, s *Server) int {
	t.Helper()
	var n int
	if err := s.Repo.Pool.QueryRow(context.Background(), `SELECT ultimo_correlativo FROM series WHERE serie='F001'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestIdempotencia(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	_, key := crearKey(t, s, ck, "pos-caja1")
	antes := ultimoCorrelativo(t, s)
	r1 := doKey(t, s, http.MethodPost, "/api/cpe", factura, key, "Idempotency-Key", "venta-1")
	r2 := doKey(t, s, http.MethodPost, "/api/cpe", factura, key, "Idempotency-Key", "venta-1")
	var a, b struct{ ID string }
	decode(t, r1, &a)
	decode(t, r2, &b)
	if r1.Code != http.StatusAccepted || r2.Code != http.StatusOK || a.ID == "" || a.ID != b.ID {
		t.Fatalf("r1=%d %s r2=%d %s", r1.Code, r1.Body, r2.Code, r2.Body)
	}
	if !strings.Contains(r2.Body.String(), `"impresion"`) {
		t.Fatalf("respuesta idempotente sin impresión: %s", r2.Body)
	}
	if d := ultimoCorrelativo(t, s) - antes; d != 1 {
		t.Fatalf("correlativos consumidos = %d, want 1", d)
	}
	// La misma clave desde la UI (otro origen) es otra venta.
	req := httptest.NewRequest(http.MethodPost, "/api/cpe", strings.NewReader(factura))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "venta-1")
	req.AddCookie(ck)
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ui con la misma clave: %d %s", rec.Code, rec.Body)
	}
	// La UI reintenta tras perder la respuesta: mismo CPE, sin otro número.
	antes = ultimoCorrelativo(t, s)
	req = httptest.NewRequest(http.MethodPost, "/api/cpe", strings.NewReader(factura))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "venta-1")
	req.AddCookie(ck)
	rec2 := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec2, req)
	var u1, u2 struct{ ID string }
	decode(t, rec, &u1)
	decode(t, rec2, &u2)
	if rec2.Code != http.StatusOK || u1.ID != u2.ID || ultimoCorrelativo(t, s) != antes {
		t.Fatalf("reintento ui: %d %s (ids %s / %s)", rec2.Code, rec2.Body, u1.ID, u2.ID)
	}
	if rec := doKey(t, s, http.MethodPost, "/api/cpe", factura, key, "Idempotency-Key", strings.Repeat("x", 101)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("clave larga: %d", rec.Code)
	}
}

func TestIdempotenciaConcurrente(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	_, key := crearKey(t, s, ck, "pos-caja1")
	antes := ultimoCorrelativo(t, s)
	ids := make([]string, 10)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doKey(t, s, http.MethodPost, "/api/cpe", factura, key, "Idempotency-Key", "venta-concurrente")
			var out struct{ ID string }
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			ids[i] = out.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("ids = %v", ids)
		}
	}
	if d := ultimoCorrelativo(t, s) - antes; d != 1 {
		t.Fatalf("correlativos consumidos = %d, want 1", d)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Un proxy con autenticación básica manda "Authorization: Basic …" en cada pedido del navegador: la sesión de la
// UI no puede romperse por eso. Solo "Bearer fy_…" toma el camino de API key.
func TestAuthorizationAjenoNoAnulaLaSesion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	req := httptest.NewRequest(http.MethodGet, "/api/integraciones", nil)
	req.AddCookie(ck)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("con Basic + cookie = %d %s, want 200", rec.Code, rec.Body)
	}
}
