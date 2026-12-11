package repository

import (
	"context"
	"io/fs"
	"testing"

	"github.com/farid/factuflow/migrations"
)

func TestMigrate(t *testing.T) {
	pool := testPool(t) // ya migró una vez
	ctx := context.Background()
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("segunda migración: %v", err)
	}
	archivos, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(archivos) {
		t.Fatalf("schema_migrations filas = %d, want %d, err = %v", n, len(archivos), err)
	}
	for _, tbl := range []string{"series", "comprobantes", "comprobante_items", "comprobante_cuotas", "intentos", "outbox", "validaciones"} {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, tbl).Scan(&ok); err != nil || !ok {
			t.Errorf("falta tabla %s (err %v)", tbl, err)
		}
	}
}
