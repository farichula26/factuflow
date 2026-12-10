package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/farid/factuflow/internal/agent"
)

type agentChatRequest struct {
	Messages []agent.ChatMessage `json:"messages"`
}

func (s *Server) agentChat(w http.ResponseWriter, r *http.Request) {
	if s.Agent == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "Copiloto IA no configurado (falta GEMINI_API_KEY)",
		})
		return
	}
	var req agentChatRequest
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Messages) == 0 {
		writeErr(w, r, errCampo{"messages", "messages debe tener al menos un mensaje"})
		return
	}
	for i, m := range req.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			writeErr(w, r, errCampo{"messages", fmt.Sprintf("messages[%d].role debe ser user o assistant", i)})
			return
		}
		if strings.TrimSpace(m.Content) == "" {
			writeErr(w, r, errCampo{"messages", fmt.Sprintf("messages[%d].content no puede estar vacío", i)})
			return
		}
	}
	if req.Messages[len(req.Messages)-1].Role != "user" {
		writeErr(w, r, errCampo{"messages", "el último mensaje debe tener role user"})
		return
	}
	if len(req.Messages) > 30 {
		req.Messages = req.Messages[len(req.Messages)-30:]
	}

	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, r, fmt.Errorf("el ResponseWriter no soporta flush"))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	var mu sync.Mutex
	sendEvent := func(event string, data any) {
		b, err := json.Marshal(data)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err == nil {
			fl.Flush()
		}
	}

	if err := s.Agent.StreamChat(r.Context(), req.Messages, sendEvent); err != nil {
		if r.Context().Err() != nil {
			return
		}
		slog.Error("error en stream de copiloto IA", "err", err)
		sendEvent("error", map[string]string{"error": "No se pudo completar la respuesta del copiloto IA"})
	}
	sendEvent("done", map[string]any{})
}
