package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/farid/factuflow/internal/repository"
)

// Relay publica la outbox transaccional en Kafka. Una fila solo se marca publicada tras el ack de Kafka;
// si se publicó pero el commit en BD falla, se republica (at-least-once: los consumidores toleran duplicados).
type Relay struct {
	Repo     *repository.Repo
	Client   *kgo.Client   // de NewProducer
	Interval time.Duration // 0 → 500ms
}

const relayLote = 100

// Run publica cada Interval hasta que ctx se cancele.
func (r *Relay) Run(ctx context.Context) {
	iv := r.Interval
	if iv == 0 {
		iv = 500 * time.Millisecond
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	var ultimaPurga time.Time
	for {
		if err := r.publicar(ctx); err != nil && ctx.Err() == nil {
			slog.Error("relay outbox: se reintentará", "err", err)
		}
		if time.Since(ultimaPurga) >= time.Hour { // ~1 fila por emisión: sin purga la tabla crece para siempre
			ultimaPurga = time.Now()
			if _, err := r.Repo.PurgarOutbox(ctx, 7*24*time.Hour, 10_000); err != nil && ctx.Err() == nil {
				slog.Warn("purgar outbox", "err", err) // no frena la publicación
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (r *Relay) publicar(ctx context.Context) error {
	tx, msgs, err := r.Repo.PendientesOutbox(ctx, relayLote)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck // no-op tras Commit; ante error las filas quedan sin publicar
	if len(msgs) == 0 {
		return nil
	}
	recs := make([]*kgo.Record, len(msgs))
	ids := make([]int64, len(msgs))
	for i, m := range msgs {
		recs[i] = &kgo.Record{Topic: m.Topic, Key: []byte(m.Key), Value: m.Payload}
		ids[i] = m.ID
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second) // acota el tiempo con las filas bloqueadas
	defer cancel()
	if err := r.Client.ProduceSync(pctx, recs...).FirstErr(); err != nil {
		return fmt.Errorf("publicar %d mensajes de outbox: %w", len(recs), err)
	}
	if err := r.Repo.MarcarPublicados(ctx, tx, ids); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit outbox: %w", err)
	}
	return nil
}
