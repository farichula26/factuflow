import { api } from './api';
import type { SessionUser } from './types';

export const COPILOT_STORAGE_KEY = 'factuflow.copilot_turns.v1';

class SessionStore {
	user = $state<SessionUser | null>(null);
	loading = $state(true);

	async refresh(): Promise<SessionUser | null> {
		this.loading = true;
		try {
			const u = await api.me();
			this.user = u;
			return u;
		} catch {
			this.user = null;
			return null;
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
