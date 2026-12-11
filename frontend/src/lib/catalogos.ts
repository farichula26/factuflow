import type { EstadoCPE } from './types';

export const TIPOS_COMPROBANTE: Record<string, string> = {
	'01': 'Factura',
	'03': 'Boleta de venta',
	'07': 'Nota de crédito',
	'08': 'Nota de débito'
};

export const AFECTACIONES_IGV: Record<string, string> = {
	'10': 'Gravado (18%)',
	'20': 'Exonerado',
	'30': 'Inafecto'
};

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
	'10': 'Otros conceptos'
};

// Catálogo 10 (motivos soportados en FactuFlow)
export const MOTIVOS_ND: Record<string, string> = {
	'01': 'Intereses por mora',
	'02': 'Aumento en el valor',
	'03': 'Penalidades / otros conceptos'
};

// Catálogo 06
export const TIPOS_DOC_IDENTIDAD: Record<string, string> = {
	'6': 'RUC',
	'1': 'DNI',
	'0': 'Sin doc. (menor a S/ 700)',
	'4': 'Carnet de extranjería',
	'7': 'Pasaporte',
	A: 'Cédula diplomática'
};

// Catálogo 54: bienes y servicios sujetos a detracción
export const CODIGOS_DETRACCION: { codigo: string; descripcion: string; porcentaje: string }[] = [
	{ codigo: '037', descripcion: 'Demás servicios gravados con el IGV', porcentaje: '12' },
	{ codigo: '022', descripcion: 'Otros servicios empresariales', porcentaje: '12' },
	{ codigo: '030', descripcion: 'Contratos de construcción', porcentaje: '4' },
	{ codigo: '020', descripcion: 'Mantenimiento y reparación de bienes muebles', porcentaje: '12' },
	{ codigo: '019', descripcion: 'Arrendamiento de bienes', porcentaje: '10' },
	{ codigo: '012', descripcion: 'Intermediación laboral y tercerización', porcentaje: '12' }
];

// Catálogo 53: percepciones
export const CODIGOS_PERCEPCION: { codigo: string; descripcion: string; porcentaje: string }[] = [
	{ codigo: '51', descripcion: 'Percepción venta interna (2%)', porcentaje: '2' },
	{ codigo: '52', descripcion: 'Percepción combustibles (1%)', porcentaje: '1' },
	{ codigo: '53', descripcion: 'Percepción agente (0.5%)', porcentaje: '0.5' }
];

// Catálogo 59: medios de pago
export const MEDIOS_PAGO: Record<string, string> = {
	'001': 'Depósito en cuenta',
	'003': 'Transferencia de fondos',
	'005': 'Tarjeta de débito',
	'006': 'Tarjeta de crédito',
	'008': 'Efectivo',
	'999': 'Otros medios de pago'
};

export const UNIDADES_MEDIDA: { codigo: string; nombre: string }[] = [
	{ codigo: 'NIU', nombre: 'NIU — Unidad (bienes)' },
	{ codigo: 'ZZ', nombre: 'ZZ — Servicio' },
	{ codigo: 'KGM', nombre: 'KGM — Kilogramo' },
	{ codigo: 'LTR', nombre: 'LTR — Litro' },
	{ codigo: 'BX', nombre: 'BX — Caja' },
	{ codigo: 'HUR', nombre: 'HUR — Hora' }
];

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
