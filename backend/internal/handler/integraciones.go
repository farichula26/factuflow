package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/farid/factuflow/internal/domain"
	"github.com/farid/factuflow/internal/repository"
)

type ctxOrigen struct{}

// origenDe devuelve el nombre de la integración que autenticó el request, o "ui" si fue la sesión del admin.
func origenDe(r *http.Request) string {
	if o, ok := r.Context().Value(ctxOrigen{}).(string); ok {
		return o
	}
	return "ui"
}

// Con API key solo se emite y se consulta/imprime un CPE: nada de gestión, listados ni reenvíos.
var rutaCPE = regexp.MustCompile(`^/api/cpe/[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}(/impresion)?$`)

func permitidaConAPIKey(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost:
		return r.URL.Path == "/api/cpe"
	case http.MethodGet:
		return rutaCPE.MatchString(r.URL.Path)
	}
	return false
}

func hashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// authAPIKey autentica "Authorization: Bearer fy_…": 401 si la key no es vigente, 403 si la ruta no está permitida.
func (s *Server) authAPIKey(w http.ResponseWriter, r *http.Request, h string, next http.Handler) {
	key, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || !strings.HasPrefix(key, "fy_") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
		return
	}
	k, err := s.Repo.APIKeyPorHash(r.Context(), hashAPIKey(key))
	if errors.Is(err, domain.ErrNoEncontrado) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
		return
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	if !permitidaConAPIKey(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "ruta no permitida para integraciones"})
		return
	}
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxOrigen{}, k.Nombre)))
}

type APIKeyDTO struct {
	ID         int64      `json:"id"`
	Nombre     string     `json:"nombre"`
	Prefijo    string     `json:"prefijo"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	Key        string     `json:"key,omitempty"` // solo en la respuesta de creación
}

func apiKeyDTO(k repository.APIKey) APIKeyDTO {
	return APIKeyDTO{ID: k.ID, Nombre: k.Nombre, Prefijo: k.Prefijo, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt}
}

var nombreIntegracion = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func (s *Server) listarIntegraciones(w http.ResponseWriter, r *http.Request) {
	ks, err := s.Repo.ListarAPIKeys(r.Context())
	if err != nil {
		writeErr(w, r, err)
		return
	}
	out := make([]APIKeyDTO, len(ks))
	for i, k := range ks {
		out[i] = apiKeyDTO(k)
	}
	writeJSON(w, http.StatusOK, out)
}

// crearIntegracion devuelve la key en claro una única vez; solo se guarda su sha256.
func (s *Server) crearIntegracion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nombre string `json:"nombre"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !nombreIntegracion.MatchString(req.Nombre) || req.Nombre == "ui" {
		writeErr(w, r, errCampo{"nombre", "el nombre debe tener de 1 a 40 caracteres a-z, 0-9 o guion, y no puede ser \"ui\""})
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		writeErr(w, r, err)
		return
	}
	key := "fy_" + b64.EncodeToString(b)
	k, err := s.Repo.CrearAPIKey(r.Context(), req.Nombre, key[:7], hashAPIKey(key))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	out := apiKeyDTO(k)
	out.Key = key
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) revocarIntegracion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeErr(w, r, errCampo{"id", "id inválido"})
		return
	}
	if err := s.Repo.RevocarAPIKey(r.Context(), id); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
