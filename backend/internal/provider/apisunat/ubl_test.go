package apisunat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/shopspring/decimal"
)

func TestMontoEnLetras(t *testing.T) {
	cases := []struct{ monto, moneda, want string }{
		{"295.00", "PEN", "DOSCIENTOS NOVENTA Y CINCO CON 00/100 SOLES"},
		{"1180.00", "PEN", "MIL CIENTO OCHENTA CON 00/100 SOLES"},
		{"1000000.50", "PEN", "UN MILLON CON 50/100 SOLES"},
		{"21.00", "USD", "VEINTIUNO CON 00/100 DOLARES AMERICANOS"},
		{"0.75", "PEN", "CERO CON 75/100 SOLES"},
		{"100", "PEN", "CIEN CON 00/100 SOLES"},
		{"101.10", "PEN", "CIENTO UNO CON 10/100 SOLES"},
		{"16", "PEN", "DIECISEIS CON 00/100 SOLES"},
		{"244.40", "PEN", "DOSCIENTOS CUARENTA Y CUATRO CON 40/100 SOLES"},
		{"21000", "PEN", "VEINTIUN MIL CON 00/100 SOLES"},
		{"500700", "PEN", "QUINIENTOS MIL SETECIENTOS CON 00/100 SOLES"},
		{"2000001", "PEN", "DOS MILLONES UNO CON 00/100 SOLES"},
		{"9.999", "PEN", "DIEZ CON 00/100 SOLES"},
	}
	for _, c := range cases {
		if got := MontoEnLetras(decimal.RequireFromString(c.monto), c.moneda); got != c.want {
			t.Errorf("MontoEnLetras(%s %s) = %q, want %q", c.monto, c.moneda, got, c.want)
		}
	}
}

func TestNum(t *testing.T) {
	for in, want := range map[string]string{"5": "5.00", "1.5": "1.50", "33.333333": "33.333333",
		"2.500": "2.500", "1.123456789012": "1.1234567890"} {
		if got := num(dec(in)); got != want {
			t.Errorf("num(%s) = %s, want %s", in, got, want)
		}
	}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func item(desc, cant, vu, dscto string, af domain.Afectacion) domain.Item {
	it := domain.Item{Descripcion: desc, Unidad: "NIU", Cantidad: dec(cant), ValorUnitario: dec(vu), Afectacion: af}
	if dscto != "" {
		it.Descuento = dec(dscto)
	}
	return it
}

// cuotas vencen a +30 y +60 días de la emisión del envío ACEPTADO (2026-12-09).
func cuotas(montos ...string) []domain.Cuota {
	venc := []string{"2027-01-08", "2027-02-07"}
	var cs []domain.Cuota
	for i, m := range montos {
		v, _ := time.Parse("2006-01-02", venc[i])
		cs = append(cs, domain.Cuota{Numero: i + 1, Monto: dec(m), Vencimiento: v})
	}
	return cs
}

// Emisor del sandbox DESARROLLO (datos de prueba de APISUNAT, sin valor legal).
var emisorSandbox = Emisor{RUC: "15000000000", RazonSocial: "Somos Fantasmas", Direccion: "Jr. LOS FANTASMAS 67", Ubigeo: "150101"}

// Mismos casos que cmd/sandbox; fecha y correlativo son los del envío ACEPTADO.
func TestBuildDocumentBody(t *testing.T) {
	ruc := domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "CLIENTE DE PRUEBA S.A.C."}
	g, ex, ina := domain.AfectacionGravado, domain.AfectacionExonerado, domain.AfectacionInafecto
	cases := []struct {
		nombre, fecha string
		c             domain.Comprobante
	}{
		{"factura_gravado_simple", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc,
			Items: []domain.Item{item("PRODUCTO A", "2", "100.00", "", g), item("PRODUCTO B", "1", "50.00", "", g)}}},
		{"boleta_gravado", "2026-12-09", domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Correlativo: 1,
			Moneda: "PEN", FormaPago: "Contado", Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "CLIENTE BOLETA"},
			Items: []domain.Item{item("SERVICIO", "1", "100.00", "", g)}}},
		{"mixto_descuentos", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 2,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc, DescuentoGlobal: dec("10.00"),
			Items: []domain.Item{item("GRAVADO CON DESCUENTO", "1", "100.00", "10.00", g),
				item("EXONERADO", "1", "100.00", "", ex), item("INAFECTO", "1", "50.00", "", ina)}}},
		{"usd", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 3,
			Moneda: "USD", TipoCambio: dec("3.750"), FormaPago: "Contado", Cliente: ruc,
			Items: []domain.Item{item("PRODUCTO USD", "2", "50.00", "", g)}}},
		{"credito_cuotas", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 4,
			Moneda: "PEN", FormaPago: "Credito", Cliente: ruc, Cuotas: cuotas("500.00", "680.00"),
			Items: []domain.Item{item("SERVICIO AL CREDITO", "1", "1000.00", "", g)}}},
		{"detraccion", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 5,
			Moneda: "PEN", FormaPago: "Credito", Cliente: ruc, Cuotas: cuotas("500.00", "538.00"),
			Detraccion: &domain.Detraccion{Codigo: "037", Porcentaje: dec("12"), CuentaBN: "00-000-000000", MedioPago: "001"},
			Items:      []domain.Item{item("SERVICIO SUJETO A DETRACCION", "1", "1000.00", "", g)}}},
		{"retencion", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 6,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc, Retencion: &domain.Retencion{Porcentaje: dec("3")},
			Items: []domain.Item{item("SERVICIO SUJETO A RETENCION", "1", "1000.00", "", g)}}},
		{"percepcion", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 7,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc, Percepcion: &domain.Percepcion{Codigo: "51", Porcentaje: dec("2")},
			Items: []domain.Item{item("PRODUCTO SUJETO A PERCEPCION", "1", "1000.00", "", g)}}},
		{"nota_credito", "2026-12-09", domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Correlativo: 1,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01"},
			Items:      []domain.Item{item("PRODUCTO A", "2", "100.00", "", g), item("PRODUCTO B", "1", "50.00", "", g)}}},
		{"nota_debito", "2026-12-09", domain.Comprobante{Tipo: domain.TipoNotaDebito, Serie: "FD01", Correlativo: 1,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 2, MotivoCodigo: "02"},
			Items:      []domain.Item{item("AUMENTO EN EL VALOR", "1", "10.00", "", g)}}},
		{"cantidad_fraccional", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 8,
			Moneda: "PEN", FormaPago: "Contado", Cliente: ruc,
			Items: []domain.Item{item("PRODUCTO A GRANEL", "2.5", "33.333333", "", g)}}},
		{"caracteres_xml", "2026-12-09", domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 9,
			Moneda: "PEN", FormaPago: "Contado", Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "A & B <S.A.C.>"},
			Items: []domain.Item{item("CAÑO PVC CODO 90°", "1", "10.00", "", g)}}},
		{"boleta_sin_doc", "2026-12-09", domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Correlativo: 2,
			Moneda: "PEN", FormaPago: "Contado", Cliente: domain.Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "CLIENTES VARIOS"},
			Items: []domain.Item{item("VENTA MENOR", "1", "50.00", "", g)}}},
	}
	for _, tc := range cases {
		t.Run(tc.nombre, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join("testdata", tc.nombre+".json"))
			if err != nil {
				t.Fatal(err)
			}
			c := tc.c
			c.FechaEmision, _ = time.Parse("2006-01-02", tc.fecha)
			tot, err := c.Validar(dec("0.18"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := BuildDocumentBody(c, tot, emisorSandbox)
			if err != nil {
				t.Fatal(err)
			}
			// Se compara el JSON compacto (no solo DeepEqual) porque el orden de claves es parte del contrato.
			var w, gc bytes.Buffer
			if err := json.Compact(&w, want); err != nil {
				t.Fatal(err)
			}
			if err := json.Compact(&gc, got); err != nil {
				t.Fatal(err)
			}
			if w.String() != gc.String() {
				var gi bytes.Buffer
				_ = json.Indent(&gi, got, "", "  ")
				t.Fatalf("documentBody difiere del fixture:\n%s", primeraDiferencia(string(want), gi.String()))
			}
		})
	}
}

// primeraDiferencia muestra la primera línea distinta entre dos JSON indentados.
func primeraDiferencia(want, got string) string {
	wl, gl := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			return fmt.Sprintf("línea %d\n  fixture: %s\n  got:     %s", i+1, w, g)
		}
	}
	return "difieren solo en espacios"
}

func TestBuildDocumentBodyClienteDireccion(t *testing.T) {
	c := domain.Comprobante{
		Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1, Moneda: "PEN", FormaPago: "Contado",
		FechaEmision: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
		Cliente:      domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "CLIENTE SAC", Direccion: "AV. AREQUIPA 1234, LIMA"},
		Items:        []domain.Item{item("SERVICIO", "1", "100.00", "", domain.AfectacionGravado)},
	}
	tot, err := c.Validar(dec("0.18"))
	if err != nil {
		t.Fatal(err)
	}
	conDir, err := BuildDocumentBody(c, tot, emisorSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conDir), `"AV. AREQUIPA 1234, LIMA"`) || strings.Count(string(conDir), `"cac:RegistrationAddress"`) != 2 {
		t.Fatalf("esperaba RegistrationAddress en proveedor y cliente: %s", conDir)
	}
	c.Cliente.Direccion = ""
	sinDir, err := BuildDocumentBody(c, tot, emisorSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(sinDir), `"cac:RegistrationAddress"`) != 1 {
		t.Fatalf("sin dirección del cliente solo debe existir 1 RegistrationAddress: %s", sinDir)
	}
}
