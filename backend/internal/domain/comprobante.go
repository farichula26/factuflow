package domain

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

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
	DigestValue, ArchivosEstado        string
	Version                            int
	Origen, IdempotencyKey             string // origen: "ui" o el nombre de la integración POS; vacío → "ui"
	Faults, Notas                      []string // respuesta de APISUNAT/SUNAT; nil si no hay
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

var (
	rucRe     = regexp.MustCompile(`^\d{11}$`)
	dniRe     = regexp.MustCompile(`^\d{8}$`)
	cien      = decimal.NewFromInt(100)
	pesosRUC  = [10]int{5, 4, 3, 2, 7, 6, 5, 4, 3, 2}
)

// ValidarRUC verifica longitud (11 dígitos), prefijo válido SUNAT (10, 15, 16, 17, 20) y dígito verificador Módulo 11.
func ValidarRUC(ruc string) bool {
	if !rucRe.MatchString(ruc) {
		return false
	}
	switch ruc[:2] {
	case "10", "15", "16", "17", "20":
	default:
		return false
	}
	sum := 0
	for i, w := range pesosRUC {
		sum += int(ruc[i]-'0') * w
	}
	check := (11 - (sum % 11)) % 10
	return int(ruc[10]-'0') == check
}

// PlazoMaximoDias devuelve el plazo máximo de envío en días calendario según norma SUNAT (regla 2108).
func PlazoMaximoDias(tipo TipoComprobante) int {
	if tipo == TipoFactura {
		return 3
	}
	return 7
}

// ValidarPlazoEmision verifica que la fecha de emisión no exceda el plazo máximo permitido por SUNAT respecto a hoy.
// Extrae Y/M/D directamente sin convertir de zona horaria porque pgx lee columnas DATE como 00:00 UTC.
func ValidarPlazoEmision(tipo TipoComprobante, fechaEmision, hoy time.Time) error {
	if fechaEmision.IsZero() {
		return nil
	}
	fy, fm, fd := fechaEmision.Date()
	hy, hm, hd := hoy.Date()
	fUTC := time.Date(fy, fm, fd, 0, 0, 0, 0, time.UTC)
	hUTC := time.Date(hy, hm, hd, 0, 0, 0, 0, time.UTC)
	dias := int(hUTC.Sub(fUTC).Hours() / 24)
	maxDias := PlazoMaximoDias(tipo)
	if dias > maxDias {
		return errVal("la fecha de emisión (%s) excede el plazo máximo de %d días permitido por SUNAT (código 2108)",
			fUTC.Format(time.DateOnly), maxDias)
	}
	return nil
}

// enRango: un porcentaje en (0, 100]; más de 100 dejaría el neto pendiente negativo.
func enRango(p decimal.Decimal) bool { return p.IsPositive() && !p.GreaterThan(cien) }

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
		// shortcut: motivos NC 11/12/13 y ND 11 sin soporte, agregar con fixture ACEPTADO cuando se necesiten
		if m := c.Referencia.MotivoCodigo; m == "11" || (c.Tipo == TipoNotaCredito && (m == "12" || m == "13")) {
			return errVal("motivo %s aún no soportado", m)
		}
		switch c.Referencia.Tipo {
		case TipoFactura:
		case TipoBoleta:
			letra = "B"
		default:
			return errVal("la nota solo puede referenciar factura o boleta")
		}
		if len(c.Referencia.Serie) != 4 || c.Referencia.Correlativo <= 0 {
			return errVal("la nota requiere serie y correlativo del comprobante modificado")
		}
	}
	if !strings.HasPrefix(c.Serie, letra) {
		return errVal("la serie %q debe empezar con %s", c.Serie, letra)
	}
	if _, ok := TiposDocIdentidad[c.Cliente.TipoDoc]; !ok {
		return errVal("tipo de documento del cliente %q inválido", c.Cliente.TipoDoc)
	}
	// Lo mismo que exige la UI: un POS que se salte estas reglas gastaría un número en un CPE que SUNAT rechaza.
	switch doc := c.Cliente.NumDoc; {
	case c.Cliente.TipoDoc == "6" && !ValidarRUC(doc):
		return errVal("el RUC del cliente debe tener 11 dígitos y dígito verificador válido")
	case c.Cliente.TipoDoc == "1" && !dniRe.MatchString(doc):
		return errVal("el DNI del cliente debe tener 8 dígitos")
	case c.Cliente.TipoDoc != "0" && strings.TrimSpace(doc) == "":
		return errVal("falta el número de documento del cliente")
	case strings.TrimSpace(c.Cliente.Nombre) == "":
		return errVal("falta el nombre o razón social del cliente")
	case utf8.RuneCountInString(c.Cliente.Nombre) > 1500:
		return errVal("el nombre del cliente supera los 1500 caracteres")
	case utf8.RuneCountInString(c.Cliente.Direccion) > 500:
		return errVal("la dirección del cliente supera los 500 caracteres")
	}
	if e := c.Cliente.Email; e != "" {
		// Un correo inválido haría que APISUNAT rechace el envío y el CPE quede en ERROR sin llegar a SUNAT.
		if a, err := mail.ParseAddress(e); err != nil || a.Address != e || a.Name != "" {
			return errVal("correo del cliente %q inválido", e)
		}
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
	// shortcut: retención solo en PEN (no verificada en USD en el sandbox), soportar USD con fixture ACEPTADO cuando se necesite
	if c.Retencion != nil && c.Moneda != "PEN" {
		return errVal("la retención solo se soporta en PEN")
	}
	if c.Detraccion != nil && c.Tipo == TipoBoleta {
		return errVal("la boleta no admite detracción")
	}
	if (c.Tipo == TipoNotaCredito || c.Tipo == TipoNotaDebito) && (c.Detraccion != nil || c.Retencion != nil || c.Percepcion != nil) {
		return errVal("la nota no admite detracción, retención ni percepción")
	}
	if d := c.Detraccion; d != nil {
		if _, ok := CodigosDetraccion[d.Codigo]; !ok {
			return errVal("código de detracción %q inválido", d.Codigo)
		}
		if !enRango(d.Porcentaje) {
			return errVal("el porcentaje de detracción debe ser mayor a 0 y hasta 100")
		}
		if strings.TrimSpace(d.CuentaBN) == "" {
			return errVal("la detracción requiere la cuenta del Banco de la Nación")
		}
		if d.MedioPago != "" {
			if _, ok := MediosPago[d.MedioPago]; !ok {
				return errVal("medio de pago de detracción %q inválido", d.MedioPago)
			}
		}
	}
	if p := c.Percepcion; p != nil {
		if _, ok := CodigosPercepcion[p.Codigo]; !ok {
			return errVal("código de percepción %q inválido", p.Codigo)
		}
		if !enRango(p.Porcentaje) {
			return errVal("el porcentaje de percepción debe ser mayor a 0 y hasta 100")
		}
	}
	if r := c.Retencion; r != nil && !enRango(r.Porcentaje) {
		return errVal("el porcentaje de retención debe ser mayor a 0 y hasta 100")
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
		if strings.TrimSpace(it.Descripcion) == "" {
			return errVal("ítem %d: falta la descripción", i+1)
		}
		if utf8.RuneCountInString(it.Descripcion) > 500 {
			return errVal("ítem %d: la descripción supera los 500 caracteres", i+1)
		}
		if !UnidadMedidaValida(it.Unidad) {
			return errVal("ítem %d: unidad de medida %q inválida (Catálogo 03)", i+1, it.Unidad)
		}
		if _, ok := Afectaciones[string(it.Afectacion)]; !ok {
			return errVal("ítem %d: afectación %q inválida", i+1, it.Afectacion)
		}
	}
	return nil
}
