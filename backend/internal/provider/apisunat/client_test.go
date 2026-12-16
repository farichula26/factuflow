package apisunat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/farid/factuflow/internal/provider"
)

const tok = "SECRET-TOKEN-123"

func newTS(t *testing.T, h http.HandlerFunc) (*httptest.Server, *Client) {
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts, New(ts.URL, "pid-1", tok, ts.Client())
}

func TestSendOK(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/personas/v1/sendBill" || r.Method != "POST" {
			t.Errorf("ruta %s %s", r.Method, r.URL.Path)
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if b["personaId"] != "pid-1" || b["personaToken"] != tok || b["fileName"] != "F-1" {
			t.Errorf("body %v", b)
		}
		if _, ok := b["documentBody"].(map[string]any); !ok {
			t.Errorf("documentBody no es objeto: %T", b["documentBody"])
		}
		if _, ok := b["customerEmail"]; ok {
			t.Errorf("customerEmail debe omitirse si vacío")
		}
		w.Write([]byte(`{"status":"PENDIENTE","documentId":"doc-1"}`))
	})
	id, err := c.Send(context.Background(), "F-1", []byte(`{"a":1}`), "")
	if err != nil || id != "doc-1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

// Postgres rechaza UTF-8 inválido en text y NUL en text/jsonb: un texto así de APISUNAT no se podría guardar en
// intentos y el consumidor reintentaría el registro para siempre, bloqueando la cola.
func TestTextosAptosParaPostgres(t *testing.T) {
	apto := func(s string) bool { return utf8.ValidString(s) && !strings.Contains(s, "\x00") }
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getById") {
			w.Write([]byte(`{"_id":"d","status":"RECHAZADO","faults":["2017 Numeración\u0000"],"notes":[{"code":"4000\u0000"}]}`))
			return
		}
		w.WriteHeader(400)
		w.Write([]byte("Numeraci\xf3n\x00 repetida")) // Latin-1 y NUL desde un proxy
	})
	_, err := c.Send(context.Background(), "F-1", []byte(`{}`), "")
	var re *provider.RejectedError
	if !errors.As(err, &re) || !apto(re.Detail) || !apto(err.Error()) {
		t.Fatalf("detalle no apto: %q", err)
	}
	d, err := c.Get(context.Background(), "d")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(d.Faults, d.Notes...) {
		if !apto(s) {
			t.Errorf("fault/nota no apta: %q", s)
		}
	}
}

func TestSend400(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"status":"ERROR","error":{"message":"x"}}`))
	})
	_, err := c.Send(context.Background(), "F-1", []byte(`{}`), "")
	var re *provider.RejectedError
	if !errors.As(err, &re) || !strings.Contains(re.Detail, `"x"`) {
		t.Fatalf("err=%v", err)
	}
}

func TestSend503(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	_, err := c.Send(context.Background(), "F-1", []byte(`{}`), "")
	var te *provider.TransientError
	if !errors.As(err, &te) || !te.Ambiguo || te.HTTPStatus != 503 {
		t.Fatalf("err=%v", err)
	}
}

func TestSend429NoAmbiguo(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	_, err := c.Send(context.Background(), "F-1", []byte(`{}`), "")
	var te *provider.TransientError
	if !errors.As(err, &te) || te.Ambiguo {
		t.Fatalf("err=%v", err)
	}
}

func TestSendConexionRechazada(t *testing.T) {
	ts, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {})
	ts.Close()
	_, err := c.Send(context.Background(), "F-1", []byte(`{}`), "")
	var te *provider.TransientError
	if !errors.As(err, &te) || te.Ambiguo {
		t.Fatalf("err=%v", err)
	}
}

func TestSendTimeoutAmbiguo(t *testing.T) {
	_, c := newTS(t, hang(t))
	ctx, cancel := context.WithTimeout(context.Background(), 50*1e6)
	defer cancel()
	_, err := c.Send(ctx, "F-1", []byte(`{}`), "")
	var te *provider.TransientError
	if !errors.As(err, &te) || !te.Ambiguo {
		t.Fatalf("err=%v", err)
	}
}

func TestGet(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/documents/doc-1/getById" {
			t.Errorf("ruta %s", r.URL.Path)
		}
		w.Write([]byte(`{"status":"RECHAZADO","xml":"http://x/xml","cdr":"http://x/cdr","fileName":"F-1",
			"faults":["f1",{"code":"2000"}],"notes":["n1"]}`))
	})
	d, err := c.Get(context.Background(), "doc-1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != provider.Rechazado || d.XMLURL != "http://x/xml" || d.CDRURL != "http://x/cdr" ||
		d.FileName != "F-1" || len(d.Faults) != 2 || d.Faults[0] != "f1" || d.Faults[1] != `{"code":"2000"}` ||
		len(d.Notes) != 1 || d.ID != "doc-1" {
		t.Fatalf("%+v", d)
	}
}

func TestFindBySerieNumero(t *testing.T) {
	resp := `[]`
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/documents/getAll" || q.Get("personaId") != "pid-1" || q.Get("personaToken") != tok ||
			q.Get("type") != "01" || q.Get("serie") != "F001" || q.Get("number") != "00000007" {
			t.Errorf("req %s", r.URL)
		}
		w.Write([]byte(resp))
	})
	d, err := c.FindBySerieNumero(context.Background(), "01", "F001", 7)
	if err != nil || d != nil {
		t.Fatalf("d=%v err=%v", d, err)
	}
	resp = `[{"_id":"abc","status":"ACEPTADO","fileName":"20100066603-01-F001-00000007"}]`
	d, err = c.FindBySerieNumero(context.Background(), "01", "F001", 7)
	if err != nil || d == nil || d.ID != "abc" || d.Status != provider.Aceptado {
		t.Fatalf("d=%v err=%v", d, err)
	}
	// forma real observada en el sandbox: getAll devuelve "id" (no "_id" ni "documentId")
	resp = `[{"id":"real","status":"ACEPTADO","fileName":"20100066603-01-F001-00000007"}]`
	d, err = c.FindBySerieNumero(context.Background(), "01", "F001", 7)
	if err != nil || d == nil || d.ID != "real" {
		t.Fatalf("[id]: d=%v err=%v", d, err)
	}
	resp = `[{"_id":"otro","status":"ACEPTADO","fileName":"20100066603-01-F001-00000008"},{"_id":"exc","status":"EXCEPCION","fileName":"20100066603-01-F001-00000007"},{"_id":"pen","status":"PENDIENTE","fileName":"20100066603-01-F001-00000007"}]`
	d, err = c.FindBySerieNumero(context.Background(), "01", "F001", 7)
	if err != nil || d == nil || d.ID != "pen" || d.Status != provider.Pendiente {
		t.Fatalf("[EXCEPCION, PENDIENTE]: d=%v err=%v", d, err)
	}
	resp = `[{"_id":"exc","status":"EXCEPCION","fileName":"20100066603-01-F001-00000007"}]`
	d, err = c.FindBySerieNumero(context.Background(), "01", "F001", 7)
	if err != nil || d != nil {
		t.Fatalf("[EXCEPCION]: d=%v err=%v", d, err)
	}
}

func TestLastNumber(t *testing.T) {
	body := `{"lastNumber":"00000012","suggestedNumber":"00000013"}`
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/personas/lastDocument" {
			t.Errorf("ruta %s", r.URL.Path)
		}
		w.Write([]byte(body))
	})
	if n, err := c.LastNumber(context.Background(), "01", "F001"); err != nil || n != 12 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	body = `{"lastNumber":""}`
	if n, err := c.LastNumber(context.Background(), "01", "F001"); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestProduction(t *testing.T) {
	body := `{"lastNumber":"00000001","production":false}`
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/personas/lastDocument" {
			t.Errorf("ruta %s", r.URL.Path)
		}
		w.Write([]byte(body))
	})
	if p, err := c.Production(context.Background(), "01", "F001"); err != nil || p {
		t.Fatalf("false: p=%v err=%v", p, err)
	}
	body = `{"lastNumber":"00000001","production":true}`
	if p, err := c.Production(context.Background(), "01", "F001"); err != nil || !p {
		t.Fatalf("true: p=%v err=%v", p, err)
	}
	// Sin el campo no se puede afirmar que es DESARROLLO: error.
	body = `{"lastNumber":"00000001"}`
	if _, err := c.Production(context.Background(), "01", "F001"); err == nil {
		t.Fatal("sin production: se esperaba error")
	}
}

func TestPDF(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/documents/doc-1/getPDF/A4/F-1.pdf" {
			t.Errorf("ruta %s", r.URL.Path)
		}
		w.Write([]byte("%PDF"))
	})
	rc, err := c.PDF(context.Background(), "doc-1", "A4", "F-1")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if b, _ := io.ReadAll(rc); string(b) != "%PDF" {
		t.Fatalf("%q", b)
	}
}

func TestTokenNoSeLoguea(t *testing.T) {
	// servidor cerrado: net/http incluiría la URL (con token en getAll) en el error
	ts, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {})
	ts.Close()
	ctx := context.Background()
	_, e1 := c.FindBySerieNumero(ctx, "01", "F001", 7)
	_, e2 := c.Send(ctx, "F-1", []byte(`{}`), "")
	_, e3 := c.Get(ctx, "doc-1")
	_, e4 := c.LastNumber(ctx, "01", "F001")
	_, e5 := c.PDF(ctx, "doc-1", "A4", "F-1")
	for i, e := range []error{e1, e2, e3, e4, e5} {
		if e == nil || strings.Contains(e.Error(), tok) {
			t.Errorf("e%d: %v", i+1, e)
		}
	}
	// timeout también (url.Error con URL)
	_, c2 := newTS(t, hang(t))
	cctx, cancel := context.WithTimeout(ctx, 50*1e6)
	defer cancel()
	_, e6 := c2.FindBySerieNumero(cctx, "01", "F001", 7)
	if e6 == nil || strings.Contains(e6.Error(), tok) {
		t.Errorf("e6: %v", e6)
	}
}

// hang retiene la request un rato (el server no detecta el cierre del cliente sin leer el body).
func hang(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }
}

func TestVoidOK(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if r.URL.Path != "/personas/v1/voidBill" || b["personaToken"] != tok || b["documentId"] != "doc-1" || b["reason"] != "Error en el precio" {
			t.Errorf("%s %v", r.URL.Path, b)
		}
		w.Write([]byte(`{"status":"PENDIENTE","documentId":"ra-1"}`))
	})
	if id, err := c.Void(context.Background(), "doc-1", "Error en el precio"); err != nil || id != "ra-1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestVoidSinDocumentIDEsAmbiguo(t *testing.T) {
	_, c := newTS(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"PENDIENTE"}`)) })
	_, err := c.Void(context.Background(), "doc-1", "Error en el precio")
	var te *provider.TransientError
	if !errors.As(err, &te) || !te.Ambiguo {
		t.Fatalf("err = %v", err)
	}
}
