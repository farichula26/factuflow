package handler

import (
	"net/http"
	"strings"
	"testing"
)

func TestValidarComprobanteEndpoint(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)

	// GET inicial en modo simulado
	rec := do(t, s, http.MethodGet, "/api/validar", "", ck)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"simulado":true`) {
		t.Fatalf("GET /api/validar: %d %s", rec.Code, rec.Body)
	}

	// POST válido (número como entero o string, fecha YYYY-MM-DD o DD/MM/YYYY)
	rec = do(t, s, http.MethodPost, "/api/validar", `{
		"num_ruc":"20100066603","cod_comp":"01","serie":"F001","numero":749,"fecha_emision":"2026-12-09","monto":"236.00"
	}`, ck)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/validar: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID           int64  `json:"id"`
		EstadoCp     string `json:"estado_cp"`
		EstadoCpDesc string `json:"estado_cp_desc"`
		Simulado     bool   `json:"simulado"`
	}
	decode(t, rec, &out)
	if out.ID == 0 || out.EstadoCp != "1" || out.EstadoCpDesc != "ACEPTADO" || !out.Simulado {
		t.Fatalf("respuesta inesperada: %+v", out)
	}

	// POST electrónico sin monto → 422
	rec = do(t, s, http.MethodPost, "/api/validar", `{
		"num_ruc":"20100066603","cod_comp":"01","serie":"F001","numero":"750","fecha_emision":"09/12/2026"
	}`, ck)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("sin monto electrónico: %d %s", rec.Code, rec.Body)
	}

	// GET listado ahora contiene 1 registro
	rec = do(t, s, http.MethodGet, "/api/validar", "", ck)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"20100066603"`) {
		t.Fatalf("GET /api/validar tras guardar: %d %s", rec.Code, rec.Body)
	}
}
