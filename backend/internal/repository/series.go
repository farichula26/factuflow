package repository

import (
	"context"
	"fmt"

	"github.com/farid/factuflow/internal/domain"
)

func (r *Repo) Series(ctx context.Context) ([]Serie, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id, tipo, serie, ultimo_correlativo, activa, bloqueada, COALESCE(motivo_bloqueo,'')
		FROM series ORDER BY tipo, serie`)
	if err != nil {
		return nil, fmt.Errorf("listar series: %w", err)
	}
	defer rows.Close()
	var out []Serie
	for rows.Next() {
		var s Serie
		if err := rows.Scan(&s.ID, &s.Tipo, &s.Serie, &s.UltimoCorrelativo, &s.Activa, &s.Bloqueada, &s.MotivoBloqueo); err != nil {
			return nil, fmt.Errorf("leer serie: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repo) BloquearSerie(ctx context.Context, id int, motivo string) error {
	ct, err := r.Pool.Exec(ctx, `UPDATE series SET bloqueada=true, motivo_bloqueo=$2 WHERE id=$1`, id, motivo)
	if err != nil {
		return fmt.Errorf("bloquear serie: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNoEncontrado
	}
	return nil
}

// ReconciliarSerie fija ultimo_correlativo y desbloquea.
func (r *Repo) ReconciliarSerie(ctx context.Context, id int, ultimo int) error {
	ct, err := r.Pool.Exec(ctx, `UPDATE series SET ultimo_correlativo=$2, bloqueada=false, motivo_bloqueo=NULL WHERE id=$1`, id, ultimo)
	if err != nil {
		return fmt.Errorf("reconciliar serie: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNoEncontrado
	}
	return nil
}

func (r *Repo) UpsertSerie(ctx context.Context, tipo domain.TipoComprobante, serie string) error {
	if _, err := r.Pool.Exec(ctx, `INSERT INTO series (tipo, serie) VALUES ($1,$2) ON CONFLICT (tipo, serie) DO NOTHING`, string(tipo), serie); err != nil {
		return fmt.Errorf("upsert serie: %w", err)
	}
	return nil
}
