package kafka

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/farid/factuflow/internal/provider"
)

// ErrProveedorCaido: una lectura a APISUNAT (getAll/getById) falló. El consumidor retiene el registro sin commit y
// lo reintenta más tarde: la cola queda en pausa y en orden, sin gastar intentos ni mandar nada a DLQ.
var ErrProveedorCaido = errors.New("APISUNAT no responde")

// Salud recuerda desde cuándo APISUNAT está caída, para la UI. Seguro para uso concurrente; el valor cero es "arriba".
type Salud struct {
	mu    sync.Mutex
	desde time.Time
}

// CaidaDesde devuelve el inicio de la caída en curso, o nil si APISUNAT responde.
func (s *Salud) CaidaDesde() *time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desde.IsZero() {
		return nil
	}
	d := s.desde
	return &d
}

// marcarCaida devuelve true si es una transición (estaba arriba).
func (s *Salud) marcarCaida(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.desde.IsZero() {
		return false
	}
	s.desde = now
	return true
}

// marcarArriba devuelve true si es una transición (estaba caída).
func (s *Salud) marcarArriba() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desde.IsZero() {
		return false
	}
	s.desde = time.Time{}
	return true
}

type ctxEscalera struct{}

// conEscalera marca un Handle en el que una falla transitoria va a la escalera en vez de pausar el tópico.
func conEscalera(ctx context.Context) context.Context {
	return context.WithValue(ctx, ctxEscalera{}, true)
}

// esCaida dice si err indica que APISUNAT no está disponible (red, 429 o 5xx), salvo que el consumidor ya haya
// pedido la escalera para este registro. Un 401/403/404 es un problema del documento o de credenciales, no una caída.
func esCaida(ctx context.Context, err error) bool {
	var te *provider.TransientError
	if !errors.As(err, &te) || ctx.Value(ctxEscalera{}) != nil {
		return false
	}
	return te.HTTPStatus == 0 || te.HTTPStatus == 429 || te.HTTPStatus >= 500
}
