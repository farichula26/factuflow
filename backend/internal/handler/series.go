package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/repository"
)

type SerieDTO struct {
	ID                int    `json:"id"`
	Tipo              string `json:"tipo"`
	Serie             string `json:"serie"`
	UltimoCorrelativo int    `json:"ultimo_correlativo"`
	Activa            bool   `json:"activa"`
	Bloqueada         bool   `json:"bloqueada"`
	MotivoBloqueo     string `json:"motivo_bloqueo,omitempty"`
}

func serieDTO(s repository.Serie) SerieDTO {
	return SerieDTO{s.ID, string(s.Tipo), s.Serie, s.UltimoCorrelativo, s.Activa, s.Bloqueada, s.MotivoBloqueo}
}

// bloquearSiAdelantada bloquea la serie si APISUNAT ya usó números que FactuFlow no reservó (emitir chocaría).
// Local por delante de APISUNAT es normal (CPE encolados, en ERROR o aún no enviados) y no se bloquea:
// bloquear ahí obligaría a reconciliar en cada arranque con CPE en ERROR.
func bloquearSiAdelantada(ctx context.Context, repo *repository.Repo, s repository.Serie, remoto int) error {
	if remoto > s.UltimoCorrelativo {
		return repo.BloquearSerie(ctx, s.ID, fmt.Sprintf("APISUNAT=%d, local=%d: reconcilie la serie", remoto, s.UltimoCorrelativo))
	}
	if remoto < s.UltimoCorrelativo {
		slog.Info("serie con CPE locales aún no registrados en APISUNAT", "tipo", s.Tipo, "serie", s.Serie, "apisunat", remoto, "local", s.UltimoCorrelativo)
	}
	return nil
}

// VerificarSeries compara cada serie activa con el lastNumber de APISUNAT al iniciar. Si APISUNAT no responde
// solo registra un warning. Devuelve error solo ante fallos de BD.
func VerificarSeries(ctx context.Context, repo *repository.Repo, p provider.InvoicingProvider) error {
	series, err := repo.Series(ctx)
	if err != nil {
		return err
	}
	for _, s := range series {
		if !s.Activa {
			continue
		}
		n, err := p.LastNumber(ctx, string(s.Tipo), s.Serie)
		if err != nil {
			slog.Warn("no se pudo verificar la serie con APISUNAT", "tipo", s.Tipo, "serie", s.Serie, "err", err)
			continue
		}
		if err := bloquearSiAdelantada(ctx, repo, s, n); err != nil {
			return fmt.Errorf("verificar serie %s: %w", s.Serie, err)
		}
	}
	return nil
}

// VerificarAmbiente compara APISUNAT_ENV con el ambiente del token (el mismo URL sirve DESARROLLO y PRODUCCIÓN y
// solo el token decide): si no coinciden no se arranca, porque la UI rotularía como prueba CPE reales o al revés.
// Si APISUNAT no responde o no hay series activas solo registra un warning.
func VerificarAmbiente(ctx context.Context, repo *repository.Repo, production func(ctx context.Context, tipo, serie string) (bool, error), ambiente string) error {
	series, err := repo.Series(ctx)
	if err != nil {
		return err
	}
	for _, s := range series {
		if !s.Activa {
			continue
		}
		prod, err := production(ctx, string(s.Tipo), s.Serie)
		if err != nil {
			slog.Warn("no se pudo verificar el ambiente del token con APISUNAT", "err", err)
			return nil
		}
		if prod != (ambiente == "PRODUCCION") {
			return fmt.Errorf("APISUNAT_ENV=%s pero APISUNAT reporta production=%t para el token: corrija APISUNAT_ENV o APISUNAT_PERSONA_TOKEN", ambiente, prod)
		}
		return nil
	}
	slog.Warn("sin series activas: no se pudo verificar el ambiente del token con APISUNAT")
	return nil
}

func (s *Server) listarSeries(w http.ResponseWriter, r *http.Request) {
	ss, err := s.Repo.Series(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	out := make([]SerieDTO, len(ss))
	for i, x := range ss {
		out[i] = serieDTO(x)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) buscarSerie(ctx context.Context, match func(repository.Serie) bool) (repository.Serie, error) {
	ss, err := s.Repo.Series(ctx)
	if err != nil {
		return repository.Serie{}, err
	}
	for _, x := range ss {
		if match(x) {
			return x, nil
		}
	}
	return repository.Serie{}, domain.ErrNoEncontrado
}

var serieRe = regexp.MustCompile(`^[FB][A-Z0-9]{3}$`)

func (s *Server) crearSerie(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tipo  string `json:"tipo"`
		Serie string `json:"serie"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	letras := map[string]string{"01": "F", "03": "B", "07": "FB", "08": "FB"}[req.Tipo]
	switch {
	case letras == "":
		writeErr(w, r, errCampo{"tipo", "tipo debe ser 01, 03, 07 u 08"})
		return
	case !serieRe.MatchString(req.Serie) || !strings.ContainsRune(letras, rune(req.Serie[0])):
		writeErr(w, r, errCampo{"serie", fmt.Sprintf("serie inválida: 4 caracteres en mayúscula que empiezan con %s", letras)})
		return
	}
	ctx := r.Context()
	tipo := domain.TipoComprobante(req.Tipo)
	// Nace bloqueada: una serie nueva puede tener números previos en APISUNAT y sin verificarla no se emite.
	id, creada, err := s.Repo.UpsertSerie(ctx, tipo, req.Serie)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if !creada {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "la serie ya existe; use reconciliar para verificarla con APISUNAT"})
		return
	}
	n, err := s.Provider.LastNumber(ctx, req.Tipo, req.Serie)
	switch {
	case err != nil:
		slog.Warn("serie nueva sin verificar en APISUNAT", "serie", req.Serie, "err", err)
		err = s.Repo.BloquearSerie(ctx, id, "no se pudo verificar con APISUNAT: reconcilie la serie")
	case n > 0:
		err = s.Repo.BloquearSerie(ctx, id, fmt.Sprintf("APISUNAT=%d, local=0: reconcilie la serie", n))
	default:
		err = s.Repo.ReconciliarSerie(ctx, id, 0)
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	sr, err := s.buscarSerie(ctx, func(x repository.Serie) bool { return x.ID == id })
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, serieDTO(sr))
}

// reconciliarSerie lleva ultimo_correlativo al lastNumber de APISUNAT (sin retroceder bajo el local) y desbloquea.
func (s *Server) reconciliarSerie(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, r, domain.ErrNoEncontrado)
		return
	}
	ctx := r.Context()
	sr, err := s.buscarSerie(ctx, func(x repository.Serie) bool { return x.ID == id })
	if err != nil {
		writeErr(w, r, err)
		return
	}
	n, err := s.Provider.LastNumber(ctx, string(sr.Tipo), sr.Serie)
	if err != nil {
		slog.Error("lastNumber para reconciliar", "serie", sr.Serie, "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "APISUNAT no respondió; intente de nuevo"})
		return
	}
	// ReconciliarSerie no retrocede bajo el contador local (lo compara dentro del UPDATE, no con sr leído antes).
	if err := s.Repo.ReconciliarSerie(ctx, id, n); err != nil {
		writeErr(w, r, err)
		return
	}
	if sr, err = s.buscarSerie(ctx, func(x repository.Serie) bool { return x.ID == id }); err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, serieDTO(sr))
}
