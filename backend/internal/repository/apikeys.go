package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/farid/factuflow/internal/domain"
)

// APIKey es una integración POS. El hash de la key nunca sale del repositorio.
type APIKey struct {
	ID                    int64
	Nombre, Prefijo       string
	CreatedAt             time.Time
	LastUsedAt, RevokedAt *time.Time
}

const apiKeyCols = `id, nombre, prefijo, created_at, last_used_at, revoked_at`

type scanner interface{ Scan(dest ...any) error }

func scanAPIKey(s scanner) (APIKey, error) {
	var k APIKey
	err := s.Scan(&k.ID, &k.Nombre, &k.Prefijo, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	return k, err
}

func (r *Repo) CrearAPIKey(ctx context.Context, nombre, prefijo, hash string) (APIKey, error) {
	k, err := scanAPIKey(r.Pool.QueryRow(ctx, `INSERT INTO api_keys (nombre, prefijo, hash) VALUES ($1,$2,$3) RETURNING `+apiKeyCols, nombre, prefijo, hash))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "api_keys_nombre_key" {
		return APIKey{}, fmt.Errorf("%w: ya existe una integración %q", domain.ErrValidacion, nombre)
	}
	if err != nil {
		return APIKey{}, fmt.Errorf("crear api key: %w", err)
	}
	return k, nil
}

func (r *Repo) ListarAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := r.Pool.Query(ctx, `SELECT `+apiKeyCols+` FROM api_keys ORDER BY revoked_at IS NOT NULL, created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("listar api keys: %w", err)
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, fmt.Errorf("leer api key: %w", err)
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// RevocarAPIKey: ErrNoEncontrado si no existe o ya estaba revocada.
func (r *Repo) RevocarAPIKey(ctx context.Context, id int64) error {
	tag, err := r.Pool.Exec(ctx, `UPDATE api_keys SET revoked_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("revocar api key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("api key %d: %w", id, domain.ErrNoEncontrado)
	}
	return nil
}

// APIKeyPorHash autentica una key vigente y registra su uso. ErrNoEncontrado si no existe o está revocada.
func (r *Repo) APIKeyPorHash(ctx context.Context, hash string) (APIKey, error) {
	k, err := scanAPIKey(r.Pool.QueryRow(ctx, `UPDATE api_keys SET last_used_at=now() WHERE hash=$1 AND revoked_at IS NULL RETURNING `+apiKeyCols, hash))
	if err != nil {
		return APIKey{}, fmt.Errorf("api key: %w", notFound(err))
	}
	return k, nil
}
