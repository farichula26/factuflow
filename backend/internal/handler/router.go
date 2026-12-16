// Package handler expone la API REST + SSE de FactuFlow.
package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // America/Lima aunque la imagen no traiga zoneinfo

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/twmb/franz-go/pkg/kadm"

	"github.com/farid/factuflow/internal/agent"
	"github.com/farid/factuflow/internal/config"
	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/kafka"
	"github.com/farid/factuflow/internal/provider"
	"github.com/farid/factuflow/internal/repository"
	"github.com/farid/factuflow/internal/sunatvalidator"
)

var lima = mustLoc("America/Lima")

func mustLoc(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

type Server struct {
	Cfg       config.Config
	Repo      *repository.Repo
	Provider  provider.InvoicingProvider
	Hub       *Hub
	Kadm      *kadm.Client // nil → /api/resiliencia responde colas vacías y kafka_ok=false
	HTTP      *http.Client // descarga de XML/CDR desde el almacenamiento de APISUNAT
	Validator *sunatvalidator.Client
	Agent     *agent.Copilot
	Salud     *kafka.Salud // nil → resiliencia informa apisunat_caida_desde: null
	BuildBody func(domain.Comprobante, domain.Totales) ([]byte, error)
	Hoy       func() time.Time

	throttle throttle
}

func (s *Server) hoy() time.Time {
	if s.Hoy != nil {
		return s.Hoy()
	}
	return hoy()
}

func (s *Server) buildBody(c domain.Comprobante, t domain.Totales) ([]byte, error) {
	if s.BuildBody != nil {
		return s.BuildBody(c, t)
	}
	return json.Marshal(map[string]any{"tipo": c.Tipo, "serie": c.Serie, "correlativo": c.Correlativo})
}

func New(cfg config.Config, repo *repository.Repo, p provider.InvoicingProvider, hub *Hub, adm *kadm.Client) *Server {
	sunatRUC := cfg.SunatRUC
	if sunatRUC == "" {
		sunatRUC = cfg.EmisorRUC
	}
	s := &Server{
		Cfg: cfg, Repo: repo, Provider: p, Hub: hub, Kadm: adm,
		Validator: sunatvalidator.New(sunatvalidator.Config{
			ClientID:     cfg.SunatClientID,
			ClientSecret: cfg.SunatClientSecret,
			RUC:          sunatRUC,
		}, nil),
	}
	s.HTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if !s.hostPermitido(r.URL) {
			return errors.New("redirección a host no permitido")
		}
		return nil
	}}
	return s
}

func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) })
	r.Route("/api", func(r chi.Router) {
		r.Use(requireJSON)
		r.Post("/login", s.login)
		r.Group(func(r chi.Router) {
			r.Use(s.auth)
			r.Post("/logout", s.logout)
			r.Get("/me", s.me)
			r.Get("/events", s.events)

			r.Get("/cpe", s.listarCPE)
			r.Post("/cpe", s.crearCPE)
			r.Get("/cpe/conteo", s.conteoCPE)
			r.Post("/cpe/reenviar-dlq", s.reenviarDLQ)
			r.Get("/cpe/{id}", s.obtenerCPE)
			r.Put("/cpe/{id}", s.editarCPE)
			r.Post("/cpe/{id}/reenviar", s.reenviarCPE)
			r.Post("/cpe/{id}/anular", s.anularCPE)
			r.Get("/cpe/{id}/baja/xml", s.archivoCPE("xml", true))
			r.Get("/cpe/{id}/baja/cdr", s.archivoCPE("cdr", true))
			r.Get("/cpe/{id}/pdf", s.pdfCPE)
			r.Get("/cpe/{id}/impresion", s.impresionCPE)
			r.Get("/cpe/{id}/xml", s.archivoCPE("xml", false))
			r.Get("/cpe/{id}/cdr", s.archivoCPE("cdr", false))

			r.Get("/series", s.listarSeries)
			r.Post("/series", s.crearSerie)
			r.Post("/series/{id}/reconciliar", s.reconciliarSerie)

			r.Get("/integraciones", s.listarIntegraciones)
			r.Post("/integraciones", s.crearIntegracion)
			r.Post("/integraciones/{id}/revocar", s.revocarIntegracion)

			r.Get("/kpis", s.kpis)
			r.Get("/estadisticas", s.estadisticas)
			r.Get("/resiliencia", s.resiliencia)
			r.Get("/validar", s.listarValidaciones)
			r.Post("/validar", s.validarComprobante)
			r.Post("/agent/chat", s.agentChat)
		})
	})
	return r
}

// errCampo es un 422 con el campo del request que lo causó.
type errCampo struct{ campo, msg string }

func (e errCampo) Error() string { return e.msg }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("escribir respuesta", "err", err)
	}
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ec errCampo
	var code int
	switch {
	case errors.As(err, &ec):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": ec.msg, "campo": ec.campo})
		return
	case errors.Is(err, domain.ErrValidacion):
		code = http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrSerieBloqueada), errors.Is(err, domain.ErrEstadoInvalido):
		code = http.StatusConflict
	case errors.Is(err, domain.ErrNoEncontrado):
		code = http.StatusNotFound
	default:
		slog.Error("error interno", "method", r.Method, "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "error interno"})
		return
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// readJSON decodifica el body (máx. 1 MiB, sin campos desconocidos). Ante error ya respondió 400/413.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil && dec.More() {
		err = errors.New("datos extra tras el objeto JSON")
	}
	if err != nil {
		code := http.StatusBadRequest
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			code = http.StatusRequestEntityTooLarge
		}
		writeJSON(w, code, map[string]string{"error": "JSON inválido: " + err.Error()})
		return false
	}
	return true
}

// hostPermitido es la guarda SSRF del proxy de XML/CDR: solo https a *.apisunat.com o al host configurado.
func (s *Server) hostPermitido(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	h := u.Hostname()
	if h == "apisunat.com" || strings.HasSuffix(h, ".apisunat.com") {
		return true
	}
	base, err := url.Parse(s.Cfg.APISUNATBaseURL)
	return err == nil && base.Hostname() != "" && h == base.Hostname()
}
