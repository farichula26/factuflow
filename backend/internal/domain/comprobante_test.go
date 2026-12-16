package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestFileName(t *testing.T) {
	got := FileName("20123456789", TipoFactura, "F001", 1)
	if want := "20123456789-01-F001-00000001"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func facturaValida() Comprobante {
	return Comprobante{
		Tipo: TipoFactura, Serie: "F001", Correlativo: 1, FechaEmision: time.Now(),
		Moneda: "PEN", FormaPago: "Contado",
		Cliente: Cliente{TipoDoc: "6", NumDoc: "20100070970", Nombre: "ACME SAC"},
		Items: []Item{{Descripcion: "x", Unidad: "NIU", Cantidad: decimal.NewFromInt(1),
			ValorUnitario: decimal.NewFromInt(100), Afectacion: AfectacionGravado}},
	}
}

// exportar convierte la factura de prueba en una exportación a un cliente no domiciliado.
func exportar(c *Comprobante) {
	c.Cliente = Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "FOREIGN CUSTOMER INC"}
	c.Items[0].Afectacion, c.Items[0].CodigoSUNAT = AfectacionExportacion, "50192101"
}

func anticipo(tipo string) Anticipo {
	return Anticipo{Tipo: tipo, Serie: "F001", Correlativo: 9, Valor: decimal.NewFromInt(50), Afectacion: AfectacionGravado}
}

func TestValidarEstructura(t *testing.T) {
	cuota := []Cuota{{Numero: 1, Monto: decimal.NewFromInt(100), Vencimiento: time.Now()}}
	ncF := func(c *Comprobante) {
		c.Tipo = TipoNotaCredito
		c.Referencia = &Referencia{Tipo: TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01"}
	}
	tests := []struct {
		name    string
		mut     func(*Comprobante)
		wantErr bool
		kw      string // palabra que debe aparecer en el mensaje de error
	}{
		{"factura valida", func(c *Comprobante) {}, false, ""},
		{"factura serie B", func(c *Comprobante) { c.Serie = "B001" }, true, ""},
		{"boleta serie F", func(c *Comprobante) { c.Tipo = TipoBoleta; c.Cliente = Cliente{TipoDoc: "0"} }, true, ""},
		{"boleta valida", func(c *Comprobante) {
			c.Tipo, c.Serie, c.Cliente = TipoBoleta, "B001", Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "CLIENTES VARIOS"}
		}, false, ""},
		{"NC sin referencia", func(c *Comprobante) { c.Tipo = TipoNotaCredito }, true, ""},
		{"NC valida", ncF, false, ""},
		{"retencion con detraccion", func(c *Comprobante) {
			c.Retencion, c.Detraccion = &Retencion{Porcentaje: decimal.NewFromInt(3)}, &Detraccion{Codigo: "037"}
		}, true, ""},
		{"retencion con percepcion", func(c *Comprobante) {
			c.Retencion, c.Percepcion = &Retencion{Porcentaje: decimal.NewFromInt(3)}, &Percepcion{Codigo: "51"}
		}, true, ""},
		{"percepcion en USD", func(c *Comprobante) {
			c.Moneda, c.TipoCambio, c.Percepcion = "USD", decimal.NewFromInt(4), &Percepcion{Codigo: "51"}
		}, true, ""},
		{"NC motivo 99", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "99" }, true, ""},
		{"NC sobre F con serie B", func(c *Comprobante) { ncF(c); c.Serie = "B001" }, true, ""},
		{"ND motivo de NC", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "05" }, true, ""},
		{"ND valida", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "01" }, false, ""},
		{"factura cliente DNI", func(c *Comprobante) { c.Cliente.TipoDoc = "1" }, true, ""},
		{"detraccion en boleta", func(c *Comprobante) {
			c.Tipo = TipoBoleta
			c.Serie = "B001"
			c.Cliente = Cliente{TipoDoc: "0"}
			c.Detraccion = &Detraccion{Codigo: "037"}
		}, true, ""},
		{"detraccion y percepcion", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037"}
			c.Percepcion = &Percepcion{Codigo: "51"}
		}, true, ""},
		{"USD sin tipo de cambio", func(c *Comprobante) { c.Moneda = "USD" }, true, ""},
		{"USD con tipo de cambio", func(c *Comprobante) { c.Moneda = "USD"; c.TipoCambio = decimal.RequireFromString("3.75") }, false, ""},
		{"contado con cuotas", func(c *Comprobante) { c.Cuotas = cuota }, true, ""},
		{"credito sin cuotas", func(c *Comprobante) { c.FormaPago = "Credito" }, true, ""},
		{"credito con cuotas", func(c *Comprobante) { c.FormaPago = "Credito"; c.Cuotas = cuota }, false, ""},
		{"cantidad cero", func(c *Comprobante) { c.Items[0].Cantidad = decimal.Zero }, true, ""},
		{"sin items", func(c *Comprobante) { c.Items = nil }, true, ""},
		{"NC motivo 10 valido", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "10" }, false, ""},
		{"NC motivo 11 sin exportacion", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "11" }, true, "exportación (40)"},
		{"NC motivo 11 exportacion", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "11"; exportar(c) }, false, ""},
		{"NC motivo 12 sin IVAP", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "12" }, true, "IVAP (17)"},
		{"NC motivo 12 IVAP", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "12"; c.Items[0].Afectacion = AfectacionIVAP }, false, ""},
		{"NC motivo 13 al contado", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "13" }, true, "3257"},
		{"NC motivo 13 sobre boleta", func(c *Comprobante) {
			ncF(c)
			c.Serie, c.Referencia.MotivoCodigo, c.Referencia.Tipo, c.Referencia.Serie = "BC01", "13", TipoBoleta, "B001"
			c.FormaPago, c.Cuotas = "Credito", cuota
		}, true, "3259"},
		{"NC motivo 13 valida", func(c *Comprobante) {
			ncF(c)
			c.Referencia.MotivoCodigo = "13"
			c.FormaPago, c.Cuotas = "Credito", cuota
		}, false, ""},
		{"ND motivo 11 sin exportacion", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "11" }, true, "exportación (40)"},
		{"exportacion mezclada", func(c *Comprobante) { exportar(c); c.Items = append(c.Items, facturaValida().Items[0]) }, true, "2642"},
		{"exportacion sin codigo SUNAT", func(c *Comprobante) { exportar(c); c.Items[0].CodigoSUNAT = "" }, true, "3001"},
		{"exportacion cliente extranjero", exportar, false, ""},
		{"exportacion en boleta", func(c *Comprobante) { exportar(c); c.Tipo, c.Serie = TipoBoleta, "B001" }, true, "factura"},
		{"exportacion con retencion", func(c *Comprobante) { exportar(c); c.Retencion = &Retencion{Porcentaje: decimal.NewFromInt(3)} }, true, "no admite"},
		{"codigo SUNAT corto", func(c *Comprobante) { c.Items[0].CodigoSUNAT = "1234" }, true, "8 dígitos"},
		{"IVAP mezclado", func(c *Comprobante) {
			c.Items = append(c.Items, facturaValida().Items[0])
			c.Items[0].Afectacion = AfectacionIVAP
		}, true, "2644"},
		{"gratuita con descuento", func(c *Comprobante) {
			c.Items[0].Afectacion, c.Items[0].Descuento = "15", decimal.NewFromInt(1)
		}, true, "gratuitas no admiten descuento"},
		{"icbper valido", func(c *Comprobante) { c.Items[0].ICBPER = true }, false, ""},
		{"icbper fraccional", func(c *Comprobante) { c.Items[0].ICBPER, c.Items[0].Cantidad = true, decimal.RequireFromString("1.5") }, true, "cantidad entera"},
		{"icbper gratuito", func(c *Comprobante) { c.Items[0].ICBPER, c.Items[0].Afectacion = true, "15" }, true, "onerosos"},
		{"icbper en USD", func(c *Comprobante) { c.Items[0].ICBPER, c.Moneda, c.TipoCambio = true, "USD", decimal.NewFromInt(4) }, true, "solo se soporta en PEN"},
		{"isc sistema invalido", func(c *Comprobante) { c.Items[0].ISC = &ISC{Sistema: "09"} }, true, "sistema de cálculo"},
		{"isc en exonerado", func(c *Comprobante) {
			c.Items[0].Afectacion, c.Items[0].ISC = AfectacionExonerado, &ISC{Sistema: "01", Tasa: decimal.NewFromInt(10)}
		}, true, "gravados (10)"},
		{"isc monto fijo sin monto", func(c *Comprobante) { c.Items[0].ISC = &ISC{Sistema: "02"} }, true, "monto por unidad"},
		{"isc precio publico sin precio", func(c *Comprobante) { c.Items[0].ISC = &ISC{Sistema: "03", Tasa: decimal.NewFromInt(10)} }, true, "precio de venta al público"},
		{"isc valido", func(c *Comprobante) { c.Items[0].ISC = &ISC{Sistema: "01", Tasa: decimal.NewFromInt(10)} }, false, ""},
		{"anticipo en nota", func(c *Comprobante) { ncF(c); c.Anticipos = []Anticipo{anticipo("02")} }, true, "factura o boleta"},
		{"anticipo tipo boleta en factura", func(c *Comprobante) { c.Anticipos = []Anticipo{anticipo("03")} }, true, "debe ser 02"},
		{"anticipo valido", func(c *Comprobante) { c.Anticipos = []Anticipo{anticipo("02")} }, false, ""},
		{"percepcion al credito", func(c *Comprobante) {
			c.Percepcion, c.FormaPago, c.Cuotas = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(2)}, "Credito", cuota
		}, true, "3330"},
		{"ND motivo 03 valido", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "03" }, false, ""},
		{"detraccion valida", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
		}, false, ""},
		{"detraccion codigo invalido", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
			c.Detraccion.Codigo = "37"
		}, true, "código de detracción"},
		{"detraccion sin cuenta BN", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
			c.Detraccion.CuentaBN = " "
		}, true, "Banco de la Nación"},
		{"detraccion medio pago invalido", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000", MedioPago: "998"}
		}, true, "medio de pago de detracción"},
		{"detraccion medio pago valido", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000", MedioPago: "003"}
		}, false, ""},
		{"RUC modulo 11 invalido", func(c *Comprobante) { c.Cliente.NumDoc = "20123456789" }, true, "dígito verificador"},
		{"RUC prefijo invalido", func(c *Comprobante) { c.Cliente.NumDoc = "99100070970" }, true, "dígito verificador"},
		{"unidad catalogo 03 invalida", func(c *Comprobante) { c.Items[0].Unidad = "XXXX" }, true, "unidad de medida"},
		{"direccion supera 500", func(c *Comprobante) { c.Cliente.Direccion = strings.Repeat("a", 501) }, true, "500 caracteres"},
		{"descripcion item supera 500", func(c *Comprobante) { c.Items[0].Descripcion = strings.Repeat("b", 501) }, true, "500 caracteres"},
		{"detraccion porcentaje cero", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
			c.Detraccion.Porcentaje = decimal.Zero
		}, true, "porcentaje de detracción"},
		{"percepcion valida", func(c *Comprobante) { c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(2)} }, false, ""},
		{"percepcion codigo invalido", func(c *Comprobante) {
			c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(2)}
			c.Percepcion.Codigo = "50"
		}, true, "código de percepción"},
		{"percepcion porcentaje cero", func(c *Comprobante) {
			c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(2)}
			c.Percepcion.Porcentaje = decimal.Zero
		}, true, "porcentaje de percepción"},
		{"retencion porcentaje cero", func(c *Comprobante) { c.Retencion = &Retencion{} }, true, "porcentaje de retención"},
		{"retencion en USD", func(c *Comprobante) {
			c.Moneda, c.TipoCambio, c.Retencion = "USD", decimal.NewFromInt(4), &Retencion{Porcentaje: decimal.NewFromInt(3)}
		}, false, ""},
		{"NC con detraccion", func(c *Comprobante) {
			ncF(c)
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
		}, true, "la nota no admite"},
		{"ND con retencion", func(c *Comprobante) {
			ncF(c)
			c.Tipo, c.Referencia.MotivoCodigo, c.Retencion = TipoNotaDebito, "02", &Retencion{Porcentaje: decimal.NewFromInt(3)}
		}, true, "la nota no admite"},
		// Reglas que ya exige la UI y que un POS podría saltarse (el número se gastaría en un CPE que SUNAT rechaza).
		{"RUC de 10 digitos", func(c *Comprobante) { c.Cliente.NumDoc = "2012345678" }, true, "RUC del cliente"},
		{"DNI de 7 digitos", func(c *Comprobante) {
			c.Tipo, c.Serie, c.Cliente = TipoBoleta, "B001", Cliente{TipoDoc: "1", NumDoc: "1234567", Nombre: "ANA"}
		}, true, "DNI del cliente"},
		{"DNI valido", func(c *Comprobante) {
			c.Tipo, c.Serie, c.Cliente = TipoBoleta, "B001", Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "ANA"}
		}, false, ""},
		{"pasaporte sin numero", func(c *Comprobante) {
			c.Tipo, c.Serie, c.Cliente = TipoBoleta, "B001", Cliente{TipoDoc: "7", Nombre: "ANA"}
		}, true, "número de documento"},
		{"cliente sin nombre", func(c *Comprobante) { c.Cliente.Nombre = "  " }, true, "nombre o razón social"},
		{"item sin descripcion", func(c *Comprobante) { c.Items[0].Descripcion = "" }, true, "descripción"},
		{"NC sin correlativo referenciado", func(c *Comprobante) { ncF(c); c.Referencia.Correlativo = 0 }, true, "serie y correlativo"},
		{"retencion mayor a 100", func(c *Comprobante) { c.Retencion = &Retencion{Porcentaje: decimal.NewFromInt(300)} }, true, "hasta 100"},
		{"percepcion 100 valida", func(c *Comprobante) { c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(100)} }, false, ""},
		{"NC con percepcion", func(c *Comprobante) {
			ncF(c)
			c.Percepcion = &Percepcion{Codigo: "51", Porcentaje: decimal.NewFromInt(2)}
		}, true, "la nota no admite"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := facturaValida()
			tt.mut(&c)
			err := c.ValidarEstructura()
			if tt.wantErr && !errors.Is(err, ErrValidacion) {
				t.Fatalf("want ErrValidacion, got %v", err)
			}
			if tt.wantErr && !strings.Contains(err.Error(), tt.kw) {
				t.Fatalf("mensaje %q no contiene %q", err, tt.kw)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected: %v", err)
			}
		})
	}
}

func TestTipoOperacion(t *testing.T) {
	c := facturaValida()
	if c.TipoOperacion() != "0101" {
		t.Fatal("0101")
	}
	c.Detraccion = &Detraccion{}
	if c.TipoOperacion() != "1001" {
		t.Fatal("1001")
	}
	c.Detraccion, c.Percepcion = nil, &Percepcion{}
	if c.TipoOperacion() != "2001" {
		t.Fatal("2001")
	}
}

func TestValidarCorreo(t *testing.T) {
	tests := []struct {
		email   string
		wantErr bool
	}{
		{"", false},
		{"ana@correo.pe", false},
		{"ana@", true},
		{"ana correo.pe", true},
		{"Ana <ana@correo.pe>", true},
	}
	for _, tt := range tests {
		c := facturaValida()
		c.Cliente.Email = tt.email
		err := c.ValidarEstructura()
		if tt.wantErr != (err != nil) || (err != nil && !errors.Is(err, ErrValidacion)) {
			t.Errorf("email %q: err = %v, wantErr %v", tt.email, err, tt.wantErr)
		}
	}
}

func TestValidarRUCMódulo11(t *testing.T) {
	for _, okRUC := range []string{"20100070970", "20100066603"} {
		if !ValidarRUC(okRUC) {
			t.Errorf("ValidarRUC(%q) = false, want true", okRUC)
		}
	}
	for _, badRUC := range []string{"20123456789", "30100070970", "20100070971", "123"} {
		if ValidarRUC(badRUC) {
			t.Errorf("ValidarRUC(%q) = true, want false", badRUC)
		}
	}
}

func TestValidarPlazoEmision(t *testing.T) {
	lima := time.FixedZone("America/Lima", -5*3600)
	hoy := time.Date(2026, 12, 16, 19, 30, 0, 0, lima)
	// Simula pgx leyendo columna DATE (00:00 UTC): 2026-12-13 -> 3 días atrás (válido para Factura).
	f3d := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	if err := ValidarPlazoEmision(TipoFactura, f3d, hoy); err != nil {
		t.Fatalf("factura a 3 días debe ser válida: %v", err)
	}
	// 4 días atrás -> excede 3 días en Factura, pero válido en Boleta (7 días).
	f4d := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	if err := ValidarPlazoEmision(TipoFactura, f4d, hoy); !errors.Is(err, ErrValidacion) {
		t.Fatalf("factura a 4 días debe fallar con ErrValidacion, got %v", err)
	}
	if err := ValidarPlazoEmision(TipoBoleta, f4d, hoy); err != nil {
		t.Fatalf("boleta a 4 días debe ser válida: %v", err)
	}
	f8d := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	if err := ValidarPlazoEmision(TipoBoleta, f8d, hoy); !errors.Is(err, ErrValidacion) {
		t.Fatalf("boleta a 8 días debe fallar, got %v", err)
	}
}

func TestValidarAnulacion(t *testing.T) {
	hoy := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	ok := Comprobante{Estado: EstadoAceptado, ProviderDocumentID: "doc", FechaEmision: hoy.AddDate(0, 0, -7)}
	tests := []struct {
		name   string
		c      func(Comprobante) Comprobante
		motivo string
		err    string
	}{
		{"ok_en_el_dia_7", func(c Comprobante) Comprobante { return c }, "Error en el precio", ""},
		{"fuera_de_plazo", func(c Comprobante) Comprobante { c.FechaEmision = hoy.AddDate(0, 0, -8); return c }, "Error en el precio", "7 días"},
		{"no_aceptado", func(c Comprobante) Comprobante { c.Estado = EstadoError; return c }, "Error en el precio", "ACEPTADO"},
		{"motivo_corto", func(c Comprobante) Comprobante { return c }, " ab ", "entre 3 y 100"},
		{"motivo_largo", func(c Comprobante) Comprobante { return c }, strings.Repeat("x", 101), "entre 3 y 100"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidarAnulacion(tc.c(ok), tc.motivo, hoy)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Fatalf("err = %v, want %q", err, tc.err)
			}
		})
	}
}
