package domain

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

//go:embed sunatdata/catalogo_03_unidades.json
var catalogo03JSON []byte

// Catálogo 03: códigos UN/ECE Rec 20 válidos en SUNAT (código → descripción).
var UnidadesMedida map[string]string

func init() {
	if err := json.Unmarshal(catalogo03JSON, &UnidadesMedida); err != nil {
		panic(fmt.Sprintf("catalogo_03_unidades.json inválido: %v", err))
	}
}

// UnidadMedidaValida verifica si u pertenece al Catálogo 03 de SUNAT.
func UnidadMedidaValida(u string) bool {
	_, ok := UnidadesMedida[strings.TrimSpace(u)]
	return ok
}

// DescripcionUnidad devuelve la descripción del código Catálogo 03 o "" si no existe.
func DescripcionUnidad(u string) string {
	return UnidadesMedida[strings.TrimSpace(u)]
}

var TiposComprobante = map[string]string{
	"01": "Factura", "03": "Boleta de venta", "07": "Nota de crédito", "08": "Nota de débito",
}

var Afectaciones = map[string]string{
	"10": "Gravado - Operación onerosa", "11": "Gravado - Retiro por premio", "12": "Gravado - Retiro por donación",
	"13": "Gravado - Retiro", "14": "Gravado - Retiro por publicidad", "15": "Gravado - Bonificaciones",
	"16": "Gravado - Retiro por entrega a trabajadores", "17": "Gravado - IVAP",
	"20": "Exonerado - Operación onerosa", "21": "Exonerado - Transferencia gratuita",
	"30": "Inafecto - Operación onerosa", "31": "Inafecto - Retiro por bonificación", "32": "Inafecto - Retiro",
	"33": "Inafecto - Retiro por muestras médicas", "34": "Inafecto - Retiro por convenio colectivo",
	"35": "Inafecto - Retiro por premio", "36": "Inafecto - Retiro por publicidad",
	"40": "Exportación de bienes o servicios",
}

// Catálogo 08: sistemas de cálculo del ISC.
var SistemasISC = map[string]string{"01": "Sistema al valor", "02": "Aplicación del monto fijo", "03": "Sistema de precios de venta al público"}

// Catálogo 12 (documentos de anticipo): factura o boleta emitida por anticipos.
var TiposAnticipo = map[string]string{"02": "Factura emitida por anticipos", "03": "Boleta de venta emitida por anticipos"}

var (
	// TasaICBPER: S/ por bolsa desde 2023 (Ley 30884). shortcut: monto fijo, pasar a tabla por año si la ley lo cambia.
	TasaICBPER = decimal.RequireFromString("0.50")
	TasaIVAP   = decimal.RequireFromString("0.04")
	// FactorISCPrecioPublico: base del ISC en el sistema 03 = precio de venta al público × 0.847 (TUO IGV-ISC, art. 56).
	FactorISCPrecioPublico = decimal.RequireFromString("0.847")
)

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

// Catálogo 54: código → descripción (44 bienes y servicios sujetos a SPOT).
var CodigosDetraccion = map[string]string{
	"001": "Azúcar y melaza de caña",
	"002": "Arroz",
	"003": "Alcohol etílico",
	"004": "Recursos hidrobiológicos",
	"005": "Maíz amarillo duro",
	"007": "Caña de azúcar",
	"008": "Madera",
	"009": "Arena y piedra.",
	"010": "Residuos, subproductos, desechos, recortes y desperdicios",
	"011": "Bienes gravados con el IGV, o renuncia a la exoneración",
	"012": "Intermediación laboral y tercerización",
	"013": "Animales vivos",
	"014": "Carnes y despojos comestibles",
	"015": "Abonos, cueros y pieles de origen animal",
	"016": "Aceite de pescado",
	"017": "Harina, polvo y “pellets” de pescado, crustáceos, moluscos y demás invertebrados acuáticos",
	"019": "Arrendamiento de bienes muebles",
	"020": "Mantenimiento y reparación de bienes muebles",
	"021": "Movimiento de carga",
	"022": "Otros servicios empresariales",
	"023": "Leche",
	"024": "Comisión mercantil",
	"025": "Fabricación de bienes por encargo",
	"026": "Servicio de transporte de personas",
	"027": "Servicio de transporte de carga",
	"028": "Transporte de pasajeros",
	"030": "Contratos de construcción",
	"031": "Oro gravado con el IGV",
	"032": "Paprika y otros frutos de los generos capsicum o pimienta",
	"034": "Minerales metálicos no auríferos",
	"035": "Bienes exonerados del IGV",
	"036": "Oro y demás minerales metálicos exonerados del IGV",
	"037": "Demás servicios gravados con el IGV",
	"038": "Espectáculos públicos gravados con el IGV",
	"039": "Minerales no metálicos",
	"040": "Bien inmueble gravado con IGV",
	"041": "Plomo",
	"042": "Ladrillos de construcción, bovedillas, cubrevigas y artículos similares, de cerámica",
	"043": "Estructuras metálicas para la construcción",
	"044": "Servicio de beneficio de minerales metálicos gravado con el IGV",
	"045": "Minerales de oro y sus concentrados gravados con el IGV",
	"046": "Cobre gravado con el IGV",
	"047": "Plata gravada con el IGV",
	"099": "Ley 30737",
}

// Porcentaje por defecto (en %) de cada código de detracción.
var PorcentajeDetraccion = map[string]decimal.Decimal{
	"001": decimal.NewFromInt(10),
	"002": decimal.RequireFromString("3.85"),
	"003": decimal.NewFromInt(10),
	"004": decimal.NewFromInt(4),
	"005": decimal.NewFromInt(4),
	"007": decimal.NewFromInt(10),
	"008": decimal.NewFromInt(4),
	"009": decimal.NewFromInt(10),
	"010": decimal.NewFromInt(15),
	"011": decimal.NewFromInt(10),
	"012": decimal.NewFromInt(12),
	"013": decimal.NewFromInt(10),
	"014": decimal.NewFromInt(4),
	"015": decimal.NewFromInt(10),
	"016": decimal.NewFromInt(10),
	"017": decimal.NewFromInt(4),
	"019": decimal.NewFromInt(10),
	"020": decimal.NewFromInt(12),
	"021": decimal.NewFromInt(10),
	"022": decimal.NewFromInt(12),
	"023": decimal.NewFromInt(4),
	"024": decimal.NewFromInt(10),
	"025": decimal.NewFromInt(10),
	"026": decimal.NewFromInt(10),
	"027": decimal.NewFromInt(4),
	"028": decimal.NewFromInt(10),
	"030": decimal.NewFromInt(4),
	"031": decimal.NewFromInt(10),
	"032": decimal.NewFromInt(10),
	"034": decimal.NewFromInt(10),
	"035": decimal.RequireFromString("1.5"),
	"036": decimal.RequireFromString("1.5"),
	"037": decimal.NewFromInt(12),
	"038": decimal.NewFromInt(10),
	"039": decimal.NewFromInt(10),
	"040": decimal.NewFromInt(4),
	"041": decimal.NewFromInt(15),
	"042": decimal.NewFromInt(10),
	"043": decimal.NewFromInt(10),
	"044": decimal.NewFromInt(10),
	"045": decimal.NewFromInt(10),
	"046": decimal.NewFromInt(10),
	"047": decimal.NewFromInt(10),
	"099": decimal.NewFromInt(10),
}

// Catálogo 53: código → descripción
var CodigosPercepcion = map[string]string{
	"51": "Percepción venta interna 2%", "52": "Percepción combustibles 1%", "53": "Percepción agente 0.5%",
}

// Porcentaje por defecto (en %) de cada código de percepción.
var PorcentajePercepcion = map[string]decimal.Decimal{
	"51": decimal.NewFromInt(2), "52": decimal.NewFromInt(1), "53": decimal.RequireFromString("0.5"),
}

// Catálogo 59: medios de pago (detracción y comprobantes)
var MediosPago = map[string]string{
	"001": "Depósito en cuenta",
	"002": "Giro",
	"003": "Transferencia de fondos",
	"004": "Orden de pago",
	"005": "Tarjeta de débito",
	"006": "Tarjeta de crédito emitida en el país por una empresa del sistema financiero",
	"007": `Cheques con la cláusula de "NO NEGOCIABLE", "INTRANSFERIBLES", "NO A LA ORDEN" u otra equivalente, a que se refiere el inciso g) del artículo 5° de la ley`,
	"008": "Efectivo, por operaciones en las que no existe obligación de utilizar medio de pago",
	"009": "Efectivo, en los demás casos",
	"010": "Medios de pago usados en comercio exterior",
	"011": "Documentos emitidos por las EDPYMES y las cooperativas de ahorro y crédito no autorizadas a captar depósitos del público",
	"012": "Tarjeta de crédito emitida en el país o en el exterior por una empresa no perteneciente al sistema financiero, cuyo objeto principal sea la emisión y administración de tarjetas de crédito",
	"013": "Tarjetas de crédito emitidas en el exterior por empresas bancarias o financieras no domiciliadas",
	"101": "Transferencias – Comercio exterior",
	"102": "Cheques bancarios - Comercio exterior",
	"103": "Orden de pago simple - Comercio exterior",
	"104": "Orden de pago documentario - Comercio exterior",
	"105": "Remesa simple - Comercio exterior",
	"106": "Remesa documentaria - Comercio exterior",
	"107": "Carta de crédito simple - Comercio exterior",
	"108": "Carta de crédito documentario - Comercio exterior",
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
