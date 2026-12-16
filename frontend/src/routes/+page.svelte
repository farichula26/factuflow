<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstado, TIPOS_COMPROBANTE } from '$lib/catalogos';
	import CpeDrawer from '$lib/components/CpeDrawer.svelte';
	import { fechaLima } from '$lib/fechas';
	import { sseStore } from '$lib/sse.svelte';
	import { throttle } from '$lib/throttle';
	import type { CPEResponse, KPIsResponse, ResilienciaResponse, SerieDTO } from '$lib/types';

	let kpis = $state<KPIsResponse | null>(null);
	let recientes = $state<CPEResponse[]>([]);
	let series = $state<SerieDTO[]>([]);
	let resEstado = $state<ResilienciaResponse | null>(null);
	let loading = $state(true);
	let error = $state('');

	let desde = $state('');
	let hasta = $state('');
	let selectedCpeId = $state<string | null>(null);

	function rangoMesActual() {
		hasta = fechaLima();
		desde = `${hasta.slice(0, 8)}01`;
	}

	function aplicarRangoDias(dias: number) {
		const hoy = new Date();
		const ini = new Date(hoy);
		ini.setDate(hoy.getDate() - dias);
		desde = fechaLima(ini);
		hasta = fechaLima(hoy);
		cargar();
	}

	async function cargar() {
		loading = true;
		error = '';
		try {
			const [k, list, ss, res] = await Promise.all([
				api.kpis(desde || undefined, hasta || undefined),
				api.listarCPE({ limit: 8 }),
				api.series(),
				api.resiliencia()
			]);
			kpis = k;
			recientes = list.items ?? [];
			series = ss ?? [];
			resEstado = res;
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Error al cargar indicadores.';
		} finally {
			loading = false;
		}
	}

	// Cada CPE emite ~4 eventos y cargar() son 4 endpoints pesados: una ráfaga del POS no debe multiplicarlos.
	const recargar = throttle(() => cargar(), 2000);

	$effect(() => {
		if (!desde && !hasta) rangoMesActual();
		cargar();
		return sseStore.subscribe(() => recargar());
	});

	const seriesBloqueadas = $derived(series.filter((s) => s.bloqueada));
	const enProceso = $derived(
		(kpis?.por_estado['ENCOLADO'] ?? 0) +
			(kpis?.por_estado['ENVIANDO'] ?? 0) +
			(kpis?.por_estado['PENDIENTE'] ?? 0)
	);
	const conFallo = $derived(
		(kpis?.por_estado['ERROR'] ?? 0) +
			(kpis?.por_estado['EXCEPCION'] ?? 0) +
			(kpis?.por_estado['DLQ'] ?? 0)
	);
	const maxDia = $derived(
		Math.max(1, ...(kpis?.por_dia ?? []).map((d) => Number(d.total) || 0))
	);
</script>

<div class="space-y-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">
				Panel de facturación
			</h1>
			<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
				Estado operativo de emisión CPE, colas de envío y actividad en tiempo real.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<button type="button" class="btn-secondary text-xs" onclick={() => aplicarRangoDias(0)}>
				Hoy
			</button>
			<button type="button" class="btn-secondary text-xs" onclick={() => aplicarRangoDias(6)}>
				7 días
			</button>
			<button
				type="button"
				class="btn-secondary text-xs"
				onclick={() => {
					rangoMesActual();
					cargar();
				}}
			>
				Mes actual
			</button>
			<input type="date" bind:value={desde} class="field-input w-auto text-xs" aria-label="Desde" />
			<input type="date" bind:value={hasta} class="field-input w-auto text-xs" aria-label="Hasta" />
			<button type="button" class="btn-secondary text-xs" onclick={cargar}>Aplicar</button>
			<a href={`/estadisticas?desde=${desde}&hasta=${hasta}`} class="btn-secondary text-xs">Ver estadísticas</a>
			<a href="/emitir" class="btn-primary text-xs">Nuevo comprobante</a>
		</div>
	</div>

	{#if error}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]">
			{error}
		</div>
	{/if}

	<!-- Alertas operativas accionables -->
	{#if seriesBloqueadas.length > 0 || (resEstado && resEstado.dlq.length > 0)}
		<div class="space-y-2">
			{#if seriesBloqueadas.length > 0}
				<div
					class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[#fecaca] bg-[#fef2f2] px-4 py-3 text-xs text-[#991b1b]"
					role="alert"
				>
					<span>
						<strong>{seriesBloqueadas.length} serie(s) bloqueada(s)</strong> por desfase de correlativo con APISUNAT ({seriesBloqueadas.map((s) => s.serie).join(', ')}).
					</span>
					<a href="/resiliencia" class="font-semibold underline">Reconciliar en Monitor de colas y reintentos</a>
				</div>
			{/if}
			{#if resEstado && resEstado.dlq.length > 0}
				<div
					class="flex flex-wrap items-center justify-between gap-3 rounded-md border border-[#fde68a] bg-[#fffbeb] px-4 py-3 text-xs text-[#92400e]"
					role="alert"
				>
					<span>
						<strong>{resEstado.dlq.length} comprobante(s) en DLQ</strong> requieren revisión o reencolado manual.
					</span>
					<a href="/resiliencia" class="font-semibold underline">Ir a Monitor de colas y reintentos</a>
				</div>
			{/if}
		</div>
	{/if}

	<!-- KPIs -->
	<div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
		<div class="surface-card p-4">
			<p class="text-xs font-medium text-[var(--ink-muted)]">Facturado aceptado (PEN)</p>
			<p class="font-mono-num mt-2 text-2xl font-bold text-[var(--ink-primary)]">
				S/ {kpis?.total_emitido_pen ?? '0.00'}
			</p>
			<p class="mt-1 text-xs text-[var(--ink-muted)]">
				{kpis?.cantidad ?? 0} comprobante(s) aceptados
			</p>
		</div>

		<div class="surface-card p-4">
			<p class="text-xs font-medium text-[var(--ink-muted)]">Facturado aceptado (USD)</p>
			<p class="font-mono-num mt-2 text-2xl font-bold text-[var(--ink-primary)]">
				US$ {kpis?.total_emitido_usd ?? '0.00'}
			</p>
			<p class="mt-1 text-xs text-[var(--ink-muted)]">Solo estado ACEPTADO</p>
		</div>

		<div class="surface-card p-4">
			<p class="text-xs font-medium text-[var(--ink-muted)]">En tránsito / cola</p>
			<p class="font-mono-num mt-2 text-2xl font-bold text-[#92400e]">{enProceso}</p>
			<p class="mt-1 text-xs text-[var(--ink-muted)]">
				Outbox pendiente: <span class="font-mono-num">{resEstado?.outbox_pendiente ?? 0}</span>
			</p>
		</div>

		<div class="surface-card p-4">
			<p class="text-xs font-medium text-[var(--ink-muted)]">Requieren atención</p>
			<p class="font-mono-num mt-2 text-2xl font-bold {conFallo > 0 ? 'text-[#991b1b]' : 'text-[var(--ink-primary)]'}">
				{conFallo}
			</p>
			<p class="mt-1 text-xs text-[var(--ink-muted)]">
				ERROR / EXCEPCION / DLQ · Rechazados: <span class="font-mono-num">{kpis?.por_estado['RECHAZADO'] ?? 0}</span>
			</p>
		</div>
	</div>

	<div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
		<!-- Gráfico diario en PEN -->
		<section class="surface-card p-5 lg:col-span-2">
			<div class="flex items-center justify-between">
				<h2 class="text-sm font-semibold text-[var(--ink-primary)]">
					Emisión aceptada por día (equivalente PEN)
				</h2>
				<span class="font-mono-num text-xs text-[var(--ink-muted)]">
					{desde} → {hasta}
				</span>
			</div>

			{#if loading && !kpis}
				<div class="mt-4 h-44 rounded bg-[var(--bg-subtle)]"></div>
			{:else if !kpis || kpis.por_dia.length === 0}
				<div class="mt-4 flex h-44 items-center justify-center rounded border border-dashed border-[var(--border-strong)] text-xs text-[var(--ink-muted)]">
					Sin comprobantes aceptados en el rango seleccionado.
				</div>
			{:else}
				<div class="mt-4 overflow-x-auto">
					<svg
						viewBox={`0 0 ${Math.max(420, kpis.por_dia.length * 56)} 170`}
						class="h-44 w-full min-w-[400px]"
						role="img"
						aria-label="Totales diarios emitidos"
					>
						{#each kpis.por_dia as d, idx}
							{@const val = Number(d.total) || 0}
							{@const barH = Math.max(4, Math.round((val / maxDia) * 110))}
							{@const x = idx * 56 + 16}
							{@const y = 130 - barH}
							<rect
								{x}
								{y}
								width="32"
								height={barH}
								rx="3"
								fill="#0f52ba"
							/>
							<text
								x={x + 16}
								y={y - 6}
								text-anchor="middle"
								font-size="9"
								fill="#334155"
								class="font-mono-num"
							>
								{val.toFixed(0)}
							</text>
							<text
								x={x + 16}
								y="150"
								text-anchor="middle"
								font-size="9"
								fill="#475569"
								class="font-mono-num"
							>
								{d.fecha.slice(5)}
							</text>
						{/each}
					</svg>
				</div>
			{/if}
		</section>

		<!-- Actividad SSE en tiempo real -->
		<section class="surface-card flex flex-col p-5">
			<div class="flex items-center justify-between">
				<h2 class="text-sm font-semibold text-[var(--ink-primary)]">Actividad SSE en vivo</h2>
				<span class="badge {sseStore.status === 'conectado' ? 'badge-ok' : 'badge-warn'}">
					{sseStore.status}
				</span>
			</div>

			<div class="mt-3 flex-1 space-y-2 overflow-y-auto max-h-56">
				{#if sseStore.eventos.length === 0}
					<p class="py-8 text-center text-xs text-[var(--ink-muted)]">
						Esperando transiciones de comprobantes en cola...
					</p>
				{:else}
					{#each sseStore.eventos as ev}
						<button
							type="button"
							class="feed-pulse surface-interactive block w-full rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-left text-xs"
							onclick={() => (selectedCpeId = ev.comprobante_id)}
						>
							<div class="flex items-center justify-between gap-2">
								<span class="font-mono-num truncate font-medium text-[var(--ink-primary)]">
									{ev.file_name || ev.comprobante_id.slice(0, 8)}
								</span>
								<span class={badgeClassEstado(ev.estado)}>{ev.estado}</span>
							</div>
							{#if ev.detalle}
								<p class="mt-1 truncate text-[11px] text-[var(--ink-muted)]">{ev.detalle}</p>
							{/if}
						</button>
					{/each}
				{/if}
			</div>
		</section>
	</div>

	<!-- Últimos comprobantes -->
	<section class="surface-card overflow-hidden">
		<div class="flex items-center justify-between border-b border-[var(--border-subtle)] px-5 py-3.5">
			<h2 class="text-sm font-semibold text-[var(--ink-primary)]">Comprobantes recientes</h2>
			<a href="/comprobantes" class="text-xs font-semibold text-[var(--accent)] hover:underline">
				Ver todos
			</a>
		</div>

		{#if recientes.length === 0}
			<div class="p-8 text-center text-sm text-[var(--ink-muted)]">
				Aún no hay comprobantes registrados. <a href="/emitir" class="font-semibold text-[var(--accent)] underline">Emitir el primero</a>.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="bg-[var(--bg-subtle)] text-xs text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">Número</th>
							<th class="px-4 py-2.5 font-medium">Tipo</th>
							<th class="px-4 py-2.5 font-medium">Cliente</th>
							<th class="px-4 py-2.5 font-medium">Emisión</th>
							<th class="px-4 py-2.5 font-medium text-right">Total</th>
							<th class="px-4 py-2.5 font-medium">Estado</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each recientes as c (c.id)}
							<tr
								class="row-hover cursor-pointer"
								onclick={() => (selectedCpeId = c.id)}
							>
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
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</div>

<CpeDrawer cpeId={selectedCpeId} onClose={() => (selectedCpeId = null)} onUpdated={cargar} />
