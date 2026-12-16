<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstado, TIPOS_COMPROBANTE } from '$lib/catalogos';
	import ApisunatCaida from '$lib/components/ApisunatCaida.svelte';
	import CpeDrawer from '$lib/components/CpeDrawer.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import { throttle } from '$lib/throttle';
	import type { ResilienciaResponse, SerieDTO } from '$lib/types';

	let data = $state<ResilienciaResponse | null>(null);
	let series = $state<SerieDTO[]>([]);
	let loading = $state(true);
	let error = $state('');
	let feedback = $state('');

	let busyId = $state<string | number | null>(null);
	let selectedCpeId = $state<string | null>(null);

	let nuevoTipo = $state('01');
	let nuevaSerie = $state('');
	let creandoSerie = $state(false);

	async function cargar() {
		loading = true;
		error = '';
		try {
			const [res, ss] = await Promise.all([api.resiliencia(), api.series()]);
			data = res;
			series = ss ?? [];
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Error al consultar el monitor de colas y reintentos.';
		} finally {
			loading = false;
		}
	}

	// Espera de un nivel de reintento (RETRY_DELAYS) en la unidad más legible: 1 min, 1 h, 45 s.
	function duracion(seg: number): string {
		if (seg % 3600 === 0) return `${seg / 3600} h`;
		if (seg % 60 === 0) return `${seg / 60} min`;
		return seg > 60 ? `${Math.floor(seg / 60)} min ${seg % 60} s` : `${seg} s`;
	}

	// Con ~7 000 CPE/día cada uno genera varios eventos: se recarga como máximo cada 2 s.
	const recargar = throttle(() => cargar(), 2000);

	$effect(() => {
		cargar();
		return sseStore.subscribe(recargar);
	});

	async function reencolar(id: string) {
		busyId = id;
		error = '';
		feedback = '';
		try {
			await api.reenviarCPE(id);
			feedback = 'Comprobante reencolado a cpe.emit.';
			await cargar();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo reencolar.';
		} finally {
			busyId = null;
		}
	}

	async function reconciliar(id: number) {
		busyId = id;
		error = '';
		feedback = '';
		try {
			const updated = await api.reconciliarSerie(id);
			feedback = `Serie ${updated.serie} reconciliada (último correlativo ${updated.ultimo_correlativo}).`;
			await cargar();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo reconciliar con APISUNAT.';
		} finally {
			busyId = null;
		}
	}

	async function crearSerie(e: Event) {
		e.preventDefault();
		if (!nuevaSerie.trim() || creandoSerie) return;
		creandoSerie = true;
		error = '';
		feedback = '';
		try {
			const creada = await api.crearSerie(nuevoTipo, nuevaSerie.trim().toUpperCase());
			feedback = creada.bloqueada
				? `Serie ${creada.serie} creada como bloqueada: reconcíliala para continuar.`
				: `Serie ${creada.serie} creada y verificada.`;
			nuevaSerie = '';
			await cargar();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo crear la serie.';
		} finally {
			creandoSerie = false;
		}
	}
</script>

<div class="space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">
				Monitor de colas y reintentos
			</h1>
			<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
				Reintentos por niveles, pausa automática si APISUNAT cae, Dead Letter Queue y reconciliación de correlativos.
			</p>
		</div>
		<button type="button" class="btn-secondary text-xs" onclick={cargar}>Actualizar</button>
	</div>

	<ApisunatCaida desde={data?.apisunat_caida_desde ?? null} />

	{#if error}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]">{error}</div>
	{/if}
	{#if feedback}
		<div class="rounded-md border border-[#a7f3d0] bg-[#ecfdf5] p-3 text-sm text-[#065f46]">{feedback}</div>
	{/if}

	<!-- Estado de colas + Outbox -->
	<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
		<div class="surface-card p-4">
			<p class="text-xs text-[var(--ink-muted)]">Estado del motor de colas</p>
			<div class="mt-2 flex items-center gap-2">
				<span class="badge {data?.kafka_ok ? 'badge-ok' : 'badge-err'}">
					{data?.kafka_ok ? 'Conectado' : 'Sin conexión'}
				</span>
			</div>
		</div>
		<div class="surface-card p-4">
			<p class="text-xs text-[var(--ink-muted)]">Outbox pendiente de publicar</p>
			<p class="font-mono-num mt-2 text-2xl font-bold text-[var(--ink-primary)]">
				{data?.outbox_pendiente ?? 0}
			</p>
		</div>
		<div class="surface-card p-4">
			<p class="text-xs text-[var(--ink-muted)]">Comprobantes en DLQ</p>
			<p class="font-mono-num mt-2 text-2xl font-bold {(data?.dlq.length ?? 0) > 0 ? 'text-[#991b1b]' : 'text-[var(--ink-primary)]'}">
				{data?.dlq.length ?? 0}
			</p>
		</div>
	</div>

	<!-- Pipeline 5 tópicos -->
	<section class="surface-card p-5">
		<h2 class="text-sm font-semibold text-[var(--ink-primary)]">Colas y niveles de reintento</h2>
		{#if loading && !data}
			<div class="mt-3 h-20 rounded bg-[var(--bg-subtle)]"></div>
		{:else if data && data.colas.length > 0}
			<div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
				{#each data.colas as cola}
					<div class="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5" title={`Tópico Kafka: ${cola.topic}`}>
						<p class="text-sm font-semibold text-[var(--ink-primary)]">{cola.nombre}</p>
						<p class="mt-0.5 text-xs text-[var(--ink-secondary)]">
							{cola.espera_seg ? `Espera ${duracion(cola.espera_seg)}` : cola.nombre === 'DLQ' ? 'Revisión manual' : 'Envío inmediato'}
						</p>
						<div class="mt-2 flex items-baseline justify-between">
							<span class="text-xs text-[var(--ink-muted)]">Lag</span>
							<span class="font-mono-num text-lg font-bold text-[var(--ink-primary)]">{cola.lag}</span>
						</div>
						<div class="mt-1 flex items-baseline justify-between">
							<span class="text-xs text-[var(--ink-muted)]">En espera</span>
							<span class="font-mono-num text-xs text-[var(--ink-secondary)]">{cola.en_espera}</span>
						</div>
					</div>
				{/each}
			</div>
		{:else}
			<p class="mt-3 text-xs text-[var(--ink-muted)]">Sin estadísticas de colas disponibles.</p>
		{/if}
	</section>

	<!-- DLQ -->
	<section class="surface-card overflow-hidden">
		<div class="border-b border-[var(--border-subtle)] px-5 py-3.5">
			<h2 class="text-sm font-semibold text-[var(--ink-primary)]">
				Dead Letter Queue (DLQ) — intervención manual
			</h2>
		</div>
		{#if !data || data.dlq.length === 0}
			<div class="p-6 text-center text-xs text-[var(--ink-muted)]">
				No hay comprobantes en la DLQ.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-xs">
					<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">FileName</th>
							<th class="px-4 py-2.5 font-medium">Último error</th>
							<th class="px-4 py-2.5 font-medium">Actualizado</th>
							<th class="px-4 py-2.5 font-medium text-right">Acción</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each data.dlq as item}
							<tr class="row-hover">
								<td class="px-4 py-2.5">
									<button
										type="button"
										class="font-mono-num font-semibold text-[var(--accent)] hover:underline"
										onclick={() => (selectedCpeId = item.id)}
									>
										{item.file_name}
									</button>
								</td>
								<td class="max-w-md truncate px-4 py-2.5 text-[#991b1b]">{item.last_error || '—'}</td>
								<td class="font-mono-num px-4 py-2.5 text-[var(--ink-muted)]">
									{new Date(item.updated_at).toLocaleString('es-PE')}
								</td>
								<td class="px-4 py-2.5 text-right">
									<button
										type="button"
										class="btn-primary px-3 py-1 text-xs"
										disabled={busyId === item.id}
										onclick={() => reencolar(item.id)}
									>
										{busyId === item.id ? 'Reencolando...' : 'Reencolar'}
									</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<!-- Recurrentes: el mismo CPE vuelve una y otra vez a la cuarentena -->
	<section class="surface-card overflow-hidden">
		<div class="border-b border-[var(--border-subtle)] px-5 py-3.5">
			<h2 class="text-sm font-semibold text-[var(--ink-primary)]">
				Recurrentes: más de 3 reprocesos ({data?.recurrentes.length ?? 0})
			</h2>
			<p class="text-xs text-[var(--ink-muted)]">
				Comprobantes reenviados o corregidos más de tres veces. Revisa si comparten la causa: cliente, serie o tipo de
				error.
			</p>
		</div>
		{#if !data || data.recurrentes.length === 0}
			<div class="p-6 text-center text-xs text-[var(--ink-muted)]">Ningún comprobante supera los tres reprocesos.</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-xs">
					<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">FileName</th>
							<th class="px-4 py-2.5 font-medium">Estado</th>
							<th class="px-4 py-2.5 font-medium text-right">Reprocesos</th>
							<th class="px-4 py-2.5 font-medium">Último error</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each data.recurrentes as item (item.id)}
							<tr class="row-hover cursor-pointer" onclick={() => (selectedCpeId = item.id)}>
								<td class="font-mono-num px-4 py-2.5 font-semibold text-[var(--accent)]">{item.file_name}</td>
								<td class="px-4 py-2.5"><span class={badgeClassEstado(item.estado)}>{item.estado}</span></td>
								<td class="font-mono-num px-4 py-2.5 text-right font-semibold text-[#92400e]">{item.reprocesos}</td>
								<td class="max-w-md truncate px-4 py-2.5 text-[var(--ink-muted)]">{item.last_error || '—'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<!-- En reintento -->
	<section class="surface-card overflow-hidden">
		<div class="border-b border-[var(--border-subtle)] px-5 py-3.5">
			<h2 class="text-sm font-semibold text-[var(--ink-primary)]">
				Comprobantes en curso / reintento ({data?.en_reintento.length ?? 0})
			</h2>
		</div>
		{#if !data || data.en_reintento.length === 0}
			<div class="p-6 text-center text-xs text-[var(--ink-muted)]">
				Ningún comprobante esperando reintento o poll.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-xs">
					<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">FileName</th>
							<th class="px-4 py-2.5 font-medium">Estado</th>
							<th class="px-4 py-2.5 font-medium">Nivel / Resultado</th>
							<th class="px-4 py-2.5 font-medium">Detalle</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each data.en_reintento as item}
							<tr class="row-hover cursor-pointer" onclick={() => (selectedCpeId = item.id)}>
								<td class="font-mono-num px-4 py-2.5 font-semibold text-[var(--accent)]">{item.file_name}</td>
								<td class="px-4 py-2.5"><span class={badgeClassEstado(item.estado)}>{item.estado}</span></td>
								<td class="font-mono-num px-4 py-2.5">{item.nivel || '0'} · {item.resultado || '—'}</td>
								<td class="max-w-md truncate px-4 py-2.5 text-[var(--ink-muted)]">{item.last_error || '—'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<!-- Series y reconciliación -->
	<section class="surface-card overflow-hidden">
		<div class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-3.5">
			<div>
				<h2 class="text-sm font-semibold text-[var(--ink-primary)]">Series y reconciliación de correlativos</h2>
				<p class="text-xs text-[var(--ink-muted)]">
					Sincroniza el último correlativo local contra <code>lastDocument</code> de APISUNAT.
				</p>
			</div>

			<form class="flex flex-wrap items-center gap-2" onsubmit={crearSerie}>
				<select bind:value={nuevoTipo} aria-label="Tipo de nueva serie" class="field-input w-auto text-xs">
					{#each Object.entries(TIPOS_COMPROBANTE) as [cod, desc]}
						<option value={cod}>{cod} — {desc}</option>
					{/each}
				</select>
				<input
					type="text"
					bind:value={nuevaSerie}
					maxlength={4}
					placeholder="F002"
					class="field-input font-mono-num w-24 uppercase text-xs"
				/>
				<button type="submit" class="btn-secondary text-xs" disabled={creandoSerie}>
					{creandoSerie ? 'Creando...' : 'Registrar serie'}
				</button>
			</form>
		</div>

		<div class="overflow-x-auto">
			<table class="w-full text-left text-xs">
				<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
					<tr>
						<th class="px-4 py-2.5 font-medium">Tipo</th>
						<th class="px-4 py-2.5 font-medium">Serie</th>
						<th class="px-4 py-2.5 font-medium text-right">Último correlativo</th>
						<th class="px-4 py-2.5 font-medium">Estado</th>
						<th class="px-4 py-2.5 font-medium">Motivo</th>
						<th class="px-4 py-2.5 font-medium text-right">Acción</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-[var(--border-subtle)]">
					{#each series as s}
						<tr>
							<td class="px-4 py-2.5">{s.tipo} — {TIPOS_COMPROBANTE[s.tipo] ?? s.tipo}</td>
							<td class="font-mono-num px-4 py-2.5 font-semibold">{s.serie}</td>
							<td class="font-mono-num px-4 py-2.5 text-right font-semibold">{s.ultimo_correlativo}</td>
							<td class="px-4 py-2.5">
								{#if s.bloqueada}
									<span class="badge badge-err">Bloqueada</span>
								{:else if s.activa}
									<span class="badge badge-ok">Activa</span>
								{:else}
									<span class="badge badge-neutral">Inactiva</span>
								{/if}
							</td>
							<td class="px-4 py-2.5 text-[var(--ink-muted)]">{s.motivo_bloqueo || '—'}</td>
							<td class="px-4 py-2.5 text-right">
								<!-- Solo las bloqueadas: en una activa el número ya coincide con APISUNAT. -->
								{#if s.bloqueada}
									<button
										type="button"
										class="btn-secondary px-3 py-1 text-xs"
										disabled={busyId === s.id}
										onclick={() => reconciliar(s.id)}
									>
										{busyId === s.id ? 'Reconciliando...' : 'Reconciliar con APISUNAT'}
									</button>
								{:else}
									<span class="text-[var(--ink-muted)]">—</span>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</section>
</div>

<CpeDrawer cpeId={selectedCpeId} onClose={() => (selectedCpeId = null)} onUpdated={cargar} />
