/**
 * throttle ejecuta fn como máximo una vez cada `ms`: la primera llamada es inmediata y, si llegaron más durante la
 * ventana, se hace una sola llamada final al cerrarla (así la última recarga por SSE nunca se pierde).
 */
export function throttle(fn: () => void, ms: number): () => void {
	let timer: ReturnType<typeof setTimeout> | null = null;
	let pendiente = false;
	const cerrar = () => {
		if (pendiente) {
			pendiente = false;
			fn();
			timer = setTimeout(cerrar, ms);
		} else {
			timer = null;
		}
	};
	return () => {
		if (timer) {
			pendiente = true;
			return;
		}
		fn();
		timer = setTimeout(cerrar, ms);
	};
}
