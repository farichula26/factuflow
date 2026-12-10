package handler

import (
	"net/http"
	"time"

	"github.com/shopspring/decimal"
)

type diaDTO struct {
	Fecha string          `json:"fecha"`
	Total decimal.Decimal `json:"total"` // en PEN (USD convertido con el tipo de cambio del CPE)
}

// kpis: GET /api/kpis?desde&hasta (por defecto, el mes en curso en Lima). Totales y por_dia cuentan solo ACEPTADO.
func (s *Server) kpis(w http.ResponseWriter, r *http.Request) {
	hasta := hoy()
	desde := time.Date(hasta.Year(), hasta.Month(), 1, 0, 0, 0, 0, lima)
	for _, p := range []struct {
		campo string
		dst   *time.Time
	}{{"desde", &desde}, {"hasta", &hasta}} {
		if v := r.URL.Query().Get(p.campo); v != "" {
			d, err := fecha(p.campo, v)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			*p.dst = d
		}
	}
	k, err := s.Repo.KPIs(r.Context(), desde, hasta)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	dias := make([]diaDTO, len(k.PorDia))
	for i, d := range k.PorDia {
		dias[i] = diaDTO{d.Fecha.Format(time.DateOnly), d.Total}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"por_estado": k.PorEstado, "total_emitido_pen": k.TotalPEN, "total_emitido_usd": k.TotalUSD,
		"cantidad": k.Cantidad, "por_dia": dias,
	})
}
