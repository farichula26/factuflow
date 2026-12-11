<script lang="ts">
	import { renderSVG } from 'uqr';

	let { texto, size = '24mm' }: { texto: string; size?: string } = $props();

	// uqr genera el SVG completo y escapa sus atributos; el texto del QR viene del backend (solo datos del CPE).
	const svg = $derived(renderSVG(texto, { border: 0, ecc: 'M' }));
</script>

<div class="qr" style:width={size} style:height={size} role="img" aria-label="Código QR del comprobante">
	{@html svg}
</div>

<style>
	.qr :global(svg) {
		display: block;
		width: 100%;
		height: 100%;
		shape-rendering: crispEdges;
	}
</style>
