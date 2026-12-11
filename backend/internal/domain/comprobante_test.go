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
		Cliente: Cliente{TipoDoc: "6", NumDoc: "20123456789", Nombre: "ACME SAC"},
		Items: []Item{{Descripcion: "x", Unidad: "NIU", Cantidad: decimal.NewFromInt(1),
			ValorUnitario: decimal.NewFromInt(100), Afectacion: AfectacionGravado}},
	}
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
		{"boleta valida", func(c *Comprobante) { c.Tipo = TipoBoleta; c.Serie = "B001"; c.Cliente = Cliente{TipoDoc: "0"} }, false, ""},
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
		{"NC motivo 11 sin soporte", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "11" }, true, "aún no soportado"},
		{"NC motivo 12 sin soporte", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "12" }, true, "aún no soportado"},
		{"NC motivo 13 sin soporte", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "13" }, true, "motivo 13 aún no soportado"},
		{"NC motivo 10 valido", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "10" }, false, ""},
		{"ND motivo 11 sin soporte", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "11" }, true, "aún no soportado"},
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
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000", MedioPago: "002"}
		}, true, "medio de pago de detracción"},
		{"detraccion medio pago valido", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000", MedioPago: "003"}
		}, false, ""},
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
		}, true, "retención solo se soporta en PEN"},
		{"NC con detraccion", func(c *Comprobante) {
			ncF(c)
			c.Detraccion = &Detraccion{Codigo: "037", Porcentaje: decimal.NewFromInt(12), CuentaBN: "00-000-000000"}
		}, true, "la nota no admite"},
		{"ND con retencion", func(c *Comprobante) {
			ncF(c)
			c.Tipo, c.Referencia.MotivoCodigo, c.Retencion = TipoNotaDebito, "02", &Retencion{Porcentaje: decimal.NewFromInt(3)}
		}, true, "la nota no admite"},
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
