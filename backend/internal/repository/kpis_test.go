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
