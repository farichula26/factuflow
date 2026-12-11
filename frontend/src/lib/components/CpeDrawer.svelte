<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstado, TIPOS_COMPROBANTE } from '$lib/catalogos';
	import { draftStore } from '$lib/draft.svelte';
	import { backdropFade, drawerSlide } from '$lib/motion.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import type { CPEResponse } from '$lib/types';

	let {
		cpeId,
		onClose,
		onUpdated
	}: {
		cpeId: string | null;
		onClose: () => void;
		onUpdated?: () => void;
	} = $props();

	let cpe = $state<CPEResponse | null>(null);
	let loading = $state(false);
	let error = $state('');
	let actionMsg = $state('');
	let reenviando = $state(false);

	async function cargar(id: string) {
		loading = true;
		error = '';
		try {
			cpe = await api.obtenerCPE(id);
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo cargar el comprobante.';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (!cpeId) {
			cpe = null;
			actionMsg = '';
			error = '';
			return;
		}
		cargar(cpeId);
		const unsub = sseStore.subscribe((ev) => {
			if (ev.comprobante_id === cpeId) {
				cargar(cpeId);
				onUpdated?.();
			}
		});
		return unsub;
	});

	async function handleReenviar() {
		if (!cpe || reenviando) return;
		reenviando = true;
		actionMsg = '';
		error = '';
		try {
			await api.reenviarCPE(cpe.id);
			actionMsg = 'Comprobante reencolado para envío.';
			await cargar(cpe.id);
			onUpdated?.();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo reencolar.';
		} finally {
			reenviando = false;
		}
	}

	function irAEditar() {
		if (!cpe) return;
		onClose();
		goto(`/emitir?editar=${cpe.id}`);
	}

	function emitirNotaCredito() {
		if (!cpe) return;
		const pref = cpe.tipo === '03' ? 'BC01' : 'FC01';
		draftStore.set({
			tipo: '07',
			serie: pref,
			moneda: cpe.moneda,
			tipo_cambio: cpe.tipo_cambio,
			cliente: { ...cpe.cliente },
			items: (cpe.items ?? []).map((it) => ({ ...it })),
			descuento_global: cpe.descuento_global ?? '0.00',
			forma_pago: 'Contado',
			referencia: {
				tipo: cpe.tipo as '01' | '03',
				serie: cpe.serie,
				correlativo: cpe.correlativo,
				motivo_codigo: '01',
				motivo_desc: 'Anulación de la operación'
			}
		});
		onClose();
		goto('/emitir');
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
			class="drawer-panel relative z-10 flex h-full w-full max-w-2xl flex-col bg-[var(--bg-surface)] border-l border-[var(--border-subtle)]"
			role="dialog"
			aria-modal="true"
			aria-label="Detalle de comprobante"
			in:drawerSlide={{ duration: 240 }}
			out:drawerSlide={{ duration: 180 }}
		>
			<header class="flex items-start justify-between gap-4 border-b border-[var(--border-subtle)] px-6 py-4">
				<div>
					{#if cpe}
						<div class="flex flex-wrap items-center gap-2">
							<h2 class="font-mono-num text-base font-semibold text-[var(--ink-primary)]">
								{cpe.serie}-{String(cpe.correlativo).padStart(8, '0')}
							</h2>
							<span class={badgeClassEstado(cpe.estado)}>{cpe.estado}</span>
							<span class="badge badge-neutral font-mono-num">v{cpe.version}</span>
						</div>
						<p class="mt-1 text-xs text-[var(--ink-muted)]">
							{TIPOS_COMPROBANTE[cpe.tipo] ?? cpe.tipo} · <span class="font-mono-num">{cpe.file_name}</span>
						</p>
					{:else}
						<h2 class="text-base font-semibold text-[var(--ink-primary)]">Detalle de comprobante</h2>
					{/if}
				</div>
				<button type="button" class="btn-secondary px-3 py-1.5 text-xs" onclick={onClose}>
					Cerrar
				</button>
			</header>

			<div class="flex-1 space-y-5 overflow-y-auto px-6 py-5 text-sm">
				{#if loading && !cpe}
					<div class="space-y-3">
						<div class="h-10 rounded bg-[var(--bg-subtle)]"></div>
						<div class="h-32 rounded bg-[var(--bg-subtle)]"></div>
					</div>
				{:else if error && !cpe}
					<div class="rounded border border-[#fecaca] bg-[#fef2f2] p-3 text-xs text-[#991b1b]">
						{error}
					</div>
				{:else if cpe}
					{#if error}
						<div class="rounded border border-[#fecaca] bg-[#fef2f2] p-3 text-xs text-[#991b1b]">
							{error}
						</div>
					{/if}
					{#if actionMsg}
						<div class="rounded border border-[#a7f3d0] bg-[#ecfdf5] p-3 text-xs text-[#065f46]">
							{actionMsg}
						</div>
					{/if}

					<!-- Impresión: la oficial la genera APISUNAT; la local sale de FactuYa aunque APISUNAT no responda. -->
					<div class="space-y-2.5 border-b border-[var(--border-subtle)] pb-4">
						<div class="flex flex-wrap items-center gap-2">
							<span class="w-28 text-xs font-medium text-[var(--ink-secondary)]">Oficial APISUNAT</span>
							{#if cpe.tiene_pdf}
								<a
									href={`/api/cpe/${cpe.id}/pdf?formato=ticket80mm`}
									target="_blank"
									rel="noopener"
									class="btn-secondary text-xs"
								>
									Ticket oficial
								</a>
								<a
									href={`/api/cpe/${cpe.id}/pdf?formato=A4`}
									target="_blank"
									rel="noopener"
									class="btn-secondary text-xs"
								>
									A4 oficial
								</a>
							{:else}
								<span class="btn-secondary text-xs opacity-45" aria-disabled="true">
									Disponibles cuando APISUNAT lo acepte
								</span>
							{/if}
						</div>
						<div class="flex flex-wrap items-center gap-2">
							<span class="w-28 text-xs font-medium text-[var(--ink-secondary)]">Impresión local</span>
							<a
								href={`/imprimir/${cpe.id}?formato=ticket80mm`}
								target="_blank"
								rel="noopener"
								class="btn-secondary text-xs"
							>
								Ticket local
							</a>
							<a href={`/imprimir/${cpe.id}?formato=A4`} target="_blank" rel="noopener" class="btn-secondary text-xs">
								A4 local
							</a>
						</div>
					</div>

					<!-- Descargas y acciones -->
					<div class="flex flex-wrap items-center gap-2 border-b border-[var(--border-subtle)] pb-4">
						{#if cpe.tiene_xml}
							<a href={`/api/cpe/${cpe.id}/xml`} download class="btn-secondary text-xs">
								Descargar XML
							</a>
						{/if}
						{#if cpe.tiene_cdr}
							<a href={`/api/cpe/${cpe.id}/cdr`} download class="btn-secondary text-xs">
								Descargar CDR
							</a>
						{/if}

						{#if cpe.estado === 'ERROR' || cpe.estado === 'EXCEPCION'}
							<button type="button" class="btn-primary text-xs" onclick={irAEditar}>
								Editar y reenviar (mismo número)
							</button>
							<button
								type="button"
								class="btn-secondary text-xs"
								disabled={reenviando}
								onclick={handleReenviar}
							>
								{reenviando ? 'Reenviando...' : 'Reenviar sin cambios'}
							</button>
						{:else if cpe.estado === 'DLQ'}
							<button
								type="button"
								class="btn-primary text-xs"
								disabled={reenviando}
								onclick={handleReenviar}
							>
								{reenviando ? 'Reencolando...' : 'Reencolar desde DLQ'}
							</button>
						{/if}

						{#if cpe.estado === 'ACEPTADO' && (cpe.tipo === '01' || cpe.tipo === '03')}
							<button type="button" class="btn-secondary text-xs" onclick={emitirNotaCredito}>
								Emitir Nota de Crédito
							</button>
						{/if}
					</div>

					{#if cpe.faults && cpe.faults.length > 0}
						<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-xs text-[#991b1b]">
							<p class="font-semibold">Errores / Rechazos SUNAT</p>
							<ul class="mt-1 list-disc pl-4 space-y-0.5">
								{#each cpe.faults as f}
									<li>{f}</li>
								{/each}
							</ul>
						</div>
					{/if}

					{#if cpe.notas && cpe.notas.length > 0}
						<div class="rounded-md border border-[#fde68a] bg-[#fffbeb] p-3 text-xs text-[#92400e]">
							<p class="font-semibold">Observaciones SUNAT</p>
							<ul class="mt-1 list-disc pl-4 space-y-0.5">
								{#each cpe.notas as n}
									<li>{n}</li>
								{/each}
							</ul>
						</div>
					{/if}

					<!-- Cliente y datos generales -->
					<div class="grid grid-cols-1 gap-4 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4 sm:grid-cols-2 text-xs">
						<div>
							<p class="text-[var(--ink-muted)]">Cliente</p>
							<p class="mt-0.5 font-semibold text-[var(--ink-primary)]">{cpe.cliente.nombre}</p>
							<p class="font-mono-num text-[var(--ink-secondary)]">
								Doc {cpe.cliente.tipo_doc}: {cpe.cliente.num_doc}
							</p>
							{#if cpe.cliente.email}
								<p class="text-[var(--ink-muted)]">{cpe.cliente.email}</p>
							{/if}
						</div>
						<div class="space-y-1">
							<div class="flex justify-between">
								<span class="text-[var(--ink-muted)]">Fecha emisión</span>
								<span class="font-mono-num font-medium">{cpe.fecha_emision}</span>
							</div>
							<div class="flex justify-between">
								<span class="text-[var(--ink-muted)]">Moneda / Pago</span>
								<span class="font-medium">
									{cpe.moneda}{cpe.tipo_cambio ? ` (TC ${cpe.tipo_cambio})` : ''} · {cpe.forma_pago}
								</span>
							</div>
							{#if cpe.referencia}
								<div class="flex justify-between">
									<span class="text-[var(--ink-muted)]">Referencia</span>
									<span class="font-mono-num font-medium">
										{cpe.referencia.serie}-{String(cpe.referencia.correlativo).padStart(8, '0')} ({cpe.referencia.motivo_codigo})
									</span>
								</div>
							{/if}
						</div>
					</div>

					<!-- Ítems -->
					{#if cpe.items && cpe.items.length > 0}
						<div>
							<h3 class="mb-2 text-xs font-semibold text-[var(--ink-secondary)]">Detalle de ítems</h3>
							<div class="overflow-x-auto rounded-md border border-[var(--border-subtle)]">
								<table class="w-full text-left text-xs">
									<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
										<tr>
											<th class="px-3 py-2 font-medium">Descripción</th>
											<th class="px-3 py-2 font-medium text-right">Cant.</th>
											<th class="px-3 py-2 font-medium text-right">V. Unit.</th>
											<th class="px-3 py-2 font-medium text-right">Desc.</th>
											<th class="px-3 py-2 font-medium">Afect.</th>
										</tr>
									</thead>
									<tbody class="divide-y divide-[var(--border-subtle)]">
										{#each cpe.items as it}
											<tr>
												<td class="px-3 py-2 text-[var(--ink-primary)]">{it.descripcion}</td>
												<td class="font-mono-num px-3 py-2 text-right">{it.cantidad} {it.unidad}</td>
												<td class="font-mono-num px-3 py-2 text-right">{it.valor_unitario}</td>
												<td class="font-mono-num px-3 py-2 text-right">{it.descuento}</td>
												<td class="font-mono-num px-3 py-2">{it.afectacion}</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</div>
						</div>
					{/if}

					<!-- Totales -->
					{#if cpe.totales}
						<div class="rounded-md border border-[var(--border-subtle)] p-4 text-xs">
							<div class="grid grid-cols-2 gap-y-1.5">
								<span class="text-[var(--ink-muted)]">Op. Gravada</span>
								<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.gravada}</span>
								<span class="text-[var(--ink-muted)]">Op. Exonerada</span>
								<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.exonerada}</span>
								<span class="text-[var(--ink-muted)]">Op. Inafecta</span>
								<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.inafecta}</span>
								<span class="text-[var(--ink-muted)]">IGV</span>
								<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.igv}</span>
								<span class="border-t border-[var(--border-subtle)] pt-1.5 font-semibold text-[var(--ink-primary)]">
									Importe total
								</span>
								<span class="font-mono-num border-t border-[var(--border-subtle)] pt-1.5 text-right font-semibold text-[var(--ink-primary)]">
									{cpe.moneda} {cpe.totales.total}
								</span>
								{#if Number(cpe.totales.detraccion) > 0}
									<span class="text-[var(--ink-muted)]">Detracción</span>
									<span class="font-mono-num text-right">PEN {cpe.totales.detraccion}</span>
								{/if}
								{#if Number(cpe.totales.retencion) > 0}
									<span class="text-[var(--ink-muted)]">Retención</span>
									<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.retencion}</span>
								{/if}
								{#if Number(cpe.totales.percepcion) > 0}
									<span class="text-[var(--ink-muted)]">Percepción</span>
									<span class="font-mono-num text-right">{cpe.moneda} {cpe.totales.percepcion}</span>
								{/if}
								{#if cpe.totales.neto_pendiente !== cpe.totales.total}
									<span class="font-medium text-[var(--ink-primary)]">Neto pendiente</span>
									<span class="font-mono-num text-right font-semibold text-[var(--accent)]">
										{cpe.moneda} {cpe.totales.neto_pendiente}
									</span>
								{/if}
							</div>
						</div>
					{/if}

					{#if cpe.cuotas && cpe.cuotas.length > 0}
						<div>
							<h3 class="mb-2 text-xs font-semibold text-[var(--ink-secondary)]">Cuotas de crédito</h3>
							<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
								{#each cpe.cuotas as q}
									<div class="flex justify-between rounded border border-[var(--border-subtle)] px-3 py-2 text-xs">
										<span class="font-mono-num">Cuota {String(q.numero).padStart(3, '0')} · {q.vencimiento}</span>
										<span class="font-mono-num font-semibold">{cpe.moneda} {q.monto}</span>
									</div>
								{/each}
							</div>
						</div>
					{/if}

					<!-- Timeline de intentos -->
					{#if cpe.intentos && cpe.intentos.length > 0}
						<div>
							<h3 class="mb-2 text-xs font-semibold text-[var(--ink-secondary)]">
								Historial de intentos ({cpe.intentos.length})
							</h3>
							<ol class="space-y-2 border-l-2 border-[var(--border-subtle)] pl-4">
								{#each cpe.intentos as it}
									<li class="text-xs">
										<div class="flex flex-wrap items-center gap-2">
											<span class="font-mono-num font-semibold text-[var(--ink-primary)]">{it.op}</span>
											{#if it.nivel}
												<span class="badge badge-neutral">nivel {it.nivel}</span>
											{/if}
											{#if it.resultado}
												<span class="text-[var(--ink-secondary)]">{it.resultado}</span>
											{/if}
											{#if it.http_status}
												<span class="font-mono-num text-[var(--ink-muted)]">HTTP {it.http_status}</span>
											{/if}
											{#if it.duracion_ms}
												<span class="font-mono-num text-[var(--ink-muted)]">{it.duracion_ms} ms</span>
											{/if}
											<span class="font-mono-num ml-auto text-[11px] text-[var(--ink-muted)]">
												{new Date(it.created_at).toLocaleString('es-PE')}
											</span>
										</div>
										{#if it.error}
											<p class="mt-0.5 text-[11px] text-[#991b1b]">{it.error}</p>
										{/if}
									</li>
								{/each}
							</ol>
						</div>
					{/if}
				{/if}
			</div>
		</div>
	</div>
{/if}
