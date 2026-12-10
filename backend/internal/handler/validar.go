package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/sunatvalidator"
)

type validarRequest struct {
	NumRUC       string          `json:"num_ruc"`
	CodComp      string          `json:"cod_comp"`
	Serie        string          `json:"serie"`
	Numero       json.RawMessage `json:"numero"`
	FechaEmision string          `json:"fecha_emision"`
	Monto        *Monto          `json:"monto"`
}

type validacionDTO struct {
	ID              int64     `json:"id"`
	NumRUC          string    `json:"num_ruc"`
	CodComp         string    `json:"cod_comp"`
	CodCompDesc     string    `json:"cod_comp_desc,omitempty"`
	Serie           string    `json:"serie"`
	Numero          string    `json:"numero"`
	FechaEmision    string    `json:"fecha_emision"`
	Monto           Monto     `json:"monto"`
	EstadoCp        string    `json:"estado_cp"`
	EstadoCpDesc    string    `json:"estado_cp_desc,omitempty"`
	EstadoRuc       string    `json:"estado_ruc"`
	EstadoRucDesc   string    `json:"estado_ruc_desc,omitempty"`
	CondDomiRuc     string    `json:"cond_domi_ruc"`
	CondDomiRucDesc string    `json:"cond_domi_ruc_desc,omitempty"`
	Observaciones   []string  `json:"observaciones"`
	Simulado        bool      `json:"simulado"`
	CreatedAt       time.Time `json:"created_at"`
}

func toValidacionDTO(v repository.Validacion) validacionDTO {
	obs := v.Observaciones
	if obs == nil {
		obs = []string{}
	}
	return validacionDTO{
		ID:              v.ID,
		NumRUC:          v.NumRUC,
		CodComp:         v.CodComp,
		CodCompDesc:     domain.CodigosCompValidacion[v.CodComp],
		Serie:           v.Serie,
		Numero:          v.Numero,
		FechaEmision:    v.FechaEmision.Format(time.DateOnly),
		Monto:           Monto(v.Monto),
		EstadoCp:        v.EstadoCp,
		EstadoCpDesc:    domain.EstadosComprobanteSUNAT[v.EstadoCp],
		EstadoRuc:       v.EstadoRuc,
		EstadoRucDesc:   domain.EstadosRucSUNAT[v.EstadoRuc],
		CondDomiRuc:     v.CondDomiRuc,
		CondDomiRucDesc: domain.CondicionesDomicilioSUNAT[v.CondDomiRuc],
		Observaciones:   obs,
		Simulado:        v.Simulado,
		CreatedAt:       v.CreatedAt,
	}
}

func parseNumeroFlexible(raw json.RawMessage) (int, error) {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return 0, errCampo{"numero", "numero es obligatorio"}
	}
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return 0, errCampo{"numero", "numero debe ser un entero positivo"}
		}
		return n, nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return 0, errCampo{"numero", "numero debe ser un entero positivo"}
	}
	return n, nil
}

func parseFechaValidacion(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.ParseInLocation(time.DateOnly, s, lima); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("02/01/2006", s, lima); err == nil {
		return t, nil
	}
	return time.Time{}, errCampo{"fecha_emision", "fecha_emision debe tener formato YYYY-MM-DD o DD/MM/YYYY"}
}

func (s *Server) listarValidaciones(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeErr(w, r, errCampo{"limit", "limit debe ser un entero entre 1 y 200"})
			return
		}
		limit = n
	}
	list, err := s.Repo.ListarValidaciones(r.Context(), limit)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	items := make([]validacionDTO, len(list))
	for i, v := range list {
		items[i] = toValidacionDTO(v)
	}
	simulado := s.Validator == nil || s.Validator.Simulado()
	writeJSON(w, http.StatusOK, map[string]any{
		"simulado": simulado,
		"items":    items,
	})
}

func (s *Server) validarComprobante(w http.ResponseWriter, r *http.Request) {
	var req validarRequest
	if !readJSON(w, r, &req) {
		return
	}
	num, err := parseNumeroFlexible(req.Numero)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	fe, err := parseFechaValidacion(req.FechaEmision)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var monto *decimal.Decimal
	montoPersist := decimal.Zero
	if req.Monto != nil {
		d := req.Monto.dec()
		monto = &d
		montoPersist = d
	}
	serie := strings.ToUpper(strings.TrimSpace(req.Serie))
	codComp := strings.ToUpper(strings.TrimSpace(req.CodComp))
	numRUC := strings.TrimSpace(req.NumRUC)

	res, err := s.Validator.Validar(r.Context(), sunatvalidator.Consulta{
		NumRUC:       numRUC,
		CodComp:      codComp,
		NumeroSerie:  serie,
		Numero:       num,
		FechaEmision: fe,
		Monto:        monto,
	})
	if err != nil {
		if errors.Is(err, domain.ErrValidacion) {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("error consultando SUNAT: %v", err)})
		return
	}
	saved, err := s.Repo.GuardarValidacion(r.Context(), repository.Validacion{
		NumRUC:        numRUC,
		CodComp:       codComp,
		Serie:         serie,
		Numero:        strconv.Itoa(num),
		FechaEmision:  fe,
		Monto:         montoPersist,
		EstadoCp:      res.EstadoCp,
		EstadoRuc:     res.EstadoRuc,
		CondDomiRuc:   res.CondDomiRuc,
		Observaciones: res.Observaciones,
		Simulado:      res.Simulado,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toValidacionDTO(saved))
}
