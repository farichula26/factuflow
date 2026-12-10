package apisunat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/farid/factuflow/internal/domain"
	"github.com/shopspring/decimal"
)

type Emisor struct{ RUC, RazonSocial, Direccion, Ubigeo string }

// obj es un objeto JSON que conserva el orden de sus claves: APISUNAT reconstruye el XML
// desde el JSON (convención xml-js compact) y UBL exige la secuencia de elementos del esquema.
type obj []kv

type kv struct {
	k string
	v any
}

func (o obj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, e := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(e.k)
		v, err := json.Marshal(e.v)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// txt arma {"_attributes":{k:v,...},"_text":s}; attrs va en pares clave, valor.
func txt(s string, attrs ...string) obj {
	var o obj
	if len(attrs) > 0 {
		var a obj
		for i := 0; i+1 < len(attrs); i += 2 {
			a = append(a, kv{attrs[i], attrs[i+1]})
		}
		o = append(o, kv{"_attributes", a})
	}
	return append(o, kv{"_text", s})
}

func monto(d decimal.Decimal, moneda string) obj { return txt(d.StringFixed(2), "currencyID", moneda) }

// num escribe al menos 2 decimales, más si el valor los tiene (precios unitarios hasta 10).
func num(d decimal.Decimal) string {
	if d.Exponent() < -2 {
		return d.String()
	}
	return d.StringFixed(2)
}

type esquema struct{ id, nombre, tipo string }

var esquemas = map[domain.Afectacion]esquema{
	domain.AfectacionGravado:   {"1000", "IGV", "VAT"},
	domain.AfectacionExonerado: {"9997", "EXO", "VAT"},
	domain.AfectacionInafecto:  {"9998", "INA", "FRE"},
}

func taxScheme(e esquema) obj {
	return obj{{"cac:TaxScheme", obj{{"cbc:ID", txt(e.id)}, {"cbc:Name", txt(e.nombre)}, {"cbc:TaxTypeCode", txt(e.tipo)}}}}
}

// descuento arma un cac:AllowanceCharge de descuento (codigo 00 por ítem, 02 global que afecta la base).
func descuento(codigo string, m, base decimal.Decimal, moneda string) obj {
	return obj{
		{"cbc:ChargeIndicator", txt("false")},
		{"cbc:AllowanceChargeReasonCode", txt(codigo)},
		{"cbc:MultiplierFactorNumeric", txt(m.DivRound(base, 5).StringFixed(5))},
		{"cbc:Amount", monto(m, moneda)},
		{"cbc:BaseAmount", monto(base, moneda)},
	}
}

// BuildDocumentBody arma el documentBody UBL 2.1 (Invoice) para sendBill. Los totales del
// documento salen de t (nunca de sumar líneas: el descuento global se aplica sobre la base).
func BuildDocumentBody(c domain.Comprobante, t domain.Totales, e Emisor) ([]byte, error) {
	if c.Tipo != domain.TipoFactura && c.Tipo != domain.TipoBoleta {
		return nil, fmt.Errorf("tipo %s no soportado por el mapper", c.Tipo)
	}
	if len(t.Lineas) != len(c.Items) {
		return nil, errors.New("totales no corresponden a los ítems")
	}
	if t.Gravada.IsPositive() && !t.TasaIGV.IsPositive() {
		return nil, errors.New("totales sin tasa de IGV")
	}
	m := c.Moneda
	cero := decimal.Zero
	baseGravada := t.Gravada.Sub(t.DescuentoGlobal)

	doc := obj{
		{"cbc:UBLVersionID", txt("2.1")},
		{"cbc:CustomizationID", txt("2.0")},
		{"cbc:ID", txt(fmt.Sprintf("%s-%08d", c.Serie, c.Correlativo))},
		{"cbc:IssueDate", txt(c.FechaEmision.Format("2006-01-02"))},
		{"cbc:InvoiceTypeCode", txt(string(c.Tipo), "listID", c.TipoOperacion())},
		{"cbc:Note", []obj{txt(MontoEnLetras(t.Total, m), "languageLocaleID", "1000")}},
		{"cbc:DocumentCurrencyCode", txt(m)},
		{"cac:AccountingSupplierParty", obj{{"cac:Party", obj{
			{"cac:PartyIdentification", obj{{"cbc:ID", txt(e.RUC, "schemeID", "6")}}},
			{"cac:PartyLegalEntity", obj{
				{"cbc:RegistrationName", txt(e.RazonSocial)},
				{"cac:RegistrationAddress", obj{
					{"cbc:ID", txt(e.Ubigeo)},
					{"cbc:AddressTypeCode", txt("0000")},
					{"cac:AddressLine", obj{{"cbc:Line", txt(e.Direccion)}}},
					{"cac:Country", obj{{"cbc:IdentificationCode", txt("PE")}}},
				}},
			}},
		}}}},
		{"cac:AccountingCustomerParty", obj{{"cac:Party", obj{
			{"cac:PartyIdentification", obj{{"cbc:ID", txt(c.Cliente.NumDoc, "schemeID", c.Cliente.TipoDoc)}}},
			{"cac:PartyLegalEntity", obj{{"cbc:RegistrationName", txt(c.Cliente.Nombre)}}},
		}}}},
	}
	if c.Tipo == domain.TipoFactura {
		doc = append(doc, kv{"cac:PaymentTerms", []obj{{{"cbc:ID", txt("FormaPago")}, {"cbc:PaymentMeansID", txt("Contado")}}}})
	}
	if t.DescuentoGlobal.IsPositive() {
		doc = append(doc, kv{"cac:AllowanceCharge", []obj{descuento("02", t.DescuentoGlobal, t.Gravada, m)}})
	}

	var subtotales []obj
	for _, s := range []struct {
		af            domain.Afectacion
		base, tributo decimal.Decimal
	}{
		{domain.AfectacionGravado, baseGravada, t.IGV},
		{domain.AfectacionExonerado, t.Exonerada, cero},
		{domain.AfectacionInafecto, t.Inafecta, cero},
	} {
		if s.base.IsPositive() || (s.af == domain.AfectacionGravado && t.Gravada.IsPositive()) {
			subtotales = append(subtotales, obj{
				{"cbc:TaxableAmount", monto(s.base, m)},
				{"cbc:TaxAmount", monto(s.tributo, m)},
				{"cac:TaxCategory", taxScheme(esquemas[s.af])},
			})
		}
	}
	doc = append(doc,
		kv{"cac:TaxTotal", obj{{"cbc:TaxAmount", monto(t.IGV, m)}, {"cac:TaxSubtotal", subtotales}}},
		kv{"cac:LegalMonetaryTotal", obj{
			{"cbc:LineExtensionAmount", monto(baseGravada.Add(t.Exonerada).Add(t.Inafecta), m)},
			{"cbc:TaxInclusiveAmount", monto(t.Total, m)},
			{"cbc:PayableAmount", monto(t.Total, m)},
		}},
	)

	var lineas []obj
	for i, l := range t.Lineas {
		unidad := l.Unidad
		if unidad == "" {
			unidad = "NIU"
		}
		tasa := cero
		if l.Afectacion == domain.AfectacionGravado {
			tasa = t.TasaIGV
		}
		linea := obj{
			{"cbc:ID", txt(fmt.Sprint(i + 1))},
			{"cbc:InvoicedQuantity", txt(l.Cantidad.String(), "unitCode", unidad)},
			{"cbc:LineExtensionAmount", monto(l.ValorVenta, m)},
			{"cac:PricingReference", obj{{"cac:AlternativeConditionPrice", obj{
				{"cbc:PriceAmount", txt(num(l.PrecioUnitario), "currencyID", m)},
				{"cbc:PriceTypeCode", txt("01")},
			}}}},
		}
		if l.Descuento.IsPositive() {
			bruto := l.Cantidad.Mul(l.ValorUnitario).Round(2)
			linea = append(linea, kv{"cac:AllowanceCharge", []obj{descuento("00", l.Descuento, bruto, m)}})
		}
		linea = append(linea,
			kv{"cac:TaxTotal", obj{
				{"cbc:TaxAmount", monto(l.IGV, m)},
				{"cac:TaxSubtotal", []obj{{
					{"cbc:TaxableAmount", monto(l.ValorVenta, m)},
					{"cbc:TaxAmount", monto(l.IGV, m)},
					{"cac:TaxCategory", append(obj{
						{"cbc:Percent", txt(tasa.Shift(2).StringFixed(2))},
						{"cbc:TaxExemptionReasonCode", txt(string(l.Afectacion))},
					}, taxScheme(esquemas[l.Afectacion])...)},
				}}},
			}},
			kv{"cac:Item", obj{{"cbc:Description", txt(l.Descripcion)}}},
			kv{"cac:Price", obj{{"cbc:PriceAmount", txt(num(l.ValorUnitario), "currencyID", m)}}},
		)
		lineas = append(lineas, linea)
	}
	doc = append(doc, kv{"cac:InvoiceLine", lineas})
	return json.Marshal(doc)
}

var (
	unidades = []string{"", "UNO", "DOS", "TRES", "CUATRO", "CINCO", "SEIS", "SIETE", "OCHO", "NUEVE",
		"DIEZ", "ONCE", "DOCE", "TRECE", "CATORCE", "QUINCE", "DIECISEIS", "DIECISIETE", "DIECIOCHO", "DIECINUEVE",
		"VEINTE", "VEINTIUNO", "VEINTIDOS", "VEINTITRES", "VEINTICUATRO", "VEINTICINCO", "VEINTISEIS",
		"VEINTISIETE", "VEINTIOCHO", "VEINTINUEVE"}
	decenas = []string{"", "", "", "TREINTA", "CUARENTA", "CINCUENTA", "SESENTA", "SETENTA", "OCHENTA", "NOVENTA"}
	cientos = []string{"", "CIENTO", "DOSCIENTOS", "TRESCIENTOS", "CUATROCIENTOS", "QUINIENTOS",
		"SEISCIENTOS", "SETECIENTOS", "OCHOCIENTOS", "NOVECIENTOS"}
	monedas = map[string]string{"PEN": "SOLES", "USD": "DOLARES AMERICANOS"}
)

// menorMil escribe 1..999.
func menorMil(n int64) string {
	if n == 100 {
		return "CIEN"
	}
	var p []string
	if n >= 100 {
		p = append(p, cientos[n/100])
		n %= 100
	}
	switch {
	case n >= 30:
		s := decenas[n/10]
		if n%10 > 0 {
			s += " Y " + unidades[n%10]
		}
		p = append(p, s)
	case n > 0:
		p = append(p, unidades[n])
	}
	return strings.Join(p, " ")
}

func enteroEnLetras(n int64) string {
	if n == 0 {
		return "CERO"
	}
	var p []string
	if mill := n / 1_000_000; mill == 1 {
		p = append(p, "UN MILLON")
	} else if mill > 1 {
		p = append(p, apocopeUno(enteroEnLetras(mill))+" MILLONES")
	}
	resto := n % 1_000_000
	if miles := resto / 1000; miles == 1 {
		p = append(p, "MIL")
	} else if miles > 1 {
		p = append(p, apocopeUno(menorMil(miles))+" MIL")
	}
	if r := resto % 1000; r > 0 {
		p = append(p, menorMil(r))
	}
	return strings.Join(p, " ")
}

// apocopeUno: "VEINTIUNO" → "VEINTIUN" delante de MIL/MILLONES.
func apocopeUno(s string) string {
	if strings.HasSuffix(s, "UNO") {
		return strings.TrimSuffix(s, "O")
	}
	return s
}

// MontoEnLetras escribe el monto para la leyenda 1000: "DOSCIENTOS NOVENTA Y CINCO CON 00/100 SOLES".
func MontoEnLetras(m decimal.Decimal, moneda string) string {
	m = m.Round(2)
	entero := m.Truncate(0)
	cent := m.Sub(entero).Shift(2).IntPart()
	nombre, ok := monedas[moneda]
	if !ok {
		nombre = moneda
	}
	return fmt.Sprintf("%s CON %02d/100 %s", enteroEnLetras(entero.IntPart()), cent, nombre)
}
