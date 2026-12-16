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
	"github.com/farid/factuflow/internal/provider/apisunat/casos"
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

// Emisor del sandbox DESARROLLO (datos de prueba de APISUNAT, sin valor legal).
var emisorSandbox = Emisor{RUC: "15000000000", RazonSocial: "Somos Fantasmas", Direccion: "Jr. LOS FANTASMAS 67", Ubigeo: "150101"}

// Cada testdata/<caso>.json es el body que el sandbox dejó ACEPTADO; se reconstruye con casos.Casos usando la
// serie, el correlativo y la fecha del propio fixture.
func TestBuildDocumentBody(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("sin fixtures: %v", err)
	}
	for _, f := range files {
		nombre := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(nombre, func(t *testing.T) {
			build, ok := casos.Casos[nombre]
			if !ok {
				t.Fatalf("fixture %s sin caso en casos.Casos", nombre)
			}
			want, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var cab struct {
				ID, IssueDate struct {
					Text string `json:"_text"`
				}
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(want, &raw); err != nil {
				t.Fatal(err)
			}
			_ = json.Unmarshal(raw["cbc:ID"], &cab.ID)
			_ = json.Unmarshal(raw["cbc:IssueDate"], &cab.IssueDate)
			fecha, err := time.Parse("2006-01-02", cab.IssueDate.Text)
			if err != nil {
				t.Fatalf("IssueDate del fixture: %v", err)
			}
			c := build(fecha)
			c.FechaEmision = fecha
			if _, err := fmt.Sscanf(cab.ID.Text[5:], "%d", &c.Correlativo); err != nil {
				t.Fatalf("cbc:ID del fixture %q: %v", cab.ID.Text, err)
			}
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
