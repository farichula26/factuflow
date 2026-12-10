package repository

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestGuardarYListarValidaciones(t *testing.T) {
	pool := testPool(t)
	r := &Repo{Pool: pool}
	ctx := context.Background()

	v1, err := r.GuardarValidacion(ctx, Validacion{
		NumRUC:        "20100066603",
		CodComp:       "01",
		Serie:         "F001",
		Numero:        "749",
		FechaEmision:  time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
		Monto:         decimal.RequireFromString("236.00"),
		EstadoCp:      "1",
		EstadoRuc:     "00",
		CondDomiRuc:   "00",
		Observaciones: []string{"Modo simulado"},
		Simulado:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v1.ID == 0 || v1.CreatedAt.IsZero() {
		t.Fatalf("validación sin id/created_at: %+v", v1)
	}

	list, err := r.ListarValidaciones(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].NumRUC != "20100066603" || !list[0].Simulado || len(list[0].Observaciones) != 1 {
		t.Fatalf("listado inesperado: %+v", list)
	}
}
