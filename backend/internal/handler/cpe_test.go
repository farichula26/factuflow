package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/archiver"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/xmlutils"
)

func TestCrearCPE202(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	rec := do(t, s, http.MethodPost, "/api/cpe", factura, ck)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out map[string]any
	decode(t, rec, &out)
	if out["estado"] != "ENCOLADO" || out["file_name"] != "20123456789-01-F001-00000001" || out["id"] == "" {
		t.Errorf("respuesta = %v", out)
	}
	if tot, _ := out["totales"].(map[string]any); tot["total"] != "295.00" || tot["igv"] != "45.00" || tot["gravada"] != "250.00" || tot["detraccion"] != "0.00" {
		t.Errorf("totales = %v", out["totales"])
	}
	var n int
	if err := s.Repo.Pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE key=$1 AND topic='cpe.emit'`, out["file_name"]).Scan(&n); err != nil || n != 1 {
		t.Errorf("outbox = %d, %v", n, err)
	}
}

func TestCrearCPE422(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	body := strings.Replace(factura, `"forma_pago":"Contado"`, `"forma_pago":"Credito","cuotas":[{"numero":1,"monto":"100.00","vencimiento":"2027-01-09"}]`, 1)
	rec := do(t, s, http.MethodPost, "/api/cpe", body, ck)
	var out struct{ Error string }
	decode(t, rec, &out)
	if rec.Code != http.StatusUnprocessableEntity || out.Error == "" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	rec = do(t, s, http.MethodPost, "/api/cpe", strings.Replace(factura, "2026-12-09", "09/12/2026", 1), ck)
	var out2 struct{ Error, Campo string }
	decode(t, rec, &out2)
	if rec.Code != http.StatusUnprocessableEntity || out2.Campo != "fecha_emision" {
		t.Errorf("fecha inválida: %d %s", rec.Code, rec.Body)
	}
	if n := serieID(t, s, "F001").UltimoCorrelativo; n != 0 {
		t.Errorf("correlativo consumido: %d", n)
	}
}

func TestCrearCPESerieBloqueada(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	if err := s.Repo.BloquearSerie(context.Background(), serieID(t, s, "F001").ID, "prueba"); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, s, http.MethodPost, "/api/cpe", factura, ck); rec.Code != http.StatusConflict {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if n := serieID(t, s, "F001").UltimoCorrelativo; n != 0 {
		t.Errorf("correlativo = %d", n)
	}
}

func TestEditarSoloEnErrorOExcepcion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	id := crearCPE(t, s, ck)
	if err := s.Repo.Transicionar(ctx, id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, repository.Cambios{}, repository.Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, s, http.MethodPut, "/api/cpe/"+id, factura, ck); rec.Code != http.StatusConflict {
		t.Errorf("ACEPTADO: %d %s", rec.Code, rec.Body)
	}

	id2 := crearCPE(t, s, ck)
	if err := s.Repo.Transicionar(ctx, id2, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, repository.Cambios{}, repository.Intento{Op: "send", Error: "x"}); err != nil {
		t.Fatal(err)
	}
	boleta := strings.Replace(factura, `"tipo":"01","serie":"F001"`, `"tipo":"03","serie":"B001"`, 1)
	if rec := do(t, s, http.MethodPut, "/api/cpe/"+id2, boleta, ck); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("cambiar tipo/serie: %d %s", rec.Code, rec.Body)
	}
	editada := strings.Replace(factura, `"125.00"`, `"130.00"`, 1)
	if rec := do(t, s, http.MethodPut, "/api/cpe/"+id2, editada, ck); rec.Code != http.StatusAccepted {
		t.Fatalf("ERROR: %d %s", rec.Code, rec.Body)
	}
	c, tot, err := s.Repo.Obtener(ctx, id2)
	if err != nil || c.Estado != domain.EstadoEncolado || c.Correlativo != 2 || !tot.Total.Equal(decimal.RequireFromString("306.8")) {
		t.Errorf("editado: %v %s %d %s", err, c.Estado, c.Correlativo, tot.Total)
	}
}

func TestFlujoCPE(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	id := crearCPE(t, s, ck)

	rec := do(t, s, http.MethodGet, "/api/cpe?tipo=01&desde=2026-12-01&hasta=2026-12-31&limit=10", "", ck)
	var lista struct {
		Items []map[string]any
		Total int
	}
	decode(t, rec, &lista)
	if rec.Code != 200 || lista.Total != 1 || len(lista.Items) != 1 || lista.Items[0]["id"] != id ||
		lista.Items[0]["total"] != "295.00" || lista.Items[0]["moneda"] != "PEN" || lista.Items[0]["fecha_emision"] != "2026-12-09" {
		t.Errorf("listar: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe?desde=ayer", "", ck); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("desde inválido: %d", rec.Code)
	}

	rec = do(t, s, http.MethodGet, "/api/cpe/"+id, "", ck)
	var det map[string]any
	decode(t, rec, &det)
	if rec.Code != 200 || det["fecha_emision"] != "2026-12-09" || det["totales"] == nil || det["intentos"] == nil || det["origen"] != "ui" {
		t.Errorf("detalle: %d %s", rec.Code, rec.Body)
	}
	if it := det["items"].([]any)[0].(map[string]any); it["valor_unitario"] != "125" || it["descuento"] != "0.00" {
		t.Errorf("ítem = %v", it)
	}

	if rec := do(t, s, http.MethodPost, "/api/cpe/"+id+"/reenviar", "", ck); rec.Code != http.StatusConflict {
		t.Errorf("reenviar ENCOLADO: %d", rec.Code)
	}
	if err := s.Repo.Transicionar(ctx, id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoDLQ, repository.Cambios{}, repository.Intento{Op: "send", Error: "HTTP 503"}); err != nil {
		t.Fatal(err)
	}
	rec = do(t, s, http.MethodGet, "/api/resiliencia", "", ck)
	var res map[string]any
	decode(t, rec, &res)
	if rec.Code != 200 || res["kafka_ok"] != false || res["outbox_pendiente"] != float64(1) || len(res["dlq"].([]any)) != 1 {
		t.Errorf("resiliencia: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, http.MethodPost, "/api/cpe/"+id+"/reenviar", "", ck); rec.Code != http.StatusAccepted {
		t.Errorf("reenviar DLQ: %d %s", rec.Code, rec.Body)
	}

	rec = do(t, s, http.MethodGet, "/api/kpis?desde=2026-12-01&hasta=2026-12-31", "", ck)
	var k map[string]any
	decode(t, rec, &k)
	if rec.Code != 200 || k["por_estado"].(map[string]any)["ENCOLADO"] != float64(1) {
		t.Errorf("kpis: %d %s", rec.Code, rec.Body)
	}
}

func TestCPEIdNoUUID404(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	for _, p := range []string{"/api/cpe/no-es-uuid", "/api/cpe/00000000-0000-0000-0000-000000000000"} {
		if rec := do(t, s, http.MethodGet, p, "", ck); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
}

func TestPDFFormatoInvalido422(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	id := crearCPE(t, s, ck)
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/pdf?formato=A3", "", ck); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("formato A3: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/pdf", "", ck); rec.Code != http.StatusConflict {
		t.Errorf("sin documento: %d", rec.Code)
	}
	doc := "mock-1"
	if err := s.Repo.Transicionar(context.Background(), id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoPendiente,
		repository.Cambios{ProviderDocumentID: &doc}, repository.Intento{Op: "send"}); err != nil {
		t.Fatal(err)
	}
	rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/pdf?formato=ticket80mm", "", ck)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/pdf" || rec.Body.String() != "%PDF-mock" ||
		rec.Header().Get("Content-Disposition") != `inline; filename="20123456789-01-F001-00000001.pdf"` {
		t.Errorf("pdf: %d %v %q", rec.Code, rec.Header(), rec.Body)
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestXMLProxyRechazaHostAjeno(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	var salientes atomic.Int32
	s.HTTP.Transport = rtFunc(func(r *http.Request) (*http.Response, error) {
		salientes.Add(1)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<xml/>")), Request: r}, nil
	})
	casos := []struct {
		url    string
		code   int
		salida bool
	}{
		{"https://evil.example.com/a.xml", http.StatusBadGateway, false},
		{"https://evilapisunat.com/a.xml", http.StatusBadGateway, false},
		{"http://storage.apisunat.com/a.xml", http.StatusBadGateway, false},
		{"https://169.254.169.254/a.xml", http.StatusBadGateway, false},
		{"https://storage.apisunat.com/docs/a.xml", http.StatusOK, true},
		{"https://back.apisunat.com/a.xml", http.StatusOK, true},
	}
	for _, c := range casos {
		id := crearCPE(t, s, ck)
		u := c.url
		if err := s.Repo.Transicionar(context.Background(), id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado,
			repository.Cambios{XMLURL: &u}, repository.Intento{Op: "poll"}); err != nil {
			t.Fatal(err)
		}
		antes := salientes.Load()
		rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/xml", "", ck)
		if rec.Code != c.code || (salientes.Load() > antes) != c.salida {
			t.Errorf("%s: %d salida=%v", c.url, rec.Code, salientes.Load() > antes)
		}
		if c.code == 200 && (rec.Body.String() != "<xml/>" || rec.Header().Get("Content-Type") != "application/octet-stream" ||
			!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment")) {
			t.Errorf("%s: %v %q", c.url, rec.Header(), rec.Body)
		}
		if rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/cdr", "", ck); rec.Code != http.StatusConflict {
			t.Errorf("cdr sin url: %d", rec.Code)
		}
	}
}

func TestMontoJSON(t *testing.T) {
	var v struct{ A, B, C Monto }
	if err := json.Unmarshal([]byte(`{"A":"10.5","B":3,"C":null}`), &v); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if string(b) != `{"A":"10.50","B":"3.00","C":"0.00"}` {
		t.Errorf("monto = %s", b)
	}
	if err := json.Unmarshal([]byte(`{"A":"diez"}`), &v); err == nil {
		t.Error("monto inválido aceptado")
	}
}

func TestDetalleIncluyeFaultsYNotas(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	id := crearCPE(t, s, ck)
	rec := do(t, s, http.MethodGet, "/api/cpe/"+id, "", ck)
	if strings.Contains(rec.Body.String(), `"faults"`) || strings.Contains(rec.Body.String(), `"notas"`) {
		t.Errorf("sin faults/notas deben omitirse: %s", rec.Body)
	}
	set := repository.Cambios{Faults: []byte(`["2017: RUC no habilitado"]`), Notas: []byte(`["nota 1","nota 2"]`)}
	if err := s.Repo.Transicionar(context.Background(), id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, set,
		repository.Intento{Op: "send", Resultado: "rechazado"}); err != nil {
		t.Fatal(err)
	}
	rec = do(t, s, http.MethodGet, "/api/cpe/"+id, "", ck)
	var det struct{ Faults, Notas []string }
	decode(t, rec, &det)
	if rec.Code != 200 || len(det.Faults) != 1 || det.Faults[0] != "2017: RUC no habilitado" || len(det.Notas) != 2 || det.Notas[1] != "nota 2" {
		t.Errorf("detalle: %d %s", rec.Code, rec.Body)
	}
}

func TestListarPorEventoValidacion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	for q, campo := range map[string]string{"codigo=20x7": "codigo", "codigo=1%3Bdrop": "codigo", "reprocesos_min=0": "reprocesos_min",
		"reprocesos_min=-1": "reprocesos_min", "resultado=foo": "resultado"} {
		rec := do(t, s, http.MethodGet, "/api/cpe?"+q, "", ck)
		var out struct{ Campo string }
		decode(t, rec, &out)
		if rec.Code != http.StatusUnprocessableEntity || out.Campo != campo {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe?codigo=2017&resultado=rechazado&reprocesos_min=2", "", ck); rec.Code != 200 {
		t.Errorf("válido: %d %s", rec.Code, rec.Body)
	}
}

// La cola se pausa sin gastar intentos durante una caída: el detalle trae las caídas que vivió el caso para que la
// línea de tiempo muestre la espera.
func TestDetalleIncluyeCaidasQueVivioElCaso(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	antes := time.Now().Add(-time.Hour)
	if err := s.Repo.AbrirCaida(ctx, antes); err != nil {
		t.Fatal(err)
	}
	if err := s.Repo.CerrarCaida(ctx, antes.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	id := crearCPE(t, s, ck)
	if err := s.Repo.AbrirCaida(ctx, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	rec := do(t, s, http.MethodGet, "/api/cpe/"+id, "", ck)
	var det struct {
		Estado string
		Caidas []struct {
			Inicio    time.Time
			Fin       *time.Time
			DuracionS float64 `json:"duracion_s"`
		}
	}
	decode(t, rec, &det)
	if rec.Code != 200 || len(det.Caidas) != 1 || det.Caidas[0].Fin != nil || det.Caidas[0].DuracionS <= 0 {
		t.Errorf("caídas del caso (%s) = %+v; want solo la abierta tras crearlo", det.Estado, det.Caidas)
	}
}

func TestFechaFuturaNoGastaNumero(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	antes := serieID(t, s, "F001").UltimoCorrelativo
	body := strings.Replace(factura, `"fecha_emision":"2026-12-09"`, `"fecha_emision":"2999-01-01"`, 1)
	rec := do(t, s, http.MethodPost, "/api/cpe", body, ck)
	var out struct{ Campo string }
	decode(t, rec, &out)
	if rec.Code != http.StatusUnprocessableEntity || out.Campo != "fecha_emision" {
		t.Fatalf("fecha futura: %d %s", rec.Code, rec.Body)
	}
	if serieID(t, s, "F001").UltimoCorrelativo != antes {
		t.Error("una fecha futura no debe reservar correlativo")
	}
}

// El UBL numera las cuotas por posición (Cuota001…): la BD debe usar el mismo número, no el que mande el POS.
func TestCuotasSeNumeranPorPosicion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	body := strings.Replace(factura, `"forma_pago":"Contado"`, `"forma_pago":"Credito","cuotas":[`+
		`{"numero":0,"monto":"200.00","vencimiento":"2027-01-09"},{"numero":0,"monto":"95.00","vencimiento":"2027-02-09"}]`, 1)
	rec := do(t, s, http.MethodPost, "/api/cpe", body, ck)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("crear: %d %s", rec.Code, rec.Body)
	}
	var out struct{ ID string }
	decode(t, rec, &out)
	var det struct {
		Cuotas []struct {
			Numero int
			Monto  string
		}
	}
	decode(t, do(t, s, http.MethodGet, "/api/cpe/"+out.ID, "", ck), &det)
	if len(det.Cuotas) != 2 || det.Cuotas[0].Numero != 1 || det.Cuotas[0].Monto != "200.00" || det.Cuotas[1].Numero != 2 {
		t.Errorf("cuotas = %+v", det.Cuotas)
	}
}

func TestPlazoEmisionYClienteDireccion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	antes := serieID(t, s, "F001").UltimoCorrelativo
	vencida := strings.Replace(factura, `"fecha_emision":"2026-12-09"`, `"fecha_emision":"2026-12-01"`, 1)
	rec := do(t, s, http.MethodPost, "/api/cpe", vencida, ck)
	var errOut struct{ Campo string }
	decode(t, rec, &errOut)
	if rec.Code != http.StatusUnprocessableEntity || errOut.Campo != "fecha_emision" {
		t.Fatalf("factura vencida: %d %s", rec.Code, rec.Body)
	}
	if serieID(t, s, "F001").UltimoCorrelativo != antes {
		t.Fatal("factura fuera de plazo no debe consumir correlativo")
	}

	conDir := strings.Replace(factura, `"nombre":"ACME SAC"`, `"nombre":"ACME SAC","direccion":"AV. JAVIER PRADO 456"`, 1)
	rec = do(t, s, http.MethodPost, "/api/cpe", conDir, ck)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("crear con dirección: %d %s", rec.Code, rec.Body)
	}
	var created struct{ ID string }
	decode(t, rec, &created)
	var det struct {
		Cliente struct{ Direccion string }
	}
	decode(t, do(t, s, http.MethodGet, "/api/cpe/"+created.ID, "", ck), &det)
	if det.Cliente.Direccion != "AV. JAVIER PRADO 456" {
		t.Fatalf("dirección = %q", det.Cliente.Direccion)
	}

	// Un CPE en ERROR cuya fecha ya venció (>3 días desde s.Hoy) bloquea reenviar con 422.
	ctx := context.Background()
	if err := s.Repo.Transicionar(ctx, created.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, repository.Cambios{}, repository.Intento{Op: "send"}); err != nil {
		t.Fatal(err)
	}
	s.Hoy = func() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, lima) }
	rec = do(t, s, http.MethodPost, "/api/cpe/"+created.ID+"/reenviar", "{}", ck)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reenviar vencido: %d %s", rec.Code, rec.Body)
	}
}

func TestDescargaLocalCascadaSinProxy(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	var salientes atomic.Int32
	s.HTTP.Transport = rtFunc(func(r *http.Request) (*http.Response, error) {
		salientes.Add(1)
		return nil, io.EOF
	})

	idPG := crearCPE(t, s, ck)
	gz, err := xmlutils.GzipCompress([]byte("<Invoice/>"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Repo.GuardarArchivoComprobante(ctx, idPG, "digPG==", repository.ArchivoGuardado{
		XMLGzip: gz, CDRBytes: []byte("<CDR/>"), CDRExt: ".xml",
	}); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+idPG+"/xml", "", ck); rec.Code != http.StatusOK || rec.Body.String() != "<Invoice/>" {
		t.Fatalf("xml pg: %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+idPG+"/cdr", "", ck); rec.Code != http.StatusOK || rec.Body.String() != "<CDR/>" {
		t.Fatalf("cdr pg: %d %q", rec.Code, rec.Body.String())
	}

	// Disco local cuando no está en PG
	idDisk := crearCPE(t, s, ck)
	dir := archiver.DiskDir(s.Cfg.ArchiveDir, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	fn := domain.FileName(s.Cfg.EmisorRUC, domain.TipoFactura, "F001", 2)
	if err := os.WriteFile(filepath.Join(dir, fn+".xml"), []byte("<DiskInvoice/>"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "R-"+fn+".zip"), []byte("PK-CDR"), 0o640); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+idDisk+"/xml", "", ck); rec.Code != http.StatusOK || rec.Body.String() != "<DiskInvoice/>" {
		t.Fatalf("xml disco: %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/"+idDisk+"/cdr", "", ck); rec.Code != http.StatusOK || rec.Body.String() != "PK-CDR" {
		t.Fatalf("cdr disco: %d %q", rec.Code, rec.Body.String())
	}
	if salientes.Load() != 0 {
		t.Fatalf("descargas locales no deben tocar APISUNAT, salientes=%d", salientes.Load())
	}
}

func TestAnularCPE(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	ctx := context.Background()
	rec := do(t, s, http.MethodPost, "/api/cpe", factura, ck)
	var out struct {
		ID       string `json:"id"`
		FileName string `json:"file_name"`
	}
	decode(t, rec, &out)
	anular := func(motivo string) int {
		return do(t, s, http.MethodPost, "/api/cpe/"+out.ID+"/anular", `{"motivo":"`+motivo+`"}`, ck).Code
	}
	if c := anular("Error en el precio"); c != http.StatusUnprocessableEntity {
		t.Fatalf("anular un CPE ENCOLADO = %d", c)
	}
	if _, err := s.Repo.Pool.Exec(ctx, `UPDATE comprobantes SET estado='ACEPTADO', provider_document_id='doc-1' WHERE id=$1`, out.ID); err != nil {
		t.Fatal(err)
	}
	if c := anular("ab"); c != http.StatusUnprocessableEntity {
		t.Fatalf("motivo corto = %d", c)
	}
	if c := anular("Error en el precio"); c != http.StatusAccepted {
		t.Fatalf("anular = %d", c)
	}
	var n int
	if err := s.Repo.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE key=$1 AND payload->>'op'='void_send'`, out.FileName).Scan(&n); err != nil || n != 1 {
		t.Fatalf("outbox de baja = %d %v", n, err)
	}
	if c := anular("Error en el precio"); c != http.StatusConflict {
		t.Fatalf("baja repetida = %d", c)
	}
	rec = do(t, s, http.MethodGet, "/api/cpe/"+out.ID, "", ck)
	var det struct {
		Estado string
		Baja   *struct{ Estado, Motivo string }
	}
	decode(t, rec, &det)
	if det.Estado != "ACEPTADO" || det.Baja == nil || det.Baja.Estado != "ENCOLADO" || det.Baja.Motivo != "Error en el precio" {
		t.Fatalf("detalle = %s", rec.Body)
	}
	if c := do(t, s, http.MethodGet, "/api/cpe/"+out.ID+"/baja/xml", "", ck).Code; c != http.StatusConflict {
		t.Fatalf("xml de baja aún sin archivo = %d", c)
	}
	// Fuera del plazo de 7 días ya no se puede anular.
	s.Hoy = func() time.Time { return time.Date(2026, 12, 17, 0, 0, 0, 0, lima) }
	if _, err := s.Repo.Pool.Exec(ctx, `UPDATE bajas SET estado='RECHAZADO' WHERE comprobante_id=$1`, out.ID); err != nil {
		t.Fatal(err)
	}
	if c := anular("Error en el precio"); c != http.StatusUnprocessableEntity {
		t.Fatalf("fuera de plazo = %d", c)
	}
}
