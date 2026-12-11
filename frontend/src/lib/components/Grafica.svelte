<script lang="ts">
	import uPlot from 'uplot';
	import 'uplot/dist/uPlot.min.css';

	// Envoltorio de uPlot: se recrea si cambian opts o data y se ajusta al ancho del contenedor.
	// uPlot dibuja sin animaciones, así que respeta prefers-reduced-motion sin más.
	let {
		opts,
		data,
		height = 240,
		label
	}: {
		opts: Omit<uPlot.Options, 'width' | 'height'>;
		data: uPlot.AlignedData;
		height?: number;
		label: string;
	} = $props();

	let el: HTMLDivElement;

	$effect(() => {
		const u = new uPlot({ ...opts, width: el.clientWidth || 600, height }, data, el);
		const ro = new ResizeObserver(([e]) => {
			const width = Math.floor(e.contentRect.width);
			if (width > 0) u.setSize({ width, height });
		});
		ro.observe(el);
		return () => {
			ro.disconnect();
			u.destroy();
		};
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
