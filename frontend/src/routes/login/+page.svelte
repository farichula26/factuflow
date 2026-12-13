<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api';
	import { destinoTrasLogin } from '$lib/redireccion';
	import { sessionStore } from '$lib/session.svelte';
	import { sseStore } from '$lib/sse.svelte';

	let usuario = $state('');
	let clave = $state('');
	let loading = $state(false);
	let error = $state('');

	async function submit(e: Event) {
		e.preventDefault();
		if (!usuario.trim() || !clave || loading) return;
		loading = true;
		error = '';
		try {
			await api.login(usuario.trim(), clave);
			await sessionStore.refresh();
			sseStore.connect();
			await goto(destinoTrasLogin(page.url.searchParams.get('volver')));
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'No se pudo iniciar sesión.';
		} finally {
			loading = false;
		}
	}
</script>

<main class="flex min-h-screen items-center justify-center bg-[var(--bg-canvas)] px-4 py-12">
	<div class="surface-card w-full max-w-md p-8">
		<div class="border-b border-[var(--border-subtle)] pb-5">
			<div class="flex items-center gap-2.5">
				<div
					class="flex h-9 w-9 items-center justify-center rounded-md bg-[var(--bg-rail)] text-sm font-bold text-white"
				>
					FY
				</div>
				<div>
					<h1 class="text-lg font-semibold tracking-tight text-[var(--ink-primary)]">
						FactuYa
					</h1>
					<p class="text-xs text-[var(--ink-muted)]">
						Facturación electrónica SUNAT y resiliencia operativa
					</p>
				</div>
			</div>
		</div>

		<form class="mt-6 space-y-4" onsubmit={submit}>
			<div>
				<label for="usuario" class="mb-1.5 block text-xs font-semibold text-[var(--ink-secondary)]">
					Usuario administrador
				</label>
				<input
					id="usuario"
					name="usuario"
					type="text"
					autocomplete="username"
					bind:value={usuario}
					class="field-input"
					required
				/>
			</div>

			<div>
				<label for="clave" class="mb-1.5 block text-xs font-semibold text-[var(--ink-secondary)]">
					Contraseña
				</label>
				<input
					id="clave"
					name="clave"
					type="password"
					autocomplete="current-password"
					bind:value={clave}
					class="field-input"
					required
				/>
			</div>

			{#if error}
				<div
					class="rounded-md border border-[#fecaca] bg-[#fef2f2] px-3 py-2.5 text-xs font-medium text-[#991b1b]"
					role="alert"
				>
					{error}
				</div>
			{/if}

			<button type="submit" class="btn-primary w-full" disabled={loading}>
				{loading ? 'Verificando acceso...' : 'Iniciar sesión'}
			</button>
		</form>
	</div>
</main>
