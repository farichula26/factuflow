// Package casos define los comprobantes de prueba que cmd/sandbox envía a APISUNAT DESARROLLO y que
// ubl_test.go reconstruye contra los fixtures aceptados.
package casos

import (
	"time"

	"github.com/farid/factuflow/internal/domain"
	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func item(desc, cant, vu, desc2 string, af domain.Afectacion) domain.Item {
	it := domain.Item{Descripcion: desc, Unidad: "NIU", Cantidad: d(cant), ValorUnitario: d(vu), Afectacion: af}
	if desc2 != "" {
		it.Descuento = d(desc2)
	}
	return it
}

var clienteRUC = domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "CLIENTE DE PRUEBA S.A.C."}

// cuotas arma cuotas que vencen a +30, +60… días de la emisión.
func cuotas(fecha time.Time, montos ...string) []domain.Cuota {
	var cs []domain.Cuota
	for i, m := range montos {
		cs = append(cs, domain.Cuota{Numero: i + 1, Monto: d(m), Vencimiento: fecha.AddDate(0, 0, 30*(i+1))})
	}
	return cs
}

func servicio(desc string) []domain.Item {
	return []domain.Item{item(desc, "1", "1000.00", "", domain.AfectacionGravado)}
}

// Casos arma cada caso para la fecha de emisión dada. El sandbox los envía y ubl_test.go los compara con
// testdata/<caso>.json (el body que el sandbox dejó ACEPTADO).
var clienteExterior = domain.Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "FOREIGN CUSTOMER INC"}

func conICBPER(it domain.Item) domain.Item { it.ICBPER = true; return it }

func conISC(it domain.Item, isc domain.ISC) domain.Item { it.ISC = &isc; return it }

func exportado(desc, cant, vu string) domain.Item {
	it := item(desc, cant, vu, "", domain.AfectacionExportacion)
	it.CodigoSUNAT = "43211503"
	return it
}

var Casos = map[string]func(fecha time.Time) domain.Comprobante{
	"factura_gratuita": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PREMIO POR SORTEO", "1", "100.00", "", "11"), item("MUESTRA EXONERADA", "2", "50.00", "", "21")}}
	},
	"factura_bonificacion": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A", "2", "100.00", "", domain.AfectacionGravado), item("PRODUCTO A BONIFICADO", "1", "50.00", "", "15")}}
	},
	"factura_icbper": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A", "1", "100.00", "", domain.AfectacionGravado),
				conICBPER(item("BOLSA PLASTICA", "3", "0.10", "", domain.AfectacionGravado))}}
	},
	"factura_exportacion": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado",
			Cliente: clienteExterior, Items: []domain.Item{exportado("LAPTOP EXPORTADA", "2", "500.00")}}
	},
	"factura_ivap": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("ARROZ PILADO", "10", "100.00", "", domain.AfectacionIVAP)}}
	},
	"factura_isc_01": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{conISC(item("BEBIDA AZUCARADA", "1", "100.00", "", domain.AfectacionGravado), domain.ISC{Sistema: "01", Tasa: d("17")})}}
	},
	"factura_isc_02": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{conISC(item("CERVEZA", "2", "50.00", "", domain.AfectacionGravado), domain.ISC{Sistema: "02", MontoFijo: d("2.00")})}}
	},
	"factura_isc_03": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{conISC(item("CIGARRILLOS", "1", "100.00", "", domain.AfectacionGravado), domain.ISC{Sistema: "03", Tasa: d("10"), PrecioPublico: d("150")})}}
	},
	// Deduce el anticipo pagado con la factura F001-25 (fixture factura_gravado_simple, ACEPTADO).
	"factura_anticipo": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Anticipos: []domain.Anticipo{{Tipo: "02", Serie: "F001", Correlativo: 25, Valor: d("250.00"), Afectacion: domain.AfectacionGravado}},
			Items:     servicio("SALDO DEL SERVICIO CON ANTICIPO")}
	},
	// Reprograma las cuotas de la factura al crédito F001-26 (fixture credito_cuotas).
	"nota_credito_13": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Moneda: "PEN", FormaPago: "Credito", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 26, MotivoCodigo: "13"},
			Cuotas:     cuotas(fecha, "590.00", "590.00"),
			Items:      []domain.Item{item("CORRECCION DEL CRONOGRAMA DE CUOTAS", "1", "0", "", domain.AfectacionGravado)}}
	},
	// Ajusta la exportación F001-37 (fixture factura_exportacion).
	"nota_credito_exportacion_11": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado",
			Cliente:    clienteExterior,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 37, MotivoCodigo: "11"},
			Items:      []domain.Item{exportado("AJUSTE DE PRECIO EXPORTACION", "1", "100.00")}}
	},
	"nota_debito_exportacion_11": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaDebito, Serie: "FD01", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado",
			Cliente:    clienteExterior,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 37, MotivoCodigo: "11"},
			Items:      []domain.Item{exportado("AJUSTE AL ALZA EXPORTACION", "1", "50.00")}}
	},
	// Ajusta la factura IVAP F001-38 (fixture factura_ivap).
	"nota_credito_ivap_12": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 38, MotivoCodigo: "12"},
			Items:      []domain.Item{item("AJUSTE ARROZ PILADO", "1", "100.00", "", domain.AfectacionIVAP)}}
	},
	"retencion_usd": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado", Cliente: clienteRUC,
			Retencion: &domain.Retencion{Porcentaje: d("3")}, Items: servicio("SERVICIO SUJETO A RETENCION EN USD")}
	},
	"credito_cuotas": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Credito", Cliente: clienteRUC,
			Cuotas: cuotas(fecha, "500.00", "680.00"), Items: servicio("SERVICIO AL CREDITO")}
	},
	"detraccion": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Credito", Cliente: clienteRUC,
			// Cuenta BN ficticia: el sandbox no la valida contra el Banco de la Nación.
			Detraccion: &domain.Detraccion{Codigo: "037", Porcentaje: d("12"), CuentaBN: "00-000-000000", MedioPago: "001"},
			Cuotas:     cuotas(fecha, "500.00", "538.00"), Items: servicio("SERVICIO SUJETO A DETRACCION")}
	},
	"retencion": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Retencion: &domain.Retencion{Porcentaje: d("3")}, Items: servicio("SERVICIO SUJETO A RETENCION")}
	},
	"percepcion": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Percepcion: &domain.Percepcion{Codigo: "51", Porcentaje: d("2")}, Items: servicio("PRODUCTO SUJETO A PERCEPCION")}
	},
	"nota_credito": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaCredito, Serie: "FC01", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 1, MotivoCodigo: "01"},
			Items:      []domain.Item{item("PRODUCTO A", "2", "100.00", "", domain.AfectacionGravado), item("PRODUCTO B", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"nota_debito": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoNotaDebito, Serie: "FD01", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Referencia: &domain.Referencia{Tipo: domain.TipoFactura, Serie: "F001", Correlativo: 2, MotivoCodigo: "02"},
			Items:      []domain.Item{item("AUMENTO EN EL VALOR", "1", "10.00", "", domain.AfectacionGravado)}}
	},
	"cantidad_fraccional": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A GRANEL", "2.5", "33.333333", "", domain.AfectacionGravado)}}
	},
	"caracteres_xml": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "6", NumDoc: "20100066603", Nombre: "A & B <S.A.C.>"},
			Items:   []domain.Item{item("CAÑO PVC CODO 90°", "1", "10.00", "", domain.AfectacionGravado)}}
	},
	"boleta_sin_doc": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "0", NumDoc: "-", Nombre: "CLIENTES VARIOS"},
			Items:   []domain.Item{item("VENTA MENOR", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"factura_gravado_simple": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			Items: []domain.Item{item("PRODUCTO A", "2", "100.00", "", domain.AfectacionGravado), item("PRODUCTO B", "1", "50.00", "", domain.AfectacionGravado)}}
	},
	"boleta_gravado": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "CLIENTE BOLETA"},
			Items:   []domain.Item{item("SERVICIO", "1", "100.00", "", domain.AfectacionGravado)}}
	},
	"boleta_mixta": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "CLIENTE BOLETA"},
			Items: []domain.Item{item("GRAVADO", "1", "100.00", "", domain.AfectacionGravado),
				item("EXONERADO", "1", "40.00", "", domain.AfectacionExonerado), item("INAFECTO", "1", "20.00", "", domain.AfectacionInafecto)}}
	},
	"boleta_exonerada": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoBoleta, Serie: "B001", Moneda: "PEN", FormaPago: "Contado",
			Cliente: domain.Cliente{TipoDoc: "1", NumDoc: "12345678", Nombre: "CLIENTE BOLETA"},
			Items:   []domain.Item{item("LIBRO EXONERADO", "1", "40.00", "", domain.AfectacionExonerado)}}
	},
	"mixto_descuentos": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "PEN", FormaPago: "Contado", Cliente: clienteRUC,
			DescuentoGlobal: d("10.00"),
			Items: []domain.Item{item("GRAVADO CON DESCUENTO", "1", "100.00", "10.00", domain.AfectacionGravado),
				item("EXONERADO", "1", "100.00", "", domain.AfectacionExonerado), item("INAFECTO", "1", "50.00", "", domain.AfectacionInafecto)}}
	},
	"usd": func(fecha time.Time) domain.Comprobante {
		return domain.Comprobante{Tipo: domain.TipoFactura, Serie: "F001", Moneda: "USD", TipoCambio: d("3.750"), FormaPago: "Contado",
			Cliente: clienteRUC, Items: []domain.Item{item("PRODUCTO USD", "2", "50.00", "", domain.AfectacionGravado)}}
	},
}
