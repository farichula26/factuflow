package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

var tasa = d("0.18")

func it(cant, vu string, af Afectacion) Item {
	return Item{Descripcion: "x", Unidad: "NIU", Cantidad: d(cant), ValorUnitario: d(vu), Afectacion: af}
}

func base(items ...Item) Comprobante {
	c := facturaValida()
	c.Items = items
	return c
}

func TestCalcular(t *testing.T) {
	g := AfectacionGravado
	tests := []struct {
		name string
		c    Comprobante
		want map[string]string
	}{
		{"gravado_simple", base(it("2", "100.00", g), it("1", "50.00", g)),
			map[string]string{"Gravada": "250", "IGV": "45", "Total": "295", "L0PU": "118"}},
		{"mixto", base(it("1", "100", g), it("1", "100", AfectacionExonerado), it("1", "50", AfectacionInafecto)),
			map[string]string{"Gravada": "100", "Exonerada": "100", "Inafecta": "50", "IGV": "18", "Total": "268"}},
		{"descuento_item", func() Comprobante {
			i := it("1", "100", g)
			i.Descuento = d("10")
			return base(i)
		}(), map[string]string{"L0VV": "90", "L0PU": "106.2", "IGV": "16.2", "Total": "106.2"}},
		{"descuento_global", func() Comprobante {
			c := base(it("1", "100", g))
			c.DescuentoGlobal = d("10")
			return c
		}(), map[string]string{"IGV": "16.2", "Total": "106.2"}},
		{"redondeo", base(it("3", "33.333333", g)),
			map[string]string{"L0VV": "100", "IGV": "18", "Total": "118"}},
		{"precio_unitario_fraccional_10dec", base(it("3", "10", g)),
			map[string]string{"L0VV": "30", "IGV": "5.4", "Total": "35.4", "L0PU": "11.8"}},
		{"precio_unitario_precision_ubl", base(it("3", "11.111111", g)),
			map[string]string{"L0VV": "33.33", "IGV": "6", "Total": "39.33", "L0PU": "13.11"}},
		{"suma_igv_lineas_sin_descuadre", base(it("1", "10.02", g), it("1", "10.02", g)),
			// Cada línea tiene 10.02 * 0.18 = 1.8036 → 1.80; suma de líneas = 3.60 (vs 20.04 * 0.18 = 3.61)
			map[string]string{"Gravada": "20.04", "IGV": "3.60", "Total": "23.64"}},
		{"detraccion", func() Comprobante {
			c := base(it("1", "1000", g))
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: d("12")}
			return c
		}(), map[string]string{"Total": "1180", "Detraccion": "142", "NetoPendiente": "1038"}},
		{"detraccion_usd", func() Comprobante {
			c := base(it("1", "1000", g))
			c.Moneda, c.TipoCambio = "USD", d("3.750000")
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: d("12")}
			return c
		}(), map[string]string{"Total": "1180", "Detraccion": "531", "NetoPendiente": "1038.4"}},
		{"retencion", func() Comprobante {
			c := base(it("1", "1000", g))
			c.Retencion = &Retencion{Porcentaje: d("3")}
			return c
		}(), map[string]string{"Retencion": "35.4", "NetoPendiente": "1144.6"}},
		{"percepcion", func() Comprobante {
			c := base(it("1", "1000", g))
			c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: d("2")}
			return c
		}(), map[string]string{"Percepcion": "23.6", "TotalConPercepcion": "1203.6", "NetoPendiente": "1203.6"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tot, err := Calcular(tc.c, tasa)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]decimal.Decimal{
				"Gravada": tot.Gravada, "Exonerada": tot.Exonerada, "Inafecta": tot.Inafecta, "IGV": tot.IGV,
				"Total": tot.Total, "Detraccion": tot.Detraccion, "Retencion": tot.Retencion,
				"Percepcion": tot.Percepcion, "TotalConPercepcion": tot.TotalConPercepcion,
				"NetoPendiente": tot.NetoPendiente,
				"L0PU":          tot.Lineas[0].PrecioUnitario, "L0VV": tot.Lineas[0].ValorVenta,
			}
			for k, w := range tc.want {
				if !got[k].Equal(d(w)) {
					t.Errorf("%s: got %s want %s", k, got[k], w)
				}
			}
		})
	}
}

func TestValidar(t *testing.T) {
	g := AfectacionGravado
	fecha := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	det := &Detraccion{Codigo: "037", Porcentaje: d("12"), CuentaBN: "00-000-000000"}
	cuotas := func(a, b string, da, db int) []Cuota {
		return []Cuota{{1, d(a), fecha.AddDate(0, 0, da)}, {2, d(b), fecha.AddDate(0, 0, db)}}
	}
	cred := func(c *Comprobante, cs []Cuota) {
		c.Items = []Item{it("1", "1000", g)}
		c.Detraccion, c.FormaPago, c.Cuotas = det, "Credito", cs
	}
	tests := []struct {
		name    string
		mut     func(*Comprobante)
		wantErr string // "" = sin error
		wantMsg string
	}{
		{"detraccion_bajo_umbral", func(c *Comprobante) { c.Items = []Item{it("1", "500", g)}; c.Detraccion = det }, "x", ""},
		{"credito_cuotas_no_suman", func(c *Comprobante) { cred(c, cuotas("600", "580", 30, 60)) }, "x", "1038.00"},
		{"credito_ok", func(c *Comprobante) { cred(c, cuotas("500", "538", 30, 60)) }, "", ""},
		{"credito_vencimiento_pasado", func(c *Comprobante) { cred(c, cuotas("500", "538", -1, 60)) }, "x", ""},
		{"boleta_700_sin_doc", func(c *Comprobante) {
			c.Tipo, c.Serie, c.Items = TipoBoleta, "B001", []Item{it("1", "700", g)}
			c.Cliente = Cliente{TipoDoc: "0"}
		}, "x", ""},
		{"descuento_global_sin_gravada", func(c *Comprobante) {
			c.Items = []Item{it("1", "100", AfectacionExonerado)}
			c.DescuentoGlobal = d("10")
		}, "x", ""},
		{"valor_unitario_negativo", func(c *Comprobante) { c.Items = []Item{it("1", "-5", g)} }, "x", "valor unitario"},
		{"descuento_negativo", func(c *Comprobante) {
			i := it("1", "100", g)
			i.Descuento = d("-5")
			c.Items = []Item{i}
		}, "x", "descuento negativo"},
		{"descuento_excede_item", func(c *Comprobante) {
			i := it("1", "100", g)
			i.Descuento = d("101")
			c.Items = []Item{i}
		}, "x", "excede"},
		{"valor_venta_cero", func(c *Comprobante) {
			i := it("1", "100", g)
			i.Descuento = d("100")
			c.Items = []Item{i}
		}, "x", "valor de venta"},
		{"cuota_monto_negativo", func(c *Comprobante) { cred(c, cuotas("1100", "-62", 30, 60)) }, "x", "monto"},
		{"descuento_item_3_decimales", func(c *Comprobante) {
			i := it("1", "100", g)
			i.Descuento = d("1.005")
			c.Items = []Item{i}
		}, "x", "ítem 1: descuento admite hasta 2 decimales"},
		{"descuento_global_3_decimales", func(c *Comprobante) { c.DescuentoGlobal = d("10.005") }, "x", "descuento global admite hasta 2 decimales"},
		{"cuota_3_decimales", func(c *Comprobante) { cred(c, cuotas("500.005", "537.995", 30, 60)) }, "x", "cuota 1: monto admite hasta 2 decimales"},
		{"cantidad_4_decimales", func(c *Comprobante) { c.Items = []Item{it("1.0005", "100", g)} }, "x", "ítem 1: cantidad admite hasta 3 decimales"},
		{"valor_unitario_7_decimales", func(c *Comprobante) { c.Items = []Item{it("1", "100.0000005", g)} }, "x", "ítem 1: valor unitario admite hasta 6 decimales"},
		{"tipo_cambio_7_decimales", func(c *Comprobante) { c.Moneda, c.TipoCambio = "USD", d("3.7500005") }, "x", "tipo de cambio admite hasta 6 decimales"},
		{"escala_maxima_y_ceros_finales_ok", func(c *Comprobante) {
			i := it("1.500000", "100.123456000", g)
			i.Descuento = d("1.10000")
			c.Items = []Item{i}
			c.Moneda, c.TipoCambio = "USD", d("3.123456000")
		}, "", ""},
		{"nota_factura_sin_ruc", func(c *Comprobante) {
			c.Tipo, c.Cliente = TipoNotaCredito, Cliente{TipoDoc: "1", NumDoc: "12345678"}
			c.Referencia = &Referencia{Tipo: TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01"}
		}, "x", ""},
		{"descuento_item_factor_ubl_cero", func(c *Comprobante) {
			i := it("1", "1000000", g)
			i.Descuento = d("0.01")
			c.Items = []Item{i}
		}, "x", "factor UBL"},
		{"descuento_global_factor_ubl_cero", func(c *Comprobante) {
			c.Items = []Item{it("1", "1000000", g)}
			c.DescuentoGlobal = d("0.01")
		}, "x", "factor UBL"},
		{"cantidad_fraccional_precio_unitario_10dec", func(c *Comprobante) {
			c.Items = []Item{it("1.5", "50", g)}
		}, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := facturaValida()
			c.FechaEmision = fecha
			tc.mut(&c)
			_, err := c.Validar(tasa)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("no esperaba error: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrValidacion) {
				t.Fatalf("esperaba ErrValidacion, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("mensaje %q no contiene %q", err, tc.wantMsg)
			}
		})
	}
}
