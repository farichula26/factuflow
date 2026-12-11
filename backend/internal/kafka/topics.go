package kafka

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Cola es un tópico y el grupo de consumidores que lo procesa.
type Cola struct{ Group, Topic string }

// Colas de producción: emit, los 3 niveles de reintento (en orden) y la DLQ. Los nombres de tópico son históricos
// y fijos: los delays reales los da RETRY_DELAYS (por defecto 1m/2m/5m).
var Colas = []Cola{
	{"ff-emit", "cpe.emit"},
	{"ff-retry-1m", "cpe.retry.1m"},
	{"ff-retry-5m", "cpe.retry.5m"},
	{"ff-retry-30m", "cpe.retry.30m"},
	{"ff-dlq", "cpe.dlq"},
}

// NewLadder arma la escalera de producción con los delays de RETRY_DELAYS (exactamente 3).
func NewLadder(delays []time.Duration) Ladder {
	return Ladder{
		Topics:  [3]string{Colas[1].Topic, Colas[2].Topic, Colas[3].Topic},
		Delays:  [3]time.Duration(delays),
		DLQ:     Colas[4].Topic,
		MaxPoll: 24 * time.Hour,
	}
}

// NewProducer crea el cliente con el que se publica (relay y consumidores): acks de todas las ISR, sin idempotencia.
// Con escritura idempotente franz-go no falla un registro ya enviado aunque se cancele su ctx, así que con el broker
// caído ProduceSync no respetaba el timeout de 10s del Relay (que dejaba la transacción de outbox abierta). Los consumidores ya toleran duplicados
// (at-least-once) y sin idempotencia hay 1 request en vuelo por broker, así que el orden por partición se mantiene.
func NewProducer(brokers []string) (*kgo.Client, error) {
	return kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RequiredAcks(kgo.AllISRAcks()), kgo.DisableIdempotentWrite())
}

// EnsureTopics crea los tópicos (por defecto los de Colas) con 3 particiones y RF 1; los existentes se ignoran.
func EnsureTopics(ctx context.Context, adm *kadm.Client, topics ...string) error {
	if len(topics) == 0 {
		for _, c := range Colas {
			topics = append(topics, c.Topic)
		}
	}
	rs, err := adm.CreateTopics(ctx, 3, 1, nil, topics...)
	if err != nil {
		return fmt.Errorf("crear tópicos: %w", err)
	}
	for _, r := range rs {
		if r.Err != nil && !errors.Is(r.Err, kerr.TopicAlreadyExists) {
			return fmt.Errorf("crear tópico %s: %w", r.Topic, r.Err)
		}
	}
	return nil
}
