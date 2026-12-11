<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import type { APIKeyDTO } from '$lib/types';

	let keys = $state<APIKeyDTO[]>([]);
	let loading = $state(true);
	let error = $state('');

	let nombre = $state('');
	let creando = $state(false);
	let errorNombre = $state('');
	let nueva = $state<APIKeyDTO | null>(null);
	let copiado = $state(false);

	let confirmarId = $state<number | null>(null);
	let revocandoId = $state<number | null>(null);

	const NOMBRE_VALIDO = /^[a-z0-9-]{1,40}$/;

	async function cargar() {
		loading = true;
		error = '';
		try {
			keys = await api.integraciones();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudieron cargar las integraciones.';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		cargar();
	});

	async function crear(e: Event) {
		e.preventDefault();
		const n = nombre.trim();
		if (!NOMBRE_VALIDO.test(n) || n === 'ui') {
			errorNombre = 'Usa de 1 a 40 caracteres en minúscula, números o guion (por ejemplo, pos-caja1).';
			return;
		}
		creando = true;
		errorNombre = '';
		try {
			nueva = await api.crearIntegracion(n);
			copiado = false;
			nombre = '';
			await cargar();
		} catch (err) {
			errorNombre = err instanceof ApiError ? err.message : 'No se pudo crear la integración.';
		} finally {
			creando = false;
		}
	}

	async function copiar() {
		if (!nueva?.key) return;
		await navigator.clipboard.writeText(nueva.key);
		copiado = true;
	}

	async function revocar(id: number) {
		revocandoId = id;
		error = '';
		try {
			await api.revocarIntegracion(id);
			confirmarId = null;
			if (nueva?.id === id) nueva = null;
			await cargar();
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'No se pudo revocar la integración.';
		} finally {
			revocandoId = null;
		}
	}

	function cuando(iso: string | null): string {
		return iso ? new Date(iso).toLocaleString('es-PE', { timeZone: 'America/Lima' }) : 'Nunca';
	}

	const ejemplo = $derived(
		nueva?.key
			? `curl -X POST ${typeof window === 'undefined' ? '' : window.location.origin}/api/cpe \\
  -H 'Authorization: Bearer ${nueva.key}' \\
  -H 'Content-Type: application/json' \\
  -H 'Idempotency-Key: <id-de-la-venta-en-el-POS>' \\
  -d @comprobante.json`
			: ''
	);
</script>

<div class="space-y-5">
	<div>
		<h1 class="text-xl font-bold tracking-tight text-[var(--ink-primary)]">Integraciones POS</h1>
		<p class="mt-0.5 max-w-3xl text-sm text-[var(--ink-muted)]">
			Cada caja o sistema externo emite con su propia llave. Con ella solo puede emitir y consultar o imprimir sus
			comprobantes; si una caja se pierde o cambia, revoca su llave sin afectar a las demás.
		</p>
	</div>

	<form class="surface-card flex flex-wrap items-start gap-3 p-4" onsubmit={crear} novalidate>
		<div class="min-w-64 flex-1">
			<label for="int-nombre" class="mb-1 block text-xs font-semibold text-[var(--ink-secondary)]">
				Nombre de la integración
			</label>
			<input
				id="int-nombre"
				bind:value={nombre}
				maxlength={40}
				placeholder="pos-caja1"
				autocomplete="off"
				aria-invalid={errorNombre ? 'true' : undefined}
				aria-describedby={errorNombre ? 'int-nombre-error' : undefined}
				class="field-input font-mono-num"
			/>
			{#if errorNombre}
				<p id="int-nombre-error" class="mt-1 text-xs text-[#991b1b]">{errorNombre}</p>
			{/if}
		</div>
		<button type="submit" class="btn-primary mt-5 text-xs" disabled={creando}>
			{creando ? 'Creando…' : 'Crear llave'}
		</button>
	</form>

	{#if nueva?.key}
		<section class="nueva surface-card p-4" aria-labelledby="nueva-titulo">
			<h2 id="nueva-titulo" class="text-sm font-semibold text-[var(--ink-primary)]">
				Llave de {nueva.nombre}
			</h2>
			<p class="mt-0.5 text-xs text-[#92400e]">
				Cópiala ahora y guárdala en la configuración del POS: no se volverá a mostrar.
			</p>
			<div class="mt-3 flex flex-wrap items-center gap-2">
				<code class="llave font-mono-num">{nueva.key}</code>
				<button type="button" class="btn-secondary text-xs" onclick={copiar}>
					{copiado ? 'Copiada' : 'Copiar llave'}
				</button>
			</div>
			<p class="mt-4 text-xs font-semibold text-[var(--ink-secondary)]">Ejemplo de emisión desde el POS</p>
			<pre class="ejemplo font-mono-num">{ejemplo}</pre>
			<p class="mt-2 text-xs text-[var(--ink-muted)]">
				Si el POS reintenta con el mismo <code>Idempotency-Key</code>, recibe el mismo comprobante y no se consume otro
				número. La respuesta incluye <code>impresion</code> con todo lo necesario para imprimir el ticket.
			</p>
		</section>
	{/if}

	{#if error}
		<div class="rounded-md border border-[#fecaca] bg-[#fef2f2] p-3 text-sm text-[#991b1b]" role="alert">{error}</div>
	{/if}

	<section class="surface-card overflow-hidden">
		{#if loading && keys.length === 0}
			<div class="p-8 text-sm text-[var(--ink-muted)]">Cargando integraciones…</div>
		{:else if keys.length === 0}
			<div class="p-10 text-center text-sm text-[var(--ink-muted)]">
				Todavía no hay integraciones. Crea una llave por cada caja o sistema que vaya a emitir.
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-xs">
					<thead class="bg-[var(--bg-subtle)] text-[var(--ink-secondary)]">
						<tr>
							<th class="px-4 py-2.5 font-medium">Nombre</th>
							<th class="px-4 py-2.5 font-medium">Llave</th>
							<th class="px-4 py-2.5 font-medium">Creada</th>
							<th class="px-4 py-2.5 font-medium">Último uso</th>
							<th class="px-4 py-2.5 font-medium">Estado</th>
							<th class="px-4 py-2.5 font-medium text-right">Acción</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each keys as k (k.id)}
							<tr class:revocada={k.revoked_at}>
								<td class="font-mono-num px-4 py-2.5 font-semibold text-[var(--ink-primary)]">{k.nombre}</td>
								<td class="font-mono-num px-4 py-2.5 text-[var(--ink-muted)]">{k.prefijo}…</td>
								<td class="font-mono-num px-4 py-2.5">{cuando(k.created_at)}</td>
								<td class="font-mono-num px-4 py-2.5">{cuando(k.last_used_at)}</td>
								<td class="px-4 py-2.5">
									{#if k.revoked_at}
										<span class="badge badge-neutral">Revocada</span>
									{:else}
										<span class="badge badge-ok">Activa</span>
									{/if}
								</td>
								<td class="px-4 py-2.5 text-right">
									{#if !k.revoked_at}
										{#if confirmarId === k.id}
											<span class="inline-flex items-center gap-2" role="group" aria-label={`Confirmar revocación de ${k.nombre}`}>
												<span class="text-[var(--ink-secondary)]">¿Revocar? El POS dejará de emitir.</span>
												<button
													type="button"
													class="btn-danger px-3 py-1 text-xs"
													disabled={revocandoId === k.id}
													onclick={() => revocar(k.id)}
												>
													{revocandoId === k.id ? 'Revocando…' : 'Revocar'}
												</button>
												<button type="button" class="btn-secondary px-3 py-1 text-xs" onclick={() => (confirmarId = null)}>
													Cancelar
												</button>
											</span>
										{:else}
											<button type="button" class="btn-secondary px-3 py-1 text-xs" onclick={() => (confirmarId = k.id)}>
												Revocar llave
											</button>
										{/if}
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</div>

<style>
	.nueva {
		border-color: #fde68a;
	}
	.llave {
		padding: 0.4375rem 0.6875rem;
		font-size: 0.8125rem;
		color: var(--ink-primary);
		background: var(--bg-subtle);
		border: 1px solid var(--border-strong);
		border-radius: 0.375rem;
		overflow-wrap: anywhere;
		user-select: all;
	}
	.ejemplo {
		margin-top: 0.375rem;
		padding: 0.75rem;
		font-size: 0.75rem;
		line-height: 1.5;
		color: var(--ink-secondary);
		background: var(--bg-canvas);
		border: 1px solid var(--border-subtle);
		border-radius: 0.375rem;
		overflow-x: auto;
	}
	.revocada td {
		color: var(--ink-muted);
	}
	.btn-danger {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		font-weight: 600;
		color: #fff;
		background: #b91c1c;
		border: 1px solid #b91c1c;
		border-radius: 0.375rem;
		transition:
			background-color var(--dur-ui) var(--ease-out),
			transform var(--dur-press) var(--ease-out);
	}
	.btn-danger:hover:not(:disabled) {
		background: #991b1b;
	}
	/* misma respuesta al pulsar que .btn-primary/.btn-secondary */
	.btn-danger:active:not(:disabled) {
		transform: scale(0.98);
	}
	.btn-danger:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}
</style>
