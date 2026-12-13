package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	cookieSesion   = "ff_session"
	duracionSesion = 12 * time.Hour // sin uso; cada petición la renueva (ver auth)
	renovarSesion  = 5 * time.Minute // como mucho una renovación cada 5 min
	maxFallos      = 5
	ventanaFallos  = 15 * time.Minute
)

var b64 = base64.RawURLEncoding

// firmar arma el valor de la cookie: base64url(user|exp) "." base64url(HMAC-SHA256(secret, user|exp)).
func (s *Server) firmar(user string, exp time.Time) string {
	payload := user + "|" + strconv.FormatInt(exp.Unix(), 10)
	return b64.EncodeToString([]byte(payload)) + "." + b64.EncodeToString(s.mac(payload))
}

func (s *Server) mac(payload string) []byte {
	m := hmac.New(sha256.New, []byte(s.Cfg.SessionSecret))
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// ponerSesion emite la cookie de sesión con vencimiento now+duracionSesion.
func (s *Server) ponerSesion(w http.ResponseWriter, r *http.Request, now time.Time) {
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Value: s.firmar(s.Cfg.AdminUser, now.Add(duracionSesion)), Path: "/",
		MaxAge: int(duracionSesion / time.Second), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)})
}

// verificar devuelve el usuario y el vencimiento de una cookie íntegra, vigente y del admin configurado.
func (s *Server) verificar(v string, now time.Time) (string, time.Time, bool) {
	p64, m64, ok := strings.Cut(v, ".")
	if !ok {
		return "", time.Time{}, false
	}
	payload, err1 := b64.DecodeString(p64)
	mac, err2 := b64.DecodeString(m64)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, s.mac(string(payload))) {
		return "", time.Time{}, false
	}
	i := strings.LastIndexByte(string(payload), '|')
	if i < 0 {
		return "", time.Time{}, false
	}
	user := string(payload[:i])
	exp, err := strconv.ParseInt(string(payload[i+1:]), 10, 64)
	if err != nil || now.Unix() >= exp || user != s.Cfg.AdminUser {
		return "", time.Time{}, false
	}
	return user, time.Unix(exp, 0), true
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Solo las llaves de FactuYa toman este camino: un "Basic" de un proxy delante no debe anular la sesión.
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer fy_") {
			s.authAPIKey(w, r, h, next)
			return
		}
		ck, err := r.Cookie(cookieSesion)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
			return
		}
		now := time.Now()
		_, exp, ok := s.verificar(ck.Value, now)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
			return
		}
		if exp.Sub(now) < duracionSesion-renovarSesion { // vence por inactividad, no por antigüedad del login
			s.ponerSesion(w, r, now)
		}
		next.ServeHTTP(w, r)
	})
}

// requireJSON exige Content-Type application/json en todo método que cambia estado (415 si no).
// Junto con SameSite=Strict es la defensa CSRF: un formulario o <img> de otro sitio no puede enviar
// application/json sin preflight CORS, y la API no responde CORS.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "se requiere Content-Type: application/json"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Usuario string `json:"usuario"`
		Clave   string `json:"clave"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	now := time.Now()
	// La reserva cuenta el intento antes de bcrypt: una ráfaga concurrente no supera maxFallos verificaciones.
	if !s.throttle.reservar(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "demasiados intentos; espere 15 minutos"})
		return
	}
	// bcrypt siempre, para que un usuario inválido no responda más rápido.
	claveOK := bcrypt.CompareHashAndPassword([]byte(s.Cfg.AdminPasswordHash), []byte(req.Clave)) == nil
	userOK := subtle.ConstantTimeCompare([]byte(req.Usuario), []byte(s.Cfg.AdminUser)) == 1
	if !claveOK || !userOK {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "usuario o clave incorrectos"})
		return // el intento reservado queda contado como fallo
	}
	s.throttle.exito(ip)
	s.ponerSesion(w, r, now)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Del("Set-Cookie") // descarta la renovación que auth pudo añadir
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"usuario":            s.Cfg.AdminUser,
		"ambiente":           s.Cfg.APISUNATEnv,
		"emisor_ruc":         s.Cfg.EmisorRUC,
		"emisor_razon_social": s.Cfg.EmisorRazonSocial,
		"igv_tasa":            s.Cfg.IGVTasa.String(),
		"validador_simulado":  s.Validator == nil || s.Validator.Simulado(),
		"copiloto_activo":     s.Agent != nil,
	})
}

// throttle admite 5 intentos de login por IP en 15 min; al 5.º bloquea la IP 15 min. Un login exitoso
// borra el registro. Los intentos se reservan bajo el mutex antes de bcrypt (los fallidos y los en curso cuentan).
// shortcut: memoria del proceso (se pierde al reiniciar) y por RemoteAddr (detrás de un proxy todos comparten IP);
// pasar a Postgres y a la IP del proxy de confianza si la API sale de la LAN.
type throttle struct {
	mu sync.Mutex
	m  map[string]*intentosIP
}

type intentosIP struct {
	n            int
	desde, hasta time.Time // inicio de la ventana; fin del bloqueo (cero si no está bloqueada)
}

// vencido: ventana sin bloqueo ya pasada, o bloqueo terminado.
func (f *intentosIP) vencido(now time.Time) bool {
	if f.hasta.IsZero() {
		return now.Sub(f.desde) > ventanaFallos
	}
	return !now.Before(f.hasta)
}

// reservar cuenta un intento de ip; false si la IP está bloqueada (no se debe verificar la clave).
func (t *throttle) reservar(ip string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]*intentosIP{}
	}
	for k, f := range t.m { // poda de registros vencidos (incluye el de ip si venció)
		if f.vencido(now) {
			delete(t.m, k)
		}
	}
	f := t.m[ip]
	if f == nil {
		f = &intentosIP{desde: now}
		t.m[ip] = f
	}
	if !f.hasta.IsZero() {
		return false
	}
	f.n++
	if f.n >= maxFallos {
		f.hasta = now.Add(ventanaFallos)
	}
	return true
}

func (t *throttle) exito(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, ip)
}
