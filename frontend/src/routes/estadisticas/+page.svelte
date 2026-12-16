<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import uPlot from 'uplot';
	import { api, ApiError } from '$lib/api';
	import { TIPOS_COMPROBANTE } from '$lib/catalogos';
	import Grafica from '$lib/components/Grafica.svelte';
	import { apilar, soles, tasa } from '$lib/estadisticas';
	import { sseStore } from '$lib/sse.svelte';
	import { throttle } from '$lib/throttle';
	import { turnos } from '$lib/turnos';
	import { formatoDuracion } from '$lib/trazabilidad';
	import type { DimensionEstDTO, EstadisticasResponse } from '$lib/types';

	let data = $state<EstadisticasResponse | null>(null);
	let loading = $state(true);
	let error = $state('');
	let desde = $state('');
	let hasta = $state('');
	let agrupar = $state('');
	let vista = $state<'origen' | 'tipo' | 'serie'>('origen');

	// Fechas en hora local del navegador (Perú): YYYY-MM-DD.
	const iso = (d: Date) => d.toLocaleDateString('en-CA');
	const haceDias = (n: number) => {
		const d = new Date();
		d.setDate(d.getDate() - n);
		return iso(d);
	};
	const inicioMes = () => {
		const d = new Date();
		return iso(new Date(d.getFullYear(), d.getMonth(), 1));
	};
	const PRESETS = [
		{ id: '7d', label: '7 días', desde: () => haceDias(6) },
		{ id: '30d', label: '30 días', desde: () => haceDias(29) },
		{ id: 'mes', label: 'Este mes', desde: inicioMes },
		{ id: '90d', label: '90 días', desde: () => haceDias(89) },
		{ id: 'anio', label: '12 meses', desde: () => haceDias(364) }
	];
	const presetActivo = $derived(PRESETS.find((p) => p.desde() === desde && hasta === iso(new Date()))?.id ?? '');

	const turno = turnos();
	async function cargar() {
		const vigente = turno();
		loading = true;
		error = '';
		try {
			const r = await api.estadisticas(desde, hasta, agrupar || undefined);
			if (vigente()) data = r;
		} catch (e) {
			if (!vigente()) return;
			error = e instanceof ApiError ? e.message : 'No se pudieron cargar las estadísticas.';
			// Un rango inválido no tiene datos; ante un fallo de red se conservan los anteriores, atenuados.
			if (e instanceof ApiError && e.status === 422) data = null;
		} finally {
			if (vigente()) loading = false;
		}
	}

	// El rango vive en la URL (?desde&hasta&agrupar) para poder compartirlo.
	$effect(() => {
		const q = page.url.searchParams;
		untrack(() => {
			desde = q.get('desde') ?? inicioMes();
			hasta = q.get('hasta') ?? iso(new Date());
			agrupar = q.get('agrupar') ?? '';
			cargar();
		});
	});

	// Con miles de CPE al día cada uno emite varios eventos: se recalcula como máximo cada 10 s.
	const recargar = throttle(() => cargar(), 10_000);
	$effect(() => sseStore.subscribe((ev) => ev.comprobante_id && recargar()));

	function aplicar(d = desde, h = hasta, a = agrupar) {
		if (d && h && d > h) {
			error = 'La fecha «Desde» es posterior a «Hasta»: corrígela para ver el rango.';
			return;
		}
		const q = new URLSearchParams({ desde: d, hasta: h });
		if (a) q.set('agrupar', a);
		const qs = `?${q}`;
		if (qs === page.url.search) cargar();
		else goto(`/estadisticas${qs}`, { replaceState: true, keepFocus: true, noScroll: true });
	}

	// --- Formato ---
	const nf = new Intl.NumberFormat('es-PE');
	const pct = (v: number | null | undefined) =>
		v == null ? '—' : `${(v * 100).toLocaleString('es-PE', { maximumFractionDigits: 1 })} %`;
	const segs = (s: number | null | undefined) => (s == null ? '—' : formatoDuracion(s * 1000));
	const msTxt = (v: number | null | undefined) => (v == null ? '—' : `${nf.format(Math.round(v))} ms`);
	const MESES = ['ene', 'feb', 'mar', 'abr', 'may', 'jun', 'jul', 'ago', 'sep', 'oct', 'nov', 'dic'];
	function etiqueta(periodo: string, a: string): string {
		const [y, m, d] = periodo.split('-').map(Number);
		if (a === 'mes') return `${MESES[m - 1]} ${y}`;
		return `${a === 'semana' ? 'sem. ' : ''}${d} ${MESES[m - 1]}`;
	}
	const css = (v: string) =>
		typeof document === 'undefined' ? '#888' : getComputedStyle(document.documentElement).getPropertyValue(v).trim();
	const nombreTipo: Record<string, string> = { rechazo: 'Rechazo', excepcion: 'Excepción', observacion: 'Observación' };
	const badgeTipo: Record<string, string> = {
		rechazo: 'badge badge-err',
		excepcion: 'badge badge-excep',
		observacion: 'badge badge-warn'
	};

	// --- Derivados ---
	const conFallo = $derived(
		data ? data.totales.rechazados + data.totales.error + data.totales.excepcion + data.totales.dlq : 0
	);
	const vacio = $derived(data !== null && data.totales.emitidos === 0 && data.caidas.length === 0);
	const maxError = $derived(Math.max(1, ...(data?.errores ?? []).map((e) => e.cantidad)));
	const dimension = $derived<DimensionEstDTO[]>(
		data ? (vista === 'origen' ? data.por_origen : vista === 'tipo' ? data.por_tipo : data.por_serie) : []
	);
	const claveDim = (c: string) =>
		vista === 'tipo' ? (TIPOS_COMPROBANTE[c] ?? c) : vista === 'origen' && c === 'ui' ? 'Interfaz web' : c;

	// Series del gráfico por estado, en el orden de apilado validado (de abajo hacia arriba).
	const grupos = $derived(
		data
			? [
					{ label: 'Aceptados', color: css('--serie-aceptado'), v: data.serie.map((p) => p.aceptados) },
					{ label: 'Rechazados', color: css('--serie-rechazado'), v: data.serie.map((p) => p.rechazados) },
					{
						label: 'Cuarentena',
						color: css('--serie-cuarentena'),
						v: data.serie.map((p) => p.error + p.excepcion + p.dlq)
					},
					{ label: 'En curso', color: css('--serie-curso'), v: data.serie.map((p) => p.en_proceso) }
				]
			: []
	);

	function ejeX(labels: string[]): uPlot.Axis {
		return {
			stroke: css('--ink-muted'),
			grid: { show: false },
			ticks: { show: false },
			incrs: [1, 2, 3, 4, 5, 7, 10, 14, 15, 30, 60],
			values: (_u, splits) => splits.map((i) => (Number.isInteger(i) && labels[i] ? labels[i] : '')),
			font: '11px "Public Sans", sans-serif'
		};
	}
	const ejeY = (fmt: (v: number) => string): uPlot.Axis => ({
		stroke: css('--ink-muted'),
		grid: { stroke: css('--border-subtle'), width: 1 },
		ticks: { show: false },
		values: (_u, splits) => splits.map(fmt),
		font: '11px "JetBrains Mono", monospace',
		size: 48
	});

	const grafEstados = $derived.by(() => {
		if (!data || data.serie.length === 0) return null;
		const labels = data.serie.map((p) => etiqueta(p.periodo, data!.agrupar));
		const acum = apilar(grupos.map((g) => g.v));
		const bars = uPlot.paths.bars!({ size: [0.72, 56], align: 0 });
		// El acumulado más alto se dibuja primero para que cada tramo quede visible encima del anterior.
		const orden = grupos.map((_, k) => k).reverse();
		const opts: Omit<uPlot.Options, 'width' | 'height'> = {
			scales: { x: { time: false, range: (_u, min, max) => [min - 0.5, max + 0.5] }, y: { range: (_u, _m, max) => [0, Math.max(1, max)] } },
			cursor: { sync: { key: 'estadisticas' }, points: { show: false } },
			legend: { live: true },
			series: [
				{ label: 'Periodo', value: (_u, v) => (v == null ? '—' : (labels[v] ?? '')) },
				...orden.map((k) => ({
					label: grupos[k].label,
					fill: grupos[k].color,
					stroke: css('--bg-surface'),
					width: 1,
					paths: bars,
					points: { show: false },
					value: (_u: uPlot, _v: number | null, _si: number, i: number | null) =>
						i == null ? '—' : nf.format(grupos[k].v[i])
				}))
			],
			axes: [ejeX(labels), ejeY((v) => nf.format(v))]
		};
		const d: uPlot.AlignedData = [labels.map((_, i) => i), ...orden.map((k) => acum[k])];
		return { opts, data: d, clave: `${data.agrupar}|${labels.join()}` };
	});

	const grafTasa = $derived.by(() => {
		if (!data || data.serie.length === 0) return null;
		const labels = data.serie.map((p) => etiqueta(p.periodo, data!.agrupar));
		const valores = data.serie.map((p) => {
			const t = tasa(p.aceptados, p.emitidos - p.en_proceso);
			return t == null ? null : Math.round(t * 1000) / 10;
		});
		const opts: Omit<uPlot.Options, 'width' | 'height'> = {
			scales: { x: { time: false, range: (_u, min, max) => [min - 0.5, max + 0.5] }, y: { range: [0, 100] } },
			cursor: { sync: { key: 'estadisticas' }, points: { size: 8 } },
			legend: { live: true },
			series: [
				{ label: 'Periodo', value: (_u, v) => (v == null ? '—' : (labels[v] ?? '')) },
				{
					label: 'Aceptación',
					stroke: css('--accent'),
					width: 2,
					spanGaps: false,
					points: { show: valores.length <= 31, size: 8, fill: css('--bg-surface') },
					value: (_u, v) => (v == null ? '—' : `${v.toLocaleString('es-PE')} %`)
				}
			],
			axes: [ejeX(labels), ejeY((v) => `${v} %`)]
		};
		return { opts, data: [labels.map((_, i) => i), valores] as uPlot.AlignedData, clave: `${data.agrupar}|${labels.join()}` };
	});

	function teclasPestanas(e: KeyboardEvent) {
		const ids = ['origen', 'tipo', 'serie'] as const;
		const i = ids.indexOf(vista);
		if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
			e.preventDefault();
			vista = ids[(i + (e.key === 'ArrowRight' ? 1 : 2)) % 3];
			document.getElementById(`tab-${vista}`)?.focus();
		}
	}
</script>

<svelte:head>
	<title>Estadísticas · FactuYa</title>
</svelte:head>

<div class="space-y-6">
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">Estadísticas</h1>
			<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
				Histórico de emisión: cuántos se aceptaron, qué falló y cuánto tardó SUNAT en responder.
			</p>
		</div>
	</div>

	<!-- Rango: presets + fechas a mano + agrupación -->
	<form
		class="rango flex flex-wrap items-center gap-2"
		onsubmit={(e) => {
			e.preventDefault();
			aplicar();
		}}
	>
		<div class="segmentado" role="group" aria-label="Rango rápido">
			{#each PRESETS as p (p.id)}
				<button
					type="button"
					aria-pressed={presetActivo === p.id}
					onclick={() => aplicar(p.desde(), iso(new Date()), agrupar)}
				>
					{p.label}
				</button>
			{/each}
		</div>
		<input type="date" bind:value={desde} aria-label="Desde" class="field-input w-auto text-xs" />
		<input type="date" bind:value={hasta} aria-label="Hasta" class="field-input w-auto text-xs" />
		<select bind:value={agrupar} aria-label="Agrupar por" class="field-input w-auto text-xs">
			<option value="">Agrupar: automático</option>
			<option value="dia">Por día</option>
			<option value="semana">Por semana</option>
			<option value="mes">Por mes</option>
		</select>
		<button type="submit" class="btn-secondary text-xs">Aplicar</button>
	</form>

	{#if error}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]" role="alert">{error}</div>
	{/if}

	{#if loading && !data}
		<div class="space-y-4" aria-busy="true" aria-label="Cargando estadísticas">
			<div class="h-20 rounded-lg bg-[var(--bg-subtle)]"></div>
			<div class="h-72 rounded-lg bg-[var(--bg-subtle)]"></div>
			<div class="grid gap-4 lg:grid-cols-3">
				<div class="h-56 rounded-lg bg-[var(--bg-subtle)] lg:col-span-2"></div>
				<div class="h-56 rounded-lg bg-[var(--bg-subtle)]"></div>
			</div>
		</div>
	{:else if data && vacio}
		<div class="surface-card p-10 text-center">
			<p class="text-sm font-semibold text-[var(--ink-primary)]">Sin comprobantes en este rango</p>
			<p class="mt-1 text-sm text-[var(--ink-muted)]">Elige otro rango o emite un comprobante para empezar el histórico.</p>
			<a href="/emitir" class="btn-primary mt-4 inline-flex text-xs">Emitir comprobante</a>
		</div>
	{:else if data}
		<!-- Atenuado mientras recarga o si el último intento falló: lo que se ve es del rango anterior. -->
		<div class="space-y-6 transition-opacity" class:opacity-60={loading || !!error}>
			<!-- Indicadores del rango -->
			<dl class="indicadores surface-card">
				<div>
					<dt>Emitidos</dt>
					<dd class="font-mono-num">{nf.format(data.totales.emitidos)}</dd>
					<p>S/ {soles(data.totales.importe_pen)} aceptados</p>
				</div>
				<div>
					<dt>Aceptación</dt>
					<dd class="font-mono-num">{pct(data.totales.tasa_aceptacion)}</dd>
					<p>{nf.format(data.totales.aceptados)} aceptados de {nf.format(data.totales.emitidos - data.totales.en_proceso)} terminados</p>
				</div>
				<div>
					<dt>Con fallo</dt>
					<dd class="font-mono-num" class:text-[#991b1b]={conFallo > 0}>{nf.format(conFallo)}</dd>
					<p>
						<a class="enlace" href={`/comprobantes?estado=RECHAZADO,ERROR,EXCEPCION,DLQ&desde=${data.desde}&hasta=${data.hasta}`}>
							Ver comprobantes
						</a>
					</p>
				</div>
				<div>
					<dt>Tiempo a la aceptación</dt>
					<dd class="font-mono-num">{segs(data.tiempos.aceptacion_p50_s)}</dd>
					<p>mediana; 9 de cada 10 en {segs(data.tiempos.aceptacion_p90_s)}</p>
				</div>
				<div>
					<dt>Disponibilidad de APISUNAT</dt>
					<dd class="font-mono-num">{pct(data.disponibilidad)}</dd>
					<p>{data.caidas.length === 0 ? 'Sin caídas' : `${data.caidas.length} caída${data.caidas.length === 1 ? '' : 's'}, ${formatoDuracion(data.tiempo_caido_s * 1000)}`}</p>
				</div>
			</dl>

			<!-- Volumen por estado y tasa de aceptación -->
			<section class="surface-card min-w-0 p-4 sm:p-5" aria-labelledby="g-estados">
				<div class="mb-3 flex flex-wrap items-baseline justify-between gap-2">
					<h2 id="g-estados" class="text-sm font-semibold text-[var(--ink-primary)]">Comprobantes por estado</h2>
					<p class="text-xs text-[var(--ink-muted)]">
						Por {data.agrupar === 'dia' ? 'día' : data.agrupar} de emisión. Pasa el cursor para ver cada periodo.
					</p>
				</div>
				{#if grafEstados}
					<Grafica
						opts={grafEstados.opts}
						data={grafEstados.data}
						clave={grafEstados.clave}
						height={240}
						label="Barras apiladas de comprobantes por estado y periodo"
					/>
				{/if}
				{#if grafTasa}
					<h3 class="mb-1 mt-5 text-xs font-semibold text-[var(--ink-secondary)]">Tasa de aceptación por periodo</h3>
					<Grafica opts={grafTasa.opts} data={grafTasa.data} clave={grafTasa.clave} height={130} label="Línea de la tasa de aceptación por periodo" />
				{/if}
				<details class="mt-3 text-xs">
					<summary class="cursor-pointer text-[var(--accent)]">Ver los datos en tabla</summary>
					<div class="mt-2 overflow-x-auto">
						<table class="tabla">
							<thead>
								<tr>
									<th>Periodo</th><th class="num">Emitidos</th><th class="num">Aceptados</th><th class="num">Rechazados</th>
									<th class="num">Cuarentena</th><th class="num">En curso</th><th class="num">Importe aceptado (S/)</th>
								</tr>
							</thead>
							<tbody>
								{#each data.serie as p (p.periodo)}
									<tr>
										<td>{etiqueta(p.periodo, data.agrupar)}</td>
										<td class="num">{nf.format(p.emitidos)}</td>
										<td class="num">{nf.format(p.aceptados)}</td>
										<td class="num">{nf.format(p.rechazados)}</td>
										<td class="num">{nf.format(p.error + p.excepcion + p.dlq)}</td>
										<td class="num">{nf.format(p.en_proceso)}</td>
										<td class="num">{soles(p.importe_pen)}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				</details>
			</section>

			<div class="grid gap-4 lg:grid-cols-3">
				<!-- Errores frecuentes -->
				<section class="surface-card min-w-0 p-4 sm:p-5 lg:col-span-2" aria-labelledby="g-errores">
					<h2 id="g-errores" class="text-sm font-semibold text-[var(--ink-primary)]">Errores y observaciones de SUNAT</h2>
					<p class="mt-0.5 text-xs text-[var(--ink-muted)]">De los comprobantes emitidos en el rango, aunque SUNAT respondiera después.</p>
					{#if data.errores.length === 0}
						<p class="mt-3 text-sm text-[var(--ink-muted)]">SUNAT no devolvió códigos de error ni observaciones para los comprobantes de este rango.</p>
					{:else}
						<div class="mt-3 overflow-x-auto">
							<table class="tabla">
								<thead>
									<tr><th>Código</th><th>Tipo</th><th>Último mensaje</th><th class="num">Veces</th><th class="num">CPE</th></tr>
								</thead>
								<tbody>
									{#each data.errores as e (e.codigo + e.tipo)}
										<tr>
											<td>
												<a
													class="enlace font-mono-num font-semibold"
													href={`/comprobantes?codigo=${e.codigo}&desde=${data.desde}&hasta=${data.hasta}`}
													title="Ver los comprobantes con el código {e.codigo}"
												>
													{e.codigo}
												</a>
											</td>
											<td><span class={badgeTipo[e.tipo]}>{nombreTipo[e.tipo]}</span></td>
											<td class="max-w-[22rem] truncate text-[var(--ink-secondary)]" title={e.descripcion_oficial || e.ultimo_mensaje}>
												{e.descripcion_oficial || e.ultimo_mensaje || '—'}
											</td>
											<td class="num">
												<div class="flex items-center justify-end gap-2">
													<span class="barra" aria-hidden="true"><span style:width="{(e.cantidad / maxError) * 100}%"></span></span>
													{nf.format(e.cantidad)}
												</div>
											</td>
											<td class="num">{nf.format(e.comprobantes)}</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
					<p class="mt-3 text-xs text-[var(--ink-muted)]">
						Fallos de comunicación con APISUNAT: {nf.format(data.tecnicos.por_resultado.transitorio)} temporales,
						{nf.format(data.tecnicos.por_resultado.ambiguo)} ambiguos y {nf.format(data.tecnicos.por_resultado.dlq)} enviados a
						cuarentena (HTTP 4xx: {nf.format(data.tecnicos.por_http['4xx'])}, 5xx: {nf.format(data.tecnicos.por_http['5xx'])}, sin
						respuesta: {nf.format(data.tecnicos.por_http.red)}).
					</p>
				</section>

				<!-- Tiempos y reintentos -->
				<section class="surface-card min-w-0 p-4 sm:p-5" aria-labelledby="g-tiempos">
					<h2 id="g-tiempos" class="text-sm font-semibold text-[var(--ink-primary)]">Tiempos y reintentos</h2>
					<dl class="pares mt-3">
						<dt>Aceptación, mediana</dt>
						<dd>{segs(data.tiempos.aceptacion_p50_s)}</dd>
						<dt>Aceptación, 9 de cada 10</dt>
						<dd>{segs(data.tiempos.aceptacion_p90_s)}</dd>
						<dt>Aceptación, la más lenta</dt>
						<dd>{segs(data.tiempos.aceptacion_max_s)}</dd>
						<dt>Con reintentos automáticos</dt>
						<dd>{pct(tasa(data.tiempos.con_reintentos, data.totales.emitidos))} <span>({nf.format(data.tiempos.con_reintentos)})</span></dd>
						<dt>Corregidos o reenviados a mano</dt>
						<dd>{pct(tasa(data.tiempos.con_reprocesos, data.totales.emitidos))} <span>({nf.format(data.tiempos.con_reprocesos)})</span></dd>
						<dt>Respuesta de APISUNAT, mediana</dt>
						<dd>{msTxt(data.tiempos.latencia_p50_ms)}</dd>
						<dt>Respuesta de APISUNAT, 9 de cada 10</dt>
						<dd>{msTxt(data.tiempos.latencia_p90_ms)}</dd>
					</dl>
				</section>
			</div>

			<div class="grid gap-4 lg:grid-cols-3">
				<!-- Comparación por origen / tipo / serie -->
				<section class="surface-card min-w-0 p-4 sm:p-5 lg:col-span-2" aria-labelledby="g-comparar">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<h2 id="g-comparar" class="text-sm font-semibold text-[var(--ink-primary)]">¿Quién genera más fallos?</h2>
						<div class="segmentado" role="tablist" aria-label="Comparar por" tabindex="-1" onkeydown={teclasPestanas}>
							{#each [['origen', 'Origen'], ['tipo', 'Tipo'], ['serie', 'Serie']] as [id, txt] (id)}
								<button
									type="button"
									role="tab"
									id={`tab-${id}`}
									aria-selected={vista === id}
									aria-controls="panel-comparar"
									tabindex={vista === id ? 0 : -1}
									onclick={() => (vista = id as typeof vista)}
								>
									{txt}
								</button>
							{/each}
						</div>
					</div>
					<div id="panel-comparar" role="tabpanel" aria-labelledby={`tab-${vista}`} class="mt-3 overflow-x-auto">
						<table class="tabla">
							<thead>
								<tr>
									<th>{vista === 'origen' ? 'Origen' : vista === 'tipo' ? 'Tipo' : 'Serie'}</th>
									<th class="num">Emitidos</th><th class="num">Aceptados</th><th class="num">Con fallo</th><th>Aceptación</th>
								</tr>
							</thead>
							<tbody>
								{#each dimension as d (d.clave)}
									{@const t = tasa(d.aceptados, d.emitidos)}
									<tr>
										<td class={vista === 'tipo' ? '' : 'font-mono-num'}>{claveDim(d.clave)}</td>
										<td class="num">{nf.format(d.emitidos)}</td>
										<td class="num">{nf.format(d.aceptados)}</td>
										<td class="num" class:text-[#991b1b]={d.fallidos > 0}>{nf.format(d.fallidos)}</td>
										<td>
											<div class="flex items-center gap-2">
												<span class="barra barra-ok" aria-hidden="true"><span style:width="{(t ?? 0) * 100}%"></span></span>
												<span class="font-mono-num whitespace-nowrap text-xs">{pct(t)}</span>
											</div>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				</section>

				<!-- Caídas de APISUNAT -->
				<section class="surface-card min-w-0 p-4 sm:p-5" aria-labelledby="g-caidas">
					<h2 id="g-caidas" class="text-sm font-semibold text-[var(--ink-primary)]">Caídas de APISUNAT</h2>
					{#if data.caidas.length === 0}
						<p class="mt-3 text-sm text-[var(--ink-muted)]">APISUNAT respondió durante todo el rango.</p>
					{:else}
						<p class="mt-1 text-xs text-[var(--ink-muted)]">
							{formatoDuracion(data.tiempo_caido_s * 1000)} sin servicio en total. Durante una caída la cola se pausa sin perder comprobantes.
						</p>
						<ol class="mt-3 space-y-2">
							{#each data.caidas.toReversed().slice(0, 12) as c (c.inicio)}
								<li class="flex items-baseline justify-between gap-3 text-xs">
									<time class="font-mono-num text-[var(--ink-secondary)]" datetime={c.inicio}>
										{new Date(c.inicio).toLocaleString('es-PE', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit', hour12: false })}
									</time>
									{#if c.fin}
										<span class="font-mono-num font-semibold text-[var(--ink-primary)]">{formatoDuracion(c.duracion_s * 1000)}</span>
									{:else}
										<span class="badge badge-err">En curso · {formatoDuracion(c.duracion_s * 1000)}</span>
									{/if}
								</li>
							{/each}
						</ol>
					{/if}
				</section>
			</div>
		</div>
	{/if}
</div>

<style>
	/* .field-input fija width: 100% fuera de las capas de Tailwind; en la barra de rango cada control mide lo suyo. */
	.rango > .field-input {
		width: auto;
	}
	.segmentado {
		display: inline-flex;
		border: 1px solid var(--border-subtle);
		border-radius: 0.375rem;
		background: var(--bg-surface);
		padding: 2px;
	}
	.segmentado button {
		font-size: 0.75rem;
		padding: 0.3rem 0.65rem;
		border-radius: 0.25rem;
		color: var(--ink-secondary);
		transition: background-color var(--dur-ui) var(--ease-out), color var(--dur-ui) var(--ease-out);
	}
	.segmentado button:hover {
		color: var(--ink-primary);
	}
	.segmentado button[aria-pressed='true'],
	.segmentado button[aria-selected='true'] {
		background: var(--accent-tint);
		color: var(--accent);
		font-weight: 600;
	}
	.segmentado button:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: 1px;
	}
	@media (prefers-reduced-motion: reduce) {
		.segmentado button {
			transition: none;
		}
	}

	/* Indicadores: una fila de cifras separadas por filetes, no tarjetas sueltas. */
	.indicadores {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(10.5rem, 1fr));
		transition: opacity var(--dur-ui) var(--ease-out);
	}
	.indicadores > div {
		padding: 0.9rem 1.1rem;
		border-left: 1px solid var(--border-subtle);
		margin-left: -1px;
	}
	.indicadores dt {
		font-size: 0.75rem;
		color: var(--ink-muted);
	}
	.indicadores dd {
		white-space: nowrap;
		margin-top: 0.15rem;
		font-size: 1.5rem;
		line-height: 1.2;
		font-weight: 600;
		color: var(--ink-primary);
	}
	.indicadores p {
		margin-top: 0.2rem;
		font-size: 0.6875rem;
		color: var(--ink-muted);
	}

	.tabla {
		width: 100%;
		font-size: 0.75rem;
		text-align: left;
	}
	.tabla th {
		font-weight: 500;
		color: var(--ink-muted);
		padding: 0.4rem 0.5rem;
		border-bottom: 1px solid var(--border-subtle);
		white-space: nowrap;
	}
	.tabla td {
		padding: 0.45rem 0.5rem;
		border-bottom: 1px solid var(--bg-subtle);
		color: var(--ink-primary);
	}
	.tabla .num {
		text-align: right;
		font-family: 'JetBrains Mono', ui-monospace, monospace;
		font-variant-numeric: tabular-nums;
	}

	.barra {
		display: inline-block;
		width: 4.5rem;
		height: 0.375rem;
		border-radius: 9999px;
		background: var(--bg-subtle);
		overflow: hidden;
	}
	.barra > span {
		display: block;
		height: 100%;
		border-radius: 9999px;
		background: var(--serie-rechazado);
	}
	.barra-ok > span {
		background: var(--serie-aceptado);
	}

	.pares {
		display: grid;
		grid-template-columns: 1fr auto;
		row-gap: 0.55rem;
		column-gap: 1rem;
		font-size: 0.75rem;
	}
	.pares dt {
		color: var(--ink-secondary);
	}
	.pares dd {
		text-align: right;
		font-family: 'JetBrains Mono', ui-monospace, monospace;
		font-variant-numeric: tabular-nums;
		font-weight: 600;
		color: var(--ink-primary);
	}
	.pares dd span {
		font-weight: 400;
		color: var(--ink-muted);
	}

	.enlace {
		color: var(--accent);
	}
	.enlace:hover {
		text-decoration: underline;
	}
</style>
