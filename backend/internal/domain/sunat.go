package domain

import (
	"encoding/json"
	"regexp"
	"strings"
)

var (
	codigoRe     = regexp.MustCompile(`(?:^|\D)(\d{4})(?:\D|$)`)
	codigoValido = regexp.MustCompile(`^\d{4}$`)
	fechaRe      = regexp.MustCompile(`\d{4}[-/.]\d{1,2}[-/.]\d{1,2}|\d{1,2}[-/.]\d{1,2}[-/.]\d{4}`) // un año no es un código
)

// CodigosSUNAT extrae los códigos de 4 dígitos de los faults/notes de SUNAT (JSON con "code", "2017: msg" o un
// código suelto en el texto), sin duplicados y en orden de aparición. Nunca devuelve nil.
func CodigosSUNAT(msgs []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, m := range msgs {
		c := CodigoJSON(m)
		if !codigoValido.MatchString(c) {
			c = ""
			if sm := codigoRe.FindStringSubmatch(fechaRe.ReplaceAllString(m, " ")); sm != nil {
				c = sm[1]
			}
		}
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// CodigoJSON extrae "code" del cuerpo de error de APISUNAT ({"code":"1033","message":...}); acepta string o
// número y no lo valida. "" si m no es ese JSON.
func CodigoJSON(m string) string {
	if !strings.HasPrefix(strings.TrimSpace(m), "{") {
		return ""
	}
	var e struct {
		Code json.RawMessage `json:"code"`
	}
	if json.Unmarshal([]byte(m), &e) != nil || len(e.Code) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(e.Code, &s) == nil {
		return s
	}
	return string(e.Code)
}

// MensajeSUNAT vuelve legible un mensaje de SUNAT: el JSON {"code","message"} de un rechazo de APISUNAT pasa a
// "code: message"; cualquier otro texto queda igual.
func MensajeSUNAT(m string) string {
	var e struct {
		Message string `json:"message"`
	}
	c := CodigoJSON(m)
	if c == "" || json.Unmarshal([]byte(m), &e) != nil || e.Message == "" {
		return m
	}
	return c + ": " + e.Message
}

// MensajesSUNAT aplica MensajeSUNAT a cada mensaje.
func MensajesSUNAT(ms []string) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = MensajeSUNAT(m)
	}
	return out
}
