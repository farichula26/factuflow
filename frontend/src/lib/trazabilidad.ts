// Traduce los intentos de un comprobante a una línea de tiempo legible.
import type { CaidaDTO, CPEResponse, IntentoDTO } from './types';

export type Tono = 'neutro' | 'ok' | 'aviso' | 'error';

export interface EventoTraza {
	clave: string;
	titulo: string;
	detalle?: string;
	codigos: string[];
	mensajes: string[];
	tono: Tono;
	at: string;
	desdeAnteriorMs: number;
	agrupados: number;
}

export interface ResumenTraza {
	texto: string;
	duracionMs: number | null;
	reintentos: number;
	reprocesos: number;
}

export function formatoDuracion(ms: number): string {
	const s = Math.max(0, Math.round(ms / 1000));
	const [d, h, m, r] = [Math.floor(s / 86400), Math.floor((s % 86400) / 3600), Math.floor((s % 3600) / 60), s % 60];
	const par = (a: number, ua: string, b: number, ub: string) => (b ? `${a} ${ua} ${b} ${ub}` : `${a} ${ua}`);
	if (d) return par(d, 'd', h, 'h');
	if (h) return par(h, 'h', m, 'min');
	if (m) return par(m, 'min', r, 's');
	return `${r} s`;
}

function titulo(i: IntentoDTO, origen: string | undefined): [string, Tono] {
	const r = i.resultado ?? '';
	if (r === 'dlq') return ['En cuarentena (DLQ): se agotaron los reintentos', 'error'];
	if (r === 'transitorio') return ['Falla temporal de APISUNAT; se reintentará', 'aviso'];
	switch (`${i.op}·${r}`) {
		case 'crear·':
			return [!origen || origen === 'ui' ? 'Creado desde la interfaz' : `Creado desde la integración ${origen}`, 'neutro'];
		case 'send·ok':
			return ['Enviado a APISUNAT', 'neutro'];
		case 'send·adoptado':
			return ['Ya estaba en APISUNAT: se adoptó el documento', 'neutro'];
		case 'send·ambiguo':
			return ['Respuesta ambigua; se verificará antes de reenviar', 'aviso'];
		case 'send·rechazado':
			return ['APISUNAT rechazó el envío', 'error'];
		case 'poll·pendiente':
			return ['Esperando respuesta de SUNAT', 'neutro'];
		case 'poll·aceptado':
			return ['Aceptado por SUNAT', 'ok'];
		case 'poll·rechazado':
			return ['Rechazado por SUNAT', 'error'];
		case 'poll·excepcion':
			return ['Excepción en SUNAT: corrígelo y reenvíalo', 'error'];
		case 'reenvio·':
			return ['Reencolado manualmente', 'neutro'];
		case 'edicion·':
			return ['Editado y reencolado con el mismo número', 'neutro'];
	}
	return [r ? `${i.op} · ${r}` : i.op, 'neutro'];
}

const plural = (n: number, s: string) => `${n} ${s}${n === 1 ? '' : 's'}`;
const ms = (iso: string) => Date.parse(iso);
const ESTADOS: Record<string, string> = {
	ENCOLADO: 'Encolado',
	ENVIANDO: 'Enviando',
	PENDIENTE: 'Esperando a SUNAT',
	ACEPTADO: 'Aceptado',
	RECHAZADO: 'Rechazado',
	ERROR: 'Error',
	EXCEPCION: 'Excepción',
	DLQ: 'En cuarentena (DLQ)'
};

const esPendiente = (i: IntentoDTO) => i.op === 'poll' && i.resultado === 'pendiente';
const EN_VUELO = new Set(['ENCOLADO', 'ENVIANDO', 'PENDIENTE']);
// Tras estos resultados el caso sale de la cola: una caída posterior no lo detuvo.
const FUERA_DE_COLA = new Set(['aceptado', 'rechazado', 'excepcion', 'dlq']);

// Caídas de APISUNAT que retuvieron el caso en cola, a la hora en que lo afectaron (no antes de crearlo).
function caidasDelCaso(intentos: IntentoDTO[], caidas: CaidaDTO[]): { c: CaidaDTO; at: string }[] {
	if (intentos.length === 0) return [];
	const crear = intentos[0].created_at;
	return caidas
		.map((c) => ({ c, at: ms(c.inicio) < ms(crear) ? crear : c.inicio }))
		.filter(({ at }) => {
			const previo = intentos.findLast((i) => ms(i.created_at) <= ms(at));
			return !FUERA_DE_COLA.has(previo?.resultado ?? '');
		})
		.sort((a, b) => ms(a.at) - ms(b.at));
}

export function trazar(cpe: Pick<CPEResponse, 'estado' | 'origen' | 'intentos' | 'caidas'>): {
	eventos: EventoTraza[];
	resumen: ResumenTraza;
} {
	const intentos = cpe.intentos ?? [];
	const caidas = caidasDelCaso(intentos, cpe.caidas ?? []);
	const eventos: EventoTraza[] = [];
	let finAnterior: number | null = null;
	let q = 0;
	const caidaAntesDe = (t: number) => q < caidas.length && ms(caidas[q].at) < t;
	const volcarCaidas = (t: number) => {
		for (; caidaAntesDe(t); q++) {
			const { c, at } = caidas[q];
			eventos.push({
				clave: `caida-${q}`,
				titulo: c.fin
					? 'APISUNAT no respondió: el envío esperó en cola'
					: 'APISUNAT no responde: el envío espera en cola',
				detalle: c.fin
					? `Caída de ${formatoDuracion(c.duracion_s * 1000)} · no gastó reintentos`
					: 'Se enviará solo cuando vuelva · no gasta reintentos',
				codigos: [],
				mensajes: [],
				tono: 'aviso',
				at,
				desdeAnteriorMs: finAnterior === null ? 0 : ms(at) - finAnterior,
				agrupados: 1
			});
			finAnterior = ms(at);
		}
	};
	for (let k = 0; k < intentos.length; k++) {
		const i = intentos[k];
		volcarCaidas(ms(i.created_at));
		let ultimo = i;
		let n = 1;
		while (
			esPendiente(i) &&
			k + 1 < intentos.length &&
			esPendiente(intentos[k + 1]) &&
			!caidaAntesDe(ms(intentos[k + 1].created_at))
		) {
			ultimo = intentos[++k];
			n++;
		}
		const [t, tono] = titulo(i, cpe.origen);
		const mensajes = [...(i.faults ?? []), ...(i.notas ?? [])];
		// Si SUNAT trajo mensajes, el error crudo del proveedor (el mismo detalle en JSON) no se repite.
		const error = mensajes.length > 0 ? '' : i.error;
		const detalle = esPendiente(i)
			? `${n === 1 ? '1 consulta' : `${n} consultas`} · ${formatoDuracion(ms(ultimo.created_at) - ms(i.created_at))}`
			: [error, i.http_status ? `HTTP ${i.http_status}` : '', i.duracion_ms ? `${i.duracion_ms} ms` : '']
					.filter(Boolean)
					.join(' · ') || undefined;
		eventos.push({
			clave: `${k}-${i.op}`,
			titulo: t,
			detalle,
			codigos: i.codigos ?? [],
			mensajes,
			tono,
			at: i.created_at,
			desdeAnteriorMs: finAnterior === null ? 0 : ms(i.created_at) - finAnterior,
			agrupados: n
		});
		finAnterior = ms(ultimo.created_at);
	}
	volcarCaidas(Infinity);

	const reintentos = intentos.filter((i) => i.resultado === 'transitorio' || i.resultado === 'ambiguo').length;
	const reprocesos = intentos.filter((i) => i.op === 'reenvio' || i.op === 'edicion').length;
	const crear = intentos.find((i) => i.op === 'crear');
	const acept = intentos.findLast((i) => i.resultado === 'aceptado');
	const duracionMs = crear && acept ? ms(acept.created_at) - ms(crear.created_at) : null;
	const cabeza =
		cpe.estado === 'ACEPTADO' && duracionMs !== null
			? `Aceptado en ${formatoDuracion(duracionMs)}`
			: (ESTADOS[cpe.estado] ?? cpe.estado);
	const partes = [cabeza];
	if (EN_VUELO.has(cpe.estado) && caidas.some(({ c }) => !c.fin)) partes.push('esperando a APISUNAT');
	if (reintentos) partes.push(plural(reintentos, 'reintento'));
	if (reprocesos) partes.push(plural(reprocesos, 'reproceso'));
	return { eventos, resumen: { texto: partes.join(' · '), duracionMs, reintentos, reprocesos } };
}
