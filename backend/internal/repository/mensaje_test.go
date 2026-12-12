package repository

import "testing"

func TestMensajeDe(t *testing.T) {
	cases := []struct{ codigo, sunat, want string }{
		{"2017", `{"faults":["otro","2017: El RUC no existe"]}`, "2017: El RUC no existe"},
		{"2800", `{"faults":["{\"code\":\"2800\",\"message\":\"Tipo de documento\"}"]}`, "2800: Tipo de documento"},
		{"4252", `{"notas":["sin código visible"]}`, "sin código visible"}, // un solo mensaje: es el suyo
		{"2339", `{"faults":["2335: alterado","2336: corto"]}`, ""},      // varios y ninguno lo nombra: no se atribuye otro
		{"2017", `no es json`, ""},
	}
	for _, c := range cases {
		if got := mensajeDe(c.codigo, []byte(c.sunat)); got != c.want {
			t.Errorf("mensajeDe(%s, %s) = %q, want %q", c.codigo, c.sunat, got, c.want)
		}
	}
}
