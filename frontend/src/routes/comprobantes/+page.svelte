<script lang="ts">
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstado, TIPOS_COMPROBANTE } from '$lib/catalogos';
	import CpeDrawer from '$lib/components/CpeDrawer.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import type { CPEResponse } from '$lib/types';

	let items = $state<CPEResponse[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let error = $state('');

	let tipo = $state('');
	let estado = $state('');
	let serie = $state('');
	let cliente = $state('');
	let desde = $state('');
	let hasta = $state('');
	let offset = $state(0);
	const limit = 25;

	let selectedId = $state<string | null>(null);

	async function cargar() {
		loading = true;
		error = '';
		try {
			const res = await api.listarCPE({
				tipo: tipo || undefined,
				estado: estado || undefined,
				serie: serie.trim().toUpperCase() || undefined,
				cliente: cliente.trim() || undefined,
				desde: desde || undefined,
				hasta: hasta || undefined,
				limit,
				offset
			});
			items = res.items ?? [];
			total = res.total ?? 0;
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo cargar comprobantes.';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		const ver = page.url.searchParams.get('ver');
		if (ver) selectedId = ver;
		cargar();
		const unsub = sseStore.subscribe((ev) => {
			let updated = false;
			items = items.map((row) => {
				if (row.id === ev.comprobante_id) {
					updated = true;
					return { ...row, estado: ev.estado };
				}
				return row;
			});
			if (!updated) {
				cargar();
			} else if (ev.estado === 'ACEPTADO' || ev.estado === 'RECHAZADO' || ev.estado === 'EXCEPCION') {
				cargar();
			}
		});
		return unsub;
	});

	function limpiarFiltros() {
		tipo = '';
		estado = '';
		serie = '';
		cliente = '';
		desde = '';
		hasta = '';
		offset = 0;
		cargar();
	}
</script>

<div class="space-y-5">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">Comprobantes emitidos</h1>
			<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
				Consulta de historial, corrección de errores y descargas oficiales PDF, XML y CDR.
			</p>
		</div>
		<a href="/emitir" class="btn-primary text-xs">Nuevo comprobante</a>
	</div>

	<!-- Filtros -->
	<form
		class="surface-card grid grid-cols-1 gap-3 p-4 sm:grid-cols-3 lg:grid-cols-6"
		onsubmit={(e) => {
			e.preventDefault();
			offset = 0;
			cargar();
		}}
	>
		<select bind:value={tipo} aria-label="Filtrar por tipo" class="field-input text-xs">
			<option value="">Todos los tipos</option>
			{#each Object.entries(TIPOS_COMPROBANTE) as [cod, desc]}
				<option value={cod}>{cod} — {desc}</option>
			{/each}
		</select>

		<select bind:value={estado} aria-label="Filtrar por estado" class="field-input text-xs">
			<option value="">Todos los estados</option>
			{#each ['ENCOLADO', 'ENVIANDO', 'PENDIENTE', 'ACEPTADO', 'RECHAZADO', 'EXCEPCION', 'ERROR', 'DLQ'] as est}
				<option value={est}>{est}</option>
			{/each}
		</select>

		<input
			type="text"
			bind:value={serie}
			maxlength={4}
			placeholder="Serie (ej. F001)"
			class="field-input font-mono-num uppercase text-xs"
		/>

		<input
			type="text"
			bind:value={cliente}
			placeholder="RUC, DNI o razón social"
			class="field-input text-xs"
		/>

		<input type="date" bind:value={desde} aria-label="Desde" class="field-input text-xs" />

		<div class="flex gap-2">
			<button type="submit" class="btn-primary flex-1 text-xs">Filtrar</button>
			<button type="button" class="btn-secondary text-xs" onclick={limpiarFiltros}>Limpiar</button>
		</div>
	</form>

	{#if error}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]">{error}</div>
	{/if}

	<div class="surface-card overflow-hidden">
		{#if loading && items.length === 0}
			<div class="p-8 text-sm text-[var(--ink-muted)]">Cargando comprobantes...</div>
		{:else if items.length === 0}
			<div class="p-10 text-center text-sm text-[var(--ink-muted)]">
				No se encontraron comprobantes con esos filtros.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="bg-[var(--bg-subtle)] text-xs text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">Comprobante</th>
							<th class="px-4 py-2.5 font-medium">Tipo</th>
							<th class="px-4 py-2.5 font-medium">Cliente</th>
							<th class="px-4 py-2.5 font-medium">Emisión</th>
							<th class="px-4 py-2.5 font-medium text-right">Total</th>
							<th class="px-4 py-2.5 font-medium">Estado</th>
							<th class="px-4 py-2.5 font-medium text-right">Archivos</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each items as c (c.id)}
							<tr class="row-hover cursor-pointer" onclick={() => (selectedId = c.id)}>
								<td class="font-mono-num px-4 py-2.5 text-xs font-semibold text-[var(--accent)]">
									{c.serie}-{String(c.correlativo).padStart(8, '0')}
								</td>
								<td class="px-4 py-2.5 text-xs">{TIPOS_COMPROBANTE[c.tipo] ?? c.tipo}</td>
								<td class="px-4 py-2.5 text-xs">
									<div class="font-medium text-[var(--ink-primary)]">{c.cliente.nombre}</div>
									<div class="font-mono-num text-[11px] text-[var(--ink-muted)]">{c.cliente.num_doc}</div>
								</td>
								<td class="font-mono-num px-4 py-2.5 text-xs">{c.fecha_emision}</td>
								<td class="font-mono-num px-4 py-2.5 text-right text-xs font-semibold">
									{c.moneda} {c.total ?? '0.00'}
								</td>
								<td class="px-4 py-2.5">
									<span class={badgeClassEstado(c.estado)}>{c.estado}</span>
								</td>
								<td class="px-4 py-2.5 text-right text-[11px] text-[var(--ink-muted)]">
									{[c.tiene_pdf ? 'PDF' : null, c.tiene_xml ? 'XML' : null, c.tiene_cdr ? 'CDR' : null]
										.filter(Boolean)
										.join(' · ') || '—'}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>

			<div class="flex items-center justify-between border-t border-[var(--border-subtle)] px-4 py-3 text-xs text-[var(--ink-muted)]">
				<span>
					Mostrando <span class="font-mono-num">{offset + 1}–{Math.min(offset + items.length, total)}</span> de <span class="font-mono-num">{total}</span>
				</span>
				<div class="flex gap-2">
					<button
						type="button"
						class="btn-secondary px-3 py-1 text-xs"
						disabled={offset === 0}
						onclick={() => {
							offset = Math.max(0, offset - limit);
							cargar();
						}}
					>
						Anterior
					</button>
					<button
						type="button"
						class="btn-secondary px-3 py-1 text-xs"
						disabled={offset + items.length >= total}
						onclick={() => {
							offset += limit;
							cargar();
						}}
					>
						Siguiente
					</button>
				</div>
			</div>
		{/if}
	</div>
</div>

<CpeDrawer cpeId={selectedId} onClose={() => (selectedId = null)} onUpdated={cargar} />
