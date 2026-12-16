package handler

import (
	"net/http"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
)

const maxDiasEstadisticas = 366

var truncs = map[string]string{"dia": "day", "semana": "week", "mes": "month"}

type periodoDTO struct {
	Periodo    string `json:"periodo"`
	Emitidos   int    `json:"emitidos"`
	Aceptados  int    `json:"aceptados"`
	Rechazados int    `json:"rechazados"`
	Error      int    `json:"error"`
	Excepcion  int    `json:"excepcion"`
	DLQ        int    `json:"dlq"`
	EnProceso  int    `json:"en_proceso"`
	ImportePEN Monto  `json:"importe_pen"`
}

type totalesEstDTO struct {
	periodoDTO
	TasaAceptacion *float64 `json:"tasa_aceptacion"` // aceptados / (emitidos − en proceso); null sin finalizados
}

type errorDTO struct {
	Codigo             string    `json:"codigo"`
	DescripcionOficial string    `json:"descripcion_oficial,omitempty"`
	Tipo               string    `json:"tipo"`
	Cantidad           int       `json:"cantidad"`
	Comprobantes       int       `json:"comprobantes"`
	UltimoMensaje      string    `json:"ultimo_mensaje"`
	UltimaVez          time.Time `json:"ultima_vez"`
}

type dimensionDTO struct {
	Clave     string `json:"clave"`
	Emitidos  int    `json:"emitidos"`
	Aceptados int    `json:"aceptados"`
	Fallidos  int    `json:"fallidos"`
}

type caidaDTO struct {
	Inicio    time.Time  `json:"inicio"`
	Fin       *time.Time `json:"fin"`
	DuracionS float64    `json:"duracion_s"`
}

// estadisticas: GET /api/estadisticas?desde&hasta&agrupar=dia|semana|mes (por defecto, el mes en curso en Lima).
func (s *Server) estadisticas(w http.ResponseWriter, r *http.Request) {
	hasta := s.hoy()
	desde := time.Date(hasta.Year(), hasta.Month(), 1, 0, 0, 0, 0, lima)
	q := r.URL.Query()
	for _, p := range []struct {
		campo string
		dst   *time.Time
	}{{"desde", &desde}, {"hasta", &hasta}} {
		if v := q.Get(p.campo); v != "" {
			d, err := fecha(p.campo, v)
			if err != nil {
				writeErr(w, r, err)
				return
			}
			*p.dst = d
		}
	}
	dias := int(hasta.Sub(desde).Hours()/24) + 1
	if dias < 1 {
		writeErr(w, r, errCampo{"hasta", "hasta debe ser igual o posterior a desde"})
		return
	}
	if dias > maxDiasEstadisticas {
		writeErr(w, r, errCampo{"hasta", "el rango no puede superar 366 días"})
		return
	}
	agrupar := q.Get("agrupar")
	switch {
	case agrupar == "" && dias <= 62:
		agrupar = "dia"
	case agrupar == "" && dias <= 180:
		agrupar = "semana"
	case agrupar == "":
		agrupar = "mes"
	case truncs[agrupar] == "":
		writeErr(w, r, errCampo{"agrupar", "agrupar debe ser dia, semana o mes"})
		return
	}
	e, err := s.Repo.Estadisticas(r.Context(), desde, hasta, truncs[agrupar])
	if err != nil {
		writeErr(w, r, err)
		return
	}

	serie := make([]periodoDTO, len(e.Serie))
	var tot totalesEstDTO
	sum := tot.ImportePEN.dec()
	for i, p := range e.Serie {
		serie[i] = periodoDTO{p.Inicio.Format(time.DateOnly), p.Emitidos, p.Aceptados, p.Rechazados, p.Error, p.Excepcion, p.DLQ, p.EnProceso, Monto(p.ImportePEN)}
		t := &tot.periodoDTO
		t.Emitidos, t.Aceptados, t.Rechazados, t.Error = t.Emitidos+p.Emitidos, t.Aceptados+p.Aceptados, t.Rechazados+p.Rechazados, t.Error+p.Error
		t.Excepcion, t.DLQ, t.EnProceso = t.Excepcion+p.Excepcion, t.DLQ+p.DLQ, t.EnProceso+p.EnProceso
		sum = sum.Add(p.ImportePEN)
	}
	tot.ImportePEN = Monto(sum)
	if base := tot.Emitidos - tot.EnProceso; base > 0 {
		tasa := float64(tot.Aceptados) / float64(base)
		tot.TasaAceptacion = &tasa
	}

	errores := make([]errorDTO, len(e.Errores))
	for i, x := range e.Errores {
		errores[i] = errorDTO{x.Codigo, domain.DescripcionCodigoSUNAT(x.Codigo), x.Tipo, x.Cantidad, x.Comprobantes, x.UltimoMensaje, x.UltimaVez}
	}
	caidas, caido, disponibilidad := resumirCaidas(e.Caidas, desde, hasta.AddDate(0, 0, 1), time.Now())
	tm := e.Tiempos
	writeJSON(w, http.StatusOK, map[string]any{
		"desde": desde.Format(time.DateOnly), "hasta": hasta.Format(time.DateOnly), "agrupar": agrupar,
		"serie": serie, "totales": tot, "errores": errores,
		"tecnicos": map[string]any{"por_resultado": e.PorResultado, "por_http": e.PorHTTP},
		"tiempos": map[string]any{"aceptacion_p50_s": tm.AceptacionP50, "aceptacion_p90_s": tm.AceptacionP90, "aceptacion_max_s": tm.AceptacionMax,
			"finalizados": tm.Finalizados, "con_reintentos": tm.ConReintentos, "con_reprocesos": tm.ConReprocesos,
			"latencia_p50_ms": tm.LatenciaP50, "latencia_p90_ms": tm.LatenciaP90},
		"por_origen": dimensiones(e.PorOrigen), "por_tipo": dimensiones(e.PorTipo), "por_serie": dimensiones(e.PorSerie),
		"caidas": caidas, "tiempo_caido_s": caido, "disponibilidad": disponibilidad,
	})
}

func dimensiones(ds []repository.Dimension) []dimensionDTO {
	out := make([]dimensionDTO, len(ds))
	for i, d := range ds {
		out[i] = dimensionDTO{d.Clave, d.Emitidos, d.Aceptados, d.Fallidos}
	}
	return out
}

// resumirCaidas: duración real de cada caída (en curso → hasta now) y disponibilidad en [ini, min(fin, now)),
// recortando cada caída a ese intervalo para que el resultado quede en [0, 1].
func resumirCaidas(cs []repository.Caida, ini, fin, now time.Time) ([]caidaDTO, float64, float64) {
	if now.Before(fin) {
		fin = now
	}
	out := make([]caidaDTO, len(cs))
	var caido time.Duration
	for i, c := range cs {
		hasta := now
		if c.Fin != nil {
			hasta = *c.Fin
		}
		out[i] = caidaDTO{c.Inicio, c.Fin, hasta.Sub(c.Inicio).Seconds()}
		a, b := c.Inicio, hasta
		if a.Before(ini) {
			a = ini
		}
		if b.After(fin) {
			b = fin
		}
		if b.After(a) {
			caido += b.Sub(a)
		}
	}
	rango := fin.Sub(ini)
	if rango <= 0 {
		return out, caido.Seconds(), 1
	}
	return out, caido.Seconds(), 1 - min(1, float64(caido)/float64(rango))
}
