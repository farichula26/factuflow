package repository

import (
	"context"
	"testing"
)

func TestMigrate(t *testing.T) {
	pool := testPool(t) // ya migró una vez
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("segunda migración: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("schema_migrations filas = %d, err = %v", n, err)
	}
	for _, tbl := range []string{"series", "comprobantes", "comprobante_items", "comprobante_cuotas", "intentos", "outbox", "validaciones"} {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, tbl).Scan(&ok); err != nil || !ok {
			t.Errorf("falta tabla %s (err %v)", tbl, err)
		}
	}
}
