import { goto } from '$app/navigation';
import { urlLogin } from './redireccion';
import type {
	AgentChatMessage,
	APIKeyDTO,
	CPERequest,
	CPEResponse,
	DraftPayload,
	ImpresionDTO,
	EstadisticasResponse,
	KPIsResponse,
	ResilienciaResponse,
	SerieDTO,
	SessionUser,
	TotalesDTO,
	ValidacionDTO
} from './types';

// Una clave por borrador: si la respuesta de POST /api/cpe se pierde y el usuario reintenta, el backend devuelve el
// mismo CPE en vez de reservar otro número. getRandomValues y no randomUUID: este no existe fuera de HTTPS/localhost.
export function nuevaClaveIdempotencia(): string {
	return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
}

export class ApiError extends Error {
	status: number;
	campo?: string;
	constructor(status: number, message: string, campo?: string) {
		super(message);
		this.status = status;
		this.campo = campo;
	}
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
	const method = (init.method ?? 'GET').toUpperCase();
	const headers = new Headers(init.headers);
	let body = init.body;

	if (method !== 'GET' && method !== 'HEAD') {
		if (!headers.has('Content-Type')) {
			headers.set('Content-Type', 'application/json');
		}
		if (body === undefined) {
			body = '{}';
		}
	}

	const res = await fetch(path, {
		...init,
		method,
		headers,
		body,
		credentials: 'include'
	});

	if (res.status === 401 && !path.startsWith('/api/login')) {
		if (typeof window !== 'undefined' && window.location.pathname !== '/login') {
			await goto(urlLogin(window.location.pathname + window.location.search));
		}
		throw new ApiError(401, 'Sesión expirada o no autenticada');
	}

	if (res.status === 204) {
		return undefined as T;
	}

	const text = await res.text();
	let parsed: Record<string, unknown> | null = null;
	if (text) {
		try {
			parsed = JSON.parse(text) as Record<string, unknown>;
		} catch {
			// respuesta no JSON
		}
	}

	if (!res.ok) {
		const msg =
			(parsed && typeof parsed.error === 'string' && parsed.error) ||
			`Error HTTP ${res.status}`;
		const campo = parsed && typeof parsed.campo === 'string' ? parsed.campo : undefined;
		throw new ApiError(res.status, msg, campo);
	}

	return (parsed as T) ?? (undefined as T);
}

export const api = {
	login: (usuario: string, clave: string) =>
		apiFetch<void>('/api/login', {
			method: 'POST',
			body: JSON.stringify({ usuario, clave })
		}),

	logout: () => apiFetch<void>('/api/logout', { method: 'POST', body: '{}' }),

	me: () => apiFetch<SessionUser>('/api/me'),

	kpis: (desde?: string, hasta?: string) => {
		const q = new URLSearchParams();
		if (desde) q.set('desde', desde);
		if (hasta) q.set('hasta', hasta);
		const qs = q.toString();
		return apiFetch<KPIsResponse>(`/api/kpis${qs ? '?' + qs : ''}`);
	},

	estadisticas: (desde?: string, hasta?: string, agrupar?: string) => {
		const q = new URLSearchParams();
		if (desde) q.set('desde', desde);
		if (hasta) q.set('hasta', hasta);
		if (agrupar) q.set('agrupar', agrupar);
		const qs = q.toString();
		return apiFetch<EstadisticasResponse>(`/api/estadisticas${qs ? '?' + qs : ''}`);
	},

	series: () => apiFetch<SerieDTO[]>('/api/series'),

	crearSerie: (tipo: string, serie: string) =>
		apiFetch<SerieDTO>('/api/series', {
			method: 'POST',
			body: JSON.stringify({ tipo, serie })
		}),

	reconciliarSerie: (id: number) =>
		apiFetch<SerieDTO>(`/api/series/${id}/reconciliar`, {
			method: 'POST',
			body: '{}'
		}),

	listarCPE: (params: Record<string, string | number | undefined>) => {
		const q = new URLSearchParams();
		for (const [k, v] of Object.entries(params)) {
			if (v !== undefined && v !== '') q.set(k, String(v));
		}
		const qs = q.toString();
		return apiFetch<{ items: CPEResponse[]; total: number }>(`/api/cpe${qs ? '?' + qs : ''}`);
	},

	obtenerCPE: (id: string) => apiFetch<CPEResponse>(`/api/cpe/${id}`),

	crearCPE: (req: CPERequest, claveIdempotencia: string) =>
		apiFetch<{ id: string; file_name: string; estado: string; totales: TotalesDTO; impresion: ImpresionDTO }>('/api/cpe', {
			method: 'POST',
			headers: { 'Idempotency-Key': claveIdempotencia },
			body: JSON.stringify(req)
		}),

	editarCPE: (id: string, req: CPERequest) =>
		apiFetch<{ id: string; file_name: string; estado: string; totales: TotalesDTO }>(
			`/api/cpe/${id}`,
			{
				method: 'PUT',
				body: JSON.stringify(req)
			}
		),

	anularCPE: (id: string, motivo: string) =>
		apiFetch<{ id: string; file_name: string; estado_baja: string }>(`/api/cpe/${id}/anular`, {
			method: 'POST',
			body: JSON.stringify({ motivo })
		}),

	reenviarCPE: (id: string) =>
		apiFetch<{ id: string; estado: string }>(`/api/cpe/${id}/reenviar`, {
			method: 'POST',
			body: '{}'
		}),

	impresion: (id: string) => apiFetch<ImpresionDTO>(`/api/cpe/${id}/impresion`),

	conteoCPE: () => apiFetch<Record<string, number>>('/api/cpe/conteo'),

	reenviarDLQ: () =>
		apiFetch<{ reencolados: number; fallidos: number; vencidos?: number }>('/api/cpe/reenviar-dlq', {
			method: 'POST',
			body: '{}'
		}),

	integraciones: () => apiFetch<APIKeyDTO[]>('/api/integraciones'),

	crearIntegracion: (nombre: string) =>
		apiFetch<APIKeyDTO>('/api/integraciones', { method: 'POST', body: JSON.stringify({ nombre }) }),

	revocarIntegracion: (id: number) =>
		apiFetch<void>(`/api/integraciones/${id}/revocar`, { method: 'POST', body: '{}' }),

	resiliencia: () => apiFetch<ResilienciaResponse>('/api/resiliencia'),

	listarValidaciones: (limit = 50) =>
		apiFetch<{ simulado: boolean; items: ValidacionDTO[] }>(`/api/validar?limit=${limit}`),

	validarComprobante: (payload: {
		num_ruc: string;
		cod_comp: string;
		serie: string;
		numero: string | number;
		fecha_emision: string;
		monto?: string;
	}) =>
		apiFetch<ValidacionDTO>('/api/validar', {
			method: 'POST',
			body: JSON.stringify(payload)
		})
};

export interface AgentStreamCallbacks {
	onToken: (text: string) => void;
	onToolStart: (tool: string, args: unknown) => void;
	onToolResult: (tool: string, ok: boolean, summary: string) => void;
	onDraftReady: (draft: DraftPayload) => void;
	onError: (message: string) => void;
	onDone: () => void;
}

export async function streamAgentChat(
	messages: AgentChatMessage[],
	cb: AgentStreamCallbacks,
	signal?: AbortSignal
): Promise<void> {
	const res = await fetch('/api/agent/chat', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ messages }),
		credentials: 'include',
		signal
	});

	if (res.status === 401) {
		await goto(urlLogin(window.location.pathname + window.location.search));
		throw new ApiError(401, 'No autenticado');
	}
	if (!res.ok || !res.body) {
		let msg = `Error HTTP ${res.status}`;
		try {
			const j = (await res.json()) as { error?: string };
			if (j.error) msg = j.error;
		} catch {
			// ignorar
		}
		throw new ApiError(res.status, msg);
	}

	const reader = res.body.getReader();
	const decoder = new TextDecoder();
	let buffer = '';

	while (true) {
		const { done, value } = await reader.read();
		if (done) break;
		buffer += decoder.decode(value, { stream: true });

		let sep = buffer.indexOf('\n\n');
		while (sep !== -1) {
			const block = buffer.slice(0, sep);
			buffer = buffer.slice(sep + 2);
			dispatchSSEBlock(block, cb);
			sep = buffer.indexOf('\n\n');
		}
	}
	if (buffer.trim()) {
		dispatchSSEBlock(buffer, cb);
	}
}

function dispatchSSEBlock(block: string, cb: AgentStreamCallbacks) {
	let eventName = 'message';
	const dataLines: string[] = [];
	for (const line of block.split('\n')) {
		if (line.startsWith('event: ')) {
			eventName = line.slice(7).trim();
		} else if (line.startsWith('data: ')) {
			dataLines.push(line.slice(6));
		}
	}
	if (dataLines.length === 0) return;
	const rawData = dataLines.join('\n');
	try {
		const payload = JSON.parse(rawData) as Record<string, unknown>;
		switch (eventName) {
			case 'token':
				if (typeof payload.text === 'string') cb.onToken(payload.text);
				break;
			case 'tool_start':
				cb.onToolStart(String(payload.tool ?? ''), payload.args);
				break;
			case 'tool_result':
				cb.onToolResult(
					String(payload.tool ?? ''),
					Boolean(payload.ok),
					String(payload.summary ?? '')
				);
				break;
			case 'draft_ready':
				cb.onDraftReady(payload as unknown as DraftPayload);
				break;
			case 'error':
				cb.onError(String(payload.error ?? 'Error de Facturin'));
				break;
			case 'done':
				cb.onDone();
				break;
		}
	} catch {
		// bloque no JSON
	}
}
