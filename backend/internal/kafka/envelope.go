// Package kafka contiene el procesamiento asíncrono de comprobantes (envío y poll a APISUNAT).
package kafka

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Envelope es el mensaje que viaja por cpe.emit / cpe.retry.* / cpe.dlq.
type Envelope struct {
	ComprobanteID string     `json:"comprobante_id"`
	Op            string     `json:"op"` // "send" | "poll" | "void_send" | "void_poll"
	Attempt       int        `json:"attempt"`
	NotBefore     time.Time  `json:"not_before"`
	FirstPollAt   *time.Time `json:"first_poll_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	// Ambiguo: algún Send pudo haber llegado al proveedor. Solo observabilidad: el processor busca antes de todo Send.
	Ambiguo bool `json:"ambiguo,omitempty"`
}

// Next es lo que hay que publicar tras procesar un Envelope. Topic=="" → nada que publicar.
type Next struct {
	Topic string
	Env   Envelope
}

type Ladder struct {
	Topics  [3]string
	Delays  [3]time.Duration
	DLQ     string
	MaxPoll time.Duration // 24h
}

// After programa el siguiente intento. send: attempt 0..2 → nivel 0..2, attempt 3 → DLQ (1 envío + 3 reintentos).
// poll: el primero ya va en el nivel 0; luego sube hasta el último nivel y lo repite hasta MaxPoll desde FirstPollAt → DLQ.
func (l Ladder) After(env Envelope, now time.Time, lastErr string) Next {
	env.LastError = lastErr
	last := len(l.Topics) - 1
	var tier int
	if esPoll(env.Op) {
		if env.FirstPollAt != nil && now.Sub(*env.FirstPollAt) > l.MaxPoll {
			return Next{Topic: l.DLQ, Env: env}
		}
		tier = min(env.Attempt+1, last)
	} else {
		if env.Attempt > last {
			return Next{Topic: l.DLQ, Env: env}
		}
		tier = env.Attempt
	}
	env.Attempt++
	env.NotBefore = now.Add(l.Delays[tier])
	return Next{Topic: l.Topics[tier], Env: env}
}

// nivel es la etiqueta del tópico por el que llegó env: "emit" o la espera real del nivel según RETRY_DELAYS ("1m", "2m"…).
func (l Ladder) nivel(env Envelope) string {
	last := len(l.Delays) - 1
	i := min(env.Attempt, last)
	if !esPoll(env.Op) {
		if env.Attempt == 0 {
			return "emit"
		}
		i = min(env.Attempt-1, last)
	}
	d := l.Delays[i]
	switch {
	case d > 0 && d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d > 0 && d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

func esPoll(op string) bool { return strings.HasSuffix(op, "poll") }

// esBaja: la operación es de la comunicación de baja del comprobante, no de su envío.
func esBaja(op string) bool { return strings.HasPrefix(op, "void_") }

// PayloadBaja es el mensaje de outbox que inicia la baja (voidBill) de un comprobante.
func PayloadBaja(id string) []byte {
	b, _ := json.Marshal(Envelope{ComprobanteID: id, Op: "void_send"})
	return b
}

// PayloadEnvio es el mensaje de outbox para (re)encolar un envío: Envelope{op "send", attempt 0}.
// Su firma calza con el callback outboxPayload de repository.CrearComprobante.
func PayloadEnvio(id, _ string) []byte {
	b, _ := json.Marshal(Envelope{ComprobanteID: id, Op: "send"}) // Envelope siempre serializa
	return b
}
