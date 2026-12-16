package domain

import (
	"slices"
	"testing"
)

func TestCodigosSUNAT(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{nil, []string{}},
		{[]string{`{"code":"2017","message":"El RUC no existe"}`}, []string{"2017"}},
		{[]string{`{"code":3105}`}, []string{"3105"}},
		{[]string{"2800: El dato ingresado no cumple"}, []string{"2800"}},
		{[]string{"El comprobante tiene observaciones - 4252 - detalle"}, []string{"4252"}},
		{[]string{"2017: a", "2017: b", "3105: c"}, []string{"2017", "3105"}},
		{[]string{"Texto libre sin código", `{"foo":1}`}, []string{}},
		{[]string{"importe 123456.00 inválido"}, []string{}},                        // 6 dígitos no es un código
		{[]string{`{"code":"ERR_X","message":"2335: alterado"}`}, []string{"2335"}}, // code no numérico: se busca en el texto
		{[]string{`{"code":500}`}, []string{}},
		{[]string{"La fecha 2026-12-09 es inválida"}, []string{}}, // una fecha no es un código
		{[]string{"Emitido el 09/12/2026 fuera de plazo"}, []string{}},
		{[]string{"2017: fecha 2026-12-09"}, []string{"2017"}},
	}
	for _, c := range cases {
		got := CodigosSUNAT(c.in)
		if got == nil || !slices.Equal(got, c.want) {
			t.Errorf("CodigosSUNAT(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestMensajeSUNAT(t *testing.T) {
	cases := map[string]string{
		`{"code":"2800","message":"Tipo de documento no permitido"}`: "2800: Tipo de documento no permitido",
		`{"code":2017,"message":"RUC"}`:                              "2017: RUC",
		"3105: El XML no contiene el tag":                            "3105: El XML no contiene el tag",
		`{"foo":1}`:                                                  `{"foo":1}`,
	}
	for in, want := range cases {
		if got := MensajeSUNAT(in); got != want {
			t.Errorf("MensajeSUNAT(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCodigoJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"code":"1033","message":"ya existe"}`: "1033",
		`{"code":1033}`:                         "1033",
		`  {"code":"ERR"}`:                      "ERR", // sin validar: el caller decide
		`{"message":"x"}`:                       "",
		"1033: texto":                           "",
	} {
		if got := CodigoJSON(in); got != want {
			t.Errorf("CodigoJSON(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCatalogoCodigosRetornoSUNAT(t *testing.T) {
	if len(codigosRetorno) < 2000 {
		t.Fatalf("codigosRetorno cargados = %d, esperaba >= 2000", len(codigosRetorno))
	}
	if len(UnidadesMedida) < 2000 {
		t.Fatalf("UnidadesMedida cargadas = %d, esperaba >= 2000", len(UnidadesMedida))
	}
	if !UnidadMedidaValida("NIU") || !UnidadMedidaValida("ZZ") || UnidadMedidaValida("NO_EXISTE") {
		t.Error("UnidadMedidaValida no validó correctamente")
	}
	if got := NormalizarCodigoSUNAT(" 100 "); got != "0100" {
		t.Errorf("NormalizarCodigoSUNAT = %q", got)
	}
	if desc := DescripcionCodigoSUNAT("2108"); desc == "" {
		t.Error("DescripcionCodigoSUNAT(2108) vacía")
	}
	if desc := DescripcionCodigoSUNAT("100"); desc == "" {
		t.Error("DescripcionCodigoSUNAT(100) vacía tras normalizar")
	}
	casesTipo := map[string]string{
		"0000": "aceptado",
		"100":  "excepcion",
		"1033": "excepcion",
		"2108": "rechazo",
		"3270": "rechazo",
		"4252": "observacion",
		"ERR":  "desconocido",
	}
	for code, want := range casesTipo {
		if got := TipoCodigoSUNAT(code); got != want {
			t.Errorf("TipoCodigoSUNAT(%q) = %q, want %q", code, got, want)
		}
	}
	if got := MensajeSUNAT("2108"); got == "2108" || got == "" {
		t.Errorf("MensajeSUNAT(2108) no enriquecido: %q", got)
	}
	if got := MensajeSUNAT(`{"code":2108}`); got == `{"code":2108}` {
		t.Errorf("MensajeSUNAT JSON sin message no enriquecido: %q", got)
	}
}
