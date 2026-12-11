package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/farid/factuflow/internal/domain"
)

func TestAPIKeysRepo(t *testing.T) {
	r := &Repo{Pool: testPool(t)}
	ctx := context.Background()
	k, err := r.CrearAPIKey(ctx, "pos-caja1", "fy_abcd", "hash1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CrearAPIKey(ctx, "pos-caja1", "fy_efgh", "hash2"); !errors.Is(err, domain.ErrValidacion) {
		t.Fatalf("nombre repetido: %v", err)
	}
	got, err := r.APIKeyPorHash(ctx, "hash1")
	if err != nil || got.Nombre != "pos-caja1" || got.LastUsedAt == nil {
		t.Fatalf("por hash: %+v %v", got, err)
	}
	if _, err := r.APIKeyPorHash(ctx, "otro"); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("hash desconocido: %v", err)
	}
	if err := r.RevocarAPIKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.APIKeyPorHash(ctx, "hash1"); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("revocada: %v", err)
	}
	if err := r.RevocarAPIKey(ctx, k.ID); !errors.Is(err, domain.ErrNoEncontrado) {
		t.Fatalf("revocar dos veces: %v", err)
	}
	ks, err := r.ListarAPIKeys(ctx)
	if err != nil || len(ks) != 1 || ks[0].RevokedAt == nil {
		t.Fatalf("listar: %+v %v", ks, err)
	}
}
