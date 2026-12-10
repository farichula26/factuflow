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
	duracionSesion = 12 * time.Hour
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

// verificar devuelve el usuario de una cookie íntegra, vigente y del admin configurado.
func (s *Server) verificar(v string, now time.Time) (string, bool) {
	p64, m64, ok := strings.Cut(v, ".")
	if !ok {
		return "", false
	}
	payload, err1 := b64.DecodeString(p64)
	mac, err2 := b64.DecodeString(m64)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, s.mac(string(payload))) {
		return "", false
	}
	i := strings.LastIndexByte(string(payload), '|')
	if i < 0 {
		return "", false
	}
	user := string(payload[:i])
	exp, err := strconv.ParseInt(string(payload[i+1:]), 10, 64)
	if err != nil || now.Unix() >= exp || user != s.Cfg.AdminUser {
		return "", false
	}
	return user, true
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie(cookieSesion)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
			return
		}
		if _, ok := s.verificar(ck.Value, time.Now()); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "no autenticado"})
			return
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
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	now := time.Now()
	if s.throttle.bloqueado(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "demasiados intentos; espere 15 minutos"})
		return
	}
	var req struct {
		Usuario string `json:"usuario"`
		Clave   string `json:"clave"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	// bcrypt siempre, para que un usuario inválido no responda más rápido.
	claveOK := bcrypt.CompareHashAndPassword([]byte(s.Cfg.AdminPasswordHash), []byte(req.Clave)) == nil
	userOK := subtle.ConstantTimeCompare([]byte(req.Usuario), []byte(s.Cfg.AdminUser)) == 1
	if !claveOK || !userOK {
		s.throttle.fallo(ip, now)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "usuario o clave incorrectos"})
		return
	}
	s.throttle.exito(ip)
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Value: s.firmar(s.Cfg.AdminUser, now.Add(duracionSesion)), Path: "/",
		MaxAge: int(duracionSesion / time.Second), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: cookieSesion, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"usuario": s.Cfg.AdminUser, "ambiente": s.Cfg.APISUNATEnv})
}

// throttle bloquea una IP 15 min tras 5 logins fallidos dentro de 15 min.
// shortcut: memoria del proceso (se pierde al reiniciar) y por RemoteAddr (detrás de un proxy todos comparten IP);
// pasar a Postgres y a la IP del proxy de confianza si la API sale de la LAN.
type throttle struct {
	mu sync.Mutex
	m  map[string]*fallosIP
}

type fallosIP struct {
	n            int
	desde, hasta time.Time // inicio de la ventana; fin del bloqueo
}

func (t *throttle) bloqueado(ip string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.m[ip]
	return f != nil && now.Before(f.hasta)
}

func (t *throttle) fallo(ip string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]*fallosIP{}
	}
	for k, f := range t.m { // poda: ventana y bloqueo vencidos
		if now.Sub(f.desde) > ventanaFallos && !now.Before(f.hasta) {
			delete(t.m, k)
		}
	}
	f := t.m[ip]
	if f == nil {
		f = &fallosIP{desde: now}
		t.m[ip] = f
	}
	f.n++
	if f.n >= maxFallos {
		f.hasta = now.Add(ventanaFallos)
		f.n, f.desde = 0, now
	}
}

func (t *throttle) exito(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, ip)
}
