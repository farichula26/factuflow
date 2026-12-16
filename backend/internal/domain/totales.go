package domain

import (
	"strings"

	"github.com/shopspring/decimal"
)

var umbralPEN = decimal.NewFromInt(700)

type Linea struct {
	Item
	ValorVenta, IGV, PrecioUnitario, Total decimal.Decimal // IGV: también el IVAP (17) y el IGV referencial de gratuitas
	MontoISC, BaseISC, MontoICBPER         decimal.Decimal
}

type Totales struct {
	Lineas                                                    []Linea
	Gravada, Exonerada, Inafecta, DescuentoGlobal, IGV, Total decimal.Decimal
	Gratuita, IGVGratuita                                     decimal.Decimal // referenciales: no suman al total
	Exportacion, BaseIVAP, IVAP, ICBPER, ISC, BaseISC         decimal.Decimal
	Anticipos                                                 decimal.Decimal // total anticipado (con impuestos)
	Detraccion                                                decimal.Decimal // en PEN, entero
	Retencion, Percepcion                                     decimal.Decimal
	TotalConPercepcion, NetoPendiente                         decimal.Decimal
	TasaIGV                                                   decimal.Decimal // tasa usada en Calcular (p. ej. 0.18)
}

func pct(p decimal.Decimal) decimal.Decimal { return p.Div(decimal.NewFromInt(100)) }

// iscLinea calcula base y monto del ISC según su sistema (Catálogo 08).
func iscLinea(it Item, vv decimal.Decimal) (base, monto decimal.Decimal) {
	switch i := it.ISC; i.Sistema {
	case "02":
		return vv, it.Cantidad.Mul(i.MontoFijo).Round(2)
	case "03":
		base = it.Cantidad.Mul(i.PrecioPublico).Mul(FactorISCPrecioPublico).Round(2)
		return base, base.Mul(pct(i.Tasa)).Round(2)
	default:
		return vv, vv.Mul(pct(i.Tasa)).Round(2)
	}
}

// AnticipoPorBase suma los valores de anticipo deducidos de cada base (10, 20, 30).
func AnticipoPorBase(as []Anticipo) map[Afectacion]decimal.Decimal {
	m := map[Afectacion]decimal.Decimal{}
	for _, a := range as {
		m[a.Afectacion] = m[a.Afectacion].Add(a.Valor)
	}
	return m
}

// Calcular computa líneas y totales. Redondeo: Round(2) (mitad hacia afuera), detracción Round(0).
func Calcular(c Comprobante, tasaIGV decimal.Decimal) (Totales, error) {
	t := Totales{TasaIGV: tasaIGV}
	uno := decimal.NewFromInt(1)
	for _, it := range c.Items {
		l := Linea{Item: it}
		l.ValorVenta = it.Cantidad.Mul(it.ValorUnitario).Sub(it.Descuento).Round(2)
		if it.ISC != nil {
			l.BaseISC, l.MontoISC = iscLinea(it, l.ValorVenta)
			t.ISC, t.BaseISC = t.ISC.Add(l.MontoISC), t.BaseISC.Add(l.BaseISC)
		}
		switch af := it.Afectacion; {
		case af == AfectacionGravado:
			l.IGV = l.ValorVenta.Add(l.MontoISC).Mul(tasaIGV).Round(2) // el ISC integra la base del IGV
			t.Gravada = t.Gravada.Add(l.ValorVenta)
			t.IGV = t.IGV.Add(l.IGV)
		case af == AfectacionIVAP:
			l.IGV = l.ValorVenta.Mul(TasaIVAP).Round(2)
			t.BaseIVAP = t.BaseIVAP.Add(l.ValorVenta)
			t.IVAP = t.IVAP.Add(l.IGV)
		case af == AfectacionExonerado:
			t.Exonerada = t.Exonerada.Add(l.ValorVenta)
		case af == AfectacionInafecto:
			t.Inafecta = t.Inafecta.Add(l.ValorVenta)
		case af == AfectacionExportacion:
			t.Exportacion = t.Exportacion.Add(l.ValorVenta)
		case af.EsGratuita():
			if af.GratuitaGravada() {
				l.IGV = l.ValorVenta.Mul(tasaIGV).Round(2)
			}
			t.Gratuita = t.Gratuita.Add(l.ValorVenta)
			t.IGVGratuita = t.IGVGratuita.Add(l.IGV)
		}
		if it.ICBPER {
			l.MontoICBPER = it.Cantidad.Mul(TasaICBPER).Round(2)
			t.ICBPER = t.ICBPER.Add(l.MontoICBPER)
		}
		if it.Afectacion.EsGratuita() {
			l.PrecioUnitario = it.ValorUnitario // valor referencial unitario (PriceTypeCode 02); no se cobra
		} else {
			l.Total = l.ValorVenta.Add(l.MontoISC).Add(l.IGV).Add(l.MontoICBPER)
			// SUNAT 3270: el precio unitario (con tributos, sin ICBPER) sale del valor de venta ya descontado, con
			// hasta 10 decimales UBL sin ceros finales sobrantes.
			conTributos := l.ValorVenta.Add(l.MontoISC).Add(l.IGV)
			pu := strings.TrimRight(strings.TrimRight(conTributos.DivRound(it.Cantidad, 10).StringFixed(10), "0"), ".")
			l.PrecioUnitario = decimal.RequireFromString(pu)
		}
		t.Lineas = append(t.Lineas, l)
	}

	// El descuento global afecta la base gravada (o la del IVAP, que no se mezcla con gravados).
	t.DescuentoGlobal = c.DescuentoGlobal
	baseDesc := t.Gravada.Add(t.BaseIVAP)
	if t.DescuentoGlobal.IsNegative() {
		return t, errVal("el descuento global no puede ser negativo")
	}
	if t.DescuentoGlobal.IsPositive() {
		if !baseDesc.IsPositive() {
			return t, errVal("el descuento global requiere operaciones gravadas")
		}
		if t.DescuentoGlobal.GreaterThan(baseDesc) {
			return t, errVal("el descuento global %s excede la base gravada %s",
				t.DescuentoGlobal.StringFixed(2), baseDesc.StringFixed(2))
		}
	}
	ant := AnticipoPorBase(c.Anticipos)
	dgGravada := t.DescuentoGlobal
	if t.BaseIVAP.IsPositive() {
		dgGravada = decimal.Zero
	}
	for _, b := range []struct {
		af   Afectacion
		nomb string
		v    decimal.Decimal
	}{
		{AfectacionGravado, "gravada", t.Gravada.Sub(dgGravada)},
		{AfectacionExonerado, "exonerada", t.Exonerada},
		{AfectacionInafecto, "inafecta", t.Inafecta},
	} {
		if ant[b.af].GreaterThan(b.v) {
			return t, errVal("los anticipos de base %s (%s) exceden esa base del comprobante (%s)",
				b.nomb, ant[b.af].StringFixed(2), b.v.StringFixed(2))
		}
	}
	antG := ant[AfectacionGravado]
	if t.DescuentoGlobal.IsPositive() || antG.IsPositive() {
		if t.BaseIVAP.IsPositive() {
			t.IVAP = t.BaseIVAP.Sub(t.DescuentoGlobal).Mul(TasaIVAP).Round(2)
		} else {
			t.IGV = t.Gravada.Add(t.ISC).Sub(t.DescuentoGlobal).Sub(antG).Mul(tasaIGV).Round(2)
		}
	}
	for _, a := range c.Anticipos {
		t.Anticipos = t.Anticipos.Add(a.Valor)
		if a.Afectacion == AfectacionGravado {
			t.Anticipos = t.Anticipos.Add(a.Valor.Mul(tasaIGV).Round(2))
		}
	}
	t.Total = t.Gravada.Add(t.BaseIVAP).Sub(t.DescuentoGlobal).Sub(antG).
		Add(t.Exonerada).Sub(ant[AfectacionExonerado]).Add(t.Inafecta).Sub(ant[AfectacionInafecto]).Add(t.Exportacion).
		Add(t.ISC).Add(t.IGV).Add(t.IVAP).Add(t.ICBPER)

	tc := uno
	if c.Moneda == "USD" {
		tc = c.TipoCambio
	}
	totalPEN := t.Total.Mul(tc).Round(2)

	t.TotalConPercepcion = t.Total
	t.NetoPendiente = t.Total
	if c.EsNotaCredito13() { // importe 0: lo que informa es el nuevo saldo, repartido en las cuotas
		t.NetoPendiente = decimal.Zero
		for _, q := range c.Cuotas {
			t.NetoPendiente = t.NetoPendiente.Add(q.Monto)
		}
	}
	if c.Detraccion != nil {
		if !totalPEN.GreaterThan(umbralPEN) {
			return t, errVal("detracción solo procede en operaciones > S/ 700")
		}
		t.Detraccion = totalPEN.Mul(pct(c.Detraccion.Porcentaje)).Round(0)
		detMoneda := t.Detraccion
		if c.Moneda == "USD" {
			detMoneda = t.Detraccion.Div(tc).Round(2)
		}
		t.NetoPendiente = t.NetoPendiente.Sub(detMoneda)
	}
	if c.Retencion != nil {
		if !totalPEN.GreaterThan(umbralPEN) {
			return t, errVal("retención solo procede en operaciones > S/ 700")
		}
		t.Retencion = t.Total.Mul(pct(c.Retencion.Porcentaje)).Round(2)
		t.NetoPendiente = t.NetoPendiente.Sub(t.Retencion)
	}
	if c.Percepcion != nil {
		t.Percepcion = t.Total.Mul(pct(c.Percepcion.Porcentaje)).Round(2)
		t.TotalConPercepcion = t.Total.Add(t.Percepcion)
		t.NetoPendiente = t.NetoPendiente.Add(t.Percepcion)
	}
	return t, nil
}

// masDecimales indica si d tiene más de n decimales significativos (los ceros finales no cuentan).
func masDecimales(d decimal.Decimal, n int32) bool { return !d.Equal(d.Round(n)) }

// Validar = ValidarEstructura + Calcular + reglas que dependen de montos.
func (c Comprobante) Validar(tasaIGV decimal.Decimal) (Totales, error) {
	if err := c.ValidarEstructura(); err != nil {
		return Totales{}, err
	}
	if (c.Tipo == TipoNotaCredito || c.Tipo == TipoNotaDebito) &&
		c.Referencia.Tipo == TipoFactura && c.Cliente.TipoDoc != "6" && !c.EsExportacion() {
		return Totales{}, errVal("la nota sobre factura requiere cliente con RUC")
	}
	switch {
	case masDecimales(c.DescuentoGlobal, 2):
		return Totales{}, errVal("descuento global admite hasta 2 decimales")
	case masDecimales(c.TipoCambio, 6):
		return Totales{}, errVal("tipo de cambio admite hasta 6 decimales")
	}
	for i, it := range c.Items {
		bruto := it.Cantidad.Mul(it.ValorUnitario)
		switch {
		case masDecimales(it.Cantidad, 3):
			return Totales{}, errVal("ítem %d: cantidad admite hasta 3 decimales", i+1)
		case masDecimales(it.ValorUnitario, 6):
			return Totales{}, errVal("ítem %d: valor unitario admite hasta 6 decimales", i+1)
		case masDecimales(it.Descuento, 2):
			return Totales{}, errVal("ítem %d: descuento admite hasta 2 decimales", i+1)
		case it.ValorUnitario.IsNegative():
			return Totales{}, errVal("ítem %d: valor unitario negativo", i+1)
		case it.Descuento.IsNegative():
			return Totales{}, errVal("ítem %d: descuento negativo", i+1)
		case it.Descuento.GreaterThan(bruto):
			return Totales{}, errVal("ítem %d: descuento excede el valor del ítem", i+1)
		case c.EsNotaCredito13() && !it.ValorUnitario.IsZero():
			return Totales{}, errVal("ítem %d: la nota de crédito 13 va con valor unitario 0 (regla SUNAT 3315)", i+1)
		case !c.EsNotaCredito13() && !bruto.Sub(it.Descuento).Round(2).IsPositive():
			return Totales{}, errVal("ítem %d: valor de venta debe ser mayor a 0", i+1)
		case it.Descuento.IsPositive() && bruto.IsPositive() && it.Descuento.DivRound(bruto, 5).IsZero():
			return Totales{}, errVal("ítem %d: descuento demasiado pequeño para el factor UBL", i+1)
		}
	}
	for _, q := range c.Cuotas {
		if !q.Monto.IsPositive() {
			return Totales{}, errVal("cuota %d: monto debe ser mayor a 0", q.Numero)
		}
		if masDecimales(q.Monto, 2) {
			return Totales{}, errVal("cuota %d: monto admite hasta 2 decimales", q.Numero)
		}
	}
	t, err := Calcular(c, tasaIGV)
	if err != nil {
		return t, err
	}
	if c.DescuentoGlobal.IsPositive() && t.Gravada.IsPositive() && c.DescuentoGlobal.DivRound(t.Gravada, 5).IsZero() {
		return t, errVal("descuento global demasiado pequeño para el factor UBL")
	}
	// Total 0 solo en la NC 13 (regla SUNAT 3315) y en la transferencia gratuita (leyenda 1002).
	if !t.Total.IsPositive() && !c.EsNotaCredito13() && !c.TodoGratuito() {
		return t, errVal("el total debe ser mayor a 0")
	}
	if c.FormaPago == "Credito" && !t.NetoPendiente.IsPositive() {
		return t, errVal("pago a crédito requiere neto pendiente mayor a 0")
	}
	if c.Tipo == TipoBoleta && c.Cliente.TipoDoc == "0" {
		tc := decimal.NewFromInt(1)
		if c.Moneda == "USD" {
			tc = c.TipoCambio
		}
		if t.Total.Mul(tc).Round(2).GreaterThanOrEqual(umbralPEN) {
			return t, errVal("la boleta de S/ 700 o más requiere cliente identificado")
		}
	}
	if c.FormaPago == "Credito" {
		var suma decimal.Decimal
		for _, q := range c.Cuotas {
			if !q.Vencimiento.After(c.FechaEmision) {
				return t, errVal("la cuota %d vence en o antes de la fecha de emisión", q.Numero)
			}
			suma = suma.Add(q.Monto)
		}
		if !suma.Equal(t.NetoPendiente) {
			return t, errVal("las cuotas suman %s y el neto pendiente es %s",
				suma.StringFixed(2), t.NetoPendiente.StringFixed(2))
		}
	}
	return t, nil
}
