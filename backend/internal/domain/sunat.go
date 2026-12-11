package domain

import (
	"encoding/json"
	"regexp"
	"strings"
)

var codigoRe = regexp.MustCompile(`(?:^|\D)(\d{4})(?:\D|$)`)

// CodigosSUNAT extrae los códigos de 4 dígitos de los faults/notes de SUNAT (JSON con "code", "2017: msg" o un
// código suelto en el texto), sin duplicados y en orden de aparición. Nunca devuelve nil.
func CodigosSUNAT(msgs []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, m := range msgs {
		c := codigoJSON(m)
		if c == "" {
			if sm := codigoRe.FindStringSubmatch(m); sm != nil {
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

func codigoJSON(m string) string {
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
