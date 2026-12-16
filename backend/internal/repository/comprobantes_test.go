package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

const ruc = "20123456789"

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func nuevoRepo(t *testing.T) (*Repo, *pgxpool.Pool) {
	pool := testPool(t)
	r := &Repo{Pool: pool}
	ctx := context.Background()
	id, creada, err := r.UpsertSerie(ctx, domain.TipoFactura, "F001")
	if err != nil || !creada {
		t.Fatalf("crear serie: %v %v", creada, err)
	}
	if ss, _ := r.Series(ctx); len(ss) != 1 || !ss[0].Bloqueada { // nace bloqueada hasta verificarla
		t.Fatalf("series = %+v", ss)
	}
	if _, creada, err := r.UpsertSerie(ctx, domain.TipoFactura, "F001"); err != nil || creada {
		t.Fatalf("serie repetida: %v %v", creada, err)
	}
	if err := r.ReconciliarSerie(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	return r, pool
}

func muestra() (domain.Comprobante, domain.Totales) {
	it := domain.Item{Descripcion: "Servicio", Unidad: "ZZ", Cantidad: d("2"), ValorUnitario: d("100"), Afectacion: domain.AfectacionGravado}
	c := domain.Comprobante{
		Tipo: domain.TipoFactura, Serie: "F001", FechaEmision: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Moneda: "PEN",
		Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC", Email: "a@b.pe"},
		Items:   []domain.Item{it}, FormaPago: "Credito",
		Cuotas:     []domain.Cuota{{Numero: 1, Monto: d("236"), Vencimiento: time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)}},
		Detraccion: &domain.Detraccion{Codigo: "037", Porcentaje: d("12"), CuentaBN: "00-123", MedioPago: "001"},
	}
	t := domain.Totales{
		Lineas:  []domain.Linea{{Item: it, ValorVenta: d("200"), IGV: d("36"), PrecioUnitario: d("118"), Total: d("236")}},
		Gravada: d("200"), IGV: d("36"), Total: d("236"), Detraccion: d("28"), NetoPendiente: d("208"), TotalConPercepcion: d("236"),
	}
	return c, t
}

func crear(r *Repo, c domain.Comprobante, t domain.Totales) (domain.Comprobante, error) {
	return r.CrearComprobante(context.Background(), c, t, ruc,
		func(c domain.Comprobante) ([]byte, error) { return []byte(fmt.Sprintf(`{"n":%d}`, c.Correlativo)), nil },
		"cpe.emit", func(id, _ string) []byte {
			return []byte(fmt.Sprintf(`{"comprobante_id":%q,"op":"send","attempt":0}`, id))
		})
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReservarCorrelativoConcurrente(t *testing.T) {
	r, pool := nuevoRepo(t)
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion = "Contado", nil, nil
	const n = 50
	var wg sync.WaitGroup
	res := make(chan int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := crear(r, c, tot)
			if err != nil {
				t.Error(err)
				return
			}
			res <- out.Correlativo
		}()
	}
	wg.Wait()
	close(res)
	var got []int
	for v := range res {
		got = append(got, v)
	}
	sort.Ints(got)
	if len(got) != n {
		t.Fatalf("creados %d", len(got))
	}
	for i, v := range got {
		if v != i+1 {
			t.Fatalf("correlativos no contiguos: %v", got)
		}
	}
	if c := count(t, pool, `SELECT count(*) FROM outbox`); c != n {
		t.Fatalf("outbox = %d", c)
	}
}

func TestCrearComprobanteSerieBloqueada(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	ss, _ := r.Series(ctx)
	if err := r.BloquearSerie(ctx, ss[0].ID, "prueba"); err != nil {
		t.Fatal(err)
	}
	c, tot := muestra()
	if _, err := crear(r, c, tot); !errors.Is(err, domain.ErrSerieBloqueada) {
		t.Fatalf("err = %v", err)
	}
	if n := count(t, pool, `SELECT ultimo_correlativo FROM series`); n != 0 {
		t.Fatalf("ultimo = %d", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM outbox`); n != 0 {
		t.Fatalf("outbox = %d", n)
	}
}

func TestCrearComprobanteSerieInactiva(t *testing.T) {
	r, pool := nuevoRepo(t)
	if _, err := pool.Exec(context.Background(), `UPDATE series SET activa=false`); err != nil {
		t.Fatal(err)
	}
	c, tot := muestra()
	if _, err := crear(r, c, tot); !errors.Is(err, domain.ErrSerieBloqueada) {
		t.Fatalf("err = %v", err)
	}
	if n := count(t, pool, `SELECT count(*) FROM comprobantes`); n != 0 {
		t.Fatalf("comprobantes = %d", n)
	}
}

func TestReconciliarSerieNoRetrocede(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	ss, _ := r.Series(ctx)
	if err := r.ReconciliarSerie(ctx, ss[0].ID, 5); err != nil {
		t.Fatal(err)
	}
	if err := r.BloquearSerie(ctx, ss[0].ID, "prueba"); err != nil {
		t.Fatal(err)
	}
	if err := r.ReconciliarSerie(ctx, ss[0].ID, 2); err != nil {
		t.Fatal(err)
	}
	if ss, _ = r.Series(ctx); ss[0].UltimoCorrelativo != 5 || ss[0].Bloqueada {
		t.Fatalf("serie = %+v, se esperaba ultimo 5 y desbloqueada", ss[0])
	}
}

func TestCrearComprobanteRollback(t *testing.T) {
	r, pool := nuevoRepo(t)
	c, tot := muestra()
	_, err := r.CrearComprobante(context.Background(), c, tot, ruc,
		func(domain.Comprobante) ([]byte, error) { return nil, errors.New("boom") }, "cpe.emit", func(string, string) []byte { return []byte(`{}`) })
	if err == nil {
		t.Fatal("esperaba error")
	}
	if count(t, pool, `SELECT ultimo_correlativo FROM series`) != 0 || count(t, pool, `SELECT count(*) FROM comprobantes`) != 0 {
		t.Fatal("quedó estado persistido")
	}
}

func TestCrearYObtenerRoundTrip(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if out.Correlativo != 1 || out.Estado != domain.EstadoEncolado || out.ID == "" {
		t.Fatalf("out = %+v", out)
	}
	g, gt, err := r.Obtener(ctx, out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.Correlativo != 1 || g.Estado != domain.EstadoEncolado || g.Cliente.NumDoc != "20100070970" || g.Cliente.Email != "a@b.pe" || g.Version != 1 {
		t.Fatalf("g = %+v", g)
	}
	if len(g.Items) != 1 || !g.Items[0].Cantidad.Equal(d("2")) || g.Items[0].Afectacion != domain.AfectacionGravado {
		t.Fatalf("items = %+v", g.Items)
	}
	if len(g.Cuotas) != 1 || !g.Cuotas[0].Monto.Equal(d("236")) || !g.Cuotas[0].Vencimiento.Equal(c.Cuotas[0].Vencimiento) {
		t.Fatalf("cuotas = %+v", g.Cuotas)
	}
	if g.Detraccion == nil || g.Detraccion.Codigo != "037" || !g.Detraccion.Porcentaje.Equal(d("12")) || !gt.Detraccion.Equal(d("28")) || !gt.NetoPendiente.Equal(d("208")) || !gt.TotalConPercepcion.Equal(d("236")) {
		t.Fatalf("detraccion = %+v / %s", g.Detraccion, gt.Detraccion)
	}
	if !gt.Total.Equal(d("236")) || !gt.IGV.Equal(d("36")) || !gt.Gravada.Equal(d("200")) || len(gt.Lineas) != 1 || !gt.Lineas[0].ValorVenta.Equal(d("200")) {
		t.Fatalf("totales = %+v", gt)
	}
	fn, body, err := r.DocumentBody(ctx, out.ID)
	if err != nil || fn != "20123456789-01-F001-00000001" || string(body) != `{"n":1}` {
		t.Fatalf("fn=%s body=%s err=%v", fn, body, err)
	}
	if _, _, err := r.Obtener(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("err = %v", err)
	}
	if ls, n, err := r.Listar(ctx, Filtro{Estado: "ENCOLADO", Cliente: "acme"}); err != nil || n != 1 || len(ls) != 1 {
		t.Fatalf("listar = %v %d %v", ls, n, err)
	}
	if ls, _, _ := r.Listar(ctx, Filtro{Estado: "ENCOLADO"}); len(ls) != 1 || !ls[0].Total.Equal(tot.Total) || ls[0].Moneda != "PEN" || ls[0].FechaEmision.IsZero() {
		t.Errorf("listar sin total/moneda/fecha: %+v", ls)
	}
}

// El documentBody se envía tal cual a APISUNAT y el orden de claves es la secuencia UBL: jsonb lo reordenaba
// (claves cortas primero) y SUNAT respondía 0306 "No se puede leer (parsear) el archivo XML".
// Los campos de la Etapa 4 (ICBPER, ISC, código SUNAT, gratuitas, anticipos) vuelven tal cual de la BD.
func TestCrearYObtenerTributosEtapa4(t *testing.T) {
	r, _ := nuevoRepo(t)
	bolsa := domain.Item{Descripcion: "Bolsa", Unidad: "NIU", Cantidad: d("3"), ValorUnitario: d("0.10"), Afectacion: domain.AfectacionGravado,
		ICBPER: true, CodigoSUNAT: "24111503"}
	cerveza := domain.Item{Descripcion: "Cerveza", Unidad: "NIU", Cantidad: d("2"), ValorUnitario: d("50"), Afectacion: domain.AfectacionGravado,
		ISC: &domain.ISC{Sistema: "02", MontoFijo: d("2")}}
	regalo := domain.Item{Descripcion: "Regalo", Unidad: "NIU", Cantidad: d("1"), ValorUnitario: d("20"), Afectacion: "15"}
	c := domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", FechaEmision: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), Moneda: "PEN",
		Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC"}, FormaPago: "Contado",
		Items:     []domain.Item{bolsa, cerveza, regalo},
		Anticipos: []domain.Anticipo{{Tipo: "02", Serie: "F001", Correlativo: 9, Valor: d("10"), Afectacion: domain.AfectacionGravado}}}
	tot, err := c.Validar(d("0.18"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	got, gt, err := r.Obtener(context.Background(), out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a := got.Anticipos; len(a) != 1 || a[0].Tipo != "02" || a[0].Correlativo != 9 || a[0].Afectacion != "10" || !a[0].Valor.Equal(d("10")) {
		t.Fatalf("anticipos = %+v", got.Anticipos)
	}
	if !got.Items[0].ICBPER || got.Items[0].CodigoSUNAT != "24111503" || got.Items[1].ISC == nil || !got.Items[1].ISC.MontoFijo.Equal(d("2")) {
		t.Fatalf("ítems = %+v", got.Items)
	}
	for k, par := range map[string][2]decimal.Decimal{
		"ICBPER": {gt.ICBPER, tot.ICBPER}, "ISC": {gt.ISC, tot.ISC}, "BaseISC": {gt.BaseISC, tot.BaseISC},
		"Gratuita": {gt.Gratuita, tot.Gratuita}, "IGVGratuita": {gt.IGVGratuita, tot.IGVGratuita},
		"Anticipos": {gt.Anticipos, tot.Anticipos}, "Total": {gt.Total, tot.Total},
		"L0ICBPER": {gt.Lineas[0].MontoICBPER, tot.Lineas[0].MontoICBPER}, "L1ISC": {gt.Lineas[1].MontoISC, tot.Lineas[1].MontoISC},
		"L1Total": {gt.Lineas[1].Total, tot.Lineas[1].Total}, "L2Total": {gt.Lineas[2].Total, tot.Lineas[2].Total},
	} {
		if !par[0].Equal(par[1]) {
			t.Errorf("%s = %s, want %s", k, par[0], par[1])
		}
	}
}

func TestDocumentBodyConservaOrdenDeClaves(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	orig := `{"cbc:UBLVersionID":"2.1","cac:Party":{"cbc:ID":"150101","cbc:AddressTypeCode":"0000","cac:AddressLine":{}}}`
	out, err := r.CrearComprobante(ctx, c, tot, ruc, func(domain.Comprobante) ([]byte, error) { return []byte(orig), nil },
		"cpe.emit", func(id, _ string) []byte { return []byte(`{}`) })
	if err != nil {
		t.Fatal(err)
	}
	if _, b, err := r.DocumentBody(ctx, out.ID); err != nil || string(b) != orig {
		t.Fatalf("body = %s err=%v", b, err)
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, Cambios{}, Intento{Op: "send"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Editar(ctx, out.ID, c, tot, []byte(`{"n":"nuevo"}`), "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	var previo string
	if err := pool.QueryRow(ctx, `SELECT body_previo::text FROM intentos WHERE comprobante_id=$1 AND op='edicion'`, out.ID).Scan(&previo); err != nil || previo != orig {
		t.Fatalf("body_previo = %s err=%v", previo, err)
	}
}

func TestTransicionarEstadoInvalido(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, Cambios{}, Intento{Op: "envio"}); err != nil {
		t.Fatal(err)
	}
	err = r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEnviando}, domain.EstadoError, Cambios{}, Intento{Op: "envio"})
	if !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("err = %v", err)
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoAceptado}, domain.EstadoEnviando, Cambios{}, Intento{Op: "envio"}); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("salir de estado final: %v", err)
	}
	if err := r.Reencolar(ctx, out.ID, []domain.Estado{domain.EstadoAceptado}, "cpe.emit", []byte(`{}`)); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("reencolar ACEPTADO: %v", err)
	}
	if n := count(t, pool, `SELECT count(*) FROM outbox`); n != 1 {
		t.Fatalf("outbox = %d", n)
	}
	var e string
	_ = pool.QueryRow(ctx, `SELECT estado FROM comprobantes WHERE id=$1`, out.ID).Scan(&e)
	if e != "ACEPTADO" {
		t.Fatalf("estado = %s", e)
	}
	if err := r.Transicionar(ctx, "00000000-0000-0000-0000-000000000000", nil, domain.EstadoError, Cambios{}, Intento{}); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("err = %v", err)
	}
}

func TestEditarYReencolar(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	c.Referencia = &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 7, MotivoCodigo: "01", MotivoDesc: "viejo"}
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"n":"nuevo"}`)
	if err := r.Editar(ctx, out.ID, c, tot, body, "cpe.emit", []byte(`{}`)); !errors.Is(err, domain.ErrEstadoInvalido) {
		t.Fatalf("editar en ENCOLADO: %v", err)
	}
	docs := func(id string) Cambios {
		x, c := "http://x/xml", "http://x/cdr"
		return Cambios{ProviderDocumentID: &id, XMLURL: &x, CDRURL: &c, Notas: []byte(`["nota vieja"]`), Faults: []byte(`["fault viejo"]`)}
	}
	sinNotasNiFaults := func() bool {
		return count(t, pool, `SELECT count(*) FROM comprobantes WHERE id=$1 AND notas IS NULL AND faults IS NULL`, out.ID) == 1
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, docs("doc-err"), Intento{Op: "envio", Nivel: "1m", Error: "x"}); err != nil {
		t.Fatal(err)
	}
	c2, t2 := c, tot
	c2.Referencia = &domain.Referencia{Tipo: domain.TipoBoleta, Serie: "B001", Correlativo: 9, MotivoCodigo: "02", MotivoDesc: "nuevo"}
	it := domain.Item{Descripcion: "Otro", Unidad: "NIU", Cantidad: d("1"), ValorUnitario: d("50"), Afectacion: domain.AfectacionGravado}
	c2.Items = []domain.Item{it, it}
	t2.Lineas = []domain.Linea{{Item: it, ValorVenta: d("50")}, {Item: it, ValorVenta: d("50")}}
	if err := r.Editar(ctx, out.ID, c2, t2, body, "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	g, _, err := r.Obtener(ctx, out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if g.Correlativo != 1 || g.Version != 2 || g.Estado != domain.EstadoEncolado || g.ProviderDocumentID != "" || g.XMLURL != "" || g.CDRURL != "" {
		t.Fatalf("g = %+v", g)
	}
	if !sinNotasNiFaults() {
		t.Fatal("editar desde ERROR conserva notas/faults")
	}
	if rf := g.Referencia; rf == nil || rf.Tipo != domain.TipoBoleta || rf.Serie != "B001" || rf.Correlativo != 9 || rf.MotivoCodigo != "02" || rf.MotivoDesc != "nuevo" {
		t.Fatalf("referencia = %+v", g.Referencia)
	}
	if len(g.Items) != 2 || g.Items[0].Descripcion != "Otro" {
		t.Fatalf("items = %+v", g.Items)
	}
	if _, b, err := r.DocumentBody(ctx, out.ID); err != nil || string(b) != `{"n":"nuevo"}` {
		t.Fatalf("body = %s err=%v", b, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM intentos WHERE op='edicion' AND body_previo->>'n'='1'`); n != 1 {
		t.Fatalf("intento edicion con body previo = %d", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM outbox`); n != 2 {
		t.Fatalf("outbox = %d", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM intentos WHERE nivel='1m'`); n != 1 {
		t.Fatalf("nivel texto = %d", n)
	}
	// Reencolar desde EXCEPCION: el documento previo no tiene valor legal, se olvida para reenviar
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoExcepcion, docs("doc-exc"), Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Reencolar(ctx, out.ID, []domain.Estado{domain.EstadoExcepcion}, "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := r.Obtener(ctx, out.ID); g.ProviderDocumentID != "" || g.XMLURL != "" || g.CDRURL != "" {
		t.Fatalf("reencolar desde EXCEPCION conserva documento: %+v", g)
	}
	if !sinNotasNiFaults() {
		t.Fatal("reencolar desde EXCEPCION conserva notas/faults")
	}
	// Reencolar desde DLQ: conserva el documento para seguir haciendo poll
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoDLQ, docs("doc-dlq"), Intento{Op: "dlq"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Reencolar(ctx, out.ID, []domain.Estado{domain.EstadoDLQ}, "cpe.emit", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := r.Obtener(ctx, out.ID); g.ProviderDocumentID != "doc-dlq" || g.XMLURL != "http://x/xml" || g.CDRURL != "http://x/cdr" {
		t.Fatalf("reencolar desde DLQ perdió el documento: %+v", g)
	}
	if sinNotasNiFaults() {
		t.Fatal("reencolar desde DLQ perdió notas/faults")
	}
	if n := count(t, pool, `SELECT count(*) FROM intentos WHERE op='reenvio'`); n != 2 {
		t.Fatalf("reenvio = %d", n)
	}
}

func TestPendientesOutboxSkipLocked(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	for i := 0; i < 4; i++ {
		if _, err := crear(r, c, tot); err != nil {
			t.Fatal(err)
		}
	}
	tx1, m1, err := r.PendientesOutbox(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	tx2, m2, err := r.PendientesOutbox(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, m := range append(append([]OutboxMsg{}, m1...), m2...) {
		if seen[m.ID] {
			t.Fatalf("id %d duplicado", m.ID)
		}
		seen[m.ID] = true
	}
	if len(seen) != 4 {
		t.Fatalf("vistos = %d", len(seen))
	}
	if err := r.MarcarPublicados(ctx, tx1, []int64{m1[0].ID, m1[1].ID}); err != nil {
		t.Fatal(err)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	_ = tx2.Rollback(ctx)
	tx3, m3, _ := r.PendientesOutbox(ctx, 10)
	defer tx3.Rollback(ctx) //nolint:errcheck
	if len(m3) != 2 {
		t.Fatalf("pendientes = %d", len(m3))
	}
}

func TestPurgarOutboxSoloPublicadosAntiguos(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	for i := 0; i < 3; i++ {
		if _, err := crear(r, c, tot); err != nil {
			t.Fatal(err)
		}
	}
	// 3 filas: publicada hace 8 días, publicada recién y pendiente.
	if _, err := pool.Exec(ctx, `UPDATE outbox SET published_at = CASE
		WHEN id = (SELECT min(id) FROM outbox) THEN now() - interval '8 days'
		WHEN id = (SELECT max(id) FROM outbox) THEN NULL ELSE now() END`); err != nil {
		t.Fatal(err)
	}
	n, err := r.PurgarOutbox(ctx, 7*24*time.Hour, 100)
	if err != nil || n != 1 {
		t.Fatalf("purgadas = %d, err %v; want 1", n, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM outbox WHERE published_at IS NULL`); n != 1 {
		t.Fatalf("pendientes = %d; la purga no debe tocarlos", n)
	}
}

func TestReclamar(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	oks := make([]bool, 2)
	for i := range oks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := r.Reclamar(ctx, out.ID, 30*time.Second)
			if err != nil {
				t.Error(err)
			}
			oks[i] = ok
		}()
	}
	wg.Wait()
	if oks[0] == oks[1] {
		t.Fatalf("reclamos concurrentes = %v, se esperaba exactamente uno", oks)
	}
	if g, _, _ := r.Obtener(ctx, out.ID); g.Estado != domain.EstadoEnviando {
		t.Fatalf("estado = %s", g.Estado)
	}
	if ok, err := r.Reclamar(ctx, out.ID, 30*time.Second); ok || err != nil {
		t.Fatalf("reclamar con lease vigente: ok=%v err=%v", ok, err)
	}
	// un intento fallido que se queda en ENVIANDO libera el lease para el siguiente nivel
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEnviando}, domain.EstadoEnviando, Cambios{}, Intento{Op: "send", Resultado: "transitorio"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Reclamar(ctx, out.ID, -time.Second); !ok || err != nil { // lease ya vencido al tomarlo
		t.Fatalf("reclamar tras liberar: ok=%v err=%v", ok, err)
	}
	if ok, err := r.Reclamar(ctx, out.ID, 30*time.Second); !ok || err != nil {
		t.Fatalf("reclamar con lease vencido: ok=%v err=%v", ok, err)
	}
	if err := r.Transicionar(ctx, out.ID, []domain.Estado{domain.EstadoEnviando}, domain.EstadoPendiente, Cambios{}, Intento{Op: "send", Resultado: "ok"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Reclamar(ctx, out.ID, 30*time.Second); ok || err != nil {
		t.Fatalf("reclamar en PENDIENTE: ok=%v err=%v", ok, err)
	}
}

func TestObtenerIDNoUUID(t *testing.T) {
	r, _ := nuevoRepo(t)
	if _, _, err := r.Obtener(context.Background(), "not-a-uuid"); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("err = %v, want ErrNoEncontrado", err)
	}
}

func TestObtenerFaultsNotasTolerante(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	out, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE comprobantes SET faults=$2::jsonb, notas=$3::jsonb WHERE id=$1`,
		out.ID, `[{"code":"1033","message":"Duplicado"},123]`, `{"detalle":"texto"}`); err != nil {
		t.Fatal(err)
	}
	got, _, err := r.Obtener(ctx, out.ID)
	if err != nil {
		t.Fatalf("Obtener falló con faults/notas heterogéneos: %v", err)
	}
	if len(got.Faults) != 2 || got.Faults[0] != "1033: Duplicado" || got.Faults[1] != "123" {
		t.Fatalf("Faults = %#v", got.Faults)
	}
	if len(got.Notas) != 1 || !strings.Contains(got.Notas[0], "texto") {
		t.Fatalf("Notas = %#v", got.Notas)
	}
}

func TestLiberarLease(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	cpe, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Reclamar(ctx, cpe.ID, time.Hour); err != nil || !ok {
		t.Fatalf("1er reclamo: %v %v", ok, err)
	}
	if ok, _ := r.Reclamar(ctx, cpe.ID, time.Hour); ok {
		t.Fatal("reclamó con lease vigente")
	}
	if err := r.Liberar(ctx, cpe.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Reclamar(ctx, cpe.ID, time.Hour); err != nil || !ok {
		t.Fatalf("reclamo tras liberar: %v %v", ok, err)
	}
}

func TestIntentoGuardaCodigosYSunat(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tt := muestra()
	c, err := crear(r, c, tt)
	if err != nil {
		t.Fatal(err)
	}
	in := Intento{Op: "send", Resultado: "rechazado", Codigos: []string{"2017"}, SUNAT: []byte(`{"faults":["2017: RUC"]}`)}
	if err := r.Transicionar(ctx, c.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, Cambios{}, in); err != nil {
		t.Fatal(err)
	}
	is, err := r.Intentos(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	u := is[len(is)-1]
	if !slices.Equal(u.Codigos, []string{"2017"}) || !strings.Contains(string(u.SUNAT), "2017: RUC") {
		t.Fatalf("intento = %+v sunat=%s", u, u.SUNAT)
	}
	if len(is[0].Codigos) != 0 || is[0].SUNAT != nil { // el intento "crear" no trae códigos
		t.Fatalf("crear = %+v", is[0])
	}
	got, _, err := r.Obtener(ctx, c.ID)
	if err != nil || got.Origen != "ui" {
		t.Fatalf("origen = %q err=%v", got.Origen, err)
	}
}

func TestListarPorEvento(t *testing.T) {
	r, pool := nuevoRepo(t)
	ctx := context.Background()
	hoy := hoyLima()
	rech := sembrar(t, r, hoy, "ui", domain.EstadoError, Intento{Op: "send", Resultado: "rechazado", Codigos: []string{"2017"}})
	sembrar(t, r, hoy, "ui", domain.EstadoAceptado, aceptado())
	for range 4 {
		if _, err := pool.Exec(ctx, `INSERT INTO intentos (comprobante_id, op) VALUES ($1, 'reenvio')`, rech); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []Filtro{{Codigo: "2017"}, {Resultado: "rechazado"}, {ReprocesosMin: 4}} {
		cs, total, err := r.Listar(ctx, f)
		if err != nil || total != 1 || len(cs) != 1 || cs[0].ID != rech {
			t.Errorf("filtro %+v: total=%d cs=%d err=%v", f, total, len(cs), err)
		}
	}
	if _, total, err := r.Listar(ctx, Filtro{ReprocesosMin: 5}); err != nil || total != 0 {
		t.Errorf("reprocesos_min 5: total=%d err=%v", total, err)
	}
}
