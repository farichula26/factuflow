<script lang="ts">
	import { goto } from '$app/navigation';
	import { api, ApiError, nuevaClaveIdempotencia } from '$lib/api';
	import { TIPOS_COMPROBANTE } from '$lib/catalogos';
	import { draftStore } from '$lib/draft.svelte';
	import type { DraftPayload } from '$lib/types';

	let {
		draft,
		openLinksInNewTab = false,
		onConfirmSuccess
	}: {
		draft: DraftPayload;
		openLinksInNewTab?: boolean;
		onConfirmSuccess?: (res: { id: string; file_name?: string; estado: string }) => void;
	} = $props();

	let submitting = $state(false);
	let error = $state('');
	const claveIdempotencia = nuevaClaveIdempotencia(); // una por propuesta: reintentar tras un error no duplica el CPE
	let confirmed = $state<{ id: string; file_name?: string; estado: string } | null>(null);

	async function confirmarEmision() {
		if (!draft.cpe_request || submitting || confirmed) return;
		submitting = true;
		error = '';
		try {
			const res = await api.crearCPE(draft.cpe_request, claveIdempotencia);
			confirmed = res;
			onConfirmSuccess?.(res);
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo emitir el comprobante.';
		} finally {
			submitting = false;
		}
	}

	function editarEnFormulario() {
		if (!draft.cpe_request) return;
		draftStore.set(draft.cpe_request);
		if (openLinksInNewTab && typeof window !== 'undefined') {
			window.open('/emitir', '_blank', 'noopener');
			return;
		}
		goto('/emitir');
	}

	async function confirmarReencolado() {
		if (!draft.comprobante_id || submitting || confirmed) return;
		submitting = true;
		error = '';
		try {
			const res = await api.reenviarCPE(draft.comprobante_id);
			confirmed = { id: res.id, file_name: draft.file_name, estado: res.estado };
			onConfirmSuccess?.(confirmed);
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo reencolar el comprobante.';
		} finally {
			submitting = false;
		}
	}
</script>

<div class="surface-card card-enter mt-2 overflow-hidden border-[var(--border-strong)] p-3.5 text-sm">
	<div class="flex items-start justify-between gap-2">
		<div>
			<span class="badge badge-warn mb-1.5">Confirmación requerida</span>
			<h4 class="font-semibold text-[var(--ink-primary)]">{draft.titulo}</h4>
			<p class="mt-0.5 text-xs text-[var(--ink-muted)]">{draft.resumen}</p>
		</div>
	</div>

	{#if draft.advertencia}
		<div
			class="mt-2.5 rounded border border-[#fde68a] bg-[#fffbeb] px-2.5 py-2 text-xs text-[#92400e]"
			role="alert"
		>
			{draft.advertencia}
		</div>
	{/if}

	{#if draft.kind === 'emitir_cpe' && draft.cpe_request}
		{@const req = draft.cpe_request}
		{@const tot = draft.totales}
		<div class="mt-3 space-y-2 border-t border-[var(--border-subtle)] pt-2.5 text-xs">
			<div class="flex justify-between gap-2">
				<span class="text-[var(--ink-muted)]">Comprobante</span>
				<span class="font-medium text-[var(--ink-primary)]">
					{TIPOS_COMPROBANTE[req.tipo] ?? req.tipo} · <span class="font-mono-num">{req.serie}</span>
				</span>
			</div>
			<div class="flex justify-between gap-2">
				<span class="text-[var(--ink-muted)]">Cliente</span>
				<span class="text-right font-medium text-[var(--ink-primary)]">
					{req.cliente.nombre}
					<span class="font-mono-num text-[var(--ink-muted)]">({req.cliente.num_doc})</span>
				</span>
			</div>
			{#if req.referencia}
				<div class="flex justify-between gap-2">
					<span class="text-[var(--ink-muted)]">Modifica</span>
					<span class="font-mono-num font-medium text-[var(--ink-primary)]">
						{req.referencia.serie}-{String(req.referencia.correlativo).padStart(8, '0')}
					</span>
				</div>
			{/if}

			<div class="rounded bg-[var(--bg-subtle)] p-2">
				<p class="mb-1 text-[11px] font-semibold text-[var(--ink-secondary)]">
					Ítems ({req.items.length})
				</p>
				<ul class="space-y-1">
					{#each req.items as it}
						<li class="flex justify-between gap-2 text-[11px]">
							<span class="truncate text-[var(--ink-primary)]">
								<span class="font-mono-num">{it.cantidad}</span> × {it.descripcion}
							</span>
							<span class="font-mono-num shrink-0 text-[var(--ink-secondary)]">
								VU {it.valor_unitario}
							</span>
						</li>
					{/each}
				</ul>
			</div>

			{#if tot}
				<div class="grid grid-cols-2 gap-x-3 gap-y-1 border-t border-[var(--border-subtle)] pt-2">
					<span class="text-[var(--ink-muted)]">Gravada</span>
					<span class="font-mono-num text-right">{req.moneda} {tot.gravada}</span>
					{#if Number(tot.exonerada) > 0}
						<span class="text-[var(--ink-muted)]">Exonerada</span>
						<span class="font-mono-num text-right">{req.moneda} {tot.exonerada}</span>
					{/if}
					{#if Number(tot.inafecta) > 0}
						<span class="text-[var(--ink-muted)]">Inafecta</span>
						<span class="font-mono-num text-right">{req.moneda} {tot.inafecta}</span>
					{/if}
					<span class="text-[var(--ink-muted)]">IGV (18%)</span>
					<span class="font-mono-num text-right">{req.moneda} {tot.igv}</span>
					<span class="font-semibold text-[var(--ink-primary)]">Importe total</span>
					<span class="font-mono-num text-right font-semibold text-[var(--ink-primary)]">
						{req.moneda} {tot.total}
					</span>
					{#if Number(tot.detraccion) > 0}
						<span class="text-[var(--ink-muted)]">Detracción</span>
						<span class="font-mono-num text-right">PEN {tot.detraccion}</span>
					{/if}
					{#if Number(tot.retencion) > 0}
						<span class="text-[var(--ink-muted)]">Retención</span>
						<span class="font-mono-num text-right">{req.moneda} {tot.retencion}</span>
					{/if}
					{#if Number(tot.percepcion) > 0}
						<span class="text-[var(--ink-muted)]">Percepción</span>
						<span class="font-mono-num text-right">{req.moneda} {tot.percepcion}</span>
					{/if}
					{#if tot.neto_pendiente !== tot.total}
						<span class="font-medium text-[var(--ink-primary)]">Neto pendiente</span>
						<span class="font-mono-num text-right font-semibold text-[var(--accent)]">
							{req.moneda} {tot.neto_pendiente}
						</span>
					{/if}
				</div>
			{/if}
		</div>
	{:else if draft.kind === 'reencolar_cpe'}
		<div class="mt-2.5 space-y-1.5 border-t border-[var(--border-subtle)] pt-2 text-xs">
			<div class="flex justify-between gap-2">
				<span class="text-[var(--ink-muted)]">Archivo</span>
				<span class="font-mono-num font-medium">{draft.file_name}</span>
			</div>
			<div class="flex justify-between gap-2">
				<span class="text-[var(--ink-muted)]">Estado actual</span>
				<span class="badge badge-err">{draft.estado_actual}</span>
			</div>
			{#if draft.ultimo_error}
				<p class="rounded bg-[#fef2f2] p-2 text-[11px] text-[#991b1b]">
					{draft.ultimo_error}
				</p>
			{/if}
		</div>
	{/if}

	{#if error}
		<div class="mt-2.5 rounded border border-[#fecaca] bg-[#fef2f2] px-2.5 py-2 text-xs text-[#991b1b]">
			{error}
		</div>
	{/if}

	{#if confirmed}
		<div
			class="mt-3 flex items-center justify-between gap-2 rounded border border-[#a7f3d0] bg-[#ecfdf5] px-2.5 py-2 text-xs text-[#065f46]"
		>
			<span>
				Confirmado · <strong class="font-mono-num">{confirmed.file_name ?? confirmed.id}</strong> ({confirmed.estado})
			</span>
			<a
				href={`/comprobantes?ver=${confirmed.id}`}
				target={openLinksInNewTab ? '_blank' : undefined}
				rel={openLinksInNewTab ? 'noopener' : undefined}
				class="font-semibold underline hover:opacity-80"
			>
				Ver detalle
			</a>
		</div>
	{:else if draft.kind === 'emitir_cpe'}
		<div class="mt-3 flex flex-wrap gap-2">
			<button
				type="button"
				class="btn-primary flex-1 text-xs"
				disabled={submitting}
				onclick={confirmarEmision}
			>
				{submitting ? 'Emitiendo...' : 'Confirmar y emitir'}
			</button>
			<button
				type="button"
				class="btn-secondary text-xs"
				disabled={submitting}
				onclick={editarEnFormulario}
			>
				Editar en formulario
			</button>
		</div>
	{:else if draft.kind === 'reencolar_cpe'}
		<div class="mt-3 flex gap-2">
			<button
				type="button"
				class="btn-primary flex-1 text-xs"
				disabled={submitting}
				onclick={confirmarReencolado}
			>
				{submitting ? 'Reencolando...' : 'Confirmar reencolado'}
			</button>
		</div>
	{/if}
</div>
