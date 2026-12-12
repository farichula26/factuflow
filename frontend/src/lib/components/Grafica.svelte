<script lang="ts">
	import { untrack } from 'svelte';
	import uPlot from 'uplot';
	import 'uplot/dist/uPlot.min.css';

	// Envoltorio de uPlot: se recrea solo si cambia `clave` (otro eje: rango o agrupación); si solo cambian los
	// datos (recarga en vivo) usa setData, sin parpadeo ni perder el cursor. Se ajusta al ancho del contenedor.
	// uPlot dibuja sin animaciones, así que respeta prefers-reduced-motion sin más.
	let {
		opts,
		data,
		clave,
		height = 240,
		label
	}: {
		opts: Omit<uPlot.Options, 'width' | 'height'>;
		data: uPlot.AlignedData;
		clave: string;
		height?: number;
		label: string;
	} = $props();

	let el: HTMLDivElement;
	let grafica: uPlot | undefined;
	// La prop llega como getter del objeto del padre (nuevo en cada recarga): el derived solo avisa si el texto cambia.
	const claveEstable = $derived(clave);

	$effect(() => {
		void claveEstable;
		const u = untrack(() => new uPlot({ ...opts, width: el.clientWidth || 600, height }, data, el));
		grafica = u;
		const ro = new ResizeObserver(([e]) => {
			const width = Math.floor(e.contentRect.width);
			if (width > 0) u.setSize({ width, height });
		});
		ro.observe(el);
		return () => {
			ro.disconnect();
			u.destroy();
			grafica = undefined;
		};
	});

	$effect(() => {
		const d = data;
		untrack(() => grafica?.setData(d));
	});
</script>

<div bind:this={el} class="grafica" role="img" aria-label={label}></div>

<style>
	.grafica {
		width: 100%;
		min-width: 0;
	}
	.grafica :global(.u-legend) {
		font-size: 11px;
		color: var(--ink-secondary);
		text-align: left;
		margin-top: 0.25rem;
	}
	.grafica :global(.u-legend .u-value) {
		font-family: 'JetBrains Mono', ui-monospace, monospace;
		font-variant-numeric: tabular-nums;
		color: var(--ink-primary);
	}
	.grafica :global(.u-legend .u-marker) {
		border-radius: 2px;
	}
</style>
