package kafka

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Con escritura idempotente (default de franz-go) ProduceSync ignora el ctx mientras el broker está caído:
// medido en e2e, un deadline de 5s volvió a los 56s, cuando Kafka regresó, y el Relay quedó con la transacción
// de outbox abierta (idle in transaction) toda la caída.
func TestNewProducerSinIdempotencia(t *testing.T) {
	cl, err := NewProducer([]string{"127.0.0.1:9"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if v, _ := cl.OptValue(kgo.DisableIdempotentWrite).(bool); !v {
		t.Fatal("el productor debe deshabilitar la escritura idempotente para respetar el ctx de ProduceSync")
	}
}
