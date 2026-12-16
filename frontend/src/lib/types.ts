export type TipoComprobante = '01' | '03' | '07' | '08';
// Catálogo 07 completo: 10/17/20/30/40 onerosas; 11–16, 21, 31–36 gratuitas (retiros y bonificaciones).
export type AfectacionIGV =
	| '10' | '11' | '12' | '13' | '14' | '15' | '16' | '17'
	| '20' | '21'
	| '30' | '31' | '32' | '33' | '34' | '35' | '36'
	| '40';
export type FormaPago = 'Contado' | 'Credito';
export type Moneda = 'PEN' | 'USD';

export type EstadoCPE =
	| 'ENCOLADO'
	| 'ENVIANDO'
	| 'PENDIENTE'
	| 'ACEPTADO'
	| 'RECHAZADO'
	| 'EXCEPCION'
	| 'ERROR'
	| 'DLQ';

export interface SessionUser {
	usuario: string;
	ambiente: string;
	emisor_ruc: string;
	emisor_razon_social: string;
	igv_tasa: string;
	validador_simulado: boolean;
	copiloto_activo: boolean;
}

export interface ClienteDTO {
	tipo_doc: string;
	num_doc: string;
	nombre: string;
	email?: string;
	direccion?: string;
}

export interface ItemDTO {
	descripcion: string;
	unidad: string;
	cantidad: string;
	valor_unitario: string;
	descuento: string;
	afectacion: AfectacionIGV;
	icbper?: boolean;
	codigo_sunat?: string;
	isc?: ISCDTO;
}

export interface ISCDTO {
	sistema: '01' | '02' | '03';
	tasa: string; // porcentaje
	monto_fijo: string;
	precio_publico: string;
}

export interface AnticipoDTO {
	tipo: '02' | '03';
	serie: string;
	correlativo: number;
	valor: string; // sin impuestos
	afectacion: '10' | '20' | '30';
}

export interface CuotaDTO {
	numero: number;
	monto: string;
	vencimiento: string;
}

export interface DetraccionDTO {
	codigo: string;
	porcentaje: string;
	cuenta_bn: string;
	medio_pago: string;
}

export interface RetencionDTO {
	porcentaje: string;
}

export interface PercepcionDTO {
	codigo: string;
	porcentaje: string;
}

export interface ReferenciaDTO {
	tipo: '01' | '03';
	serie: string;
	correlativo: number;
	motivo_codigo: string;
	motivo_desc: string;
}

export interface CPERequest {
	tipo: TipoComprobante;
	serie: string;
	fecha_emision?: string;
	moneda: Moneda;
	tipo_cambio?: string;
	cliente: ClienteDTO;
	items: ItemDTO[];
	descuento_global: string;
	forma_pago: FormaPago;
	cuotas?: CuotaDTO[];
	detraccion?: DetraccionDTO;
	retencion?: RetencionDTO;
	percepcion?: PercepcionDTO;
	referencia?: ReferenciaDTO;
	anticipos?: AnticipoDTO[];
}

export interface LineaDTO {
	valor_venta: string;
	igv: string; // IGV o IVAP; en gratuitas, el referencial
	isc: string;
	icbper: string;
	precio_unitario: string;
	total: string;
}

export interface TotalesDTO {
	gravada: string;
	exonerada: string;
	inafecta: string;
	descuento_global: string;
	igv: string;
	total: string;
	detraccion: string;
	retencion: string;
	percepcion: string;
	total_con_percepcion: string;
	neto_pendiente: string;
	gratuita: string;
	igv_gratuita: string;
	exportacion: string;
	base_ivap: string;
	ivap: string;
	isc: string;
	icbper: string;
	anticipos: string; // con IGV
	lineas?: LineaDTO[];
}

export interface IntentoDTO {
	op: string;
	nivel?: string;
	resultado?: string;
	http_status?: number;
	error?: string;
	duracion_ms?: number;
	created_at: string;
	codigos?: string[];
	faults?: string[];
	notas?: string[];
}

export interface CaidaDTO {
	inicio: string;
	fin: string | null;
	duracion_s: number;
}

export interface CPEResponse {
	id: string;
	file_name: string;
	tipo: TipoComprobante;
	serie: string;
	correlativo: number;
	fecha_emision: string;
	moneda: Moneda;
	tipo_cambio?: string;
	cliente: ClienteDTO;
	estado: EstadoCPE;
	version: number;
	items?: ItemDTO[];
	descuento_global?: string;
	total?: string;
	forma_pago?: FormaPago;
	cuotas?: CuotaDTO[];
	detraccion?: DetraccionDTO;
	retencion?: RetencionDTO;
	percepcion?: PercepcionDTO;
	referencia?: ReferenciaDTO;
	anticipos?: AnticipoDTO[];
	estado_baja?: EstadoCPE; // listado
	baja?: BajaDTO;
	tiene_pdf: boolean;
	tiene_xml: boolean;
	tiene_cdr: boolean;
	digest_value?: string;
	archivos_estado?: string;
	totales?: TotalesDTO;
	intentos?: IntentoDTO[];
	faults?: string[];
	notas?: string[];
	reprocesos?: number;
	origen?: string;
	caidas?: CaidaDTO[];
}

// Comunicación de baja (voidBill): el comprobante sigue ACEPTADO para SUNAT.
export interface BajaDTO {
	estado: EstadoCPE;
	motivo: string;
	file_name?: string;
	tiene_xml: boolean;
	tiene_cdr: boolean;
	faults?: string[];
	notas?: string[];
	solicitada_at: string;
}

export interface ImpresionDTO {
	emisor: { ruc: string; razon_social: string; direccion: string };
	tipo_nombre: string;
	numero: string;
	comprobante: CPEResponse;
	monto_letras: string;
	qr_texto: string;
	digest_value?: string;
	leyenda: string;
	correo_enmascarado?: string;
	documento_modificado?: string;
	leyendas?: string[];
}

export interface APIKeyDTO {
	id: number;
	nombre: string;
	prefijo: string;
	created_at: string;
	last_used_at: string | null;
	revoked_at: string | null;
	key?: string;
}

export interface SerieDTO {
	id: number;
	tipo: TipoComprobante;
	serie: string;
	ultimo_correlativo: number;
	activa: boolean;
	bloqueada: boolean;
	motivo_bloqueo?: string;
}

export interface KPIsResponse {
	por_estado: Record<string, number>;
	total_emitido_pen: string;
	total_emitido_usd: string;
	cantidad: number;
	por_dia: { fecha: string; total: string }[];
}

export type Agrupacion = 'dia' | 'semana' | 'mes';

export interface PeriodoEstDTO {
	periodo: string;
	emitidos: number;
	aceptados: number;
	rechazados: number;
	error: number;
	excepcion: number;
	dlq: number;
	en_proceso: number;
	importe_pen: string;
}

export interface DimensionEstDTO {
	clave: string;
	emitidos: number;
	aceptados: number;
	fallidos: number;
}

export interface EstadisticasResponse {
	desde: string;
	hasta: string;
	agrupar: Agrupacion;
	serie: PeriodoEstDTO[];
	totales: PeriodoEstDTO & { tasa_aceptacion: number | null };
	errores: {
		codigo: string;
		descripcion_oficial?: string;
		tipo: 'rechazo' | 'excepcion' | 'observacion';
		cantidad: number;
		comprobantes: number;
		ultimo_mensaje: string;
		ultima_vez: string;
	}[];
	tecnicos: {
		por_resultado: { transitorio: number; ambiguo: number; dlq: number };
		por_http: { '4xx': number; '5xx': number; red: number };
	};
	tiempos: {
		aceptacion_p50_s: number | null;
		aceptacion_p90_s: number | null;
		aceptacion_max_s: number | null;
		finalizados: number;
		con_reintentos: number;
		con_reprocesos: number;
		latencia_p50_ms: number | null;
		latencia_p90_ms: number | null;
	};
	por_origen: DimensionEstDTO[];
	por_tipo: DimensionEstDTO[];
	por_serie: DimensionEstDTO[];
	caidas: CaidaDTO[];
	tiempo_caido_s: number;
	disponibilidad: number;
}

export interface ColaStatsDTO {
	topic: string;
	nombre: string;
	espera_seg?: number;
	lag: number;
	en_espera: number;
}

export interface AtascadoDTO {
	id: string;
	file_name: string;
	estado: EstadoCPE;
	nivel?: string;
	resultado?: string;
	last_error?: string;
	updated_at: string;
	reprocesos?: number;
}

export interface ResilienciaResponse {
	colas: ColaStatsDTO[];
	kafka_ok: boolean;
	outbox_pendiente: number;
	dlq: AtascadoDTO[];
	en_reintento: AtascadoDTO[];
	recurrentes: AtascadoDTO[];
	apisunat_caida_desde: string | null;
}

export interface ValidacionDTO {
	id: number;
	num_ruc: string;
	cod_comp: string;
	cod_comp_desc?: string;
	serie: string;
	numero: string;
	fecha_emision: string;
	monto: string;
	estado_cp: string;
	estado_cp_desc?: string;
	estado_ruc: string;
	estado_ruc_desc?: string;
	cond_domi_ruc: string;
	cond_domi_ruc_desc?: string;
	observaciones: string[];
	simulado: boolean;
	created_at: string;
}

export interface CPEEvent {
	comprobante_id: string;
	file_name?: string;
	estado: EstadoCPE;
	detalle?: string;
	at: string;
}

export interface DraftPayload {
	kind: 'emitir_cpe' | 'reencolar_cpe';
	titulo: string;
	resumen: string;
	advertencia?: string;
	cpe_request?: CPERequest;
	totales?: TotalesDTO;
	comprobante_id?: string;
	file_name?: string;
	estado_actual?: string;
	ultimo_error?: string;
}

export interface AgentChatMessage {
	role: 'user' | 'assistant';
	content: string;
}
