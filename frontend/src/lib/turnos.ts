/** Cada carga toma un turno; al volver de la red solo escribe si su turno sigue siendo el último
 * (evita que una respuesta lenta pise a una más nueva). */
export function turnos() {
	let n = 0;
	return () => {
		const mio = ++n;
		return () => mio === n;
	};
}
