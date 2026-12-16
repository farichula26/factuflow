// Package mock es un InvoicingProvider en memoria para tests.
package mock

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/farid/factuflow/internal/provider"
)

type Mock struct {
	mu sync.Mutex

	FailSendN      int   // primeros N Send fallan con SendErr (sin registrar el documento)
	SendErr        error // por defecto *TransientError{Ambiguo:false}
	AmbiguousSendN int   // primeros N Send registran el documento y devuelven TransientError{Ambiguo:true}
	StatusSeq      []provider.Status
	Docs           map[string]provider.Documento
	LastNumbers    map[string]int // "tipo-serie" -> último número
	Sends          []string       // fileName de cada Send
	Caido          bool           // FindBySerieNumero y Get fallan con TransientError 503 (APISUNAT caída)

	getCalls int
}

func New() *Mock {
	return &Mock{Docs: map[string]provider.Documento{}, LastNumbers: map[string]int{}}
}

// SetCaido cambia Caido con el lock: los consumidores lo leen desde sus workers.
func (m *Mock) SetCaido(v bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Caido = v
}

// NumSends cuenta los Send recibidos, con el lock.
func (m *Mock) NumSends() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.Sends)
}

func (m *Mock) Send(_ context.Context, fileName string, _ []byte, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Sends = append(m.Sends, fileName)
	if m.FailSendN > 0 {
		m.FailSendN--
		if m.SendErr != nil {
			return "", m.SendErr
		}
		return "", &provider.TransientError{Err: fmt.Errorf("mock: fallo de envío")}
	}
	for _, d := range m.Docs { // como APISUNAT: un fileName solo puede tener un documento vigente (no EXCEPCION)
		if d.FileName == fileName && d.Status != provider.Excepcion {
			return "", &provider.RejectedError{HTTPStatus: 400, Detail: "mock: documento duplicado " + fileName}
		}
	}
	id := "mock-" + strconv.Itoa(len(m.Docs)+1)
	m.Docs[id] = provider.Documento{ID: id, Status: provider.Pendiente, FileName: fileName}
	if m.AmbiguousSendN > 0 {
		m.AmbiguousSendN--
		return "", &provider.TransientError{Err: fmt.Errorf("mock: timeout"), Ambiguo: true}
	}
	return id, nil
}

func (m *Mock) Get(_ context.Context, id string) (provider.Documento, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Caido {
		return provider.Documento{}, caido()
	}
	d, ok := m.Docs[id]
	if !ok {
		return provider.Documento{}, &provider.RejectedError{HTTPStatus: 400, Detail: "documento no encontrado"}
	}
	if n := len(m.StatusSeq); n > 0 {
		i := m.getCalls
		if i >= n {
			i = n - 1
		}
		d.Status = m.StatusSeq[i]
		m.getCalls++
	}
	return d, nil
}

func (m *Mock) FindBySerieNumero(_ context.Context, tipo, serie string, numero int) (*provider.Documento, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Caido {
		return nil, caido()
	}
	for _, d := range m.Docs {
		p := strings.Split(d.FileName, "-") // RUC-TT-SSSS-NNNNNNNN
		if len(p) != 4 || p[1] != tipo || p[2] != serie || d.Status == provider.Excepcion {
			continue
		}
		if n, err := strconv.Atoi(p[3]); err == nil && n == numero {
			d := d
			return &d, nil
		}
	}
	return nil, nil
}

func (m *Mock) Void(_ context.Context, documentID, _ string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Caido {
		return "", caido()
	}
	orig, ok := m.Docs[documentID]
	if !ok || orig.Status != provider.Aceptado && orig.Status != provider.Pendiente {
		return "", &provider.RejectedError{HTTPStatus: 400, Detail: "mock: documento no anulable"}
	}
	orig.Status = provider.Baja
	m.Docs[documentID] = orig
	id := "mock-" + strconv.Itoa(len(m.Docs)+1)
	m.Docs[id] = provider.Documento{ID: id, Status: provider.Pendiente, FileName: "baja-de-" + orig.FileName}
	return id, nil
}

func (m *Mock) PDF(context.Context, string, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("%PDF-mock")), nil
}

func (m *Mock) LastNumber(_ context.Context, tipo, serie string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.LastNumbers[tipo+"-"+serie], nil
}

func caido() error {
	return &provider.TransientError{HTTPStatus: 503, Err: fmt.Errorf("mock: APISUNAT caída")}
}

var _ provider.InvoicingProvider = (*Mock)(nil)
