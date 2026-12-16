package domain

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed sunatdata/codigos_retorno.json
var codigosRetornoJSON []byte

var codigosRetorno map[string]string

func init() {
	if err := json.Unmarshal(codigosRetornoJSON, &codigosRetorno); err != nil {
		panic(fmt.Sprintf("codigos_retorno.json inválido: %v", err))
	}
}

var (
	codigoRe     = regexp.MustCompile(`(?:^|\D)(\d{4})(?:\D|$)`)
	codigoValido = regexp.MustCompile(`^\d{4}$`)
	fechaRe      = regexp.MustCompile(`\d{4}[-/.]\d{1,2}[-/.]\d{1,2}|\d{1,2}[-/.]\d{1,2}[-/.]\d{4}`) // un año no es un código
)

// NormalizarCodigoSUNAT limpia espacios y antepone '0' si el código numérico tiene 3 dígitos (p. ej. "100" → "0100").
func NormalizarCodigoSUNAT(code string) string {
	code = strings.TrimSpace(code)
	if len(code) == 3 && code[0] >= '0' && code[0] <= '9' && code[1] >= '0' && code[1] <= '9' && code[2] >= '0' && code[2] <= '9' {
		return "0" + code
	}
	return code
}

// DescripcionCodigoSUNAT devuelve la descripción oficial del Anexo VIII / tabla de códigos SUNAT, o "" si no existe.
func DescripcionCodigoSUNAT(code string) string {
	return codigosRetorno[NormalizarCodigoSUNAT(code)]
}

// TipoCodigoSUNAT clasifica un código de retorno SUNAT: "aceptado", "excepcion", "rechazo", "observacion" o "desconocido".
func TipoCodigoSUNAT(code string) string {
	norm := NormalizarCodigoSUNAT(code)
	if !codigoValido.MatchString(norm) {
		return "desconocido"
	}
	n, err := strconv.Atoi(norm)
	if err != nil {
		return "desconocido"
	}
	switch {
	case n == 0:
		return "aceptado"
	case n >= 100 && n <= 1999:
		return "excepcion"
	case n >= 2000 && n <= 3999:
		return "rechazo"
	case n >= 4000:
		return "observacion"
	default:
		return "desconocido"
	}
}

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
// "code: message"; si el mensaje o JSON solo trae un código oficial, lo enriquece con DescripcionCodigoSUNAT.
func MensajeSUNAT(m string) string {
	var e struct {
		Message string `json:"message"`
	}
	c := CodigoJSON(m)
	if c != "" {
		if json.Unmarshal([]byte(m), &e) == nil && e.Message != "" {
			return c + ": " + e.Message
		}
		if desc := DescripcionCodigoSUNAT(c); desc != "" {
			return NormalizarCodigoSUNAT(c) + ": " + desc
		}
		return m
	}
	trimmed := strings.TrimSpace(m)
	norm := NormalizarCodigoSUNAT(trimmed)
	if codigoValido.MatchString(norm) {
		if desc := DescripcionCodigoSUNAT(norm); desc != "" {
			return norm + ": " + desc
		}
	}
	return m
}

// MensajesSUNAT aplica MensajeSUNAT a cada mensaje.
func MensajesSUNAT(ms []string) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = MensajeSUNAT(m)
	}
	return out
}
