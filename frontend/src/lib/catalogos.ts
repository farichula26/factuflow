import type { EstadoCPE } from './types';

export const TIPOS_COMPROBANTE: Record<string, string> = {
	'01': 'Factura',
	'03': 'Boleta de venta',
	'07': 'Nota de crédito',
	'08': 'Nota de débito'
};

export const AFECTACIONES_IGV: Record<string, string> = {
	'10': 'Gravado (18%)',
	'17': 'Gravado IVAP (4%)',
	'20': 'Exonerado',
	'30': 'Inafecto',
	'40': 'Exportación'
};

// Catálogo 07, operaciones gratuitas: no suman al total (valor referencial).
export const AFECTACIONES_GRATUITAS: Record<string, string> = {
	'11': 'Gravado - Retiro por premio',
	'12': 'Gravado - Retiro por donación',
	'13': 'Gravado - Retiro',
	'14': 'Gravado - Retiro por publicidad',
	'15': 'Gravado - Bonificación',
	'16': 'Gravado - Entrega a trabajadores',
	'21': 'Exonerado - Transferencia gratuita',
	'31': 'Inafecto - Bonificación',
	'32': 'Inafecto - Retiro',
	'33': 'Inafecto - Muestras médicas',
	'34': 'Inafecto - Convenio colectivo',
	'35': 'Inafecto - Premio',
	'36': 'Inafecto - Publicidad'
};

export const esGratuita = (af: string) => af in AFECTACIONES_GRATUITAS;
export const gratuitaGravada = (af: string) => af >= '11' && af <= '16';

// Catálogo 08
export const SISTEMAS_ISC: Record<string, string> = {
	'01': 'Al valor',
	'02': 'Monto fijo',
	'03': 'Precio de venta al público'
};

export const TASA_ICBPER = '0.50';
export const TASA_IVAP = '0.04';
export const FACTOR_ISC_PRECIO_PUBLICO = '0.847';

// Catálogo 09 (motivos soportados en FactuFlow)
export const MOTIVOS_NC: Record<string, string> = {
	'01': 'Anulación de la operación',
	'02': 'Anulación por error en el RUC',
	'03': 'Corrección por error en la descripción',
	'04': 'Descuento global',
	'05': 'Descuento por ítem',
	'06': 'Devolución total',
	'07': 'Devolución por ítem',
	'08': 'Bonificación',
	'09': 'Disminución en el valor',
	'10': 'Otros conceptos',
	'11': 'Ajustes de operaciones de exportación',
	'12': 'Ajustes afectos al IVAP',
	'13': 'Corrección del monto neto pendiente y/o cuotas'
};

// Catálogo 10 (motivos soportados en FactuFlow)
export const MOTIVOS_ND: Record<string, string> = {
	'01': 'Intereses por mora',
	'02': 'Aumento en el valor',
	'03': 'Penalidades / otros conceptos',
	'11': 'Ajustes de operaciones de exportación'
};

// Catálogo 06
export const TIPOS_DOC_IDENTIDAD: Record<string, string> = {
	'6': 'RUC',
	'1': 'DNI',
	'0': 'Sin doc. (< S/ 700) / no domiciliado',
	'4': 'Carnet de extranjería',
	'7': 'Pasaporte',
	A: 'Cédula diplomática'
};

// Catálogo 54: bienes y servicios sujetos a detracción (44 códigos oficiales SUNAT)
export const CODIGOS_DETRACCION: { codigo: string; descripcion: string; porcentaje: string }[] = [
	{ codigo: '001', descripcion: 'Azúcar y melaza de caña', porcentaje: '10' },
	{ codigo: '002', descripcion: 'Arroz', porcentaje: '3.85' },
	{ codigo: '003', descripcion: 'Alcohol etílico', porcentaje: '10' },
	{ codigo: '004', descripcion: 'Recursos hidrobiológicos', porcentaje: '4' },
	{ codigo: '005', descripcion: 'Maíz amarillo duro', porcentaje: '4' },
	{ codigo: '007', descripcion: 'Caña de azúcar', porcentaje: '10' },
	{ codigo: '008', descripcion: 'Madera', porcentaje: '4' },
	{ codigo: '009', descripcion: 'Arena y piedra.', porcentaje: '10' },
	{ codigo: '010', descripcion: 'Residuos, subproductos, desechos, recortes y desperdicios', porcentaje: '15' },
	{ codigo: '011', descripcion: 'Bienes gravados con el IGV, o renuncia a la exoneración', porcentaje: '10' },
	{ codigo: '012', descripcion: 'Intermediación laboral y tercerización', porcentaje: '12' },
	{ codigo: '013', descripcion: 'Animales vivos', porcentaje: '10' },
	{ codigo: '014', descripcion: 'Carnes y despojos comestibles', porcentaje: '4' },
	{ codigo: '015', descripcion: 'Abonos, cueros y pieles de origen animal', porcentaje: '10' },
	{ codigo: '016', descripcion: 'Aceite de pescado', porcentaje: '10' },
	{ codigo: '017', descripcion: 'Harina, polvo y “pellets” de pescado y otros acuáticos', porcentaje: '4' },
	{ codigo: '019', descripcion: 'Arrendamiento de bienes muebles', porcentaje: '10' },
	{ codigo: '020', descripcion: 'Mantenimiento y reparación de bienes muebles', porcentaje: '12' },
	{ codigo: '021', descripcion: 'Movimiento de carga', porcentaje: '10' },
	{ codigo: '022', descripcion: 'Otros servicios empresariales', porcentaje: '12' },
	{ codigo: '023', descripcion: 'Leche', porcentaje: '4' },
	{ codigo: '024', descripcion: 'Comisión mercantil', porcentaje: '10' },
	{ codigo: '025', descripcion: 'Fabricación de bienes por encargo', porcentaje: '10' },
	{ codigo: '026', descripcion: 'Servicio de transporte de personas', porcentaje: '10' },
	{ codigo: '027', descripcion: 'Servicio de transporte de carga', porcentaje: '4' },
	{ codigo: '028', descripcion: 'Transporte de pasajeros', porcentaje: '10' },
	{ codigo: '030', descripcion: 'Contratos de construcción', porcentaje: '4' },
	{ codigo: '031', descripcion: 'Oro gravado con el IGV', porcentaje: '10' },
	{ codigo: '032', descripcion: 'Paprika y otros frutos de los géneros capsicum o pimienta', porcentaje: '10' },
	{ codigo: '034', descripcion: 'Minerales metálicos no auríferos', porcentaje: '10' },
	{ codigo: '035', descripcion: 'Bienes exonerados del IGV', porcentaje: '1.5' },
	{ codigo: '036', descripcion: 'Oro y demás minerales metálicos exonerados del IGV', porcentaje: '1.5' },
	{ codigo: '037', descripcion: 'Demás servicios gravados con el IGV', porcentaje: '12' },
	{ codigo: '038', descripcion: 'Espectáculos públicos gravados con el IGV', porcentaje: '10' },
	{ codigo: '039', descripcion: 'Minerales no metálicos', porcentaje: '10' },
	{ codigo: '040', descripcion: 'Bien inmueble gravado con IGV', porcentaje: '4' },
	{ codigo: '041', descripcion: 'Plomo', porcentaje: '15' },
	{ codigo: '042', descripcion: 'Ladrillos de construcción y similares de cerámica', porcentaje: '10' },
	{ codigo: '043', descripcion: 'Estructuras metálicas para la construcción', porcentaje: '10' },
	{ codigo: '044', descripcion: 'Servicio de beneficio de minerales metálicos gravado con IGV', porcentaje: '10' },
	{ codigo: '045', descripcion: 'Minerales de oro y sus concentrados gravados con IGV', porcentaje: '10' },
	{ codigo: '046', descripcion: 'Cobre gravado con el IGV', porcentaje: '10' },
	{ codigo: '047', descripcion: 'Plata gravada con el IGV', porcentaje: '10' },
	{ codigo: '099', descripcion: 'Ley 30737', porcentaje: '10' }
];

// Catálogo 53: percepciones
export const CODIGOS_PERCEPCION: { codigo: string; descripcion: string; porcentaje: string }[] = [
	{ codigo: '51', descripcion: 'Percepción venta interna (2%)', porcentaje: '2' },
	{ codigo: '52', descripcion: 'Percepción combustibles (1%)', porcentaje: '1' },
	{ codigo: '53', descripcion: 'Percepción agente (0.5%)', porcentaje: '0.5' }
];

// Catálogo 59: medios de pago (completo SUNAT)
export const MEDIOS_PAGO: Record<string, string> = {
	'001': 'Depósito en cuenta',
	'002': 'Giro',
	'003': 'Transferencia de fondos',
	'004': 'Orden de pago',
	'005': 'Tarjeta de débito',
	'006': 'Tarjeta de crédito emitida en el país por empresa del sistema financiero',
	'007': 'Cheques con cláusula NO NEGOCIABLE / INTRANSFERIBLES',
	'008': 'Efectivo, sin obligación de usar medio de pago',
	'009': 'Efectivo, en los demás casos',
	'010': 'Medios de pago usados en comercio exterior',
	'011': 'Documentos EDPYMES / cooperativas de ahorro y crédito',
	'012': 'Tarjeta de crédito no perteneciente al sistema financiero',
	'013': 'Tarjetas de crédito emitidas en el exterior no domiciliadas',
	'101': 'Transferencias – Comercio exterior',
	'102': 'Cheques bancarios - Comercio exterior',
	'103': 'Orden de pago simple - Comercio exterior',
	'104': 'Orden de pago documentario - Comercio exterior',
	'105': 'Remesa simple - Comercio exterior',
	'106': 'Remesa documentaria - Comercio exterior',
	'107': 'Carta de crédito simple - Comercio exterior',
	'108': 'Carta de crédito documentario - Comercio exterior',
	'999': 'Otros medios de pago'
};

// Catálogo 03: unidades comerciales habituales (el backend valida las 2,117 unidades UN/ECE Rec 20)
export const UNIDADES_MEDIDA: { codigo: string; nombre: string }[] = [
	{ codigo: 'NIU', nombre: 'NIU — Unidad (bienes)' },
	{ codigo: 'ZZ', nombre: 'ZZ — Servicio' },
	{ codigo: 'KGM', nombre: 'KGM — Kilogramo' },
	{ codigo: 'GRM', nombre: 'GRM — Gramo' },
	{ codigo: 'TNE', nombre: 'TNE — Tonelada métrica' },
	{ codigo: 'LTR', nombre: 'LTR — Litro' },
	{ codigo: 'MLT', nombre: 'MLT — Mililitro' },
	{ codigo: 'GLL', nombre: 'GLL — Galón US' },
	{ codigo: 'MTR', nombre: 'MTR — Metro' },
	{ codigo: 'CMT', nombre: 'CMT — Centímetro' },
	{ codigo: 'MTK', nombre: 'MTK — Metro cuadrado' },
	{ codigo: 'MTQ', nombre: 'MTQ — Metro cúbico' },
	{ codigo: 'BX', nombre: 'BX — Caja' },
	{ codigo: 'PK', nombre: 'PK — Paquete' },
	{ codigo: 'BG', nombre: 'BG — Bolsa' },
	{ codigo: 'BO', nombre: 'BO — Botella' },
	{ codigo: 'CJ', nombre: 'CJ — Cono / cartucho' },
	{ codigo: 'CT', nombre: 'CT — Cartón' },
	{ codigo: 'DZN', nombre: 'DZN — Docena' },
	{ codigo: 'PR', nombre: 'PR — Par' },
	{ codigo: 'SET', nombre: 'SET — Juego' },
	{ codigo: 'HUR', nombre: 'HUR — Hora' },
	{ codigo: 'DAY', nombre: 'DAY — Día' },
	{ codigo: 'MON', nombre: 'MON — Mes' },
	{ codigo: 'ANN', nombre: 'ANN — Año' },
	{ codigo: 'MIL', nombre: 'MIL — Millar' },
	{ codigo: 'CEN', nombre: 'CEN — Ciento' }
];

const RUC_PESOS = [5, 4, 3, 2, 7, 6, 5, 4, 3, 2];
const RUC_PREFIJOS = new Set(['10', '15', '16', '17', '20']);

export function validarRUC(ruc: string): boolean {
	if (!/^\d{11}$/.test(ruc)) return false;
	if (!RUC_PREFIJOS.has(ruc.slice(0, 2))) return false;
	let sum = 0;
	for (let i = 0; i < 10; i++) {
		sum += Number(ruc[i]) * RUC_PESOS[i];
	}
	const check = (11 - (sum % 11)) % 10;
	return Number(ruc[10]) === check;
}

export function plazoMaximoDias(tipo: string): number {
	return tipo === '01' ? 3 : 7;
}

export const CODIGOS_COMP_VALIDACION: Record<string, string> = {
	'01': 'Factura',
	'03': 'Boleta de venta',
	'04': 'Liquidación de compra',
	'07': 'Nota de crédito',
	'08': 'Nota de débito',
	R1: 'Recibo por honorarios',
	R7: 'Nota de crédito de recibos'
};

// Bandejas de /comprobantes: agrupaciones de estados (la cuarentena es lo que necesita a una persona).
export const BANDEJAS = [
	{ id: 'por-procesar', label: 'Por procesar', estados: ['ENCOLADO'] },
	{ id: 'en-curso', label: 'En curso', estados: ['ENVIANDO', 'PENDIENTE'] },
	{ id: 'procesados', label: 'Procesados', estados: ['ACEPTADO', 'RECHAZADO'] },
	{ id: 'cuarentena', label: 'Cuarentena', estados: ['ERROR', 'EXCEPCION', 'DLQ'] }
] as const;

export type BandejaId = (typeof BANDEJAS)[number]['id'] | 'todas';

// Un CPE reprocesado más de estas veces se marca para buscar la causa común (mismo umbral que el backend).
export const UMBRAL_REPROCESOS = 3;

export function badgeClassEstado(estado: EstadoCPE | string): string {
	switch (estado) {
		case 'ACEPTADO':
			return 'badge badge-ok';
		case 'ENCOLADO':
		case 'ENVIANDO':
		case 'PENDIENTE':
			return 'badge badge-warn';
		case 'EXCEPCION':
			return 'badge badge-excep';
		case 'RECHAZADO':
		case 'ERROR':
		case 'DLQ':
			return 'badge badge-err';
		default:
			return 'badge badge-neutral';
	}
}

// Etiqueta de la baja de un CPE ACEPTADO: anulado, en proceso o fallida (se puede volver a pedir).
export function etiquetaBaja(estado: string | undefined): { texto: string; clase: string } | null {
	switch (estado) {
		case undefined:
		case '':
			return null;
		case 'ACEPTADO':
			return { texto: 'ANULADO', clase: 'badge badge-err' };
		case 'ENCOLADO':
		case 'ENVIANDO':
		case 'PENDIENTE':
			return { texto: 'BAJA EN PROCESO', clase: 'badge badge-warn' };
		default:
			return { texto: 'BAJA FALLIDA', clase: 'badge badge-excep' };
	}
}

export const PLAZO_BAJA_DIAS = 7;

export function badgeClassEstadoCp(codigo: string): string {
	switch (codigo) {
		case '1':
		case '3':
			return 'badge badge-ok';
		case '0':
		case '2':
		case '4':
			return 'badge badge-err';
		default:
			return 'badge badge-neutral';
	}
}
