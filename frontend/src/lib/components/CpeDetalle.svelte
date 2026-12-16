<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstado, etiquetaBaja, PLAZO_BAJA_DIAS, TIPOS_COMPROBANTE } from '$lib/catalogos';
	import { fechaLima } from '$lib/fechas';
	import { draftStore } from '$lib/draft.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import type { CPEResponse } from '$lib/types';
	import LineaTiempo from './LineaTiempo.svelte';

	// Detalle completo de un comprobante: lo usan el panel lateral y la página /comprobantes/[id].
	let {
		cpeId,
		onUpdated,
		onNavigate
	}: {
		cpeId: string;
		onUpdated?: () => void;
		onNavigate?: () => void; // antes de cada goto (el panel lateral se cierra)
	} = $props();

	let cpe = $state<CPEResponse | null>(null);
	let loading = $state(false);
	let error = $state('');
	let actionMsg = $state('');
	let reenviando = $state(false);
	let anulando = $state(false);
	let anularAbierto = $state(false);
	let motivoBaja = $state('');

	const etiqueta = $derived(etiquetaBaja(cpe?.baja?.estado));
	// SUNAT admite la baja hasta 7 días calendario desde la emisión; luego corresponde una nota de crédito.
	const diasDesdeEmision = $derived(
		cpe ? Math.round((Date.parse(fechaLima()) - Date.parse(cpe.fecha_emision)) / 86_400_000) : 0
	);
	const puedeAnular = $derived(
		!!cpe &&
			cpe.estado === 'ACEPTADO' &&
			diasDesdeEmision <= PLAZO_BAJA_DIAS &&
			(!cpe.baja || ['ERROR', 'RECHAZADO', 'EXCEPCION', 'DLQ'].includes(cpe.baja.estado))
	);

	async function handleAnular(e: Event) {
		e.preventDefault();
		if (!cpe || anulando) return;
		anulando = true;
		actionMsg = '';
		error = '';
		try {
			await api.anularCPE(cpe.id, motivoBaja.trim());
			actionMsg = 'Comunicación de baja encolada. SUNAT la procesa en unos minutos.';
			anularAbierto = false;
			motivoBaja = '';
			await cargar(cpe.id);
			onUpdated?.();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'No se pudo solicitar la baja.';
		} finally {
			anulando = false;
		}
	}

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
		actionMsg = '';
		error = '';
		cargar(cpeId);
		const unsub = sseStore.subscribe((ev) => {
			if (ev.comprobante_id === cpeId) {
				cargar(cpeId);
				onUpdated?.();
			} else if (
				(ev.detalle === 'apisunat_caida' || ev.detalle === 'apisunat_ok') &&
				cpe &&
				['ENCOLADO', 'ENVIANDO', 'PENDIENTE'].includes(cpe.estado)
			) {
				cargar(cpeId); // la línea de tiempo muestra la caída que retiene este caso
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
		onNavigate?.();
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
		onNavigate?.();
		goto('/emitir');
	}
</script>

<div class="space-y-5 text-sm">
	<header class="border-b border-[var(--border-subtle)] pb-4">
		{#if cpe}
			<div class="flex flex-wrap items-center gap-2">
				<h2 class="font-mono-num text-base font-semibold text-[var(--ink-primary)]">
					{cpe.serie}-{String(cpe.correlativo).padStart(8, '0')}
				</h2>
				<span class={badgeClassEstado(cpe.estado)}>{cpe.estado}</span>
				{#if etiqueta}
					<span class={etiqueta.clase}>{etiqueta.texto}</span>
				{/if}
				<span class="badge badge-neutral font-mono-num">v{cpe.version}</span>
				{#if cpe.archivos_estado === 'ARCHIVADO'}
					<span class="badge badge-ok" title="XML/CDR respaldados localmente en BD y disco">Archivado local</span>
				{/if}
			</div>
			<p class="mt-1 text-xs text-[var(--ink-muted)]">
				{TIPOS_COMPROBANTE[cpe.tipo] ?? cpe.tipo} · <span class="font-mono-num">{cpe.file_name}</span>
			</p>
		{:else}
			<div class="h-6 w-48 rounded bg-[var(--bg-subtle)]" aria-hidden="true"></div>
		{/if}
	</header>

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

			{#if cpe.estado === 'ACEPTADO' && (cpe.tipo === '01' || cpe.tipo === '03') && cpe.baja?.estado !== 'ACEPTADO'}
				<button type="button" class="btn-secondary text-xs" onclick={emitirNotaCredito}>
					Emitir Nota de Crédito
				</button>
			{/if}
			{#if puedeAnular && !anularAbierto}
				<button type="button" class="btn-secondary text-xs text-[#991b1b]" onclick={() => (anularAbierto = true)}>
					Anular comprobante
				</button>
			{/if}
		</div>

		{#if anularAbierto}
			<form class="space-y-2 rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-xs" onsubmit={handleAnular}>
				<label for="motivo-baja" class="block font-semibold text-[#991b1b]">
					Motivo de la baja (se comunica a SUNAT; quedan {PLAZO_BAJA_DIAS - diasDesdeEmision} día(s) de plazo)
				</label>
				<input
					id="motivo-baja"
					bind:value={motivoBaja}
					minlength={3}
					maxlength={100}
					required
					placeholder="Ej. Error en el precio del ítem"
					class="field-input text-xs"
				/>
				<div class="flex gap-2">
					<button type="submit" class="btn-primary text-xs" disabled={anulando || motivoBaja.trim().length < 3}>
						{anulando ? 'Solicitando…' : 'Confirmar anulación'}
					</button>
					<button type="button" class="btn-secondary text-xs" onclick={() => (anularAbierto = false)}>Cancelar</button>
				</div>
			</form>
		{/if}

		{#if cpe.baja}
			<div class="space-y-1.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3 text-xs">
				<p class="font-semibold text-[var(--ink-primary)]">
					Comunicación de baja · <span class={badgeClassEstado(cpe.baja.estado)}>{cpe.baja.estado}</span>
				</p>
				<p class="text-[var(--ink-secondary)]">Motivo: {cpe.baja.motivo}</p>
				{#if cpe.baja.file_name}
					<p class="font-mono-num text-[var(--ink-muted)]">{cpe.baja.file_name}</p>
				{/if}
				{#each [...(cpe.baja.faults ?? []), ...(cpe.baja.notas ?? [])] as m}
					<p class="text-[#991b1b]">{m}</p>
				{/each}
				<div class="flex gap-2 pt-1">
					{#if cpe.baja.tiene_xml}
						<a href={`/api/cpe/${cpe.id}/baja/xml`} download class="btn-secondary text-xs">XML de baja</a>
					{/if}
					{#if cpe.baja.tiene_cdr}
						<a href={`/api/cpe/${cpe.id}/baja/cdr`} download class="btn-secondary text-xs">CDR de baja</a>
					{/if}
				</div>
			</div>
		{/if}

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

		<LineaTiempo {cpe} />

		<!-- Cliente y datos generales -->
		<div class="grid grid-cols-1 gap-4 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4 sm:grid-cols-2 text-xs">
			<div>
				<p class="text-[var(--ink-muted)]">Cliente</p>
				<p class="mt-0.5 font-semibold text-[var(--ink-primary)]">{cpe.cliente.nombre}</p>
				<p class="font-mono-num text-[var(--ink-secondary)]">
					Doc {cpe.cliente.tipo_doc}: {cpe.cliente.num_doc}
				</p>
				{#if cpe.cliente.direccion}
					<p class="text-[var(--ink-muted)]">{cpe.cliente.direccion}</p>
				{/if}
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
				{#if cpe.digest_value}
					<div class="flex justify-between gap-2">
						<span class="text-[var(--ink-muted)]">Hash XML</span>
						<span class="font-mono-num truncate text-[11px]" title={cpe.digest_value}>{cpe.digest_value}</span>
					</div>
				{/if}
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
	{/if}
</div>
