package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/farid/factuflow/internal/domain"
)

var limaTest, _ = time.LoadLocation("America/Lima")

// hoyLima: medianoche de hoy en Lima (los intentos se crean con now()).
func hoyLima() time.Time {
	y, m, d := time.Now().In(limaTest).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, limaTest)
}

// sembrar crea un CPE con la fecha y el origen dados y, si a != ENCOLADO, lo transiciona registrando in.
func sembrar(t *testing.T, r *Repo, fecha time.Time, origen string, a domain.Estado, in Intento) string {
	t.Helper()
	ctx := context.Background()
	c, tt := muestra()
	c.Origen = origen
	c, err := crear(r, c, tt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Pool.Exec(ctx, `UPDATE comprobantes SET fecha_emision=$2 WHERE id=$1`, c.ID, fecha); err != nil {
		t.Fatal(err)
	}
	if a != domain.EstadoEncolado {
		if err := r.Transicionar(ctx, c.ID, []domain.Estado{domain.EstadoEncolado}, a, Cambios{}, in); err != nil {
			t.Fatal(err)
		}
	}
	return c.ID
}

func aceptado() Intento { return Intento{Op: "poll", Resultado: "aceptado"} }

func TestEstadisticasSerieYTasa(t *testing.T) {
	r, _ := nuevoRepo(t)
	hoy := hoyLima()
	ayer := hoy.AddDate(0, 0, -1)
	sembrar(t, r, ayer, "ui", domain.EstadoAceptado, aceptado())
	sembrar(t, r, ayer, "ui", domain.EstadoAceptado, aceptado())
	sembrar(t, r, hoy, "ui", domain.EstadoAceptado, aceptado())
	sembrar(t, r, hoy, "ui", domain.EstadoRechazado, Intento{Op: "poll", Resultado: "rechazado"})
	sembrar(t, r, hoy, "ui", domain.EstadoEncolado, Intento{})

	e, err := r.Estadisticas(context.Background(), ayer, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Serie) != 2 {
		t.Fatalf("serie = %+v", e.Serie)
	}
	a, h := e.Serie[0], e.Serie[1]
	if a.Inicio.Format(time.DateOnly) != ayer.Format(time.DateOnly) || a.Emitidos != 2 || a.Aceptados != 2 || !a.ImportePEN.Equal(d("472")) {
		t.Errorf("ayer = %+v", a)
	}
	if h.Emitidos != 3 || h.Aceptados != 1 || h.Rechazados != 1 || h.EnProceso != 1 {
		t.Errorf("hoy = %+v", h)
	}
	// Ayer y hoy pueden caer en semanas distintas (lunes): con un rango de una semana completa hay un solo periodo.
	lunes := hoy.AddDate(0, 0, -((int(hoy.Weekday()) + 6) % 7))
	w, err := r.Estadisticas(context.Background(), lunes, hoy, "week")
	if err != nil || len(w.Serie) != 1 || w.Serie[0].Inicio.Format(time.DateOnly) != lunes.Format(time.DateOnly) {
		t.Fatalf("semana = %+v err=%v", w.Serie, err)
	}
}

func TestEstadisticasTopErrores(t *testing.T) {
	r, _ := nuevoRepo(t)
	hoy := hoyLima()
	rech := func(cod, msg string) Intento {
		return Intento{Op: "send", Resultado: "rechazado", Codigos: []string{cod}, SUNAT: []byte(`{"faults":["otro","` + msg + `"]}`)}
	}
	sembrar(t, r, hoy, "ui", domain.EstadoError, rech("2017", "2017: El RUC no existe"))
	sembrar(t, r, hoy, "ui", domain.EstadoError, rech("2017", "2017: El RUC no existe (2)"))
	sembrar(t, r, hoy, "ui", domain.EstadoError, rech("3105", "3105: x"))
	sembrar(t, r, hoy, "ui", domain.EstadoAceptado, Intento{Op: "poll", Resultado: "aceptado", Codigos: []string{"4252"}, SUNAT: []byte(`{"notas":["4252: obs"]}`)})

	e, err := r.Estadisticas(context.Background(), hoy, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Errores) != 3 {
		t.Fatalf("errores = %+v", e.Errores)
	}
	top := e.Errores[0]
	if top.Codigo != "2017" || top.Tipo != "rechazo" || top.Cantidad != 2 || top.Comprobantes != 2 || !strings.Contains(top.UltimoMensaje, "2017") {
		t.Errorf("top = %+v", top)
	}
	var obs bool
	for _, x := range e.Errores {
		obs = obs || (x.Codigo == "4252" && x.Tipo == "observacion" && x.UltimoMensaje == "4252: obs")
	}
	if !obs {
		t.Errorf("sin observación 4252: %+v", e.Errores)
	}
}

func TestEstadisticasTiempos(t *testing.T) {
	r, pool := nuevoRepo(t)
	hoy := hoyLima()
	id := sembrar(t, r, hoy, "ui", domain.EstadoAceptado, aceptado())
	if _, err := pool.Exec(context.Background(), `UPDATE intentos SET created_at=(SELECT created_at FROM comprobantes WHERE id=$1) + interval '120 seconds'
		WHERE comprobante_id=$1 AND resultado='aceptado'`, id); err != nil {
		t.Fatal(err)
	}
	sembrar(t, r, hoy, "ui", domain.EstadoEnviando, Intento{Op: "send", Resultado: "transitorio", DuracionMs: 300})
	// Un CPE con dos reintentos y dos ediciones cuenta una vez en cada cifra.
	doble := sembrar(t, r, hoy, "ui", domain.EstadoError, Intento{Op: "send", Resultado: "transitorio"})
	if _, err := pool.Exec(context.Background(), `INSERT INTO intentos (comprobante_id, op, resultado) VALUES
		($1,'send','ambiguo'), ($1,'edicion',NULL), ($1,'reenvio',NULL)`, doble); err != nil {
		t.Fatal(err)
	}

	e, err := r.Estadisticas(context.Background(), hoy, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	tm := e.Tiempos
	if tm.AceptacionP50 == nil || *tm.AceptacionP50 != 120 || tm.Finalizados != 2 || tm.ConReintentos != 2 || tm.ConReprocesos != 1 {
		t.Fatalf("tiempos = %+v p50=%v", tm, tm.AceptacionP50)
	}
	if tm.LatenciaP50 == nil || *tm.LatenciaP50 != 300 || e.PorResultado["transitorio"] != 2 || e.PorHTTP["red"] != 3 {
		t.Fatalf("latencia=%v por_resultado=%v por_http=%v", tm.LatenciaP50, e.PorResultado, e.PorHTTP)
	}
}

func TestEstadisticasPorDimension(t *testing.T) {
	r, _ := nuevoRepo(t)
	hoy := hoyLima()
	sembrar(t, r, hoy, "ui", domain.EstadoAceptado, aceptado())
	sembrar(t, r, hoy, "caja-1", domain.EstadoAceptado, aceptado())
	sembrar(t, r, hoy, "caja-1", domain.EstadoRechazado, Intento{Op: "poll", Resultado: "rechazado"})

	e, err := r.Estadisticas(context.Background(), hoy, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Dimension{}
	for _, x := range e.PorOrigen {
		got[x.Clave] = x
	}
	if got["ui"] != (Dimension{"ui", 1, 1, 0}) || got["caja-1"] != (Dimension{"caja-1", 2, 1, 1}) {
		t.Errorf("por origen = %+v", e.PorOrigen)
	}
	if len(e.PorTipo) != 1 || e.PorTipo[0].Clave != "01" || len(e.PorSerie) != 1 || e.PorSerie[0].Clave != "F001" {
		t.Errorf("tipo=%+v serie=%+v", e.PorTipo, e.PorSerie)
	}
}

func TestEstadisticasRangoVacio(t *testing.T) {
	r, _ := nuevoRepo(t)
	e, err := r.Estadisticas(context.Background(), hoyLima(), hoyLima(), "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Serie) != 1 || e.Serie[0].Emitidos != 0 || len(e.Errores) != 0 || e.Tiempos.AceptacionP50 != nil || e.Tiempos.LatenciaP50 != nil ||
		e.Serie == nil || e.Errores == nil || e.PorOrigen == nil || e.Caidas == nil {
		t.Fatalf("vacío = %+v", e)
	}
}

func TestEstadisticasRellenaPeriodosVacios(t *testing.T) {
	r, _ := nuevoRepo(t)
	hoy := hoyLima()
	ini := hoy.AddDate(0, 0, -3)
	sembrar(t, r, ini, "ui", domain.EstadoAceptado, aceptado())
	sembrar(t, r, hoy, "ui", domain.EstadoAceptado, aceptado())
	e, err := r.Estadisticas(context.Background(), ini, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Serie) != 4 || e.Serie[1].Emitidos != 0 || e.Serie[2].Emitidos != 0 || e.Serie[3].Emitidos != 1 ||
		e.Serie[1].Inicio.Format(time.DateOnly) != ini.AddDate(0, 0, 1).Format(time.DateOnly) || !e.Serie[1].ImportePEN.IsZero() {
		t.Fatalf("serie = %+v", e.Serie)
	}
}

// Errores y fallos técnicos cuentan los CPE emitidos en el rango, aunque el intento caiga fuera:
// así la cifra coincide con la lista de /comprobantes?codigo=…&desde&hasta (filtra por emisión).
func TestEstadisticasErroresPorFechaEmision(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	hoy := hoyLima()
	rech := func(cod string) Intento {
		return Intento{Op: "send", Resultado: "rechazado", Codigos: []string{cod}, SUNAT: []byte(`{"faults":["` + cod + `: x"]}`)}
	}
	sembrar(t, r, hoy.AddDate(0, 0, -1), "ui", domain.EstadoError, rech("2017")) // emitido ayer, rechazado hoy: fuera
	dentro := sembrar(t, r, hoy, "ui", domain.EstadoError, rech("3105"))         // emitido hoy, rechazado mañana: dentro
	if _, err := r.Pool.Exec(ctx, `UPDATE intentos SET created_at = created_at + interval '1 day' WHERE comprobante_id=$1`, dentro); err != nil {
		t.Fatal(err)
	}
	sembrar(t, r, hoy.AddDate(0, 0, -1), "ui", domain.EstadoEnviando, Intento{Op: "send", Resultado: "transitorio", HTTPStatus: 503})

	e, err := r.Estadisticas(ctx, hoy, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Errores) != 1 || e.Errores[0].Codigo != "3105" || e.Errores[0].Comprobantes != 1 {
		t.Errorf("errores = %+v, want 1 (solo el emitido hoy)", e.Errores)
	}
	if e.PorResultado["transitorio"] != 0 || e.PorHTTP["5xx"] != 0 {
		t.Errorf("técnicos = %v %v, want 0 (el CPE es de ayer)", e.PorResultado, e.PorHTTP)
	}
}

func TestEstadisticasSerieRestaNotasDeCredito(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	idNC, _, err := r.UpsertSerie(ctx, domain.TipoNotaCredito, "FC01")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ReconciliarSerie(ctx, idNC, 0); err != nil {
		t.Fatal(err)
	}
	hoy := hoyLima()
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion, c.FechaEmision = "Contado", nil, nil, hoy
	tot.Total = d("100")
	f, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, f.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, Cambios{}, Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}
	nc := c
	nc.Tipo, nc.Serie = domain.TipoNotaCredito, "FC01"
	nc.Referencia = &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01", MotivoDesc: "Anulación"}
	tot.Total = d("30")
	n, err := crear(r, nc, tot)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, n.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, Cambios{}, Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}
	e, err := r.Estadisticas(ctx, hoy, hoy, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Serie) != 1 || e.Serie[0].Aceptados != 2 || !e.Serie[0].ImportePEN.Equal(d("70")) {
		t.Fatalf("serie = %+v, want Aceptados=2 ImportePEN=70", e.Serie)
	}
}
