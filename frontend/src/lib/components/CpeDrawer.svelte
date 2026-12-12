<script lang="ts">
	import { backdropFade, drawerSlide } from '$lib/motion.svelte';
	import CpeDetalle from './CpeDetalle.svelte';

	let {
		cpeId,
		onClose,
		onUpdated
	}: {
		cpeId: string | null;
		onClose: () => void;
		onUpdated?: () => void;
	} = $props();

	// Al abrir, el foco entra al panel (teclado y lector de pantalla quedan en el diálogo); al cerrar vuelve a donde estaba.
	function enfocar(node: HTMLElement) {
		const previo = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		node.focus();
		return { destroy: () => previo?.focus() };
	}
</script>

<svelte:window
	onkeydown={(e) => {
		if (e.key === 'Escape' && cpeId) onClose();
	}}
/>

{#if cpeId}
	<div class="fixed inset-0 z-50 flex justify-end">
		<button
			type="button"
			class="drawer-backdrop fixed inset-0 bg-slate-900/40"
			aria-label="Cerrar detalle"
			in:backdropFade={{ duration: 180 }}
			out:backdropFade={{ duration: 150 }}
			onclick={onClose}
		></button>

		<div
			class="drawer-panel relative z-10 flex outline-none h-full w-full max-w-2xl flex-col bg-[var(--bg-surface)] border-l border-[var(--border-subtle)]"
			role="dialog"
			aria-modal="true"
			aria-label="Detalle de comprobante"
			tabindex="-1"
			use:enfocar
			in:drawerSlide={{ duration: 240 }}
			out:drawerSlide={{ duration: 180 }}
		>
			<header class="flex items-center justify-between gap-4 border-b border-[var(--border-subtle)] px-6 py-3">
				<h2 class="text-sm font-semibold text-[var(--ink-secondary)]">Detalle de comprobante</h2>
				<div class="flex items-center gap-2">
					<a href={`/comprobantes/${cpeId}`} class="btn-secondary px-3 py-1.5 text-xs" onclick={onClose}>
						Abrir en página
					</a>
					<button type="button" class="btn-secondary px-3 py-1.5 text-xs" onclick={onClose}>Cerrar</button>
				</div>
			</header>

			<div class="flex-1 overflow-y-auto px-6 py-5">
				{#key cpeId}
					<CpeDetalle {cpeId} {onUpdated} onNavigate={onClose} />
				{/key}
			</div>
		</div>
	</div>
{/if}
