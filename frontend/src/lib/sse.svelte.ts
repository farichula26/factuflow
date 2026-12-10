import type { CPEEvent } from './types';

export type SSEStatus = 'desconectado' | 'conectando' | 'conectado' | 'reconectando';

type Listener = (ev: CPEEvent) => void;

class SSEStore {
	status = $state<SSEStatus>('desconectado');
	eventos = $state<CPEEvent[]>([]);
	private source: EventSource | null = null;
	private listeners = new Set<Listener>();
	private reconnectTimer: ReturnType<typeof setTimeout> | null = null;

	connect() {
		if (typeof window === 'undefined' || this.source) return;
		this.status = this.status === 'reconectando' ? 'reconectando' : 'conectando';
		const es = new EventSource('/api/events', { withCredentials: true });
		this.source = es;

		es.onopen = () => {
			this.status = 'conectado';
		};

		es.addEventListener('cpe', (raw: MessageEvent<string>) => {
			try {
				const ev = JSON.parse(raw.data) as CPEEvent;
				this.eventos = [ev, ...this.eventos].slice(0, 30);
				for (const fn of this.listeners) {
					fn(ev);
				}
			} catch {
				// ignorar payload malformado
			}
		});

		es.onerror = () => {
			this.disconnect();
			this.status = 'reconectando';
			if (!this.reconnectTimer) {
				this.reconnectTimer = setTimeout(() => {
					this.reconnectTimer = null;
					this.connect();
				}, 3000);
			}
		};
	}

	disconnect() {
		if (this.reconnectTimer) {
			clearTimeout(this.reconnectTimer);
			this.reconnectTimer = null;
		}
		if (this.source) {
			this.source.close();
			this.source = null;
		}
		this.status = 'desconectado';
	}

	subscribe(fn: Listener): () => void {
		this.listeners.add(fn);
		return () => {
			this.listeners.delete(fn);
		};
	}
}

export const sseStore = new SSEStore();
