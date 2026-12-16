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

// num escribe entre 2 y 10 decimales según los que tenga el valor (precios unitarios hasta 10).
func num(d decimal.Decimal) string {
	return d.StringFixed(int32(min(max(2, -d.Exponent()), 10)))
}

type esquema struct{ id, nombre, tipo string }

var (
	esquemaIGV      = esquema{"1000", "IGV", "VAT"}
	esquemaIVAP     = esquema{"1016", "IVAP", "VAT"}
	esquemaExo      = esquema{"9997", "EXO", "VAT"}
	esquemaIna      = esquema{"9998", "INA", "FRE"}
	esquemaExp      = esquema{"9995", "EXP", "FRE"}
	esquemaGratuita = esquema{"9996", "GRA", "FRE"}
	esquemaISC      = esquema{"2000", "ISC", "EXC"}
	esquemaICBPER   = esquema{"7152", "ICBPER", "OTH"}
)

// esquemaDe: tributo del Catálogo 05 que corresponde a la afectación (las gratuitas van a 9996).
func esquemaDe(af domain.Afectacion) esquema {
	switch {
	case af.EsGratuita():
		return esquemaGratuita
	case af == domain.AfectacionIVAP:
		return esquemaIVAP
	case af == domain.AfectacionExonerado:
		return esquemaExo
	case af == domain.AfectacionInafecto:
		return esquemaIna
	case af == domain.AfectacionExportacion:
		return esquemaExp
	}
	return esquemaIGV
}

// tasaDe: Percent del IGV/IVAP de la línea (0 en exoneradas, inafectas, exportación y gratuitas no gravadas: regla 3101).
func tasaDe(af domain.Afectacion, tasaIGV decimal.Decimal) decimal.Decimal {
	switch {
	case af == domain.AfectacionGravado || af.GratuitaGravada():
		return tasaIGV
	case af == domain.AfectacionIVAP:
		return domain.TasaIVAP
	}
	return decimal.Zero
}

// tasaISC: la del ítem; en el sistema 02 (monto fijo) la efectiva sobre la base, que no puede ser 0 (regla 3104).
func tasaISC(l domain.Linea) decimal.Decimal {
	if l.ISC.Sistema == "02" {
		return l.MontoISC.Mul(decimal.NewFromInt(100)).DivRound(l.BaseISC, 5)
	}
	return l.ISC.Tasa
}

// codigoAnticipo: AllowanceCharge de deducción de anticipos según la base (Catálogo 53).
var codigoAnticipo = map[domain.Afectacion]string{domain.AfectacionGravado: "04", domain.AfectacionExonerado: "05", domain.AfectacionInafecto: "06"}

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

// raiz: nombres que cambian entre Invoice, CreditNote y DebitNote (APISUNAT elige la raíz por el tipo del fileName).
var raiz = map[domain.TipoComprobante]struct{ linea, cantidad, total string }{
	domain.TipoFactura:     {"cac:InvoiceLine", "cbc:InvoicedQuantity", "cac:LegalMonetaryTotal"},
	domain.TipoBoleta:      {"cac:InvoiceLine", "cbc:InvoicedQuantity", "cac:LegalMonetaryTotal"},
	domain.TipoNotaCredito: {"cac:CreditNoteLine", "cbc:CreditedQuantity", "cac:LegalMonetaryTotal"},
	domain.TipoNotaDebito:  {"cac:DebitNoteLine", "cbc:DebitedQuantity", "cac:RequestedMonetaryTotal"},
}

// cargo arma un cac:AllowanceCharge de documento sobre el total (62 retención, 51-53 percepción).
func cargo(esCargo bool, codigo string, porcentaje, m, base decimal.Decimal, moneda string) obj {
	return obj{
		{"cbc:ChargeIndicator", txt(fmt.Sprint(esCargo))},
		{"cbc:AllowanceChargeReasonCode", txt(codigo)},
		{"cbc:MultiplierFactorNumeric", txt(num(porcentaje.Shift(-2)))},
		{"cbc:Amount", monto(m, moneda)},
		{"cbc:BaseAmount", monto(base, moneda)},
	}
}

// BuildDocumentBody arma el documentBody UBL 2.1 (Invoice, CreditNote o DebitNote) para sendBill.
// Los totales del documento salen de t (nunca de sumar líneas: el descuento global se aplica sobre la base).
func BuildDocumentBody(c domain.Comprobante, t domain.Totales, e Emisor) ([]byte, error) {
	r, ok := raiz[c.Tipo]
	if !ok {
		return nil, fmt.Errorf("tipo %s no soportado por el mapper", c.Tipo)
	}
	nota := c.Tipo == domain.TipoNotaCredito || c.Tipo == domain.TipoNotaDebito
	if nota && c.Referencia == nil {
		return nil, errors.New("nota sin documento referenciado")
	}
	if len(t.Lineas) != len(c.Items) {
		return nil, errors.New("totales no corresponden a los ítems")
	}
	if t.Gravada.IsPositive() && !t.TasaIGV.IsPositive() {
		return nil, errors.New("totales sin tasa de IGV")
	}
	m := c.Moneda
	cero := decimal.Zero

	doc := obj{
		{"cbc:UBLVersionID", txt("2.1")},
		{"cbc:CustomizationID", txt("2.0")},
		{"cbc:ID", txt(fmt.Sprintf("%s-%08d", c.Serie, c.Correlativo))},
		{"cbc:IssueDate", txt(c.FechaEmision.Format("2006-01-02"))},
	}
	if !nota {
		doc = append(doc, kv{"cbc:InvoiceTypeCode", txt(string(c.Tipo), "listID", c.TipoOperacion())})
	}
	notas := []obj{txt(MontoEnLetras(t.Total, m), "languageLocaleID", "1000")}
	if c.TodoGratuito() { // regla 4025: solo si no hay ítems onerosos
		notas = append(notas, txt("TRANSFERENCIA GRATUITA DE UN BIEN Y/O SERVICIO PRESTADO GRATUITAMENTE", "languageLocaleID", "1002"))
	}
	if c.EsIVAP() {
		notas = append(notas, txt("Operación sujeta al IVAP", "languageLocaleID", "2007"))
	}
	if c.Detraccion != nil {
		notas = append(notas, txt("Operación sujeta a detracción", "languageLocaleID", "2006"))
	}
	if c.Percepcion != nil {
		notas = append(notas, txt("COMPROBANTE DE PERCEPCIÓN", "languageLocaleID", "2000"))
	}
	doc = append(doc, kv{"cbc:Note", notas}, kv{"cbc:DocumentCurrencyCode", txt(m)})
	if nota {
		ref := c.Referencia
		refID := fmt.Sprintf("%s-%08d", ref.Serie, ref.Correlativo)
		motivos := domain.MotivosNC
		if c.Tipo == domain.TipoNotaDebito {
			motivos = domain.MotivosND
		}
		desc := ref.MotivoDesc
		if desc == "" {
			desc = motivos[ref.MotivoCodigo]
		}
		doc = append(doc,
			kv{"cac:DiscrepancyResponse", obj{{"cbc:ReferenceID", txt(refID)}, {"cbc:ResponseCode", txt(ref.MotivoCodigo)}, {"cbc:Description", txt(desc)}}},
			kv{"cac:BillingReference", obj{{"cac:InvoiceDocumentReference", obj{{"cbc:ID", txt(refID)}, {"cbc:DocumentTypeCode", txt(string(ref.Tipo))}}}}},
		)
	}
	if len(c.Anticipos) > 0 {
		var refs []obj
		for i, a := range c.Anticipos {
			refs = append(refs, obj{
				{"cbc:ID", txt(fmt.Sprintf("%s-%08d", a.Serie, a.Correlativo))},
				{"cbc:DocumentTypeCode", txt(a.Tipo)},
				{"cbc:DocumentStatusCode", txt(fmt.Sprint(i + 1))},
				{"cac:IssuerParty", obj{{"cac:PartyIdentification", obj{{"cbc:ID", txt(e.RUC, "schemeID", "6")}}}}},
			})
		}
		doc = append(doc, kv{"cac:AdditionalDocumentReference", refs})
	}
	doc = append(doc,
		kv{"cac:AccountingSupplierParty", obj{{"cac:Party", obj{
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
		kv{"cac:AccountingCustomerParty", obj{{"cac:Party", obj{
			{"cac:PartyIdentification", obj{{"cbc:ID", txt(c.Cliente.NumDoc, "schemeID", c.Cliente.TipoDoc)}}},
			{"cac:PartyLegalEntity", partyLegalCliente(c.Cliente)},
		}}}},
	)

	var terminos []obj
	if d := c.Detraccion; d != nil {
		medio := d.MedioPago
		if medio == "" {
			medio = "001" // cat. 59: depósito en cuenta
		}
		doc = append(doc, kv{"cac:PaymentMeans", obj{
			{"cbc:ID", txt("Detraccion")},
			{"cbc:PaymentMeansCode", txt(medio)},
			{"cac:PayeeFinancialAccount", obj{{"cbc:ID", txt(d.CuentaBN)}}},
		}})
		terminos = append(terminos, obj{
			{"cbc:ID", txt("Detraccion")},
			{"cbc:PaymentMeansID", txt(d.Codigo)},
			{"cbc:PaymentPercent", txt(num(d.Porcentaje))},
			{"cbc:Amount", monto(t.Detraccion, "PEN")},
		})
	}
	if c.Percepcion != nil {
		terminos = append(terminos, obj{{"cbc:ID", txt("Percepcion")}, {"cbc:Amount", monto(t.TotalConPercepcion, "PEN")}})
	}
	if c.Tipo == domain.TipoFactura || c.EsNotaCredito13() { // la NC 13 informa el nuevo cronograma (regla 3257)
		if c.FormaPago == "Credito" {
			terminos = append(terminos, obj{{"cbc:ID", txt("FormaPago")}, {"cbc:PaymentMeansID", txt("Credito")}, {"cbc:Amount", monto(t.NetoPendiente, m)}})
			for i, q := range c.Cuotas {
				terminos = append(terminos, obj{
					{"cbc:ID", txt("FormaPago")},
					{"cbc:PaymentMeansID", txt(fmt.Sprintf("Cuota%03d", i+1))},
					{"cbc:Amount", monto(q.Monto, m)},
					{"cbc:PaymentDueDate", txt(q.Vencimiento.Format("2006-01-02"))},
				})
			}
		} else {
			terminos = append(terminos, obj{{"cbc:ID", txt("FormaPago")}, {"cbc:PaymentMeansID", txt("Contado")}})
		}
	}
	if len(terminos) > 0 {
		doc = append(doc, kv{"cac:PaymentTerms", terminos})
	}
	if len(c.Anticipos) > 0 {
		var pagos []obj
		for i, a := range c.Anticipos {
			pagado := a.Valor
			if a.Afectacion == domain.AfectacionGravado {
				pagado = pagado.Add(a.Valor.Mul(t.TasaIGV).Round(2))
			}
			pagos = append(pagos, obj{{"cbc:ID", txt(fmt.Sprint(i+1), "schemeID", a.Tipo)}, {"cbc:PaidAmount", monto(pagado, m)},
				{"cbc:InstructionID", txt(e.RUC, "schemeID", "6")}})
		}
		doc = append(doc, kv{"cac:PrepaidPayment", pagos})
	}

	// El descuento global afecta la base gravada o, en un comprobante IVAP, la del IVAP.
	dgGravada, dgIVAP := t.DescuentoGlobal, cero
	if t.BaseIVAP.IsPositive() {
		dgGravada, dgIVAP = cero, t.DescuentoGlobal
	}
	ant := domain.AnticipoPorBase(c.Anticipos)
	baseGravada := t.Gravada.Sub(dgGravada).Sub(ant[domain.AfectacionGravado])
	var cargos []obj
	if t.DescuentoGlobal.IsPositive() {
		cargos = append(cargos, descuento("02", t.DescuentoGlobal, t.Gravada.Add(t.BaseIVAP), m))
	}
	for _, b := range []struct {
		af   domain.Afectacion
		base decimal.Decimal
	}{{domain.AfectacionGravado, t.Gravada.Sub(dgGravada)}, {domain.AfectacionExonerado, t.Exonerada}, {domain.AfectacionInafecto, t.Inafecta}} {
		if v := ant[b.af]; v.IsPositive() {
			cargos = append(cargos, descuento(codigoAnticipo[b.af], v, b.base, m))
		}
	}
	if c.Retencion != nil {
		cargos = append(cargos, cargo(false, "62", c.Retencion.Porcentaje, t.Retencion, t.Total, m))
	}
	if p := c.Percepcion; p != nil {
		cargos = append(cargos, cargo(true, p.Codigo, p.Porcentaje, t.Percepcion, t.Total, "PEN"))
	}
	if len(cargos) > 0 {
		doc = append(doc, kv{"cac:AllowanceCharge", cargos})
	}

	var subtotales []obj
	for _, s := range []struct {
		e             esquema
		base, tributo decimal.Decimal
		tasa          decimal.Decimal
		mostrar       bool
	}{
		// La NC 13 informa 1000 en cero (el XSD exige al menos un subtotal).
		// Regla 3277: la base 1000 suma los valores de venta de las líneas (sin el ISC, aunque el IGV se calcule con él).
		{esquemaIGV, baseGravada, t.IGV, t.TasaIGV, t.Gravada.IsPositive() || c.EsNotaCredito13()},
		{esquemaExo, t.Exonerada.Sub(ant[domain.AfectacionExonerado]), cero, cero, t.Exonerada.IsPositive()},
		{esquemaIna, t.Inafecta.Sub(ant[domain.AfectacionInafecto]), cero, cero, t.Inafecta.IsPositive()},
		{esquemaIVAP, t.BaseIVAP.Sub(dgIVAP), t.IVAP, domain.TasaIVAP, t.BaseIVAP.IsPositive()},
		{esquemaExp, t.Exportacion, cero, cero, t.Exportacion.IsPositive()},
		// IGV referencial de las gratuitas: se informa aquí pero no suma al TaxAmount del documento (regla 3000).
		{esquemaGratuita, t.Gratuita, t.IGVGratuita, cero, t.Gratuita.IsPositive()},
	} {
		if !s.mostrar {
			continue
		}
		// La baja de boletas (RC que arma APISUNAT) toma la tasa de cada subtotal: sin Percent SUNAT da 2992.
		subtotales = append(subtotales, obj{
			{"cbc:TaxableAmount", monto(s.base, m)},
			{"cbc:TaxAmount", monto(s.tributo, m)},
			{"cac:TaxCategory", append(obj{{"cbc:Percent", txt(s.tasa.Shift(2).StringFixed(2))}}, taxScheme(s.e)...)},
		})
	}
	if t.ISC.IsPositive() {
		subtotales = append(subtotales, obj{
			{"cbc:TaxableAmount", monto(t.BaseISC, m)},
			{"cbc:TaxAmount", monto(t.ISC, m)},
			{"cac:TaxCategory", taxScheme(esquemaISC)},
		})
	}
	if t.ICBPER.IsPositive() {
		subtotales = append(subtotales, obj{{"cbc:TaxAmount", monto(t.ICBPER, m)}, {"cac:TaxCategory", taxScheme(esquemaICBPER)}})
	}
	totalMonetario := obj{
		// Regla 3278: suma de líneas menos el descuento global; lo anticipado no se resta aquí.
		{"cbc:LineExtensionAmount", monto(t.Gravada.Sub(dgGravada).Add(t.BaseIVAP).Sub(dgIVAP).Add(t.Exonerada).
			Add(t.Inafecta).Add(t.Exportacion), m)},
		// Regla 3280: PayableAmount = TaxInclusiveAmount - PrepaidAmount; el precio de venta incluye lo anticipado.
		{"cbc:TaxInclusiveAmount", monto(t.Total.Add(t.Anticipos), m)},
	}
	if t.Anticipos.IsPositive() {
		totalMonetario = append(totalMonetario, kv{"cbc:PrepaidAmount", monto(t.Anticipos, m)})
	}
	totalMonetario = append(totalMonetario, kv{"cbc:PayableAmount", monto(t.Total, m)})
	doc = append(doc,
		kv{"cac:TaxTotal", obj{{"cbc:TaxAmount", monto(t.IGV.Add(t.IVAP).Add(t.ISC).Add(t.ICBPER), m)}, {"cac:TaxSubtotal", subtotales}}},
		kv{r.total, totalMonetario},
	)

	var lineas []obj
	for i, l := range t.Lineas {
		unidad := l.Unidad
		if unidad == "" {
			unidad = "NIU"
		}
		gratuita := l.Afectacion.EsGratuita()
		precio, tipoPrecio, valorUnitario := l.PrecioUnitario, "01", l.ValorUnitario
		if gratuita { // valor referencial (02); el precio cobrado es 0 (regla 2425)
			tipoPrecio, valorUnitario = "02", cero
		}
		linea := obj{
			{"cbc:ID", txt(fmt.Sprint(i + 1))},
			{r.cantidad, txt(l.Cantidad.String(), "unitCode", unidad)},
			{"cbc:LineExtensionAmount", monto(l.ValorVenta, m)},
			{"cac:PricingReference", obj{{"cac:AlternativeConditionPrice", obj{
				{"cbc:PriceAmount", txt(num(precio), "currencyID", m)},
				{"cbc:PriceTypeCode", txt(tipoPrecio)},
			}}}},
		}
		if l.Descuento.IsPositive() {
			bruto := l.Cantidad.Mul(l.ValorUnitario).Round(2)
			linea = append(linea, kv{"cac:AllowanceCharge", []obj{descuento("00", l.Descuento, bruto, m)}})
		}
		var subs []obj
		if isc := l.MontoISC; isc.IsPositive() {
			subs = append(subs, obj{
				{"cbc:TaxableAmount", monto(l.BaseISC, m)},
				{"cbc:TaxAmount", monto(isc, m)},
				{"cac:TaxCategory", append(obj{
					{"cbc:Percent", txt(num(tasaISC(l)))},
					{"cbc:TierRange", txt(l.ISC.Sistema)},
				}, taxScheme(esquemaISC)...)},
			})
		}
		subs = append(subs, obj{
			{"cbc:TaxableAmount", monto(l.ValorVenta.Add(l.MontoISC), m)},
			{"cbc:TaxAmount", monto(l.IGV, m)},
			{"cac:TaxCategory", append(obj{
				{"cbc:Percent", txt(tasaDe(l.Afectacion, t.TasaIGV).Shift(2).StringFixed(2))},
				{"cbc:TaxExemptionReasonCode", txt(string(l.Afectacion))},
			}, taxScheme(esquemaDe(l.Afectacion))...)},
		})
		if l.MontoICBPER.IsPositive() {
			subs = append(subs, obj{
				{"cbc:TaxAmount", monto(l.MontoICBPER, m)},
				{"cbc:BaseUnitMeasure", txt(l.Cantidad.String(), "unitCode", "NIU")},
				{"cac:TaxCategory", append(obj{{"cbc:PerUnitAmount", monto(domain.TasaICBPER, m)}}, taxScheme(esquemaICBPER)...)},
			})
		}
		item := obj{{"cbc:Description", txt(l.Descripcion)}}
		if l.CodigoSUNAT != "" {
			item = append(item, kv{"cac:CommodityClassification", obj{{"cbc:ItemClassificationCode", txt(l.CodigoSUNAT)}}})
		}
		linea = append(linea,
			kv{"cac:TaxTotal", obj{{"cbc:TaxAmount", monto(l.IGV.Add(l.MontoISC).Add(l.MontoICBPER), m)}, {"cac:TaxSubtotal", subs}}},
			kv{"cac:Item", item},
			kv{"cac:Price", obj{{"cbc:PriceAmount", txt(num(valorUnitario), "currencyID", m)}}},
		)
		lineas = append(lineas, linea)
	}
	doc = append(doc, kv{r.linea, lineas})
	return json.Marshal(doc)
}

func partyLegalCliente(cl domain.Cliente) obj {
	legal := obj{{"cbc:RegistrationName", txt(cl.Nombre)}}
	if dir := strings.TrimSpace(cl.Direccion); dir != "" {
		legal = append(legal, kv{"cac:RegistrationAddress", obj{
			{"cac:AddressLine", obj{{"cbc:Line", txt(dir)}}},
		}})
	}
	return legal
}

// MontoEnLetras escribe el monto para la leyenda 1000: "DOSCIENTOS NOVENTA Y CINCO CON 00/100 SOLES".
func MontoEnLetras(m decimal.Decimal, moneda string) string {
	return domain.MontoEnLetras(m, moneda)
}
