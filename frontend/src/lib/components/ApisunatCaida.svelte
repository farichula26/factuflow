<script lang="ts">
	import { backdropFade } from '$lib/motion.svelte';

	let { desde, compacto = false }: { desde: string | null; compacto?: boolean } = $props();

	const hora = $derived(
		desde
			? new Date(desde).toLocaleTimeString('es-PE', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'America/Lima' })
			: ''
	);
</script>

{#if desde}
	<div class="caida" class:compacto role="status" transition:backdropFade>
		<svg class="icono" viewBox="0 0 20 20" fill="none" aria-hidden="true">
			<path d="M10 3.5 2.8 16h14.4L10 3.5Z" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
			<path d="M10 8.25v3.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
			<circle cx="10" cy="13.9" r="0.9" fill="currentColor" />
		</svg>
		{#if compacto}
			<p>
				<strong>APISUNAT no responde desde las {hora}.</strong>
				Puedes seguir emitiendo: el ticket se imprime igual y el comprobante se enviará solo cuando vuelva.
			</p>
		{:else}
			<p>
				<strong>APISUNAT no responde. La cola está en pausa desde las {hora}.</strong>
				Ningún comprobante gasta reintentos ni pasa a DLQ mientras tanto; el envío se reanuda solo, en orden, cuando
				APISUNAT vuelva a responder.
			</p>
		{/if}
	</div>
{/if}

<style>
	.caida {
		display: flex;
		gap: 0.75rem;
		align-items: flex-start;
		padding: 0.875rem 1rem;
		font-size: 0.875rem;
		line-height: 1.45;
		color: #78350f;
		background: #fffbeb;
		border: 1px solid #fde68a;
		border-radius: 0.5rem;
	}
	.caida.compacto {
		padding: 0.625rem 0.875rem;
		font-size: 0.8125rem;
	}
	.caida strong {
		font-weight: 600;
		color: #92400e;
	}
	.icono {
		flex: none;
		width: 1.125rem;
		height: 1.125rem;
		margin-top: 0.0625rem;
		color: #b45309;
	}
</style>
