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
		{[]string{"importe 123456.00 inválido"}, []string{}}, // 6 dígitos no es un código
	}
	for _, c := range cases {
		got := CodigosSUNAT(c.in)
		if got == nil || !slices.Equal(got, c.want) {
			t.Errorf("CodigosSUNAT(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}
