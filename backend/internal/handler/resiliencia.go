package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/repository"
)

type colaDTO struct {
	Topic    string `json:"topic"`
	Lag      int64  `json:"lag"`
	EnEspera int    `json:"en_espera"`
}

type atascadoDTO struct {
	ID        string    `json:"id"`
	FileName  string    `json:"file_name"`
	Estado    string    `json:"estado"`
	Nivel     string    `json:"nivel,omitempty"`
	Resultado string    `json:"resultado,omitempty"`
	LastError string    `json:"last_error,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func atascadosDTO(as []repository.Atascado) []atascadoDTO {
	out := make([]atascadoDTO, len(as))
	for i, a := range as {
		out[i] = atascadoDTO{a.ID, a.FileName, a.Estado, a.Nivel, a.Resultado, a.LastError, a.UpdatedAt}
	}
	return out
}

// resiliencia: GET /api/resiliencia. Si Kafka no responde devuelve colas: [] y kafka_ok: false (no 500).
func (s *Server) resiliencia(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pend, err := s.Repo.OutboxPendiente(ctx)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	dlq, err := s.Repo.Atascados(ctx, domain.EstadoDLQ)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	reintento, err := s.Repo.Atascados(ctx, domain.EstadoEnviando, domain.EstadoPendiente)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	colas, kafkaOK := []colaDTO{}, false
	if s.Kadm != nil {
		kctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		qs, err := kafka.Stats(kctx, s.Kadm)
		if err != nil {
			slog.Warn("stats de kafka", "err", err)
		} else {
			kafkaOK = true
			for _, q := range qs {
				colas = append(colas, colaDTO{q.Topic, q.Lag, q.EnEspera})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"colas": colas, "kafka_ok": kafkaOK, "outbox_pendiente": pend,
		"dlq": atascadosDTO(dlq), "en_reintento": atascadosDTO(reintento),
	})
}
