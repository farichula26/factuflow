package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/farid/factuflow/internal/kafka"
)

// Hub reparte los eventos del Processor a los clientes SSE. El valor cero está listo para usarse.
// shortcut: cliente lento pierde eventos; refresca por REST al reconectar.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan kafka.Evento]struct{}
	cerrar chan struct{}
	once   sync.Once
}

func (h *Hub) done() chan struct{} {
	h.once.Do(func() { h.cerrar = make(chan struct{}) })
	return h.cerrar
}

// Close termina los streams SSE abiertos (http.Server.Shutdown no espera conexiones que nunca quedan ociosas).
func (h *Hub) Close() {
	d := h.done()
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-d:
	default:
		close(d)
	}
}

// Publish no bloquea: si el buffer de un cliente está lleno, ese cliente pierde el evento.
func (h *Hub) Publish(e kafka.Evento) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

func (h *Hub) Subscribe() (<-chan kafka.Evento, func()) {
	ch := make(chan kafka.Evento, 32)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[chan kafka.Evento]struct{}{}
	}
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, ch)
	}
}

func (h *Hub) suscriptores() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

type eventoDTO struct {
	ComprobanteID string    `json:"comprobante_id"`
	FileName      string    `json:"file_name,omitempty"`
	Estado        string    `json:"estado"`
	Detalle       string    `json:"detalle,omitempty"`
	At            time.Time `json:"at"`
}

var pingSSE = 15 * time.Second

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, r, fmt.Errorf("el ResponseWriter no soporta flush"))
		return
	}
	ch, unsub := s.Hub.Subscribe()
	defer unsub()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	// Un byte de cuerpo ya: los proxies (Vite, Node, nginx) retienen los headers hasta el primero y el navegador
	// no abría el EventSource hasta el primer ping.
	if _, err := fmt.Fprint(w, ": conectado\n\n"); err != nil {
		return
	}
	fl.Flush()
	ping := time.NewTicker(pingSSE)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Hub.done():
			return
		case e := <-ch:
			b, _ := json.Marshal(eventoDTO{e.ComprobanteID, e.FileName, string(e.Estado), e.Detalle, e.At}) // siempre serializa
			if _, err := fmt.Fprintf(w, "event: cpe\ndata: %s\n\n", b); err != nil {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		fl.Flush()
	}
}
