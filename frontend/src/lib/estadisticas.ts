// Ayudantes puros de la página de estadísticas.

/** Sumas acumuladas por serie: salida[k][i] = series[0..k][i]. Para barras apiladas con uPlot 1.6 (sin stack nativo). */
export function apilar(series: number[][]): number[][] {
	const out: number[][] = [];
	series.forEach((s, k) => out.push(s.map((v, i) => v + (k > 0 ? out[k - 1][i] : 0))));
	return out;
}

/** Proporción en [0, 1], o null si la base es 0. */
export function tasa(aceptados: number, base: number): number | null {
	return base > 0 ? aceptados / base : null;
}
