package kafka

import (
	"context"
	"fmt"

	"github.com/twmb/franz-go/pkg/kadm"
)

type QueueStats struct {
	Topic    string
	Lag      int64
	EnEspera int // shortcut: igual al lag en los tópicos de nivel (no se distingue NotBefore futuro); 0 en emit y DLQ
}

// Stats devuelve el lag de cada cola (por defecto Colas) según los offsets confirmados por su grupo.
func Stats(ctx context.Context, adm *kadm.Client, colas ...Cola) ([]QueueStats, error) {
	if len(colas) == 0 {
		colas = Colas
	}
	groups := make([]string, len(colas))
	for i, c := range colas {
		groups[i] = c.Group
	}
	lags, err := adm.Lag(ctx, groups...)
	if err != nil {
		return nil, fmt.Errorf("lag kafka: %w", err)
	}
	out := make([]QueueStats, len(colas))
	for i, c := range colas {
		l := lags[c.Group]
		if err := l.Error(); err != nil {
			return nil, fmt.Errorf("lag del grupo %s: %w", c.Group, err)
		}
		out[i] = QueueStats{Topic: c.Topic, Lag: l.Lag.TotalByTopic()[c.Topic].Lag}
		if i > 0 && i < len(colas)-1 {
			out[i].EnEspera = int(out[i].Lag)
		}
	}
	return out, nil
}
