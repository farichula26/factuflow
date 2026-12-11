package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/repository"
)

type colaDTO struct {
	Topic     string `json:"topic"`
	Nombre    string `json:"nombre"`
	EsperaSeg int64  `json:"espera_seg,omitempty"` // solo niveles de reintento: la espera real de RETRY_DELAYS
	Lag       int64  `json:"lag"`
	EnEspera  int    `json:"en_espera"`
}

// colasDTO nombra cada cola por su función: kafka.Stats las devuelve en el orden de kafka.Colas (emit, 3 niveles,
// DLQ). Los nombres de tópico (cpe.retry.1m…) son históricos; la espera real viene de RETRY_DELAYS.
func colasDTO(qs []kafka.QueueStats, delays []time.Duration) []colaDTO {
	out := make([]colaDTO, len(qs))
	for i, q := range qs {
		d := colaDTO{Topic: q.Topic, Lag: q.Lag, EnEspera: q.EnEspera}
		switch {
		case i == 0:
			d.Nombre = "Emisión"
		case i == len(qs)-1:
			d.Nombre = "DLQ"
		default:
			d.Nombre = fmt.Sprintf("Reintento %d", i)
			if i-1 < len(delays) {
				d.EsperaSeg = int64(delays[i-1] / time.Second)
			}
		}
		out[i] = d
	}
	return out
}

type atascadoDTO struct {
	ID         string    `json:"id"`
	FileName   string    `json:"file_name"`
	Estado     string    `json:"estado"`
	Nivel      string    `json:"nivel,omitempty"`
	Resultado  string    `json:"resultado,omitempty"`
	LastError  string    `json:"last_error,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
	Reprocesos int       `json:"reprocesos,omitempty"`
}

func atascadosDTO(as []repository.Atascado) []atascadoDTO {
	out := make([]atascadoDTO, len(as))
	for i, a := range as {
		out[i] = atascadoDTO{a.ID, a.FileName, a.Estado, a.Nivel, a.Resultado, a.LastError, a.UpdatedAt, a.Reprocesos}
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
	recurrentes, err := s.Repo.Recurrentes(ctx)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var caidaDesde *time.Time
	if s.Salud != nil {
		caidaDesde = s.Salud.CaidaDesde()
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
			colas = colasDTO(qs, s.Cfg.RetryDelays)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"colas": colas, "kafka_ok": kafkaOK, "outbox_pendiente": pend,
		"dlq": atascadosDTO(dlq), "en_reintento": atascadosDTO(reintento),
		"recurrentes": atascadosDTO(recurrentes), "apisunat_caida_desde": caidaDesde,
	})
}
