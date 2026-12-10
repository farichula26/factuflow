package sunatvalidator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

func consultaEjemplo() Consulta {
	m := decimal.RequireFromString("236.00")
	return Consulta{
		NumRUC:       "20100066603",
		CodComp:      "01",
		NumeroSerie:  "F001",
		Numero:       749,
		FechaEmision: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
		Monto:        &m,
	}
}

func TestModoSimulado(t *testing.T) {
	cl := New(Config{}, nil)
	if !cl.Simulado() {
		t.Fatal("esperaba Simulado() == true sin credenciales")
	}
	ctx := context.Background()

	res, err := cl.Validar(ctx, consultaEjemplo())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Simulado || res.EstadoCp != "1" || res.EstadoCpDesc != "ACEPTADO" || res.EstadoRucDesc != "ACTIVO" || res.CondDomiRucDesc != "HABIDO" {
		t.Fatalf("resultado simulado inesperado: %+v", res)
	}

	q0 := consultaEjemplo()
	q0.Numero = 99999999
	res0, err := cl.Validar(ctx, q0)
	if err != nil || res0.EstadoCp != "0" || res0.EstadoCpDesc != "NO EXISTE" {
		t.Fatalf("99999999 = %+v, err=%v", res0, err)
	}

	q2 := consultaEjemplo()
	q2.Numero = 99999998
	res2, err := cl.Validar(ctx, q2)
	if err != nil || res2.EstadoCp != "2" || res2.EstadoCpDesc != "ANULADO" {
		t.Fatalf("99999998 = %+v, err=%v", res2, err)
	}

	// Validación de entrada aplica también en modo simulado
	qInv := consultaEjemplo()
	qInv.Monto = nil
	if _, err := cl.Validar(ctx, qInv); !errors.Is(err, domain.ErrValidacion) {
		t.Fatalf("esperaba ErrValidacion sin monto para serie F001, got %v", err)
	}
}

func TestTokenCacheConcurrenciaYRenovacion(t *testing.T) {
	var tokenCalls atomic.Int32
	var mu sync.Mutex
	currentTime := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/clientesextranet/cid/oauth2/token/":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("grant_type") != "client_credentials" ||
				r.Form.Get("scope") != oauthScope ||
				r.Form.Get("client_id") != "cid" ||
				r.Form.Get("client_secret") != "csec" {
				t.Fatalf("form oauth2 inesperado: %v", r.Form)
			}
			n := tokenCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-" + string(rune('0'+n)),
				"token_type":   "JWT",
				"expires_in":   3600,
			})
		case "/v1/contribuyente/contribuyentes/20123456789/validarcomprobante":
			if r.Header.Get("Authorization") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"message":"Operation Success!","data":{"estadoCp":1,"estadoRuc":"00","condDomiRuc":"00","Observaciones":["Obs 1"]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := New(Config{
		AuthBaseURL:  srv.URL,
		APIBaseURL:   srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RUC:          "20123456789",
	}, srv.Client())
	cl.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return currentTime
	}

	const workers = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cl.Validar(context.Background(), consultaEjemplo())
			if err != nil {
				errs <- err
				return
			}
			if res.EstadoCp != "1" || len(res.Observaciones) != 1 || res.Observaciones[0] != "Obs 1" {
				errs <- errors.New("respuesta inesperada")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Fatalf("tokenCalls = %d, esperaba 1 bajo concurrencia", got)
	}

	// A 3539s (< 3600-60=3540s) sigue usando caché
	mu.Lock()
	currentTime = currentTime.Add(3539 * time.Second)
	mu.Unlock()
	if _, err := cl.Validar(context.Background(), consultaEjemplo()); err != nil {
		t.Fatal(err)
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Fatalf("tokenCalls antes de 60s = %d, esperaba 1", got)
	}

	// A 3541s (dentro de los últimos 60s) renueva automáticamente
	mu.Lock()
	currentTime = currentTime.Add(2 * time.Second)
	mu.Unlock()
	if _, err := cl.Validar(context.Background(), consultaEjemplo()); err != nil {
		t.Fatal(err)
	}
	if got := tokenCalls.Load(); got != 2 {
		t.Fatalf("tokenCalls en ventana de renovación = %d, esperaba 2", got)
	}
}

func TestReintento401YError422(t *testing.T) {
	var tokenCalls atomic.Int32
	var valCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/clientesextranet/cid/oauth2/token/":
			n := tokenCalls.Add(1)
			tok := "stale"
			if n > 1 {
				tok = "fresh"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "expires_in": 3600})
		case "/v1/contribuyente/contribuyentes/20123456789/validarcomprobante":
			c := valCalls.Add(1)
			if r.Header.Get("Authorization") == "Bearer stale" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if c == 3 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"success":false,"message":"Unexpected character","errorCode":"99"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"data":{"estadoCp":"2","estadoRuc":"10","condDomiRuc":"12"}}`))
		}
	}))
	defer srv.Close()

	cl := New(Config{
		AuthBaseURL:  srv.URL,
		APIBaseURL:   srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RUC:          "20123456789",
	}, srv.Client())

	res, err := cl.Validar(context.Background(), consultaEjemplo())
	if err != nil {
		t.Fatalf("reintento 401 falló: %v", err)
	}
	if res.EstadoCp != "2" || res.EstadoCpDesc != "ANULADO" || res.EstadoRucDesc != "BAJA DEFINITIVA" || res.CondDomiRucDesc != "NO HABIDO" {
		t.Fatalf("res = %+v", res)
	}
	if tokenCalls.Load() != 2 {
		t.Fatalf("tokenCalls = %d, esperaba 2 tras 401", tokenCalls.Load())
	}

	if _, err := cl.Validar(context.Background(), consultaEjemplo()); !errors.Is(err, domain.ErrValidacion) {
		t.Fatalf("esperaba ErrValidacion en 422, got %v", err)
	}
}
