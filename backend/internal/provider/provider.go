// Package provider define la interfaz del proveedor de facturación (APISUNAT) y sus errores.
package provider

import (
	"context"
	"fmt"
	"io"
)

type Status string

const (
	Pendiente Status = "PENDIENTE"
	Aceptado  Status = "ACEPTADO"
	Rechazado Status = "RECHAZADO"
	Excepcion Status = "EXCEPCION"
	Baja      Status = "BAJA" // getById del documento original tras una comunicación de baja aceptada
)

type Documento struct {
	ID             string
	Status         Status
	XMLURL, CDRURL string
	Faults, Notes  []string
	FileName       string
}

type InvoicingProvider interface {
	Send(ctx context.Context, fileName string, body []byte, email string) (documentID string, err error)
	Get(ctx context.Context, documentID string) (Documento, error)
	FindBySerieNumero(ctx context.Context, tipo, serie string, numero int) (*Documento, error) // nil si no existe
	PDF(ctx context.Context, documentID, formato, fileName string) (io.ReadCloser, error)
	LastNumber(ctx context.Context, tipo, serie string) (int, error)
	// Void pide la baja (voidBill) de un documento aceptado; devuelve el documentId de la comunicación (RA/RC),
	// que se sondea con Get como cualquier documento.
	Void(ctx context.Context, documentID, reason string) (string, error)
}

// RejectedError: el proveedor respondió 400 ERROR; no es reintentable.
type RejectedError struct {
	HTTPStatus int
	Detail     string
}

func (e *RejectedError) Error() string {
	return fmt.Sprintf("proveedor rechazó la solicitud (HTTP %d): %s", e.HTTPStatus, e.Detail)
}

// TransientError: red/5xx/429. Ambiguo=true si la request pudo haber llegado al proveedor.
type TransientError struct {
	HTTPStatus int
	Err        error
	Ambiguo    bool
}

func (e *TransientError) Error() string {
	msg := "error transitorio del proveedor"
	if e.HTTPStatus != 0 {
		msg += fmt.Sprintf(" (HTTP %d)", e.HTTPStatus)
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *TransientError) Unwrap() error { return e.Err }
