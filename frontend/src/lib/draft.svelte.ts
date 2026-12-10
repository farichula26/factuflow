import type { CPERequest } from './types';

const STORAGE_KEY = 'factuflow.pending_draft.v1';
const TTL_MS = 10 * 60 * 1000;

interface StoredDraft {
	ts: number;
	req: CPERequest;
}

export class DraftStore {
	private pending: CPERequest | null = null;

	set(req: CPERequest) {
		// JSON round-trip evita DataCloneError cuando req proviene de un $state Proxy de Svelte 5.
		const clone = JSON.parse(JSON.stringify(req)) as CPERequest;
		this.pending = clone;
		if (typeof localStorage !== 'undefined') {
			try {
				const payload: StoredDraft = { ts: Date.now(), req: clone };
				localStorage.setItem(STORAGE_KEY, JSON.stringify(payload));
			} catch {
				// Ignorar si almacenamiento está bloqueado o lleno; queda en memoria para la pestaña actual.
			}
		}
	}

	consume(): CPERequest | null {
		let d = this.pending;
		this.pending = null;
		if (typeof localStorage !== 'undefined') {
			try {
				const raw = localStorage.getItem(STORAGE_KEY);
				localStorage.removeItem(STORAGE_KEY);
				if (!d && raw) {
					const parsed = JSON.parse(raw) as Partial<StoredDraft>;
					if (
						typeof parsed.ts === 'number' &&
						Date.now() - parsed.ts <= TTL_MS &&
						parsed.req &&
						typeof parsed.req === 'object'
					) {
						d = parsed.req;
					}
				}
			} catch {
				try {
					localStorage.removeItem(STORAGE_KEY);
				} catch {
					// Ignorar
				}
			}
		}
		return d;
	}
}

export const draftStore = new DraftStore();
