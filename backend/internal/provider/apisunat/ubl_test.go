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

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func item(desc, cant, vu, dscto string, af domain.Afectacion) domain.Item {
	it := domain.Item{Descripcion: desc, Unidad: "NIU", Cantidad: dec(cant), ValorUnitario: dec(vu), Afectacion: af}
	if dscto != "" {
		it.Descuento = dec(dscto)
	}
	return it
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
