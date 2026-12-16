<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import { BANDEJAS, badgeClassEstado, etiquetaBaja, TIPOS_COMPROBANTE, UMBRAL_REPROCESOS, type BandejaId } from '$lib/catalogos';
	import CpeDrawer from '$lib/components/CpeDrawer.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import { throttle } from '$lib/throttle';
	import { turnos } from '$lib/turnos';
	import type { CPEResponse } from '$lib/types';

	let bandeja = $state<BandejaId>('todas');
	let conteo = $state<Record<string, number>>({});
	let confirmarDLQ = $state(false);
	let reenviando = $state(false);
	let avisoDLQ = $state('');

	const enDLQ = $derived(conteo['DLQ'] ?? 0);

	function totalBandeja(estados: readonly string[]): number {
		return estados.reduce((n, e) => n + (conteo[e] ?? 0), 0);
	}

	async function cargarConteo() {
		try {
			conteo = await api.conteoCPE();
		} catch {
			// el conteo es auxiliar: el listado muestra su propio error
		}
	}

	function elegirBandeja(id: BandejaId) {
		bandeja = id;
		estado = '';
		offset = 0;
		confirmarDLQ = false;
		avisoDLQ = '';
		aplicarFiltros();
	}

	async function reenviarDLQ() {
		reenviando = true;
		avisoDLQ = '';
		try {
			const r = await api.reenviarDLQ();
			const partes = [`${r.reencolados} comprobantes reencolados a la cola de emisión.`];
			if (r.fallidos > 0) partes.push(`${r.fallidos} cambiaron de estado antes de reencolarse.`);
			if (r.vencidos && r.vencidos > 0) partes.push(`${r.vencidos} omitidos por plazo SUNAT vencido (edita su fecha para reenviar).`);
			avisoDLQ = partes.join(' ');
			confirmarDLQ = false;
			recargar();
		} catch (e) {
			avisoDLQ = e instanceof ApiError ? e.message : 'No se pudo reenviar la DLQ.';
		} finally {
			reenviando = false;
		}
	}

	const recargarConteo = throttle(() => cargarConteo(), 2000);

	const recargar = throttle(() => {
		cargar();
		cargarConteo();
	}, 2000);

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
	let codigo = $state('');
	let resultado = $state('');
	let reprocesosMin = $state('');
	let offset = $state(0);

	// Resultados de un intento por los que se puede buscar (GET /api/cpe?resultado=).
	const RESULTADOS: Record<string, string> = {
		rechazado: 'Rechazado por APISUNAT',
		excepcion: 'Excepción SUNAT',
		transitorio: 'Falla temporal',
		ambiguo: 'Respuesta ambigua',
		dlq: 'Pasó por cuarentena',
		adoptado: 'Adoptado (ya existía)'
	};
	const FILTROS_URL = ['bandeja', 'tipo', 'estado', 'serie', 'cliente', 'desde', 'hasta', 'codigo', 'resultado', 'reprocesos_min'] as const;
	const limit = 25;

	let selectedId = $state<string | null>(null);

	const turno = turnos();
	async function cargar() {
		const vigente = turno();
		loading = true;
		error = '';
		try {
			const res = await api.listarCPE({
				tipo: tipo || undefined,
				estado: estado || BANDEJAS.find((b) => b.id === bandeja)?.estados.join(',') || undefined,
				serie: serie.trim().toUpperCase() || undefined,
				cliente: cliente.trim() || undefined,
				desde: desde || undefined,
				hasta: hasta || undefined,
				codigo: codigo.trim() || undefined,
				resultado: resultado || undefined,
				reprocesos_min: reprocesosMin || undefined,
				limit,
				offset
			});
			if (!vigente()) return;
			items = res.items ?? [];
			total = res.total ?? 0;
		} catch (e) {
			if (vigente()) error = e instanceof ApiError ? e.message : 'No se pudo cargar comprobantes.';
		} finally {
			if (vigente()) loading = false;
		}
	}

	// Los filtros viven en la URL: así funcionan los enlaces desde Estadísticas y la línea de tiempo.
	$effect(() => {
		const q = page.url.searchParams;
		untrack(() => {
			const ver = q.get('ver');
			if (ver) selectedId = ver;
			tipo = q.get('tipo') ?? '';
			// Un enlace sin bandeja (desde Estadísticas o la línea de tiempo) muestra todos los que coinciden.
			bandeja = BANDEJAS.find((b) => b.id === q.get('bandeja'))?.id ?? 'todas';
			estado = q.get('estado') ?? '';
			serie = q.get('serie') ?? '';
			cliente = q.get('cliente') ?? '';
			desde = q.get('desde') ?? '';
			hasta = q.get('hasta') ?? '';
			codigo = q.get('codigo') ?? '';
			resultado = q.get('resultado') ?? '';
			reprocesosMin = q.get('reprocesos_min') ?? '';
			offset = 0;
			cargar();
			cargarConteo();
		});
		const unsub = sseStore.subscribe((ev) => {
			if (!ev.comprobante_id) return; // eventos de salud de APISUNAT: no cambian el listado
			let updated = false;
			items = items.map((row) => {
				if (row.id === ev.comprobante_id) {
					updated = true;
					return { ...row, estado: ev.estado };
				}
				return row;
			});
			if (!updated || ev.estado === 'ACEPTADO' || ev.estado === 'RECHAZADO' || ev.estado === 'EXCEPCION') {
				recargar();
			} else {
				recargarConteo();
			}
		});
		return unsub;
	});

	function aplicarFiltros() {
		const valores: Record<(typeof FILTROS_URL)[number], string> = {
			bandeja: bandeja === 'todas' ? '' : bandeja,
			tipo,
			estado,
			serie: serie.trim().toUpperCase(),
			cliente: cliente.trim(),
			desde,
			hasta,
			codigo: codigo.trim(),
			resultado,
			reprocesos_min: String(reprocesosMin ?? '')
		};
		const q = new URLSearchParams();
		for (const k of FILTROS_URL) if (valores[k]) q.set(k, valores[k]);
		const qs = q.toString() ? `?${q}` : '';
		if (qs === page.url.search) {
			offset = 0;
			cargar(); // misma URL: goto no navegaría
		} else {
			goto(`/comprobantes${qs}`, { replaceState: true, keepFocus: true, noScroll: true });
		}
	}

	function limpiarFiltros() {
		tipo = estado = serie = cliente = desde = hasta = codigo = resultado = reprocesosMin = '';
		aplicarFiltros();
	}

	function quitarCodigo() {
		codigo = '';
		aplicarFiltros();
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

	<!-- Bandejas: agrupan los estados por lo que hay que hacer con ellos -->
	<nav class="bandejas" aria-label="Bandejas">
		<button type="button" aria-pressed={bandeja === 'todas'} onclick={() => elegirBandeja('todas')}>Todas</button>
		{#each BANDEJAS as b (b.id)}
			<button
				type="button"
				aria-pressed={bandeja === b.id}
				class:alerta={b.id === 'cuarentena' && totalBandeja(b.estados) > 0}
				onclick={() => elegirBandeja(b.id)}
			>
				{b.label}
				<span class="font-mono-num cuenta">{totalBandeja(b.estados)}</span>
			</button>
		{/each}
	</nav>

	{#if bandeja === 'cuarentena'}
		<div class="surface-card flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-sm">
			<p class="text-[var(--ink-secondary)]">
				Revisa y corrige los comprobantes en ERROR o EXCEPCION. Los que están en DLQ agotaron sus reintentos y se pueden
				reencolar en bloque conservando su número.
			</p>
			{#if confirmarDLQ}
				<div class="flex items-center gap-2" role="group" aria-label="Confirmar reenvío de la DLQ">
					<span class="text-xs text-[var(--ink-secondary)]">
						¿Reencolar <span class="font-mono-num">{enDLQ}</span> comprobantes en DLQ?
					</span>
					<button type="button" class="btn-primary text-xs" disabled={reenviando} onclick={reenviarDLQ}>
						{reenviando ? 'Reencolando…' : 'Reencolar'}
					</button>
					<button type="button" class="btn-secondary text-xs" disabled={reenviando} onclick={() => (confirmarDLQ = false)}>
						Cancelar
					</button>
				</div>
			{:else}
				<button type="button" class="btn-secondary text-xs" disabled={enDLQ === 0} onclick={() => (confirmarDLQ = true)}>
					Reenviar todos los DLQ
				</button>
			{/if}
		</div>
		{#if avisoDLQ}
			<p class="text-xs text-[var(--ink-secondary)]" role="status">{avisoDLQ}</p>
		{/if}
	{/if}

	<!-- Filtros -->
	<form
		class="surface-card grid grid-cols-1 gap-3 p-4 sm:grid-cols-3 lg:grid-cols-5"
		onsubmit={(e) => {
			e.preventDefault();
			if (estado) bandeja = 'todas'; // un estado elegido a mano manda sobre la bandeja
			aplicarFiltros();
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
		<input type="date" bind:value={hasta} aria-label="Hasta" class="field-input text-xs" />

		<input
			type="text"
			bind:value={codigo}
			inputmode="numeric"
			maxlength={4}
			pattern="[0-9]{4}"
			title="Código SUNAT de 4 dígitos, p. ej. 2017"
			placeholder="Código SUNAT"
			aria-label="Código SUNAT"
			class="field-input font-mono-num text-xs"
		/>

		<select bind:value={resultado} aria-label="Filtrar por resultado de un intento" class="field-input text-xs">
			<option value="">Cualquier resultado</option>
			{#each Object.entries(RESULTADOS) as [cod, desc]}
				<option value={cod}>{desc}</option>
			{/each}
		</select>

		<input
			type="number"
			bind:value={reprocesosMin}
			min={1}
			max={100}
			placeholder="Reprocesos ≥"
			aria-label="Reprocesos manuales, como mínimo"
			class="field-input font-mono-num text-xs"
		/>

		<div class="flex gap-2">
			<button type="submit" class="btn-primary flex-1 text-xs">Filtrar</button>
			<button type="button" class="btn-secondary text-xs" onclick={limpiarFiltros}>Limpiar</button>
		</div>
	</form>

	{#if page.url.searchParams.get('codigo')}
		<div class="flex flex-wrap items-center gap-2 text-xs text-[var(--ink-secondary)]">
			<span>Comprobantes que recibieron el código SUNAT</span>
			<button type="button" class="badge badge-neutral font-mono-num gap-1" onclick={quitarCodigo}>
				{page.url.searchParams.get('codigo')}
				<span aria-hidden="true">×</span>
				<span class="sr-only">Quitar filtro de código</span>
			</button>
		</div>
	{/if}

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
								<td class="font-mono-num px-4 py-2.5 text-xs font-semibold whitespace-nowrap text-[var(--accent)]">
									<!-- Enlace real: con teclado (Enter) abre el panel; Ctrl/clic medio abre la página del caso. -->
									<a
										href="/comprobantes/{c.id}"
										class="hover:underline"
										onclick={(e) => {
											e.stopPropagation();
											if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
											e.preventDefault();
											selectedId = c.id;
										}}>{c.serie}-{String(c.correlativo).padStart(8, '0')}</a
									>
								</td>
								<td class="px-4 py-2.5 text-xs">{TIPOS_COMPROBANTE[c.tipo] ?? c.tipo}</td>
								<td class="px-4 py-2.5 text-xs">
									<div class="font-medium text-[var(--ink-primary)]">{c.cliente.nombre}</div>
									<div class="font-mono-num text-[11px] text-[var(--ink-muted)]">{c.cliente.num_doc}</div>
								</td>
								<td class="font-mono-num px-4 py-2.5 text-xs whitespace-nowrap">{c.fecha_emision}</td>
								<td class="font-mono-num px-4 py-2.5 text-right text-xs font-semibold whitespace-nowrap">
									{c.moneda} {c.total ?? '0.00'}
								</td>
								<td class="px-4 py-2.5">
									<span class={badgeClassEstado(c.estado)}>{c.estado}</span>
									{#if etiquetaBaja(c.estado_baja)}
										{@const b = etiquetaBaja(c.estado_baja)!}
										<span class={b.clase}>{b.texto}</span>
									{/if}
									{#if (c.reprocesos ?? 0) > UMBRAL_REPROCESOS}
										<span class="recurrente" title="Más de {UMBRAL_REPROCESOS} reprocesos: revisar si hay un problema recurrente">
											Reprocesado {c.reprocesos} veces
										</span>
									{/if}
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

<style>
	.bandejas {
		display: flex;
		flex-wrap: wrap;
		gap: 0.25rem;
		border-bottom: 1px solid var(--border-subtle);
	}
	.bandejas button {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		margin-bottom: -1px;
		padding: 0.5rem 0.875rem;
		font-size: 0.8125rem;
		font-weight: 500;
		color: var(--ink-muted);
		border-bottom: 2px solid transparent;
		transition:
			color var(--dur-ui) var(--ease-out),
			border-color var(--dur-ui) var(--ease-out);
	}
	.bandejas button:hover {
		color: var(--ink-primary);
	}
	.bandejas button[aria-pressed='true'] {
		color: var(--accent);
		font-weight: 600;
		border-bottom-color: var(--accent);
	}
	.cuenta {
		min-width: 1.5rem;
		padding: 0 0.375rem;
		font-size: 0.6875rem;
		line-height: 1.25rem;
		text-align: center;
		color: var(--ink-secondary);
		background: var(--bg-subtle);
		border-radius: 999px;
	}
	.bandejas button[aria-pressed='true'] .cuenta {
		color: var(--accent);
		background: var(--accent-tint);
	}
	.bandejas button.alerta .cuenta {
		color: #991b1b;
		background: #fef2f2;
	}
	.recurrente {
		display: block;
		margin-top: 0.25rem;
		font-size: 0.6875rem;
		font-weight: 600;
		white-space: nowrap;
		color: #92400e;
	}
</style>
