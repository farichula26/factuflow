// Package agent implementa el copiloto IA de FactuFlow sobre CloudWeGo Eino + Gemini con Human-in-the-Loop estricto.
package agent

import (
	"context"
	"sync"
)

type EmitFunc func(event string, data any)

type emitCtxKey struct{}

// WithEmitter asocia un emisor SSE al contexto de ejecución de una conversación.
func WithEmitter(ctx context.Context, emit EmitFunc) context.Context {
	if emit == nil {
		return ctx
	}
	return context.WithValue(ctx, emitCtxKey{}, emit)
}

func emitFrom(ctx context.Context, event string, data any) {
	if emit, ok := ctx.Value(emitCtxKey{}).(EmitFunc); ok && emit != nil {
		emit(event, data)
	}
}

type threadSafeEmitter struct {
	mu sync.Mutex
	fn EmitFunc
}

func newThreadSafeEmitter(fn EmitFunc) EmitFunc {
	if fn == nil {
		return nil
	}
	e := &threadSafeEmitter{fn: fn}
	return func(event string, data any) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.fn(event, data)
	}
}

// DraftPayload representa una propuesta preparada por el agente para confirmación humana en la UI.
// Ninguna herramienta modifica la BD directamente; la UI ejecuta el endpoint REST al confirmar.
type DraftPayload struct {
	Kind          string `json:"kind"` // "emitir_cpe" | "reencolar_cpe"
	Titulo        string `json:"titulo"`
	Resumen       string `json:"resumen"`
	Advertencia   string `json:"advertencia,omitempty"`
	CPERequest    any    `json:"cpe_request,omitempty"`
	Totales       any    `json:"totales,omitempty"`
	ComprobanteID string `json:"comprobante_id,omitempty"`
	FileName      string `json:"file_name,omitempty"`
	EstadoActual  string `json:"estado_actual,omitempty"`
	UltimoError   string `json:"ultimo_error,omitempty"`
}

type ChatMessage struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
}
