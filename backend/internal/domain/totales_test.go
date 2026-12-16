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
		{"gratuita_total", base(it("1", "100", "11"), it("2", "50", "21")),
			map[string]string{"Gratuita": "200", "IGVGratuita": "18", "Total": "0", "L0PU": "100", "L0Total": "0", "L0IGV": "18", "L1IGV": "0"}},
		{"bonificacion", base(it("2", "100", g), it("1", "50", "15")),
			map[string]string{"Gravada": "200", "IGV": "36", "Total": "236", "Gratuita": "50", "IGVGratuita": "9"}},
		{"icbper", func() Comprobante {
			bolsa := it("3", "0.10", g)
			bolsa.ICBPER = true
			return base(it("1", "100", g), bolsa)
		}(), map[string]string{"Gravada": "100.30", "IGV": "18.05", "ICBPER": "1.50", "Total": "119.85", "L1PU": "0.1166666667", "L1Total": "1.85"}},
		{"exportacion", base(it("2", "500", AfectacionExportacion)),
			map[string]string{"Exportacion": "1000", "IGV": "0", "Total": "1000", "L0PU": "500"}},
		{"ivap", base(it("10", "100", AfectacionIVAP)),
			map[string]string{"BaseIVAP": "1000", "IVAP": "40", "Total": "1040", "L0PU": "104", "L0IGV": "40"}},
		{"ivap_descuento_global", func() Comprobante {
			c := base(it("10", "100", AfectacionIVAP))
			c.DescuentoGlobal = d("100")
			return c
		}(), map[string]string{"IVAP": "36", "Total": "936"}},
		{"isc_al_valor", func() Comprobante {
			i := it("1", "100", g)
			i.ISC = &ISC{Sistema: "01", Tasa: d("10")}
			return base(i)
		}(), map[string]string{"ISC": "10", "BaseISC": "100", "IGV": "19.80", "Total": "129.80", "L0PU": "129.8"}},
		{"isc_monto_fijo", func() Comprobante {
			i := it("2", "100", g)
			i.ISC = &ISC{Sistema: "02", MontoFijo: d("1.50")}
			return base(i)
		}(), map[string]string{"ISC": "3", "BaseISC": "200", "IGV": "36.54", "Total": "239.54"}},
		{"isc_precio_publico", func() Comprobante {
			i := it("1", "100", g)
			i.ISC = &ISC{Sistema: "03", Tasa: d("10"), PrecioPublico: d("150")}
			return base(i)
		}(), map[string]string{"BaseISC": "127.05", "ISC": "12.71", "IGV": "20.29", "Total": "133"}},
		{"anticipo_gravado", func() Comprobante {
			c := base(it("1", "1000", g))
			c.Anticipos = []Anticipo{{Tipo: "02", Serie: "F001", Correlativo: 9, Valor: d("200"), Afectacion: g}}
			return c
		}(), map[string]string{"Gravada": "1000", "IGV": "144", "Anticipos": "236", "Total": "944"}},
		{"nota_credito_13", func() Comprobante {
			c := base(it("1", "0", g))
			c.Tipo, c.Serie, c.FormaPago = TipoNotaCredito, "FC01", "Credito"
			c.Referencia = &Referencia{Tipo: TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "13"}
			c.Cuotas = []Cuota{{Numero: 1, Monto: d("500")}, {Numero: 2, Monto: d("300")}}
			return c
		}(), map[string]string{"Total": "0", "IGV": "0", "NetoPendiente": "800", "L0PU": "0"}},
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
				"L0Total": tot.Lineas[0].Total, "L0IGV": tot.Lineas[0].IGV,
				"Gratuita": tot.Gratuita, "IGVGratuita": tot.IGVGratuita, "Exportacion": tot.Exportacion,
				"BaseIVAP": tot.BaseIVAP, "IVAP": tot.IVAP, "ICBPER": tot.ICBPER, "ISC": tot.ISC, "BaseISC": tot.BaseISC,
				"Anticipos": tot.Anticipos,
			}
			if len(tot.Lineas) > 1 {
				got["L1PU"], got["L1Total"], got["L1IGV"] = tot.Lineas[1].PrecioUnitario, tot.Lineas[1].Total, tot.Lineas[1].IGV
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
		{"transferencia_gratuita_total_cero", func(c *Comprobante) { c.Items = []Item{it("1", "100", "13")} }, "", ""},
		{"nota_credito_13_ok", func(c *Comprobante) {
			c.Tipo, c.Serie, c.FormaPago = TipoNotaCredito, "FC01", "Credito"
			c.Referencia = &Referencia{Tipo: TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "13"}
			c.Items = []Item{it("1", "0", g)}
			c.Cuotas = []Cuota{{1, d("800"), fecha.AddDate(0, 0, 30)}}
		}, "", ""},
		{"nota_credito_13_con_valor", func(c *Comprobante) {
			c.Tipo, c.Serie, c.FormaPago = TipoNotaCredito, "FC01", "Credito"
			c.Referencia = &Referencia{Tipo: TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "13"}
			c.Cuotas = []Cuota{{1, d("118"), fecha.AddDate(0, 0, 30)}}
		}, "x", "3315"},
		{"anticipo_excede_base", func(c *Comprobante) {
			c.Anticipos = []Anticipo{{Tipo: "02", Serie: "F001", Correlativo: 9, Valor: d("150"), Afectacion: g}}
		}, "x", "exceden esa base"},
		{"retencion_usd_umbral_en_soles", func(c *Comprobante) {
			c.Moneda, c.TipoCambio = "USD", d("3.75")
			c.Items = []Item{it("1", "200", g)} // 236 USD = 885 PEN > 700
			c.Retencion = &Retencion{Porcentaje: d("3")}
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
