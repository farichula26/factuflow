<script lang="ts">
	import { page } from '$app/state';
	import { api, ApiError, nuevaClaveIdempotencia } from '$lib/api';
	import {
		AFECTACIONES_GRATUITAS,
		AFECTACIONES_IGV,
		badgeClassEstado,
		CODIGOS_DETRACCION,
		CODIGOS_PERCEPCION,
		MEDIOS_PAGO,
		MOTIVOS_NC,
		MOTIVOS_ND,
		plazoMaximoDias,
		SISTEMAS_ISC,
		TIPOS_COMPROBANTE,
		TIPOS_DOC_IDENTIDAD,
		UNIDADES_MEDIDA
	} from '$lib/catalogos';
	import ApisunatCaida from '$lib/components/ApisunatCaida.svelte';
	import { fechaLima } from '$lib/fechas';
	import { draftStore } from '$lib/draft.svelte';
	import { sessionStore } from '$lib/session.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import { calcularTotales, distribuirCuotas } from '$lib/totales';
	import type {
		AfectacionIGV,
		AnticipoDTO,
		CPERequest,
		CPEResponse,
		CuotaDTO,
		FormaPago,
		ItemDTO,
		Moneda,
		SerieDTO,
		TipoComprobante
	} from '$lib/types';

	const hoy = () => fechaLima();

	type RegimenEspecial = 'ninguno' | 'detraccion' | 'retencion' | 'percepcion';

	let editId = $state<string | null>(null);
	let editCorrelativo = $state<number | null>(null);

	let tipo = $state<TipoComprobante>('01');
	let serie = $state('F001');
	let fechaEmision = $state(hoy());
	let moneda = $state<Moneda>('PEN');
	let tipoCambio = $state('3.75');

	let clienteTipoDoc = $state('6');
	let clienteNumDoc = $state('');
	let clienteNombre = $state('');
	let clienteEmail = $state('');
	let clienteDireccion = $state('');

	let formaPago = $state<FormaPago>('Contado');
	let cuotas = $state<CuotaDTO[]>([]);
	let descuentoGlobal = $state('0.00');

	let items = $state<ItemDTO[]>([
		{
			descripcion: '',
			unidad: 'NIU',
			cantidad: '1',
			valor_unitario: '100.00',
			descuento: '0.00',
			afectacion: '10'
		}
	]);

	let anticipos = $state<AnticipoDTO[]>([]);

	let regimen = $state<RegimenEspecial>('ninguno');
	let detCodigo = $state('037');
	let detPorcentaje = $state('12');
	let detCuentaBN = $state('');
	let detMedioPago = $state('001');
	let retPorcentaje = $state('3');
	let perCodigo = $state('51');
	let perPorcentaje = $state('2');

	let refTipo = $state<'01' | '03'>('01');
	let refSerie = $state('F001');
	let refCorrelativo = $state(1);
	let refMotivoCodigo = $state('01');
	let refMotivoDesc = $state(MOTIVOS_NC['01']);

	let series = $state<SerieDTO[]>([]);
	let aceptados = $state<CPEResponse[]>([]);
	let nuevaSerieOpen = $state(false);
	let nuevaSerieVal = $state('');
	let creandoSerie = $state(false);

	let loadingInit = $state(true);
	let submitting = $state(false);
	let errorMsg = $state('');
	let emitido = $state<{ id: string; file_name: string; estado: string } | null>(null);
	// Se conserva entre reintentos de la misma venta y se renueva tras emitir: un reintento tras un corte no duplica.
	let claveIdempotencia = nuevaClaveIdempotencia();
	// Ticket local: un iframe fuera de vista carga /imprimir y abre el diálogo de impresión (sin ventanas emergentes).
	let ticketId = $state<string | null>(null);
	let impresiones = $state(0);

	function imprimirTicket(id: string) {
		ticketId = id;
		impresiones++;
	}

	function letraRequerida(): 'F' | 'B' {
		if (tipo === '03') return 'B';
		if ((tipo === '07' || tipo === '08') && refTipo === '03') return 'B';
		return 'F';
	}

	const seriesDisponibles = $derived(
		series.filter(
			(s) => s.tipo === tipo && s.serie.startsWith(letraRequerida()) && s.activa && !s.bloqueada
		)
	);

	const seriesBloqueadasTipo = $derived(
		series.filter((s) => s.tipo === tipo && s.bloqueada)
	);

	function applyCPERequest(req: CPERequest) {
		tipo = req.tipo;
		serie = req.serie;
		fechaEmision = req.fecha_emision || hoy();
		moneda = req.moneda;
		tipoCambio = req.tipo_cambio || '3.75';
		clienteTipoDoc = req.cliente.tipo_doc;
		clienteNumDoc = req.cliente.num_doc;
		clienteNombre = req.cliente.nombre;
		clienteEmail = req.cliente.email ?? '';
		clienteDireccion = req.cliente.direccion ?? '';
		descuentoGlobal = req.descuento_global || '0.00';
		formaPago = req.tipo === '03' ? 'Contado' : req.forma_pago;
		cuotas = (req.cuotas ?? []).map((q) => ({ ...q }));
		items = req.items.map((it) => ({ ...it, isc: it.isc ? { ...it.isc } : undefined }));
		anticipos = (req.anticipos ?? []).map((a) => ({ ...a }));

		if (req.detraccion) {
			regimen = 'detraccion';
			detCodigo = req.detraccion.codigo;
			detPorcentaje = req.detraccion.porcentaje;
			detCuentaBN = req.detraccion.cuenta_bn;
			detMedioPago = req.detraccion.medio_pago || '001';
		} else if (req.retencion) {
			regimen = 'retencion';
			retPorcentaje = req.retencion.porcentaje;
		} else if (req.percepcion) {
			regimen = 'percepcion';
			perCodigo = req.percepcion.codigo;
			perPorcentaje = req.percepcion.porcentaje;
		} else {
			regimen = 'ninguno';
		}

		if (req.referencia) {
			refTipo = req.referencia.tipo;
			refSerie = req.referencia.serie;
			refCorrelativo = req.referencia.correlativo;
			refMotivoCodigo = req.referencia.motivo_codigo;
			refMotivoDesc = req.referencia.motivo_desc;
		}
	}

	async function cargarDatos() {
		loadingInit = true;
		errorMsg = '';
		try {
			const [ss, list] = await Promise.all([
				api.series(),
				api.listarCPE({ estado: 'ACEPTADO', limit: 30 })
			]);
			series = ss ?? [];
			aceptados = (list.items ?? []).filter((x) => x.tipo === '01' || x.tipo === '03');

			const eid = page.url.searchParams.get('editar');
			if (eid) {
				const prev = await api.obtenerCPE(eid);
				editId = prev.id;
				editCorrelativo = prev.correlativo;
				applyCPERequest({
					tipo: prev.tipo,
					serie: prev.serie,
					fecha_emision: prev.fecha_emision,
					moneda: prev.moneda,
					tipo_cambio: prev.tipo_cambio,
					cliente: { ...prev.cliente },
					items: prev.items ?? [],
					descuento_global: prev.descuento_global ?? '0.00',
					forma_pago: prev.forma_pago ?? 'Contado',
					cuotas: prev.cuotas,
					detraccion: prev.detraccion,
					retencion: prev.retencion,
					percepcion: prev.percepcion,
					referencia: prev.referencia,
					anticipos: prev.anticipos
				});
			} else {
				const pending = draftStore.consume();
				if (pending) {
					applyCPERequest(pending);
				} else {
					const def = seriesDisponibles[0];
					if (def) serie = def.serie;
				}
			}
		} catch (e) {
			errorMsg = e instanceof ApiError ? e.message : 'No se pudo cargar configuración de emisión.';
		} finally {
			loadingInit = false;
		}
	}

	// Aviso al cajero si APISUNAT está caída: puede seguir emitiendo, el envío queda en cola.
	let caidaDesde = $state<string | null>(null);

	async function cargarSalud() {
		try {
			caidaDesde = (await api.resiliencia()).apisunat_caida_desde;
		} catch {
			// el aviso es auxiliar: sin datos no se muestra
		}
	}

	$effect(() => {
		cargarDatos();
		cargarSalud();
		const unsub = sseStore.subscribe((ev) => {
			if (emitido && ev.comprobante_id === emitido.id) {
				emitido = { ...emitido, estado: ev.estado };
			}
			if (ev.detalle === 'apisunat_caida' || ev.detalle === 'apisunat_ok') {
				cargarSalud();
			}
		});
		return unsub;
	});

	function onTipoChange(nuevoTipo: TipoComprobante) {
		tipo = nuevoTipo;
		if (nuevoTipo === '01') {
			clienteTipoDoc = '6';
		} else if (nuevoTipo === '03') {
			formaPago = 'Contado';
			cuotas = [];
			if (regimen === 'detraccion') regimen = 'ninguno';
		} else {
			regimen = 'ninguno';
			const dict = nuevoTipo === '07' ? MOTIVOS_NC : MOTIVOS_ND;
			refMotivoCodigo = '01';
			refMotivoDesc = dict['01'];
		}
		const match = series.find(
			(s) => s.tipo === nuevoTipo && s.serie.startsWith(letraRequerida()) && s.activa && !s.bloqueada
		);
		if (match) serie = match.serie;
	}

	async function seleccionarReferencia(id: string) {
		if (!id) return;
		try {
			const ref = await api.obtenerCPE(id);
			refTipo = ref.tipo as '01' | '03';
			refSerie = ref.serie;
			refCorrelativo = ref.correlativo;
			clienteTipoDoc = ref.cliente.tipo_doc;
			clienteNumDoc = ref.cliente.num_doc;
			clienteNombre = ref.cliente.nombre;
			clienteEmail = ref.cliente.email ?? '';
			clienteDireccion = ref.cliente.direccion ?? '';
			moneda = ref.moneda;
			if (ref.tipo_cambio) tipoCambio = ref.tipo_cambio;
			if (ref.items && ref.items.length > 0) {
				items = ref.items.map((it) => ({ ...it }));
			}
			const match = series.find(
				(s) => s.tipo === tipo && s.serie.startsWith(refTipo === '03' ? 'B' : 'F') && s.activa && !s.bloqueada
			);
			if (match) serie = match.serie;
		} catch (e) {
			errorMsg = e instanceof ApiError ? e.message : 'No se pudo cargar el comprobante de referencia.';
		}
	}

	async function registrarNuevaSerie() {
		if (!nuevaSerieVal.trim() || creandoSerie) return;
		creandoSerie = true;
		errorMsg = '';
		try {
			const creada = await api.crearSerie(tipo, nuevaSerieVal.trim().toUpperCase());
			series = [...series, creada];
			if (!creada.bloqueada) serie = creada.serie;
			nuevaSerieVal = '';
			nuevaSerieOpen = false;
		} catch (e) {
			errorMsg = e instanceof ApiError ? e.message : 'No se pudo crear la serie.';
		} finally {
			creandoSerie = false;
		}
	}

	const requestPayload: CPERequest = $derived.by(() => {
		const req: CPERequest = {
			tipo,
			serie: serie.trim().toUpperCase(),
			fecha_emision: fechaEmision,
			moneda,
			tipo_cambio: moneda === 'USD' ? tipoCambio : undefined,
			cliente: {
				tipo_doc: clienteTipoDoc,
				num_doc: clienteTipoDoc === '0' && !clienteNumDoc.trim() ? '-' : clienteNumDoc.trim(),
				nombre: clienteTipoDoc === '0' && !clienteNombre.trim() ? 'Clientes varios' : clienteNombre.trim(),
				email: clienteEmail.trim() || undefined,
				direccion: clienteDireccion.trim() || undefined
			},
			items: items.map((it) => ({
				...it,
				afectacion: it.afectacion as AfectacionIGV,
				codigo_sunat: it.codigo_sunat?.trim() || undefined,
				icbper: it.icbper || undefined
			})),
			descuento_global: descuentoGlobal || '0.00',
			forma_pago: tipo === '03' ? 'Contado' : formaPago
		};
		if (req.forma_pago === 'Credito') {
			req.cuotas = cuotas.map((q, idx) => ({ ...q, numero: idx + 1 }));
		}
		if (regimen === 'detraccion') {
			req.detraccion = {
				codigo: detCodigo,
				porcentaje: detPorcentaje,
				cuenta_bn: detCuentaBN.trim(),
				medio_pago: detMedioPago
			};
		} else if (regimen === 'retencion') {
			req.retencion = { porcentaje: retPorcentaje };
		} else if (regimen === 'percepcion') {
			req.percepcion = { codigo: perCodigo, porcentaje: perPorcentaje };
		}
		if ((tipo === '01' || tipo === '03') && anticipos.length > 0) {
			req.anticipos = anticipos.map((a) => ({
				...a,
				tipo: tipo === '03' ? '03' : '02',
				serie: a.serie.trim().toUpperCase(),
				correlativo: Number(a.correlativo) || 0
			}));
		}
		if (tipo === '07' || tipo === '08') {
			req.referencia = {
				tipo: refTipo,
				serie: refSerie.trim().toUpperCase(),
				correlativo: Number(refCorrelativo) || 0,
				motivo_codigo: refMotivoCodigo,
				motivo_desc: refMotivoDesc.trim()
			};
		}
		return req;
	});

	const calculo = $derived(calcularTotales(requestPayload, sessionStore.user?.igv_tasa ?? '0.18'));
	const esExportacion = $derived(items.length > 0 && items.every((i) => i.afectacion === '40'));

	function alternarISC(it: ItemDTO) {
		it.isc = it.isc ? undefined : { sistema: '01', tasa: '17', monto_fijo: '0.00', precio_publico: '0.00' };
	}

	function addAnticipo() {
		anticipos = [
			...anticipos,
			{ tipo: tipo === '03' ? '03' : '02', serie: tipo === '03' ? 'B001' : 'F001', correlativo: 1, valor: '0.00', afectacion: '10' }
		];
	}

	function addItem() {
		items = [
			...items,
			{
				descripcion: '',
				unidad: 'NIU',
				cantidad: '1',
				valor_unitario: '0.00',
				descuento: '0.00',
				afectacion: '10'
			}
		];
	}

	function removeItem(idx: number) {
		if (items.length <= 1) return;
		items = items.filter((_, i) => i !== idx);
	}

	function repartirCuotas(n: number) {
		cuotas = distribuirCuotas(calculo.totales.neto_pendiente, n, fechaEmision);
	}

	async function enviarComprobante(e: Event) {
		e.preventDefault();
		if (calculo.errores.length > 0 || submitting) return;
		submitting = true;
		errorMsg = '';
		try {
			const res = editId
				? await api.editarCPE(editId, requestPayload)
				: await api.crearCPE(requestPayload, claveIdempotencia);
			emitido = res;
			if (!editId) {
				claveIdempotencia = nuevaClaveIdempotencia();
				imprimirTicket(res.id);
			}
		} catch (err) {
			errorMsg = err instanceof ApiError ? err.message : 'Error al enviar el comprobante.';
		} finally {
			submitting = false;
		}
	}
</script>

<div class="space-y-6">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">
				{editId ? `Editar y reenviar (${serie}-${String(editCorrelativo ?? 0).padStart(8, '0')})` : 'Emitir comprobante electrónico'}
			</h1>
			<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
				{editId
					? 'Conserva el número correlativo original al corregir errores o excepciones.'
					: 'Validación tributaria SUNAT previa al envío por cola transaccional y reintentos automáticos.'}
			</p>
		</div>
	</div>

	<ApisunatCaida desde={caidaDesde} compacto />

	{#if emitido}
		<div
			class="surface-card flex flex-wrap items-center justify-between gap-4 border-[#a7f3d0] bg-[#ecfdf5] p-4 text-sm text-[#065f46]"
			role="status"
		>
			<div class="flex flex-wrap items-center gap-2.5">
				<span class={badgeClassEstado(emitido.estado)}>{emitido.estado}</span>
				<span>
					Comprobante <strong class="font-mono-num">{emitido.file_name}</strong> registrado en cola de emisión.
				</span>
			</div>
			<div class="flex items-center gap-2">
				<button type="button" class="btn-primary text-xs" onclick={() => emitido && imprimirTicket(emitido.id)}>
					Reimprimir ticket
				</button>
				<a href={`/comprobantes?ver=${emitido.id}`} class="btn-secondary text-xs">
					Ver detalle y descargas
				</a>
				<button
					type="button"
					class="btn-secondary text-xs"
					onclick={() => {
						emitido = null;
						editId = null;
						editCorrelativo = null;
					}}
				>
					Emitir otro
				</button>
			</div>
		</div>
	{/if}

	{#if errorMsg}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]" role="alert">
			{errorMsg}
		</div>
	{/if}

	{#if loadingInit}
		<div class="surface-card p-8 text-sm text-[var(--ink-muted)]">Cargando series y catálogos...</div>
	{:else}
		<form class="grid grid-cols-1 gap-6 xl:grid-cols-3" onsubmit={enviarComprobante}>
			<!-- Columna izquierda: formulario -->
			<div class="space-y-5 xl:col-span-2">
				<!-- 1. Tipo y Serie -->
				<section class="surface-card p-5 space-y-4">
					<div class="flex items-center justify-between">
						<h2 class="text-sm font-semibold text-[var(--ink-primary)]">1. Comprobante y serie</h2>
						{#if !editId}
							<button
								type="button"
								class="text-xs font-semibold text-[var(--accent)] hover:underline"
								onclick={() => (nuevaSerieOpen = !nuevaSerieOpen)}
							>
								{nuevaSerieOpen ? 'Cancelar nueva serie' : '+ Registrar serie'}
							</button>
						{/if}
					</div>

					{#if nuevaSerieOpen}
						<div class="flex flex-wrap items-end gap-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3">
							<div>
								<label for="nueva-serie" class="mb-1 block text-xs font-medium text-[var(--ink-secondary)]">
									Nueva serie ({letraRequerida()}XXX)
								</label>
								<input
									id="nueva-serie"
									type="text"
									maxlength={4}
									placeholder={`${letraRequerida()}C01`}
									bind:value={nuevaSerieVal}
									class="field-input font-mono-num w-32 uppercase"
								/>
							</div>
							<button
								type="button"
								class="btn-secondary text-xs"
								disabled={creandoSerie}
								onclick={registrarNuevaSerie}
							>
								{creandoSerie ? 'Registrando...' : 'Crear serie'}
							</button>
						</div>
					{/if}

					{#if seriesBloqueadasTipo.length > 0}
						<div class="rounded border border-[#fde68a] bg-[#fffbeb] p-2.5 text-xs text-[#92400e]">
							Serie bloqueada para este tipo: {seriesBloqueadasTipo.map((s) => s.serie).join(', ')}. Reconcíliala en <a href="/resiliencia" class="underline font-semibold">Monitor de colas y reintentos</a>.
						</div>
					{/if}

					<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
						<div>
							<label for="tipo" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Tipo de comprobante
							</label>
							<select
								id="tipo"
								value={tipo}
								disabled={Boolean(editId)}
								onchange={(e) => onTipoChange((e.target as HTMLSelectElement).value as TipoComprobante)}
								class="field-input"
							>
								{#each Object.entries(TIPOS_COMPROBANTE) as [cod, label]}
									<option value={cod}>{cod} — {label}</option>
								{/each}
							</select>
						</div>

						<div>
							<label for="serie" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Serie
							</label>
							{#if seriesDisponibles.length > 0 && !editId}
								<select id="serie" bind:value={serie} class="field-input font-mono-num">
									{#each seriesDisponibles as s}
										<option value={s.serie}>{s.serie} (últ. {s.ultimo_correlativo})</option>
									{/each}
								</select>
							{:else}
								<input
									id="serie"
									type="text"
									maxlength={4}
									bind:value={serie}
									disabled={Boolean(editId)}
									class="field-input font-mono-num uppercase"
								/>
							{/if}
						</div>

						<div>
							<label for="fecha-emision" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Fecha de emisión
							</label>
							<input id="fecha-emision" type="date" bind:value={fechaEmision} class="field-input font-mono-num" />
							<p class="mt-1 text-[11px] text-[var(--ink-muted)]">Plazo SUNAT: máx. {plazoMaximoDias(tipo)} días calendario</p>
						</div>
					</div>

					{#if tipo === '07' || tipo === '08'}
						<div class="mt-2 space-y-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4">
							<div class="flex flex-wrap items-center justify-between gap-2">
								<h3 class="text-xs font-semibold text-[var(--ink-primary)]">
									Documento que modifica
								</h3>
								{#if aceptados.length > 0}
									<select
										aria-label="Cargar desde comprobante aceptado"
										class="field-input w-auto text-xs"
										onchange={(e) => seleccionarReferencia((e.target as HTMLSelectElement).value)}
									>
										<option value="">Copiar desde CPE aceptado...</option>
										{#each aceptados as a}
											<option value={a.id}>
												{a.serie}-{String(a.correlativo).padStart(8, '0')} · {a.cliente.nombre}
											</option>
										{/each}
									</select>
								{/if}
							</div>

							<div class="grid grid-cols-1 gap-3 sm:grid-cols-4">
								<div>
									<label for="ref-tipo" class="mb-1 block text-xs text-[var(--ink-secondary)]">Tipo ref.</label>
									<select id="ref-tipo" bind:value={refTipo} class="field-input text-xs">
										<option value="01">01 — Factura</option>
										<option value="03">03 — Boleta</option>
									</select>
								</div>
								<div>
									<label for="ref-serie" class="mb-1 block text-xs text-[var(--ink-secondary)]">Serie ref.</label>
									<input id="ref-serie" bind:value={refSerie} maxlength={4} class="field-input font-mono-num uppercase text-xs" />
								</div>
								<div>
									<label for="ref-corr" class="mb-1 block text-xs text-[var(--ink-secondary)]">Correlativo ref.</label>
									<input id="ref-corr" type="number" min={1} bind:value={refCorrelativo} class="field-input font-mono-num text-xs" />
								</div>
								<div>
									<label for="motivo-cod" class="mb-1 block text-xs text-[var(--ink-secondary)]">Motivo SUNAT</label>
									<select
										id="motivo-cod"
										bind:value={refMotivoCodigo}
										onchange={() => {
											const dict = tipo === '07' ? MOTIVOS_NC : MOTIVOS_ND;
											refMotivoDesc = dict[refMotivoCodigo] ?? '';
											if (tipo === '07' && refMotivoCodigo === '13') {
												// Solo corrige el cronograma: ítems en 0 y cuotas con el nuevo saldo.
												formaPago = 'Credito';
												items = items.map((it) => ({ ...it, valor_unitario: '0', descuento: '0.00', isc: undefined, icbper: false }));
											}
										}}
										class="field-input text-xs"
									>
										{#each Object.entries(tipo === '07' ? MOTIVOS_NC : MOTIVOS_ND) as [cod, desc]}
											<option value={cod}>{cod} — {desc}</option>
										{/each}
									</select>
								</div>
							</div>
							<div>
								<label for="motivo-desc" class="mb-1 block text-xs text-[var(--ink-secondary)]">Sustento del motivo</label>
								<input id="motivo-desc" bind:value={refMotivoDesc} class="field-input text-xs" />
							</div>
						</div>
					{/if}
				</section>

				<!-- 2. Cliente -->
				<section class="surface-card p-5 space-y-4">
					<h2 class="text-sm font-semibold text-[var(--ink-primary)]">2. Datos del cliente</h2>
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
						<div>
							<label for="cli-tipo" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Tipo documento
							</label>
							<select
								id="cli-tipo"
								bind:value={clienteTipoDoc}
								disabled={tipo === '01' && !esExportacion}
								class="field-input"
							>
								{#each Object.entries(TIPOS_DOC_IDENTIDAD) as [cod, label]}
									<option value={cod}>{cod} — {label}</option>
								{/each}
							</select>
						</div>

						<div>
							<label for="cli-num" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Número documento
							</label>
							<input
								id="cli-num"
								type="text"
								bind:value={clienteNumDoc}
								placeholder={clienteTipoDoc === '6' ? '20100070970' : clienteTipoDoc === '0' ? '-' : '12345678'}
								class="field-input font-mono-num"
							/>
						</div>

						<div>
							<label for="cli-email" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
								Correo (opcional)
							</label>
							<input id="cli-email" type="email" bind:value={clienteEmail} class="field-input" />
						</div>
					</div>
					<div>
						<label for="cli-nombre" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
							Razón social o nombre completo
						</label>
						<input id="cli-nombre" type="text" bind:value={clienteNombre} class="field-input" />
					</div>
					<div>
						<label for="cli-direccion" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
							Dirección fiscal (opcional)
						</label>
						<input id="cli-direccion" type="text" bind:value={clienteDireccion} maxlength="500" class="field-input" placeholder="Ej. Av. Javier Prado 456, Lima" />
					</div>
				</section>

				<!-- 3. Ítems -->
				<section class="surface-card p-5 space-y-4">
					<div class="flex items-center justify-between">
						<div>
							<h2 class="text-sm font-semibold text-[var(--ink-primary)]">3. Ítems del comprobante</h2>
							<p class="text-xs text-[var(--ink-muted)]">
								El valor unitario se ingresa <strong>sin IGV</strong>; el sistema calcula el 18% en ítems gravados.
							</p>
						</div>
						<button type="button" class="btn-secondary text-xs" onclick={addItem}>
							+ Agregar ítem
						</button>
					</div>

					<div class="space-y-3">
						{#each items as it, idx}
							{@const linea = calculo.totales.lineas?.[idx]}
							<div class="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5 space-y-3">
								<div class="flex items-center justify-between gap-2">
									<span class="text-xs font-semibold text-[var(--ink-secondary)]">Ítem #{idx + 1}</span>
									<div class="flex items-center gap-3">
										{#if linea}
											<span class="font-mono-num text-xs text-[var(--ink-secondary)]">
												Subtotal: <strong>{moneda} {linea.total}</strong>
											</span>
										{/if}
										{#if items.length > 1}
											<button
												type="button"
												class="text-xs font-medium text-[#991b1b] hover:underline"
												onclick={() => removeItem(idx)}
											>
												Quitar
											</button>
										{/if}
									</div>
								</div>

								<div class="grid grid-cols-1 gap-3 sm:grid-cols-6">
									<div class="sm:col-span-4">
										<label for={`item-desc-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Descripción</label>
										<input id={`item-desc-${idx}`} type="text" bind:value={it.descripcion} class="field-input text-xs" placeholder="Descripción del producto o servicio" />
									</div>
									<div class="sm:col-span-2">
										<label for={`item-afec-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Afectación IGV</label>
										<select id={`item-afec-${idx}`} bind:value={it.afectacion} class="field-input text-xs">
											<optgroup label="Onerosas">
												{#each Object.entries(AFECTACIONES_IGV) as [cod, desc]}
													<option value={cod}>{cod} — {desc}</option>
												{/each}
											</optgroup>
											<optgroup label="Gratuitas (no suman al total)">
												{#each Object.entries(AFECTACIONES_GRATUITAS) as [cod, desc]}
													<option value={cod}>{cod} — {desc}</option>
												{/each}
											</optgroup>
										</select>
									</div>

									<div>
										<label for={`item-uni-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Unidad</label>
										<select id={`item-uni-${idx}`} bind:value={it.unidad} class="field-input text-xs">
											{#if it.unidad && !UNIDADES_MEDIDA.some((u) => u.codigo === it.unidad)}
												<option value={it.unidad}>{it.unidad}</option>
											{/if}
											{#each UNIDADES_MEDIDA as u}
												<option value={u.codigo}>{u.codigo}</option>
											{/each}
										</select>
									</div>
									<div>
										<label for={`item-cant-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Cantidad</label>
										<input id={`item-cant-${idx}`} type="text" bind:value={it.cantidad} class="field-input font-mono-num text-xs" />
									</div>
									<div class="sm:col-span-2">
										<label for={`item-vu-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Valor unit. (sin IGV)</label>
										<input id={`item-vu-${idx}`} type="text" bind:value={it.valor_unitario} class="field-input font-mono-num text-xs" />
									</div>
									<div class="sm:col-span-2">
										<label for={`item-desc-lin-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Descuento línea</label>
										<input id={`item-desc-lin-${idx}`} type="text" bind:value={it.descuento} class="field-input font-mono-num text-xs" />
									</div>
									<div class="sm:col-span-2">
										<label for={`item-cod-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">
											Código SUNAT {it.afectacion === '40' ? '(obligatorio)' : '(opcional)'}
										</label>
										<input id={`item-cod-${idx}`} type="text" inputmode="numeric" maxlength={8} bind:value={it.codigo_sunat} placeholder="43211503" class="field-input font-mono-num text-xs" />
									</div>
									<div class="flex items-end gap-4 sm:col-span-4">
										<label class="flex items-center gap-1.5 pb-2 text-xs text-[var(--ink-secondary)]">
											<input type="checkbox" bind:checked={it.icbper} />
											Bolsa plástica (ICBPER S/ 0.50 c/u)
										</label>
										{#if it.afectacion === '10'}
											<label class="flex items-center gap-1.5 pb-2 text-xs text-[var(--ink-secondary)]">
												<input type="checkbox" checked={!!it.isc} onchange={() => alternarISC(it)} />
												Afecto a ISC
											</label>
										{/if}
									</div>
								</div>
								{#if it.isc}
									<div class="grid grid-cols-1 gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3 sm:grid-cols-3">
										<div>
											<label for={`isc-sis-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Sistema ISC (Cat. 08)</label>
											<select id={`isc-sis-${idx}`} bind:value={it.isc.sistema} class="field-input text-xs">
												{#each Object.entries(SISTEMAS_ISC) as [cod, desc]}
													<option value={cod}>{cod} — {desc}</option>
												{/each}
											</select>
										</div>
										{#if it.isc.sistema === '02'}
											<div>
												<label for={`isc-mf-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Monto fijo por unidad</label>
												<input id={`isc-mf-${idx}`} type="text" bind:value={it.isc.monto_fijo} class="field-input font-mono-num text-xs" />
											</div>
										{:else}
											<div>
												<label for={`isc-tasa-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Tasa ISC (%)</label>
												<input id={`isc-tasa-${idx}`} type="text" bind:value={it.isc.tasa} class="field-input font-mono-num text-xs" />
											</div>
										{/if}
										{#if it.isc.sistema === '03'}
											<div>
												<label for={`isc-pvp-${idx}`} class="mb-1 block text-xs text-[var(--ink-secondary)]">Precio de venta al público</label>
												<input id={`isc-pvp-${idx}`} type="text" bind:value={it.isc.precio_publico} class="field-input font-mono-num text-xs" />
											</div>
										{/if}
									</div>
								{/if}
							</div>
						{/each}
					</div>

					<div class="flex flex-wrap items-center justify-end gap-3 border-t border-[var(--border-subtle)] pt-3">
						<label for="desc-global" class="text-xs font-medium text-[var(--ink-secondary)]">
							Descuento global (base gravada):
						</label>
						<input id="desc-global" type="text" bind:value={descuentoGlobal} class="field-input font-mono-num w-36 text-xs" />
					</div>

					{#if tipo === '01' || tipo === '03'}
						<div class="space-y-3 border-t border-[var(--border-subtle)] pt-3">
							<div class="flex items-center justify-between">
								<p class="text-xs font-semibold text-[var(--ink-secondary)]">
									Anticipos a deducir <span class="font-normal text-[var(--ink-muted)]">(valor sin IGV del comprobante de anticipo)</span>
								</p>
								<button type="button" class="btn-secondary px-2.5 py-1 text-xs" onclick={addAnticipo}>+ Anticipo</button>
							</div>
							{#each anticipos as a, i}
								<div class="flex flex-wrap items-center gap-2">
									<input bind:value={a.serie} maxlength={4} aria-label={`Serie anticipo ${i + 1}`} class="field-input font-mono-num w-20 uppercase text-xs" />
									<input type="number" min={1} bind:value={a.correlativo} aria-label={`Correlativo anticipo ${i + 1}`} class="field-input font-mono-num w-28 text-xs" />
									<select bind:value={a.afectacion} aria-label={`Afectación anticipo ${i + 1}`} class="field-input w-36 text-xs">
										<option value="10">10 — Gravado</option>
										<option value="20">20 — Exonerado</option>
										<option value="30">30 — Inafecto</option>
									</select>
									<input bind:value={a.valor} aria-label={`Valor anticipo ${i + 1}`} class="field-input font-mono-num w-32 text-xs" />
									<button type="button" class="text-xs text-[#991b1b] hover:underline" onclick={() => (anticipos = anticipos.filter((_, j) => j !== i))}>
										Quitar
									</button>
								</div>
							{/each}
						</div>
					{/if}
				</section>

				<!-- 4. Moneda, forma de pago y regímenes especiales -->
				<section class="surface-card p-5 space-y-4">
					<h2 class="text-sm font-semibold text-[var(--ink-primary)]">4. Moneda, pago y regímenes SUNAT</h2>

					<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
						<div>
							<label for="moneda" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Moneda</label>
							<select
								id="moneda"
								bind:value={moneda}
								onchange={() => {
									if (moneda === 'USD' && regimen === 'percepcion') {
										regimen = 'ninguno';
									}
								}}
								class="field-input"
							>
								<option value="PEN">PEN — Soles</option>
								<option value="USD">USD — Dólares</option>
							</select>
						</div>

						{#if moneda === 'USD'}
							<div>
								<label for="tc" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Tipo de cambio</label>
								<input id="tc" type="text" bind:value={tipoCambio} class="field-input font-mono-num" />
							</div>
						{/if}

						{#if tipo !== '03'}
							<div>
								<label for="forma-pago" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Forma de pago</label>
								<select
									id="forma-pago"
									bind:value={formaPago}
									onchange={() => {
										if (formaPago === 'Credito' && cuotas.length === 0) {
											repartirCuotas(1);
										}
										if (formaPago === 'Credito' && regimen === 'percepcion') regimen = 'ninguno';
									}}
									class="field-input"
								>
									<option value="Contado">Contado</option>
									<option value="Credito">Crédito (con cuotas)</option>
								</select>
							</div>
						{/if}
					</div>

					{#if tipo !== '03' && formaPago === 'Credito'}
						<div class="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-4 space-y-3">
							<div class="flex flex-wrap items-center justify-between gap-2">
								<h3 class="text-xs font-semibold text-[var(--ink-primary)]">
									Cuotas de pago a crédito (Neto pendiente: {moneda} {calculo.totales.neto_pendiente})
								</h3>
								<div class="flex flex-wrap gap-2">
									<button type="button" class="btn-secondary px-2.5 py-1 text-xs" onclick={() => repartirCuotas(1)}>1 cuota</button>
									<button type="button" class="btn-secondary px-2.5 py-1 text-xs" onclick={() => repartirCuotas(2)}>2 cuotas</button>
									<button type="button" class="btn-secondary px-2.5 py-1 text-xs" onclick={() => repartirCuotas(3)}>3 cuotas</button>
									<button
										type="button"
										class="btn-secondary px-2.5 py-1 text-xs"
										onclick={() =>
											(cuotas = [
												...cuotas,
												{ numero: cuotas.length + 1, monto: '0.00', vencimiento: fechaEmision }
											])
										}
									>
										+ Cuota
									</button>
								</div>
							</div>

							<div class="space-y-2">
								{#each cuotas as q, i}
									<div class="flex flex-wrap items-center gap-2">
										<span class="font-mono-num w-20 text-xs font-medium text-[var(--ink-secondary)]">
											Cuota {String(i + 1).padStart(3, '0')}
										</span>
										<input
											type="date"
											bind:value={q.vencimiento}
											aria-label={`Vencimiento cuota ${i + 1}`}
											class="field-input font-mono-num w-40 text-xs"
										/>
										<input
											type="text"
											bind:value={q.monto}
											aria-label={`Monto cuota ${i + 1}`}
											class="field-input font-mono-num w-32 text-xs"
										/>
										<button
											type="button"
											class="text-xs text-[#991b1b] hover:underline"
											onclick={() => (cuotas = cuotas.filter((_, idx) => idx !== i))}
										>
											Quitar
										</button>
									</div>
								{/each}
							</div>
						</div>
					{/if}

					{#if tipo !== '07' && tipo !== '08'}
						<div class="border-t border-[var(--border-subtle)] pt-4 space-y-3">
							<p class="text-xs font-semibold text-[var(--ink-secondary)]">
								Régimen especial (mutuamente excluyente)
							</p>
							<div class="flex flex-wrap gap-2">
								{#each [
									{ id: 'ninguno', label: 'Ninguno', disabled: false },
									{ id: 'detraccion', label: 'Detracción (> S/ 700)', disabled: tipo === '03' },
									{ id: 'retencion', label: 'Retención IGV (> S/ 700)', disabled: false },
									{ id: 'percepcion', label: 'Percepción IGV (al contado)', disabled: moneda !== 'PEN' || formaPago === 'Credito' }
								] as opt}
									<button
										type="button"
										disabled={opt.disabled}
										class="surface-interactive rounded-md border px-3 py-1.5 text-xs font-medium {regimen === opt.id
											? 'border-[var(--accent)] bg-[var(--accent-tint)] text-[var(--accent)]'
											: 'border-[var(--border-strong)] bg-[var(--bg-surface)] text-[var(--ink-secondary)]'} disabled:opacity-45"
										onclick={() => (regimen = opt.id as RegimenEspecial)}
									>
										{opt.label}
									</button>
								{/each}
							</div>

							{#if regimen === 'detraccion'}
								<div class="grid grid-cols-1 gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5 sm:grid-cols-2">
									<div>
										<label for="det-codigo" class="mb-1 block text-xs text-[var(--ink-secondary)]">Bien/Servicio (Cat. 54)</label>
										<select
											id="det-codigo"
											bind:value={detCodigo}
											onchange={() => {
												const found = CODIGOS_DETRACCION.find((x) => x.codigo === detCodigo);
												if (found) detPorcentaje = found.porcentaje;
											}}
											class="field-input text-xs"
										>
											{#each CODIGOS_DETRACCION as d}
												<option value={d.codigo}>{d.codigo} — {d.descripcion} ({d.porcentaje}%)</option>
											{/each}
										</select>
									</div>
									<div>
										<label for="det-pct" class="mb-1 block text-xs text-[var(--ink-secondary)]">Porcentaje (%)</label>
										<input id="det-pct" type="text" bind:value={detPorcentaje} class="field-input font-mono-num text-xs" />
									</div>
									<div>
										<label for="det-cuenta" class="mb-1 block text-xs text-[var(--ink-secondary)]">Cuenta Banco de la Nación</label>
										<input id="det-cuenta" type="text" bind:value={detCuentaBN} placeholder="00-000-000001" class="field-input font-mono-num text-xs" />
									</div>
									<div>
										<label for="det-mp" class="mb-1 block text-xs text-[var(--ink-secondary)]">Medio de pago (Cat. 59)</label>
										<select id="det-mp" bind:value={detMedioPago} class="field-input text-xs">
											{#each Object.entries(MEDIOS_PAGO) as [cod, desc]}
												<option value={cod}>{cod} — {desc}</option>
											{/each}
										</select>
									</div>
								</div>
							{:else if regimen === 'retencion'}
								<div class="max-w-xs rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5">
									<label for="ret-pct" class="mb-1 block text-xs text-[var(--ink-secondary)]">Porcentaje de retención (%)</label>
									<input id="ret-pct" type="text" bind:value={retPorcentaje} class="field-input font-mono-num text-xs" />
								</div>
							{:else if regimen === 'percepcion'}
								<div class="grid grid-cols-1 gap-3 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3.5 sm:grid-cols-2">
									<div>
										<label for="per-cod" class="mb-1 block text-xs text-[var(--ink-secondary)]">Régimen (Cat. 53)</label>
										<select
											id="per-cod"
											bind:value={perCodigo}
											onchange={() => {
												const found = CODIGOS_PERCEPCION.find((x) => x.codigo === perCodigo);
												if (found) perPorcentaje = found.porcentaje;
											}}
											class="field-input text-xs"
										>
											{#each CODIGOS_PERCEPCION as p}
												<option value={p.codigo}>{p.codigo} — {p.descripcion}</option>
											{/each}
										</select>
									</div>
									<div>
										<label for="per-pct" class="mb-1 block text-xs text-[var(--ink-secondary)]">Porcentaje (%)</label>
										<input id="per-pct" type="text" bind:value={perPorcentaje} class="field-input font-mono-num text-xs" />
									</div>
								</div>
							{/if}
						</div>
					{/if}
				</section>
			</div>

			<!-- Columna derecha: Liquidación SUNAT en vivo (elemento firma) -->
			<aside class="xl:col-span-1">
				<div class="surface-card sticky top-6 p-5 space-y-4">
					<div class="border-b border-[var(--border-subtle)] pb-3">
						<h2 class="text-sm font-bold text-[var(--ink-primary)]">Liquidación SUNAT</h2>
						<p class="font-mono-num mt-0.5 text-xs text-[var(--ink-muted)]">
							{TIPOS_COMPROBANTE[tipo]} · {serie || '----'} · {moneda}
						</p>
					</div>

					<dl class="space-y-2 text-xs">
						<div class="flex justify-between">
							<dt class="text-[var(--ink-muted)]">Op. Gravada</dt>
							<dd class="font-mono-num">{moneda} {calculo.totales.gravada}</dd>
						</div>
						<div class="flex justify-between">
							<dt class="text-[var(--ink-muted)]">Op. Exonerada</dt>
							<dd class="font-mono-num">{moneda} {calculo.totales.exonerada}</dd>
						</div>
						<div class="flex justify-between">
							<dt class="text-[var(--ink-muted)]">Op. Inafecta</dt>
							<dd class="font-mono-num">{moneda} {calculo.totales.inafecta}</dd>
						</div>
						{#each [
							{ label: 'Op. Exportación', v: calculo.totales.exportacion },
							{ label: 'Op. IVAP', v: calculo.totales.base_ivap },
							{ label: 'IVAP (4%)', v: calculo.totales.ivap },
							{ label: 'ISC', v: calculo.totales.isc },
							{ label: 'ICBPER', v: calculo.totales.icbper },
							{ label: 'Op. Gratuitas (referencial)', v: calculo.totales.gratuita }
						].filter((f) => Number(f.v) > 0) as f}
							<div class="flex justify-between">
								<dt class="text-[var(--ink-muted)]">{f.label}</dt>
								<dd class="font-mono-num">{moneda} {f.v}</dd>
							</div>
						{/each}
						{#if Number(calculo.totales.anticipos) > 0}
							<div class="flex justify-between">
								<dt class="text-[var(--ink-muted)]">Anticipos (con IGV)</dt>
								<dd class="font-mono-num text-[#991b1b]">- {moneda} {calculo.totales.anticipos}</dd>
							</div>
						{/if}
						{#if Number(calculo.totales.descuento_global) > 0}
							<div class="flex justify-between">
								<dt class="text-[var(--ink-muted)]">Descuento global</dt>
								<dd class="font-mono-num text-[#991b1b]">- {moneda} {calculo.totales.descuento_global}</dd>
							</div>
						{/if}
						<div class="flex justify-between">
							<dt class="text-[var(--ink-muted)]">IGV (18%)</dt>
							<dd class="font-mono-num">{moneda} {calculo.totales.igv}</dd>
						</div>
						<div class="flex justify-between border-t border-[var(--border-subtle)] pt-2 text-sm font-bold text-[var(--ink-primary)]">
							<dt>Importe total</dt>
							<dd class="font-mono-num">{moneda} {calculo.totales.total}</dd>
						</div>

						{#if regimen === 'detraccion'}
							<div class="flex justify-between text-[#92400e]">
								<dt>Detracción ({detPorcentaje}%)</dt>
								<dd class="font-mono-num">PEN {calculo.totales.detraccion}</dd>
							</div>
						{:else if regimen === 'retencion'}
							<div class="flex justify-between text-[#92400e]">
								<dt>Retención ({retPorcentaje}%)</dt>
								<dd class="font-mono-num">{moneda} {calculo.totales.retencion}</dd>
							</div>
						{:else if regimen === 'percepcion'}
							<div class="flex justify-between text-[var(--accent)]">
								<dt>Percepción ({perPorcentaje}%)</dt>
								<dd class="font-mono-num">+ {moneda} {calculo.totales.percepcion}</dd>
							</div>
						{/if}

						<div class="flex justify-between rounded bg-[var(--bg-subtle)] px-2.5 py-2 text-xs font-semibold text-[var(--ink-primary)]">
							<dt>Neto pendiente de cobro</dt>
							<dd class="font-mono-num text-[var(--accent)]">{moneda} {calculo.totales.neto_pendiente}</dd>
						</div>
					</dl>

					{#if calculo.errores.length > 0}
						<div class="rounded-md border border-[#fde68a] bg-[#fffbeb] p-3 text-xs text-[#92400e]" role="status">
							<p class="font-semibold">Reglas SUNAT pendientes:</p>
							<ul class="mt-1.5 list-disc space-y-1 pl-4">
								{#each calculo.errores as err}
									<li>{err}</li>
								{/each}
							</ul>
						</div>
					{:else}
						<div class="rounded-md border border-[#a7f3d0] bg-[#ecfdf5] p-2.5 text-xs font-medium text-[#065f46]">
							Validación SUNAT conforme. Listo para encolar.
						</div>
					{/if}

					<button
						type="submit"
						class="btn-primary w-full"
						disabled={calculo.errores.length > 0 || submitting}
					>
						{submitting
							? 'Enviando a Outbox...'
							: editId
								? 'Guardar cambios y reenviar'
								: 'Emitir comprobante'}
					</button>
				</div>
			</aside>
		</form>
	{/if}
</div>

{#if ticketId}
	{#key impresiones}
		<iframe
			src={`/imprimir/${ticketId}?formato=ticket80mm&auto=1`}
			title="Impresión del ticket"
			tabindex="-1"
			aria-hidden="true"
			class="pointer-events-none fixed right-0 bottom-0 h-px w-[80mm] border-0 opacity-0"
		></iframe>
	{/key}
{/if}
