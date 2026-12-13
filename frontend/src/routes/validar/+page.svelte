<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import { badgeClassEstadoCp, CODIGOS_COMP_VALIDACION } from '$lib/catalogos';
	import { fechaLima } from '$lib/fechas';
	import type { ValidacionDTO } from '$lib/types';

	let simulado = $state(false);
	let historial = $state<ValidacionDTO[]>([]);
	let ultimo = $state<ValidacionDTO | null>(null);
	let loading = $state(true);
	let submitting = $state(false);
	let error = $state('');

	let numRuc = $state('20100066603');
	let codComp = $state('01');
	let serie = $state('F001');
	let numero = $state('749');
	let fechaEmision = $state(fechaLima());
	let monto = $state('236.00');

	async function cargar() {
		loading = true;
		error = '';
		try {
			const res = await api.listarValidaciones(50);
			simulado = res.simulado;
			historial = res.items ?? [];
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo cargar historial.';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		cargar();
	});

	async function validar(e: Event) {
		e.preventDefault();
		if (submitting) return;
		submitting = true;
		error = '';
		try {
			const res = await api.validarComprobante({
				num_ruc: String(numRuc).trim(),
				cod_comp: codComp,
				serie: String(serie).trim().toUpperCase(),
				numero: String(numero).trim(),
				fecha_emision: fechaEmision,
				monto: String(monto).trim() || undefined
			});
			ultimo = res;
			historial = [res, ...historial];
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'No se pudo validar el comprobante.';
		} finally {
			submitting = false;
		}
	}
</script>

<div class="space-y-6">
	<div>
		<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">
			Validador oficial SUNAT (Consulta Integrada)
		</h1>
		<p class="mt-0.5 text-sm text-[var(--ink-muted)]">
			Verifica la validez de comprobantes emitidos por proveedores y terceros ante SUNAT.
		</p>
	</div>

	{#if simulado}
		<div
			class="rounded-md border border-[#fde68a] bg-[#fffbeb] px-4 py-3 text-xs text-[#92400e]"
			role="status"
		>
			<strong>Modo simulado activo:</strong> aún no hay credenciales SOL configuradas (<code>SUNAT_CLIENT_ID</code> / <code>SUNAT_CLIENT_SECRET</code>). Números de prueba: <code class="font-mono-num">99999999</code> → NO EXISTE, <code class="font-mono-num">99999998</code> → ANULADO, cualquier otro → ACEPTADO.
		</div>
	{/if}

	<div class="grid grid-cols-1 gap-6 lg:grid-cols-5">
		<!-- Formulario -->
		<form class="surface-card space-y-4 p-5 lg:col-span-2" onsubmit={validar}>
			<h2 class="text-sm font-semibold text-[var(--ink-primary)]">Consultar comprobante externo</h2>

			<div>
				<label for="val-ruc" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
					RUC del emisor (11 dígitos)
				</label>
				<input id="val-ruc" type="text" maxlength={11} bind:value={numRuc} class="field-input font-mono-num" required />
			</div>

			<div class="grid grid-cols-2 gap-3">
				<div>
					<label for="val-cod" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Tipo</label>
					<select id="val-cod" bind:value={codComp} class="field-input text-xs">
						{#each Object.entries(CODIGOS_COMP_VALIDACION) as [cod, desc]}
							<option value={cod}>{cod} — {desc}</option>
						{/each}
					</select>
				</div>
				<div>
					<label for="val-serie" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Serie</label>
					<input id="val-serie" type="text" maxlength={4} bind:value={serie} class="field-input font-mono-num uppercase" required />
				</div>
			</div>

			<div class="grid grid-cols-2 gap-3">
				<div>
					<label for="val-num" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Número</label>
					<input id="val-num" type="number" min={1} bind:value={numero} class="field-input font-mono-num" required />
				</div>
				<div>
					<label for="val-fecha" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">Fecha emisión</label>
					<input id="val-fecha" type="date" bind:value={fechaEmision} class="field-input font-mono-num" required />
				</div>
			</div>

			<div>
				<label for="val-monto" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
					Monto total (obligatorio para electrónicos F/B/E)
				</label>
				<input id="val-monto" type="text" bind:value={monto} class="field-input font-mono-num" />
			</div>

			{#if error}
				<div class="rounded border border-[#fecaca] bg-[#fef2f2] p-2.5 text-xs text-[#991b1b]" role="alert">
					{error}
				</div>
			{/if}

			<button type="submit" class="btn-primary w-full" disabled={submitting}>
				{submitting ? 'Consultando SUNAT...' : 'Validar comprobante'}
			</button>
		</form>

		<!-- Dictamen y resultado -->
		<div class="space-y-4 lg:col-span-3">
			{#if ultimo}
				<section class="surface-card card-enter p-5 space-y-4">
					<div class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-subtle)] pb-3">
						<div>
							<h2 class="font-mono-num text-base font-bold text-[var(--ink-primary)]">
								{ultimo.num_ruc} · {ultimo.serie}-{ultimo.numero}
							</h2>
							<p class="text-xs text-[var(--ink-muted)]">
								{ultimo.cod_comp_desc} · Emisión {ultimo.fecha_emision} · Monto {ultimo.monto}
							</p>
						</div>
						{#if ultimo.simulado}
							<span class="badge badge-warn">Simulado</span>
						{/if}
					</div>

					<div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
						<div class="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3">
							<p class="text-[11px] text-[var(--ink-muted)]">Estado del comprobante</p>
							<div class="mt-1.5">
								<span class={badgeClassEstadoCp(ultimo.estado_cp)}>
									{ultimo.estado_cp} — {ultimo.estado_cp_desc || 'DESCONOCIDO'}
								</span>
							</div>
						</div>
						<div class="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3">
							<p class="text-[11px] text-[var(--ink-muted)]">Estado del contribuyente</p>
							<div class="mt-1.5">
								<span class="badge {ultimo.estado_ruc === '00' ? 'badge-ok' : 'badge-err'}">
									{ultimo.estado_ruc} — {ultimo.estado_ruc_desc || 'DESCONOCIDO'}
								</span>
							</div>
						</div>
						<div class="rounded border border-[var(--border-subtle)] bg-[var(--bg-canvas)] p-3">
							<p class="text-[11px] text-[var(--ink-muted)]">Condición domiciliaria</p>
							<div class="mt-1.5">
								<span class="badge {ultimo.cond_domi_ruc === '00' ? 'badge-ok' : 'badge-warn'}">
									{ultimo.cond_domi_ruc} — {ultimo.cond_domi_ruc_desc || 'DESCONOCIDO'}
								</span>
							</div>
						</div>
					</div>

					{#if ultimo.observaciones && ultimo.observaciones.length > 0}
						<div class="rounded border border-[var(--border-subtle)] bg-[var(--bg-subtle)] p-3 text-xs text-[var(--ink-secondary)]">
							<p class="font-semibold text-[var(--ink-primary)]">Observaciones</p>
							<ul class="mt-1 list-disc space-y-0.5 pl-4">
								{#each ultimo.observaciones as obs}
									<li>{obs}</li>
								{/each}
							</ul>
						</div>
					{/if}
				</section>
			{/if}

			<!-- Historial -->
			<section class="surface-card overflow-hidden">
				<div class="border-b border-[var(--border-subtle)] px-5 py-3.5">
					<h2 class="text-sm font-semibold text-[var(--ink-primary)]">
						Historial de validaciones ({historial.length})
					</h2>
				</div>

				{#if loading && historial.length === 0}
					<div class="p-6 text-xs text-[var(--ink-muted)]">Cargando historial...</div>
				{:else if historial.length === 0}
					<div class="p-6 text-center text-xs text-[var(--ink-muted)]">
						Aún no has realizado validaciones de comprobantes externos.
					</div>
				{:else}
					<div class="overflow-x-auto">
						<table class="w-full text-left text-xs">
							<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
								<tr>
									<th class="px-4 py-2.5 font-medium">RUC / CPE</th>
									<th class="px-4 py-2.5 font-medium">Emisión</th>
									<th class="px-4 py-2.5 font-medium text-right">Monto</th>
									<th class="px-4 py-2.5 font-medium">Estado CPE</th>
									<th class="px-4 py-2.5 font-medium">Contribuyente</th>
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--border-subtle)]">
								{#each historial as v (v.id)}
									<tr class="row-hover cursor-pointer" onclick={() => (ultimo = v)}>
										<td class="px-4 py-2.5">
											<div class="font-mono-num font-semibold text-[var(--ink-primary)]">
												{v.serie}-{v.numero}
											</div>
											<div class="font-mono-num text-[11px] text-[var(--ink-muted)]">{v.num_ruc}</div>
										</td>
										<td class="font-mono-num px-4 py-2.5">{v.fecha_emision}</td>
										<td class="font-mono-num px-4 py-2.5 text-right">{v.monto}</td>
										<td class="px-4 py-2.5">
											<span class={badgeClassEstadoCp(v.estado_cp)}>
												{v.estado_cp_desc || v.estado_cp}
											</span>
										</td>
										<td class="px-4 py-2.5 text-[var(--ink-secondary)]">
											{v.estado_ruc_desc} / {v.cond_domi_ruc_desc}
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
			</section>
		</div>
	</div>
</div>
