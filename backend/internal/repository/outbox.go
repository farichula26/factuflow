package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// PendientesOutbox devuelve una tx abierta (el llamador hace Commit/Rollback) con los mensajes bloqueados.
func (r *Repo) PendientesOutbox(ctx context.Context, limit int) (pgx.Tx, []OutboxMsg, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("iniciar tx outbox: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT id, topic, key, payload FROM outbox
		WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		tx.Rollback(ctx) //nolint:errcheck
		return nil, nil, fmt.Errorf("leer outbox: %w", err)
	}
	var msgs []OutboxMsg
	for rows.Next() {
		var m OutboxMsg
		if err := rows.Scan(&m.ID, &m.Topic, &m.Key, &m.Payload); err != nil {
			rows.Close()
			tx.Rollback(ctx) //nolint:errcheck
			return nil, nil, fmt.Errorf("leer mensaje outbox: %w", err)
		}
		msgs = append(msgs, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		tx.Rollback(ctx) //nolint:errcheck
		return nil, nil, fmt.Errorf("leer outbox: %w", err)
	}
	return tx, msgs, nil
}

func (r *Repo) MarcarPublicados(ctx context.Context, tx pgx.Tx, ids []int64) error {
	if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at=now() WHERE id = ANY($1)`, ids); err != nil {
		return fmt.Errorf("marcar publicados: %w", err)
	}
	return nil
}

// PurgarOutbox borra hasta limit mensajes publicados hace más de antiguedad (solo sirven hasta llegar a Kafka), los
// más antiguos primero por id: el índice de la PK encuentra el lote sin recorrer la tabla. Nunca toca los pendientes.
func (r *Repo) PurgarOutbox(ctx context.Context, antiguedad time.Duration, limit int) (int64, error) {
	tag, err := r.Pool.Exec(ctx, `DELETE FROM outbox WHERE id IN (SELECT id FROM outbox
		WHERE published_at < now() - $1 * interval '1 millisecond' ORDER BY id LIMIT $2)`, antiguedad.Milliseconds(), limit)
	if err != nil {
		return 0, fmt.Errorf("purgar outbox: %w", err)
	}
	return tag.RowsAffected(), nil
}
