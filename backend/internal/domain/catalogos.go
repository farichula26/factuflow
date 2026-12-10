package domain

import "github.com/shopspring/decimal"

var TiposComprobante = map[string]string{
	"01": "Factura", "03": "Boleta de venta", "07": "Nota de crédito", "08": "Nota de débito",
}

var Afectaciones = map[string]string{"10": "Gravado", "20": "Exonerado", "30": "Inafecto"}

// Catálogo 09
var MotivosNC = map[string]string{
	"01": "Anulación de la operación", "02": "Anulación por error en el RUC",
	"03": "Corrección por error en la descripción", "04": "Descuento global",
	"05": "Descuento por ítem", "06": "Devolución total", "07": "Devolución por ítem",
	"08": "Bonificación", "09": "Disminución en el valor", "10": "Otros conceptos",
	"11": "Ajustes de operaciones de exportación", "12": "Ajustes afectos al IVAP",
	"13": "Corrección del monto neto pendiente de pago y/o cuotas",
}

// Catálogo 10
var MotivosND = map[string]string{
	"01": "Intereses por mora", "02": "Aumento en el valor",
	"03": "Penalidades / otros conceptos", "11": "Ajustes de operaciones de exportación",
}

// Catálogo 06
var TiposDocIdentidad = map[string]string{
	"0": "Doc. trib. no dom. sin RUC", "1": "DNI", "4": "Carnet de extranjería",
	"6": "RUC", "7": "Pasaporte", "A": "Cédula diplomática de identidad",
}

// Catálogo 54: código → descripción
var CodigosDetraccion = map[string]string{
	"037": "Demás servicios gravados con el IGV", "022": "Otros servicios empresariales",
	"030": "Contratos de construcción", "020": "Mantenimiento y reparación de bienes muebles",
	"019": "Arrendamiento de bienes", "012": "Intermediación laboral y tercerización",
}

// Porcentaje por defecto (en %) de cada código de detracción.
var PorcentajeDetraccion = map[string]decimal.Decimal{
	"037": decimal.NewFromInt(12), "022": decimal.NewFromInt(12), "030": decimal.NewFromInt(4),
	"020": decimal.NewFromInt(12), "019": decimal.NewFromInt(10), "012": decimal.NewFromInt(12),
}

// Catálogo 53: código → descripción
var CodigosPercepcion = map[string]string{
	"51": "Percepción venta interna 2%", "52": "Percepción combustibles 1%", "53": "Percepción agente 0.5%",
}

// Porcentaje por defecto (en %) de cada código de percepción.
var PorcentajePercepcion = map[string]decimal.Decimal{
	"51": decimal.NewFromInt(2), "52": decimal.NewFromInt(1), "53": decimal.RequireFromString("0.5"),
}

// Catálogo 59: medios de pago (detracción)
var MediosPago = map[string]string{
	"001": "Depósito en cuenta",
	"003": "Transferencia de fondos",
	"005": "Tarjeta de débito",
	"006": "Tarjeta de crédito",
	"008": "Efectivo",
	"999": "Otros medios de pago",
}

// Catálogos del servicio web Consulta Integrada SUNAT (Manual v2.0)
var CodigosCompValidacion = map[string]string{
	"01": "Factura",
	"03": "Boleta de venta",
	"04": "Liquidación de compra",
	"07": "Nota de crédito",
	"08": "Nota de débito",
	"R1": "Recibo por honorarios",
	"R7": "Nota de crédito de recibos",
}

var EstadosComprobanteSUNAT = map[string]string{
	"0": "NO EXISTE",
	"1": "ACEPTADO",
	"2": "ANULADO",
	"3": "AUTORIZADO",
	"4": "NO AUTORIZADO",
}

var EstadosRucSUNAT = map[string]string{
	"00": "ACTIVO",
	"01": "BAJA PROVISIONAL",
	"02": "BAJA PROV. POR OFICIO",
	"03": "SUSPENSION TEMPORAL",
	"10": "BAJA DEFINITIVA",
	"11": "BAJA DE OFICIO",
	"22": "INHABILITADO-VENT.UNICA",
}

var CondicionesDomicilioSUNAT = map[string]string{
	"00": "HABIDO",
	"09": "PENDIENTE",
	"11": "POR VERIFICAR",
	"12": "NO HABIDO",
	"20": "NO HALLADO",
}
