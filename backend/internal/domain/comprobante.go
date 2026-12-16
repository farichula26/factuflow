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
	AfectacionGravado     Afectacion = "10"
	AfectacionIVAP        Afectacion = "17"
	AfectacionExonerado   Afectacion = "20"
	AfectacionInafecto    Afectacion = "30"
	AfectacionExportacion Afectacion = "40"
)

// EsGratuita: retiros, bonificaciones y transferencias gratuitas (Cat. 07: 11–16, 21, 31–36). No se cobran:
// informan un valor referencial que no suma al total.
func (a Afectacion) EsGratuita() bool {
	switch a {
	case "11", "12", "13", "14", "15", "16", "21", "31", "32", "33", "34", "35", "36":
		return true
	}
	return false
}

// GratuitaGravada: gratuitas 11–16, cuyo IGV referencial se informa (no se cobra).
func (a Afectacion) GratuitaGravada() bool { return a.EsGratuita() && a < "20" }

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

// Item: en ítems gratuitos ValorUnitario es el valor referencial (no se cobra).
type Item struct {
	Descripcion, Unidad                string
	Cantidad, ValorUnitario, Descuento decimal.Decimal
	Afectacion                         Afectacion
	ICBPER                             bool   // bolsas plásticas: cobra TasaICBPER por unidad
	CodigoSUNAT                        string // código de producto SUNAT (UNSPSC, 8 dígitos); obligatorio en exportación
	ISC                                *ISC
}

// ISC: impuesto selectivo al consumo del ítem (solo en gravados 10).
type ISC struct {
	Sistema       string          // Catálogo 08: 01 al valor, 02 monto fijo, 03 precio de venta al público
	Tasa          decimal.Decimal // en %, sistemas 01 y 03
	MontoFijo     decimal.Decimal // por unidad, sistema 02
	PrecioPublico decimal.Decimal // precio de venta al público sugerido por unidad, sistema 03
}

// Anticipo deducido en la factura o boleta final.
type Anticipo struct {
	Tipo        string // Catálogo 12: 02 factura o 03 boleta emitida por anticipos
	Serie       string
	Correlativo int
	Valor       decimal.Decimal // valor de venta del anticipo, sin impuestos
	Afectacion  Afectacion      // base de la que se deduce: 10, 20 o 30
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
	Anticipos       []Anticipo
	Estado          Estado

	ProviderDocumentID, XMLURL, CDRURL string
	DigestValue, ArchivosEstado        string
	Version                            int
	Origen, IdempotencyKey             string   // origen: "ui" o el nombre de la integración POS; vacío → "ui"
	Faults, Notas                      []string // respuesta de APISUNAT/SUNAT; nil si no hay
}

// FileName devuelve RUC-TT-SSSS-NNNNNNNN.
func FileName(ruc string, t TipoComprobante, serie string, correlativo int) string {
	return fmt.Sprintf("%s-%s-%s-%08d", ruc, t, serie, correlativo)
}

func (c Comprobante) TipoOperacion() string {
	switch {
	case c.EsExportacion():
		// shortcut: solo 0200 (exportación de bienes); los servicios 0201–0208 cuando se necesiten
		return "0200"
	case c.Detraccion != nil:
		return "1001"
	case c.Percepcion != nil:
		return "2001"
	}
	return "0101"
}

// algun indica si algún ítem cumple f.
func (c Comprobante) algun(f func(Item) bool) bool {
	for _, it := range c.Items {
		if f(it) {
			return true
		}
	}
	return false
}

// todos indica si hay ítems y todos cumplen f.
func (c Comprobante) todos(f func(Item) bool) bool {
	return len(c.Items) > 0 && !c.algun(func(it Item) bool { return !f(it) })
}

func (c Comprobante) EsExportacion() bool {
	return c.algun(func(it Item) bool { return it.Afectacion == AfectacionExportacion })
}

func (c Comprobante) EsIVAP() bool {
	return c.algun(func(it Item) bool { return it.Afectacion == AfectacionIVAP })
}

// TodoGratuito: transferencia gratuita (leyenda 1002); el total es 0.
func (c Comprobante) TodoGratuito() bool {
	return c.todos(func(it Item) bool { return it.Afectacion.EsGratuita() })
}

// EsNotaCredito13: corrige monto neto pendiente y/o cuotas de una factura al crédito; va con importe 0.
func (c Comprobante) EsNotaCredito13() bool {
	return c.Tipo == TipoNotaCredito && c.Referencia != nil && c.Referencia.MotivoCodigo == "13"
}

var (
	codigoSUNATRe = regexp.MustCompile(`^\d{8}$`)
	rucRe         = regexp.MustCompile(`^\d{11}$`)
	dniRe         = regexp.MustCompile(`^\d{8}$`)
	cien          = decimal.NewFromInt(100)
	pesosRUC      = [10]int{5, 4, 3, 2, 7, 6, 5, 4, 3, 2}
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

// PlazoBajaDias: SUNAT admite la comunicación de baja hasta 7 días calendario después de la emisión.
const PlazoBajaDias = 7

// ValidarAnulacion: solo se da de baja un CPE ACEPTADO, dentro del plazo y con un motivo de 3 a 100 caracteres.
func ValidarAnulacion(c Comprobante, motivo string, hoy time.Time) error {
	if c.Estado != EstadoAceptado || c.ProviderDocumentID == "" {
		return errVal("solo se puede anular un comprobante ACEPTADO por SUNAT (estado actual: %s)", c.Estado)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(motivo)); n < 3 || n > 100 {
		return errVal("el motivo de la baja debe tener entre 3 y 100 caracteres")
	}
	fy, fm, fd := c.FechaEmision.Date()
	hy, hm, hd := hoy.Date()
	dias := int(time.Date(hy, hm, hd, 0, 0, 0, 0, time.UTC).Sub(time.Date(fy, fm, fd, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	if dias > PlazoBajaDias {
		return errVal("la baja procede hasta %d días después de la emisión (este comprobante tiene %d); use una nota de crédito",
			PlazoBajaDias, dias)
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
		switch m := c.Referencia.MotivoCodigo; {
		case m == "11" && !c.todos(func(it Item) bool { return it.Afectacion == AfectacionExportacion }):
			return errVal("el motivo 11 ajusta exportaciones: todos los ítems deben ser de exportación (40)")
		case m == "12" && c.Tipo == TipoNotaCredito && !c.todos(func(it Item) bool { return it.Afectacion == AfectacionIVAP }):
			return errVal("el motivo 12 ajusta operaciones con IVAP: todos los ítems deben ser IVAP (17)")
		case c.EsNotaCredito13():
			if c.Referencia.Tipo != TipoFactura {
				return errVal("la nota de crédito 13 solo modifica facturas (regla SUNAT 3259)")
			}
			if c.FormaPago != "Credito" {
				return errVal("la nota de crédito 13 informa el nuevo cronograma: forma de pago Crédito con cuotas (regla SUNAT 3257)")
			}
			if c.DescuentoGlobal.IsPositive() || c.algun(func(it Item) bool { return it.ICBPER || it.ISC != nil || it.Descuento.IsPositive() }) {
				return errVal("la nota de crédito 13 no admite descuentos, ICBPER ni ISC")
			}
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
	if c.Tipo == TipoFactura && c.Cliente.TipoDoc != "6" && !c.EsExportacion() {
		return errVal("la factura requiere cliente con RUC")
	}
	if c.Detraccion != nil && c.Percepcion != nil {
		return errVal("detracción y percepción no pueden coexistir")
	}
	if c.Retencion != nil && (c.Detraccion != nil || c.Percepcion != nil) {
		return errVal("retención no puede coexistir con detracción ni percepción")
	}
	// shortcut: percepción solo en documentos en PEN; en USD habría que convertir base y monto a PEN (regla SUNAT 4315)
	if c.Percepcion != nil && c.Moneda != "PEN" {
		return errVal("la percepción solo se soporta en PEN")
	}
	if c.Percepcion != nil && c.FormaPago != "Contado" {
		return errVal("la percepción solo procede con pago al contado (regla SUNAT 3330)")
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
	if c.EsExportacion() {
		switch {
		case !c.todos(func(it Item) bool { return it.Afectacion == AfectacionExportacion }):
			return errVal("en una exportación todos los ítems deben ser de exportación (regla SUNAT 2642)")
		case c.Tipo == TipoBoleta:
			return errVal("la exportación se emite con factura")
		case c.Detraccion != nil || c.Retencion != nil || c.Percepcion != nil:
			return errVal("la exportación no admite detracción, retención ni percepción")
		}
	}
	if c.EsIVAP() && !c.todos(func(it Item) bool { return it.Afectacion == AfectacionIVAP }) {
		return errVal("un comprobante con IVAP solo admite ítems IVAP (regla SUNAT 2644)")
	}
	if len(c.Anticipos) > 0 {
		if c.Tipo != TipoFactura && c.Tipo != TipoBoleta {
			return errVal("los anticipos se deducen en una factura o boleta")
		}
		tipo := map[TipoComprobante]string{TipoFactura: "02", TipoBoleta: "03"}[c.Tipo]
		for i, a := range c.Anticipos {
			switch {
			case a.Tipo != tipo:
				return errVal("anticipo %d: debe ser %s (%s)", i+1, tipo, TiposAnticipo[tipo])
			case len(a.Serie) != 4 || a.Correlativo <= 0:
				return errVal("anticipo %d: indique serie (4 caracteres) y correlativo", i+1)
			case !a.Valor.IsPositive() || masDecimales(a.Valor, 2):
				return errVal("anticipo %d: el valor debe ser mayor a 0 y con hasta 2 decimales", i+1)
			case a.Afectacion != AfectacionGravado && a.Afectacion != AfectacionExonerado && a.Afectacion != AfectacionInafecto:
				return errVal("anticipo %d: afectación %q inválida (10, 20 o 30)", i+1, a.Afectacion)
			}
		}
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
		switch {
		case it.CodigoSUNAT != "" && !codigoSUNATRe.MatchString(it.CodigoSUNAT):
			return errVal("ítem %d: el código de producto SUNAT debe tener 8 dígitos", i+1)
		case it.Afectacion == AfectacionExportacion && it.CodigoSUNAT == "":
			return errVal("ítem %d: la exportación requiere el código de producto SUNAT (regla SUNAT 3001)", i+1)
		case it.Afectacion.EsGratuita() && it.Descuento.IsPositive():
			return errVal("ítem %d: las operaciones gratuitas no admiten descuento", i+1)
		}
		if it.ICBPER {
			switch {
			case it.Afectacion.EsGratuita() || it.Afectacion == AfectacionExportacion:
				// shortcut: ICBPER solo en ítems onerosos nacionales; bolsas entregadas gratis cuando se necesite
				return errVal("ítem %d: el ICBPER solo se cobra en ítems onerosos de venta nacional", i+1)
			case it.Unidad != "NIU" || !it.Cantidad.Equal(it.Cantidad.Truncate(0)):
				return errVal("ítem %d: el ICBPER se cobra por bolsa: unidad NIU y cantidad entera", i+1)
			case c.Moneda != "PEN":
				// shortcut: ICBPER solo en PEN; en USD el monto por bolsa debería convertirse con el tipo de cambio
				return errVal("ítem %d: el ICBPER solo se soporta en PEN", i+1)
			}
		}
		if isc := it.ISC; isc != nil {
			if _, ok := SistemasISC[isc.Sistema]; !ok {
				return errVal("ítem %d: sistema de cálculo del ISC %q inválido", i+1, isc.Sistema)
			}
			switch {
			case it.Afectacion != AfectacionGravado:
				return errVal("ítem %d: el ISC solo aplica a ítems gravados (10)", i+1)
			case c.DescuentoGlobal.IsPositive():
				// shortcut: ISC sin descuento global; habría que prorratear el descuento en la base del ISC
				return errVal("el ISC no admite descuento global")
			case isc.Sistema != "02" && !enRango(isc.Tasa):
				return errVal("ítem %d: la tasa del ISC debe ser mayor a 0 y hasta 100", i+1)
			case isc.Sistema == "02" && !isc.MontoFijo.IsPositive():
				return errVal("ítem %d: el ISC de monto fijo requiere el monto por unidad", i+1)
			case isc.Sistema == "03" && !isc.PrecioPublico.IsPositive():
				return errVal("ítem %d: el ISC por precio de venta al público requiere ese precio", i+1)
			}
		}
	}
	return nil
}
