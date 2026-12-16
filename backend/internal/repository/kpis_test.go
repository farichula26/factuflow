package repository

import (
	"context"
	"testing"
	"time"

	"github.com/farid/factuflow/internal/domain"
)

func TestKPIs(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion = "Contado", nil, nil
	dia := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	aceptar := func(id string) {
		t.Helper()
		if err := r.Transicionar(ctx, id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, Cambios{}, Intento{Op: "poll"}); err != nil {
			t.Fatal(err)
		}
	}
	nuevo := func(c domain.Comprobante) domain.Comprobante {
		t.Helper()
		out, err := crear(r, c, tot)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	c.FechaEmision = dia(9)
	aceptar(nuevo(c).ID) // PEN 236 el 9
	nuevo(c)             // ENCOLADO el 9: cuenta en por_estado, no en totales
	c.FechaEmision = dia(10)
	aceptar(nuevo(c).ID) // PEN 236 el 10
	usd := c
	usd.Moneda, usd.TipoCambio = "USD", d("3.75")
	aceptar(nuevo(usd).ID) // USD 236 (= S/ 885.00) el 10
	penTC := c
	penTC.TipoCambio = d("3.75")
	aceptar(nuevo(penTC).ID) // PEN 236 con tipo de cambio informativo: no se multiplica
	c.FechaEmision = dia(20)
	aceptar(nuevo(c).ID) // fuera de rango

	k, err := r.KPIs(ctx, dia(1), dia(15))
	if err != nil {
		t.Fatal(err)
	}
	if k.PorEstado["ACEPTADO"] != 4 || k.PorEstado["ENCOLADO"] != 1 || len(k.PorEstado) != 2 {
		t.Errorf("por_estado = %v", k.PorEstado)
	}
	if k.Cantidad != 4 || !k.TotalPEN.Equal(d("708")) || !k.TotalUSD.Equal(d("236")) {
		t.Errorf("cantidad=%d pen=%s usd=%s", k.Cantidad, k.TotalPEN, k.TotalUSD)
	}
	if len(k.PorDia) != 2 || !k.PorDia[0].Fecha.Equal(dia(9)) || !k.PorDia[0].Total.Equal(d("236")) ||
		!k.PorDia[1].Fecha.Equal(dia(10)) || !k.PorDia[1].Total.Equal(d("1357")) {
		t.Errorf("por_dia = %+v", k.PorDia)
	}
}

func TestKPIsRestaNotasDeCredito(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	idNC, _, err := r.UpsertSerie(ctx, domain.TipoNotaCredito, "FC01")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ReconciliarSerie(ctx, idNC, 0); err != nil {
		t.Fatal(err)
	}
	dia := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion, c.FechaEmision = "Contado", nil, nil, dia(10)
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
	nota, err := crear(r, nc, tot)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, nota.ID, []domain.Estado{domain.EstadoEncolado}, domain.EstadoAceptado, Cambios{}, Intento{Op: "poll"}); err != nil {
		t.Fatal(err)
	}

	k, err := r.KPIs(ctx, dia(1), dia(15))
	if err != nil {
		t.Fatal(err)
	}
	if k.Cantidad != 2 || !k.TotalPEN.Equal(d("70")) {
		t.Fatalf("esperaba 2 documentos y neto 70.00 PEN, got cant=%d pen=%s", k.Cantidad, k.TotalPEN)
	}
	if len(k.PorDia) != 1 || !k.PorDia[0].Total.Equal(d("70")) {
		t.Fatalf("por_dia = %+v, want neto 70", k.PorDia)
	}
}

func TestResiliencia(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	c.FormaPago, c.Cuotas, c.Detraccion = "Contado", nil, nil
	var ids []string
	for i := 0; i < 3; i++ {
		out, err := crear(r, c, tot)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.ID)
	}
	if err := r.Transicionar(ctx, ids[0], []domain.Estado{domain.EstadoEncolado}, domain.EstadoDLQ, Cambios{},
		Intento{Op: "send", Nivel: "30m", Resultado: "dlq", Error: "HTTP 503"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Transicionar(ctx, ids[1], []domain.Estado{domain.EstadoEncolado}, domain.EstadoPendiente, Cambios{},
		Intento{Op: "poll", Nivel: "1m", Resultado: "pendiente"}); err != nil {
		t.Fatal(err)
	}
	n, err := r.OutboxPendiente(ctx)
	if err != nil || n != 3 {
		t.Fatalf("outbox pendiente = %d, %v", n, err)
	}
	dlq, err := r.Atascados(ctx, domain.EstadoDLQ)
	if err != nil {
		t.Fatal(err)
	}
	if len(dlq) != 1 || dlq[0].ID != ids[0] || dlq[0].LastError != "HTTP 503" || dlq[0].Nivel != "30m" || dlq[0].FileName == "" {
		t.Errorf("dlq = %+v", dlq)
	}
	en, err := r.Atascados(ctx, domain.EstadoEnviando, domain.EstadoPendiente)
	if err != nil {
		t.Fatal(err)
	}
	if len(en) != 1 || en[0].ID != ids[1] || en[0].Estado != "PENDIENTE" || en[0].Resultado != "pendiente" {
		t.Errorf("en reintento = %+v", en)
	}
}

// reprocesar lleva el CPE a ERROR y lo reencola n veces (cada reencolado es un reproceso).
func reprocesar(t *testing.T, r *Repo, id string, n int) {
	t.Helper()
	ctx := context.Background()
	for range n {
		if err := r.Transicionar(ctx, id, []domain.Estado{domain.EstadoEncolado}, domain.EstadoError, Cambios{}, Intento{Op: "send", Resultado: "rechazado"}); err != nil {
			t.Fatal(err)
		}
		if err := r.Reencolar(ctx, id, []domain.Estado{domain.EstadoError}, "cpe.emit", []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReprocesosYRecurrentes(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	cuatro, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	tres, err := crear(r, c, tot)
	if err != nil {
		t.Fatal(err)
	}
	reprocesar(t, r, cuatro.ID, 4)
	reprocesar(t, r, tres.ID, 3)

	rs, _, err := r.Listar(ctx, Filtro{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, x := range rs {
		got[x.ID] = x.Reprocesos
	}
	if got[cuatro.ID] != 4 || got[tres.ID] != 3 {
		t.Fatalf("reprocesos = %v", got)
	}
	rec, err := r.Recurrentes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) != 1 || rec[0].ID != cuatro.ID || rec[0].Reprocesos != 4 {
		t.Fatalf("recurrentes = %+v", rec)
	}
}

func TestBandejasFiltroMultipleYConteo(t *testing.T) {
	r, _ := nuevoRepo(t)
	ctx := context.Background()
	c, tot := muestra()
	var ids []string
	for range 3 {
		out, err := crear(r, c, tot)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.ID)
	}
	for i, a := range []domain.Estado{domain.EstadoError, domain.EstadoDLQ} {
		if err := r.Transicionar(ctx, ids[i], []domain.Estado{domain.EstadoEncolado}, a, Cambios{}, Intento{Op: "send"}); err != nil {
			t.Fatal(err)
		}
	}
	rs, total, err := r.Listar(ctx, Filtro{Estado: "ERROR,DLQ"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rs) != 2 {
		t.Fatalf("cuarentena: total=%d filas=%d", total, len(rs))
	}
	conteo, err := r.ConteoPorEstado(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[domain.Estado]int{domain.EstadoEncolado: 1, domain.EstadoError: 1, domain.EstadoDLQ: 1}
	if len(conteo) != len(want) {
		t.Fatalf("conteo = %v", conteo)
	}
	for e, n := range want {
		if conteo[e] != n {
			t.Fatalf("conteo = %v, want %v", conteo, want)
		}
	}
}
