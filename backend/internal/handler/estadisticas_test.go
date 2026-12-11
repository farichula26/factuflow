package handler

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestEstadisticasValidacion(t *testing.T) {
	s, _ := nuevoServer(t)
	if rec := do(t, s, http.MethodGet, "/api/estadisticas", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("sin sesión: %d", rec.Code)
	}
	ck := sesion(t, s)
	for q, campo := range map[string]string{
		"agrupar=año":                       "agrupar",
		"desde=2026-01-01&hasta=2027-06-01": "hasta",
		"desde=2026-12-10&hasta=2026-12-01": "hasta",
		"desde=ayer":                        "desde",
	} {
		rec := do(t, s, http.MethodGet, "/api/estadisticas?"+q, "", ck)
		var out struct{ Campo string }
		decode(t, rec, &out)
		if rec.Code != http.StatusUnprocessableEntity || out.Campo != campo {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestDisponibilidadCaidaAbierta(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	crearCPE(t, s, ck) // fecha_emision 2026-12-09
	if err := s.Repo.AbrirCaida(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	hoy := time.Now().In(lima).Format(time.DateOnly)
	rec := do(t, s, http.MethodGet, "/api/estadisticas?desde=2026-12-01&hasta="+hoy, "", ck)
	var out struct {
		Agrupar string `json:"agrupar"`
		Serie   []struct {
			Periodo   string `json:"periodo"`
			Emitidos  int    `json:"emitidos"`
			EnProceso int    `json:"en_proceso"`
		} `json:"serie"`
		Totales struct {
			Emitidos       int      `json:"emitidos"`
			ImportePEN     string   `json:"importe_pen"`
			TasaAceptacion *float64 `json:"tasa_aceptacion"`
		} `json:"totales"`
		Errores []any `json:"errores"`
		Caidas  []struct {
			Fin       *string `json:"fin"`
			DuracionS float64 `json:"duracion_s"`
		} `json:"caidas"`
		TiempoCaidoS   float64 `json:"tiempo_caido_s"`
		Disponibilidad float64 `json:"disponibilidad"`
	}
	decode(t, rec, &out)
	if rec.Code != 200 || out.Agrupar != "dia" || len(out.Serie) < 9 || out.Serie[8].Periodo != "2026-12-09" || out.Serie[8].EnProceso != 1 ||
		out.Serie[0].Periodo != "2026-12-01" || out.Serie[0].Emitidos != 0 {
		t.Fatalf("respuesta: %d %s", rec.Code, rec.Body)
	}
	if out.Totales.Emitidos != 1 || out.Totales.ImportePEN != "0.00" || out.Totales.TasaAceptacion != nil || out.Errores == nil {
		t.Errorf("totales: %s", rec.Body)
	}
	if len(out.Caidas) != 1 || out.Caidas[0].Fin != nil || out.Caidas[0].DuracionS < 3500 ||
		out.Disponibilidad <= 0 || out.Disponibilidad >= 1 || out.TiempoCaidoS < 3500 {
		t.Errorf("caídas: %s", rec.Body)
	}
}
