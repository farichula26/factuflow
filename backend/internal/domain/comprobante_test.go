package domain

import (
	"errors"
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
	}{
		{"factura valida", func(c *Comprobante) {}, false},
		{"factura serie B", func(c *Comprobante) { c.Serie = "B001" }, true},
		{"boleta serie F", func(c *Comprobante) { c.Tipo = TipoBoleta; c.Cliente = Cliente{TipoDoc: "0"} }, true},
		{"boleta valida", func(c *Comprobante) { c.Tipo = TipoBoleta; c.Serie = "B001"; c.Cliente = Cliente{TipoDoc: "0"} }, false},
		{"NC sin referencia", func(c *Comprobante) { c.Tipo = TipoNotaCredito }, true},
		{"NC valida", ncF, false},
		{"retencion con detraccion", func(c *Comprobante) {
			c.Retencion, c.Detraccion = &Retencion{Porcentaje: decimal.NewFromInt(3)}, &Detraccion{Codigo: "037"}
		}, true},
		{"retencion con percepcion", func(c *Comprobante) {
			c.Retencion, c.Percepcion = &Retencion{Porcentaje: decimal.NewFromInt(3)}, &Percepcion{Codigo: "51"}
		}, true},
		{"percepcion en USD", func(c *Comprobante) {
			c.Moneda, c.TipoCambio, c.Percepcion = "USD", decimal.NewFromInt(4), &Percepcion{Codigo: "51"}
		}, true},
		{"NC motivo 99", func(c *Comprobante) { ncF(c); c.Referencia.MotivoCodigo = "99" }, true},
		{"NC sobre F con serie B", func(c *Comprobante) { ncF(c); c.Serie = "B001" }, true},
		{"ND motivo de NC", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "05" }, true},
		{"ND valida", func(c *Comprobante) { ncF(c); c.Tipo = TipoNotaDebito; c.Referencia.MotivoCodigo = "01" }, false},
		{"factura cliente DNI", func(c *Comprobante) { c.Cliente.TipoDoc = "1" }, true},
		{"detraccion en boleta", func(c *Comprobante) {
			c.Tipo = TipoBoleta
			c.Serie = "B001"
			c.Cliente = Cliente{TipoDoc: "0"}
			c.Detraccion = &Detraccion{Codigo: "037"}
		}, true},
		{"detraccion y percepcion", func(c *Comprobante) {
			c.Detraccion = &Detraccion{Codigo: "037"}
			c.Percepcion = &Percepcion{Codigo: "51"}
		}, true},
		{"USD sin tipo de cambio", func(c *Comprobante) { c.Moneda = "USD" }, true},
		{"USD con tipo de cambio", func(c *Comprobante) { c.Moneda = "USD"; c.TipoCambio = decimal.RequireFromString("3.75") }, false},
		{"contado con cuotas", func(c *Comprobante) { c.Cuotas = cuota }, true},
		{"credito sin cuotas", func(c *Comprobante) { c.FormaPago = "Credito" }, true},
		{"credito con cuotas", func(c *Comprobante) { c.FormaPago = "Credito"; c.Cuotas = cuota }, false},
		{"cantidad cero", func(c *Comprobante) { c.Items[0].Cantidad = decimal.Zero }, true},
		{"sin items", func(c *Comprobante) { c.Items = nil }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := facturaValida()
			tt.mut(&c)
			err := c.ValidarEstructura()
			if tt.wantErr && !errors.Is(err, ErrValidacion) {
				t.Fatalf("want ErrValidacion, got %v", err)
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
