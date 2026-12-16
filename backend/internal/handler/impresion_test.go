package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

func TestQRTexto(t *testing.T) {
	d := decimal.RequireFromString
	f := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		c    domain.Comprobante
		t    domain.Totales
		want string
	}{
		{"boleta PEN con DNI",
			domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Correlativo: 4821, FechaEmision: f, Moneda: "PEN", Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "45678912"}},
			domain.Totales{IGV: d("12.72"), Total: d("83.4")},
			"20123456789|03|B001|00004821|12.72|83.40|2026-12-11|1|45678912|"},
		{"factura USD",
			domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 7, FechaEmision: f, Moneda: "USD", Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970"}},
			domain.Totales{IGV: d("18"), Total: d("118")},
			"20123456789|01|F001|00000007|18.00|118.00|2026-12-11|6|20100070970|"},
		{"nota de crédito",
			domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "F001", Correlativo: 1, FechaEmision: f, Moneda: "PEN", Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970"}},
			domain.Totales{IGV: d("0"), Total: d("50")},
			"20123456789|07|F001|00000001|0.00|50.00|2026-12-11|6|20100070970|"},
		{"factura con digest_value",
			domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 8, FechaEmision: f, Moneda: "PEN", Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100070970"}, DigestValue: "abcHash=="},
			domain.Totales{IGV: d("18"), Total: d("118")},
			"20123456789|01|F001|00000008|18.00|118.00|2026-12-11|6|20100070970|abcHash==|"},
	}
	for _, tt := range tests {
		if got := qrTexto("20123456789", tt.c, tt.t); got != tt.want {
			t.Errorf("%s: got %q want %q", tt.name, got, tt.want)
		}
	}
}

func TestEnmascararCorreo(t *testing.T) {
	for in, want := range map[string]string{
		"juan.perez@gmail.com": "j***@gmail.com",
		"a@b.pe":               "a***@b.pe",
		"":                     "",
	} {
		if got := enmascararCorreo(in); got != want {
			t.Errorf("enmascararCorreo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImpresion(t *testing.T) {
	s, _ := nuevoServer(t)
	ck := sesion(t, s)
	id := crearCPE(t, s, ck)
	rec := do(t, s, http.MethodGet, "/api/cpe/"+id+"/impresion", "", ck)
	var out ImpresionDTO
	decode(t, rec, &out)
	if rec.Code != http.StatusOK || out.Numero != "F001-00000001" || out.TipoNombre != "FACTURA ELECTRÓNICA" ||
		out.Emisor.RUC != "20123456789" || out.MontoLetras == "" || out.QRTexto == "" || len(out.Comprobante.Items) != 1 {
		t.Fatalf("impresión: %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, s, http.MethodGet, "/api/cpe/00000000-0000-0000-0000-000000000000/impresion", "", ck); rec.Code != http.StatusNotFound {
		t.Fatalf("inexistente: %d", rec.Code)
	}
	// La respuesta de emitir trae la misma impresión para que el POS imprima sin otra llamada.
	rec = do(t, s, http.MethodPost, "/api/cpe", factura, ck)
	var creado struct{ Impresion ImpresionDTO }
	decode(t, rec, &creado)
	if creado.Impresion.Numero != "F001-00000002" {
		t.Fatalf("crear sin impresión: %s", rec.Body)
	}
}

// Una nota impresa debe decir qué comprobante modifica; las facturas y boletas no llevan referencia.
func TestDocumentoModificado(t *testing.T) {
	ref := &domain.Referencia{Tipo: "01", Serie: "F001", Correlativo: 12, MotivoCodigo: "01", MotivoDesc: "Anulación de la operación"}
	for _, tc := range []struct {
		c    domain.Comprobante
		want string
	}{
		{domain.Comprobante{Tipo: "07", Referencia: ref}, "F001-00000012"},
		{domain.Comprobante{Tipo: "01"}, ""},
	} {
		if got := documentoModificado(tc.c); got != tc.want {
			t.Errorf("documentoModificado(%s) = %q, want %q", tc.c.Tipo, got, tc.want)
		}
	}
}
