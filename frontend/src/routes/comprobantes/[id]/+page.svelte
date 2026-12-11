<script lang="ts">
	import { page } from '$app/state';
	import CpeDetalle from '$lib/components/CpeDetalle.svelte';
</script>

<svelte:head>
	<title>Comprobante · FactuYa</title>
</svelte:head>

<div class="mx-auto max-w-3xl space-y-4">
	<nav aria-label="Migas de pan" class="text-xs text-[var(--ink-muted)]">
		<a href="/comprobantes" class="hover:text-[var(--accent)]">Comprobantes</a>
		<span aria-hidden="true">/</span>
		<span class="text-[var(--ink-secondary)]">Detalle</span>
	</nav>
	<h1 class="sr-only">Detalle de comprobante</h1>
	<div class="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-5 sm:p-6">
		{#key page.params.id}
			<CpeDetalle cpeId={page.params.id ?? ''} />
		{/key}
	</div>
</div>
