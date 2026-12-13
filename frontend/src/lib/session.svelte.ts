import { api, ApiError } from './api';
import type { SessionUser } from './types';

export const COPILOT_STORAGE_KEY = 'factuflow.copilot_turns.v1';

class SessionStore {
	user = $state<SessionUser | null>(null);
	loading = $state(true);
	sinConexion = $state(false);

	// null = sin sesión (401). Si el servidor no responde, conserva el usuario y relanza: no es un cierre de sesión.
	async refresh(): Promise<SessionUser | null> {
		this.loading = true;
		try {
			const u = await api.me();
			this.user = u;
			this.sinConexion = false;
			return u;
		} catch (e) {
			if (e instanceof ApiError && e.status === 401) {
				this.sinConexion = false;
				this.user = null;
				return null;
			}
			this.sinConexion = true;
			throw e;
		} finally {
			this.loading = false;
		}
	}

	clear() {
		this.user = null;
		if (typeof sessionStorage !== 'undefined') {
			try {
				sessionStorage.removeItem(COPILOT_STORAGE_KEY);
			} catch {
				// Ignorar si sessionStorage no está disponible.
			}
		}
	}
}

export const sessionStore = new SessionStore();
