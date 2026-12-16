package domain

import (
	"strings"

	"github.com/shopspring/decimal"
)

var umbralPEN = decimal.NewFromInt(700)

type Linea struct {
	Item
	ValorVenta, IGV, PrecioUnitario, Total decimal.Decimal
}

type Totales struct {
	Lineas                                                    []Linea
	Gravada, Exonerada, Inafecta, DescuentoGlobal, IGV, Total decimal.Decimal
	Detraccion                                                decimal.Decimal // en PEN, entero
	Retencion, Percepcion                                     decimal.Decimal
	TotalConPercepcion, NetoPendiente                         decimal.Decimal
	TasaIGV                                                   decimal.Decimal // tasa usada en Calcular (p. ej. 0.18)
}

func pct(p decimal.Decimal) decimal.Decimal { return p.Div(decimal.NewFromInt(100)) }

// Calcular computa líneas y totales. Redondeo: Round(2) (mitad hacia afuera), detracción Round(0).
func Calcular(c Comprobante, tasaIGV decimal.Decimal) (Totales, error) {
	t := Totales{TasaIGV: tasaIGV}
	uno := decimal.NewFromInt(1)
	for _, it := range c.Items {
		l := Linea{Item: it}
		l.ValorVenta = it.Cantidad.Mul(it.ValorUnitario).Sub(it.Descuento).Round(2)
		switch it.Afectacion {
		case AfectacionGravado:
			l.IGV = l.ValorVenta.Mul(tasaIGV).Round(2)
			t.Gravada = t.Gravada.Add(l.ValorVenta)
			t.IGV = t.IGV.Add(l.IGV)
		case AfectacionExonerado:
			t.Exonerada = t.Exonerada.Add(l.ValorVenta)
		case AfectacionInafecto:
			t.Inafecta = t.Inafecta.Add(l.ValorVenta)
		}
		l.Total = l.ValorVenta.Add(l.IGV)
		// SUNAT 3270: el precio unitario (con tributos) sale del valor de venta ya descontado, con hasta 10 decimales UBL sin ceros finales sobrantes.
		pu := strings.TrimRight(strings.TrimRight(l.Total.DivRound(it.Cantidad, 10).StringFixed(10), "0"), ".")
		l.PrecioUnitario = decimal.RequireFromString(pu)
		t.Lineas = append(t.Lineas, l)
	}

	t.DescuentoGlobal = c.DescuentoGlobal
	if t.DescuentoGlobal.IsNegative() {
		return t, errVal("el descuento global no puede ser negativo")
	}
	if t.DescuentoGlobal.IsPositive() {
		if !t.Gravada.IsPositive() {
			return t, errVal("el descuento global requiere operaciones gravadas")
		}
		if t.DescuentoGlobal.GreaterThan(t.Gravada) {
			return t, errVal("el descuento global %s excede la base gravada %s",
				t.DescuentoGlobal.StringFixed(2), t.Gravada.StringFixed(2))
		}
	}
	if t.DescuentoGlobal.IsPositive() {
		t.IGV = t.Gravada.Sub(t.DescuentoGlobal).Mul(tasaIGV).Round(2)
	}
	t.Total = t.Gravada.Sub(t.DescuentoGlobal).Add(t.Exonerada).Add(t.Inafecta).Add(t.IGV)

	tc := uno
	if c.Moneda == "USD" {
		tc = c.TipoCambio
	}
	totalPEN := t.Total.Mul(tc).Round(2)

	t.TotalConPercepcion = t.Total
	t.NetoPendiente = t.Total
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
		c.Referencia.Tipo == TipoFactura && c.Cliente.TipoDoc != "6" {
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
		case !bruto.Sub(it.Descuento).Round(2).IsPositive():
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
	if !t.Total.IsPositive() {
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
