package domain

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

var (
	unidades = []string{"", "UNO", "DOS", "TRES", "CUATRO", "CINCO", "SEIS", "SIETE", "OCHO", "NUEVE",
		"DIEZ", "ONCE", "DOCE", "TRECE", "CATORCE", "QUINCE", "DIECISEIS", "DIECISIETE", "DIECIOCHO", "DIECINUEVE",
		"VEINTE", "VEINTIUNO", "VEINTIDOS", "VEINTITRES", "VEINTICUATRO", "VEINTICINCO", "VEINTISEIS",
		"VEINTISIETE", "VEINTIOCHO", "VEINTINUEVE"}
	decenas = []string{"", "", "", "TREINTA", "CUARENTA", "CINCUENTA", "SESENTA", "SETENTA", "OCHENTA", "NOVENTA"}
	cientos = []string{"", "CIENTO", "DOSCIENTOS", "TRESCIENTOS", "CUATROCIENTOS", "QUINIENTOS",
		"SEISCIENTOS", "SETECIENTOS", "OCHOCIENTOS", "NOVECIENTOS"}
	monedasLetras = map[string]string{"PEN": "SOLES", "USD": "DOLARES AMERICANOS"}
)

// menorMil escribe 1..999.
func menorMil(n int64) string {
	if n == 100 {
		return "CIEN"
	}
	var p []string
	if n >= 100 {
		p = append(p, cientos[n/100])
		n %= 100
	}
	switch {
	case n >= 30:
		s := decenas[n/10]
		if n%10 > 0 {
			s += " Y " + unidades[n%10]
		}
		p = append(p, s)
	case n > 0:
		p = append(p, unidades[n])
	}
	return strings.Join(p, " ")
}

func enteroEnLetras(n int64) string {
	if n == 0 {
		return "CERO"
	}
	var p []string
	if mill := n / 1_000_000; mill == 1 {
		p = append(p, "UN MILLON")
	} else if mill > 1 {
		p = append(p, apocopeUno(enteroEnLetras(mill))+" MILLONES")
	}
	resto := n % 1_000_000
	if miles := resto / 1000; miles == 1 {
		p = append(p, "MIL")
	} else if miles > 1 {
		p = append(p, apocopeUno(menorMil(miles))+" MIL")
	}
	if r := resto % 1000; r > 0 {
		p = append(p, menorMil(r))
	}
	return strings.Join(p, " ")
}

// apocopeUno: "VEINTIUNO" → "VEINTIUN" delante de MIL/MILLONES.
func apocopeUno(s string) string {
	if strings.HasSuffix(s, "UNO") {
		return strings.TrimSuffix(s, "O")
	}
	return s
}

// MontoEnLetras escribe el monto para la leyenda 1000: "DOSCIENTOS NOVENTA Y CINCO CON 00/100 SOLES".
func MontoEnLetras(m decimal.Decimal, moneda string) string {
	m = m.Round(2)
	entero := m.Truncate(0)
	cent := m.Sub(entero).Shift(2).IntPart()
	nombre, ok := monedasLetras[moneda]
	if !ok {
		nombre = moneda
	}
	return fmt.Sprintf("%s CON %02d/100 %s", enteroEnLetras(entero.IntPart()), cent, nombre)
}
