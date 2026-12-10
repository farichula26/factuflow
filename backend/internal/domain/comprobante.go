package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type TipoComprobante string
type Afectacion string
type Estado string

const (
	TipoFactura     TipoComprobante = "01"
	TipoBoleta      TipoComprobante = "03"
	TipoNotaCredito TipoComprobante = "07"
	TipoNotaDebito  TipoComprobante = "08"
)

const (
	AfectacionGravado   Afectacion = "10"
	AfectacionExonerado Afectacion = "20"
	AfectacionInafecto  Afectacion = "30"
)

const (
	EstadoEncolado  Estado = "ENCOLADO"
	EstadoEnviando  Estado = "ENVIANDO"
	EstadoPendiente Estado = "PENDIENTE"
	EstadoAceptado  Estado = "ACEPTADO"
	EstadoRechazado Estado = "RECHAZADO"
	EstadoExcepcion Estado = "EXCEPCION"
	EstadoError     Estado = "ERROR"
	EstadoDLQ       Estado = "DLQ"
)

type Item struct {
	Descripcion, Unidad                string
	Cantidad, ValorUnitario, Descuento decimal.Decimal
	Afectacion                         Afectacion
}

type Cliente struct{ TipoDoc, NumDoc, Nombre, Email, Direccion string }

type Cuota struct {
	Numero      int
	Monto       decimal.Decimal
	Vencimiento time.Time
}

type Detraccion struct {
	Codigo     string
	Porcentaje decimal.Decimal
	CuentaBN   string
	MedioPago  string
}

type Retencion struct{ Porcentaje decimal.Decimal }

type Percepcion struct {
	Codigo     string
	Porcentaje decimal.Decimal
}

type Referencia struct {
	Tipo                     TipoComprobante
	Serie                    string
	Correlativo              int
	MotivoCodigo, MotivoDesc string
}

type Comprobante struct {
	ID              string
	Tipo            TipoComprobante
	Serie           string
	Correlativo     int
	FechaEmision    time.Time
	Moneda          string
	TipoCambio      decimal.Decimal
	Cliente         Cliente
	Items           []Item
	DescuentoGlobal decimal.Decimal
	FormaPago       string // "Contado" | "Credito"
	Cuotas          []Cuota
	Detraccion      *Detraccion
	Retencion       *Retencion
	Percepcion      *Percepcion
	Referencia      *Referencia
	Estado          Estado

	ProviderDocumentID, XMLURL, CDRURL string
	Version                            int
}

// FileName devuelve RUC-TT-SSSS-NNNNNNNN.
func FileName(ruc string, t TipoComprobante, serie string, correlativo int) string {
	return fmt.Sprintf("%s-%s-%s-%08d", ruc, t, serie, correlativo)
}

func (c Comprobante) TipoOperacion() string {
	switch {
	case c.Detraccion != nil:
		return "1001"
	case c.Percepcion != nil:
		return "2001"
	}
	return "0101"
}

func errVal(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrValidacion}, a...)...)
}

// ValidarEstructura valida reglas que no dependen de los montos calculados.
func (c Comprobante) ValidarEstructura() error {
	if _, ok := TiposComprobante[string(c.Tipo)]; !ok {
		return errVal("tipo de comprobante %q no soportado", c.Tipo)
	}
	if len(c.Serie) != 4 {
		return errVal("la serie debe tener 4 caracteres")
	}
	// Letra esperada de la serie: la del documento referenciado en notas.
	letra := "F"
	switch c.Tipo {
	case TipoBoleta:
		letra = "B"
	case TipoNotaCredito, TipoNotaDebito:
		if c.Referencia == nil {
			return errVal("la nota requiere un documento referenciado")
		}
		motivos := MotivosNC
		if c.Tipo == TipoNotaDebito {
			motivos = MotivosND
		}
		if _, ok := motivos[c.Referencia.MotivoCodigo]; !ok {
			return errVal("motivo %q inválido para la nota", c.Referencia.MotivoCodigo)
		}
		switch c.Referencia.Tipo {
		case TipoFactura:
		case TipoBoleta:
			letra = "B"
		default:
			return errVal("la nota solo puede referenciar factura o boleta")
		}
	}
	if !strings.HasPrefix(c.Serie, letra) {
		return errVal("la serie %q debe empezar con %s", c.Serie, letra)
	}
	if _, ok := TiposDocIdentidad[c.Cliente.TipoDoc]; !ok {
		return errVal("tipo de documento del cliente %q inválido", c.Cliente.TipoDoc)
	}
	if c.Tipo == TipoFactura && c.Cliente.TipoDoc != "6" {
		return errVal("la factura requiere cliente con RUC")
	}
	if c.Detraccion != nil && c.Percepcion != nil {
		return errVal("detracción y percepción no pueden coexistir")
	}
	if c.Retencion != nil && (c.Detraccion != nil || c.Percepcion != nil) {
		return errVal("retención no puede coexistir con detracción ni percepción")
	}
	// shortcut: percepción solo en PEN, soportar USD convirtiendo con TipoCambio cuando un cliente lo requiera
	if c.Percepcion != nil && c.Moneda != "PEN" {
		return errVal("la percepción solo se soporta en PEN")
	}
	if c.Detraccion != nil && c.Tipo == TipoBoleta {
		return errVal("la boleta no admite detracción")
	}
	if c.Moneda != "PEN" && !(c.Moneda == "USD" && c.TipoCambio.IsPositive()) {
		return errVal("moneda %q inválida o USD sin tipo de cambio", c.Moneda)
	}
	switch c.FormaPago {
	case "Contado":
		if len(c.Cuotas) > 0 {
			return errVal("pago al contado no admite cuotas")
		}
	case "Credito":
		if len(c.Cuotas) == 0 {
			return errVal("pago a crédito requiere cuotas")
		}
	default:
		return errVal("forma de pago %q inválida", c.FormaPago)
	}
	if len(c.Items) == 0 {
		return errVal("el comprobante requiere al menos un ítem")
	}
	for i, it := range c.Items {
		if !it.Cantidad.IsPositive() {
			return errVal("ítem %d: cantidad debe ser mayor a 0", i+1)
		}
		if _, ok := Afectaciones[string(it.Afectacion)]; !ok {
			return errVal("ítem %d: afectación %q inválida", i+1, it.Afectacion)
		}
	}
	return nil
}
