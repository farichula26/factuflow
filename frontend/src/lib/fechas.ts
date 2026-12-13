// Día calendario en Lima (YYYY-MM-DD), como `hoy()` del backend: toISOString() da el de UTC, que desde las 19:00 ya es mañana.
export function fechaLima(d: Date = new Date()): string {
	return d.toLocaleDateString('en-CA', { timeZone: 'America/Lima' });
}
