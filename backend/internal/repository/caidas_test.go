package repository

import (
	"context"
	"testing"
	"time"
)

func TestCaidasAbrirCerrar(t *testing.T) {
	r := &Repo{Pool: testPool(t)}
	ctx := context.Background()
	t0 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	vieja := t0.Add(-72 * time.Hour)
	if err := r.AbrirCaida(ctx, vieja); err != nil {
		t.Fatal(err)
	}
	if err := r.CerrarCaida(ctx, vieja.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for range 2 { // abrir dos veces deja una sola caída abierta
		if err := r.AbrirCaida(ctx, t0); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, r.Pool, `SELECT count(*) FROM caidas_apisunat WHERE fin IS NULL`); n != 1 {
		t.Fatalf("abiertas = %d", n)
	}
	desde := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	cs, err := r.Caidas(ctx, desde, desde.Add(24*time.Hour))
	if err != nil || len(cs) != 1 || !cs[0].Inicio.Equal(t0) || cs[0].Fin != nil {
		t.Fatalf("caidas = %+v err=%v", cs, err)
	}
	if err := r.CerrarCaida(ctx, t0.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	cs, err = r.Caidas(ctx, desde, desde.Add(24*time.Hour))
	if err != nil || len(cs) != 1 || cs[0].Fin == nil || !cs[0].Fin.Equal(t0.Add(5*time.Minute)) {
		t.Fatalf("caidas = %+v err=%v", cs, err)
	}
}
