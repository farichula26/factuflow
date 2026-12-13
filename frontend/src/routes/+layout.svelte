<script lang="ts">
	import '../app.css';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '$lib/api';
	import { urlLogin } from '$lib/redireccion';
	import { sessionStore } from '$lib/session.svelte';
	import { sseStore } from '$lib/sse.svelte';

	let { children } = $props();
	let mobileMenuOpen = $state(false);
	let reintentarAhora = () => {};

	const isLogin = $derived(page.url.pathname === '/login');
	const isStandaloneCopilot = $derived(
		page.url.pathname === '/copiloto' || page.url.pathname.startsWith('/copiloto/')
	);
	// La página de impresión va sin la chrome de la app y sin abrir otra conexión SSE (se carga en un iframe).
	const isPrint = $derived(page.url.pathname.startsWith('/imprimir/'));

	const navItems = [
		{ href: '/', label: 'Panel general' },
		{ href: '/emitir', label: 'Emitir CPE' },
		{ href: '/comprobantes', label: 'Comprobantes' },
		{ href: '/estadisticas', label: 'Estadísticas' },
		{ href: '/resiliencia', label: 'Monitor de colas y reintentos' },
		{ href: '/validar', label: 'Validador SUNAT' },
		{ href: '/integraciones', label: 'Integraciones POS' }
	];

	$effect(() => {
		if (isLogin) return;
		let alive = true;
		let reintento: ReturnType<typeof setTimeout> | undefined;
		const comprobar = () => {
			clearTimeout(reintento);
			sessionStore.refresh().then(
				(u) => {
					if (!alive) return;
					if (!u) {
						goto(urlLogin(page.url.pathname + page.url.search));
					} else if (!isPrint) {
						sseStore.connect();
					}
				},
				// Servidor caído o reiniciándose: no es un cierre de sesión; se reintenta sin salir de la página.
				() => {
					if (alive) reintento = setTimeout(comprobar, 3000);
				}
			);
		};
		reintentarAhora = comprobar;
		comprobar();
		return () => {
			alive = false;
			clearTimeout(reintento);
		};
	});

	async function cerrarSesion() {
		try {
			await api.logout();
		} finally {
			sseStore.disconnect();
			sessionStore.clear();
			await goto('/login');
		}
	}

	function isActive(href: string): boolean {
		if (href === '/') return page.url.pathname === '/';
		return page.url.pathname.startsWith(href);
	}
</script>

{#if isLogin}
	{@render children()}
{:else if sessionStore.sinConexion && !sessionStore.user}
	<div class="flex min-h-screen items-center justify-center bg-[var(--bg-canvas)] px-4">
		<div class="surface-card max-w-sm px-5 py-4 text-sm text-[var(--ink-secondary)]" role="status">
			<p class="font-medium text-[var(--ink-primary)]">No se puede conectar con el servidor.</p>
			<p class="mt-1">Reintentando cada pocos segundos; cuando responda, seguirás en esta misma página.</p>
			<button type="button" class="btn-secondary mt-3" onclick={() => reintentarAhora()}>Reintentar ahora</button>
		</div>
	</div>
{:else if sessionStore.loading && !sessionStore.user}
	<div class="flex min-h-screen items-center justify-center bg-[var(--bg-canvas)]">
		<div class="surface-card px-5 py-4 text-sm text-[var(--ink-secondary)]">
			Cargando sesión fiscal...
		</div>
	</div>
{:else if sessionStore.user && (isStandaloneCopilot || isPrint)}
	{@render children()}
{:else if sessionStore.user}
	<div class="flex min-h-screen bg-[var(--bg-canvas)] text-[var(--ink-primary)]">
		<!-- Barra lateral fija en escritorio -->
		<aside
			class="hidden w-64 shrink-0 flex-col bg-[var(--bg-rail)] text-slate-100 lg:sticky lg:top-0 lg:flex lg:h-dvh"
		>
			<div class="shrink-0 border-b border-slate-800 px-5 py-4">
				<div class="flex items-center justify-between gap-2">
					<span class="text-base font-bold tracking-tight text-white">FactuYa</span>
					<span
						class="rounded px-2 py-0.5 text-[11px] font-semibold {sessionStore.user.ambiente === 'PRODUCCION'
							? 'border border-emerald-700 bg-emerald-950 text-emerald-300'
							: 'border border-amber-700 bg-amber-950 text-amber-300'}"
					>
						{sessionStore.user.ambiente}
					</span>
				</div>
				<p class="mt-2 truncate text-xs font-medium text-slate-200">
					{sessionStore.user.emisor_razon_social}
				</p>
				<p class="font-mono-num text-xs text-slate-400">
					RUC {sessionStore.user.emisor_ruc}
				</p>
			</div>

			<nav class="flex-1 space-y-1 overflow-y-auto px-3 py-4" aria-label="Navegación principal">
				{#each navItems as item}
					<a
						href={item.href}
						class="rail-nav-link {isActive(item.href)
							? 'bg-[var(--accent)] text-white'
							: 'text-slate-300'}"
					>
						{item.label}
					</a>
				{/each}
			</nav>

			<div class="shrink-0 space-y-3 border-t border-slate-800 p-4 text-xs">
				<div class="flex items-center justify-between text-slate-300">
					<span>Eventos en vivo</span>
					<span class="inline-flex items-center gap-1.5 font-medium">
						<span
							class="h-2 w-2 rounded-full {sseStore.status === 'conectado'
								? 'bg-emerald-400'
								: sseStore.status === 'reconectando'
									? 'bg-amber-400'
									: 'bg-slate-500'}"
						></span>
						{sseStore.status === 'conectado'
							? 'En vivo'
							: sseStore.status === 'reconectando'
								? 'Reconectando'
								: sseStore.status === 'conectando'
									? 'Conectando…'
									: 'Inactivo'}
					</span>
				</div>

				<a
					href="/copiloto"
					target="_blank"
					rel="noopener"
					class="rail-copilot-link"
					aria-label="Abrir Facturin en nueva pestaña"
				>
					<span>Facturin</span>
					<span class="inline-flex items-center gap-1 text-[11px] text-slate-300">
						Nueva pestaña
						<svg
							class="h-3.5 w-3.5"
							viewBox="0 0 16 16"
							fill="none"
							stroke="currentColor"
							stroke-width="1.6"
							aria-hidden="true"
						>
							<path d="M5.5 10.5L11 5M11 5H6.5M11 5V9.5" stroke-linecap="round" stroke-linejoin="round" />
						</svg>
					</span>
				</a>

				<div class="flex items-center justify-between pt-1 text-slate-400">
					<span>{sessionStore.user.usuario}</span>
					<button
						type="button"
						class="font-medium text-slate-300 underline hover:text-white"
						onclick={cerrarSesion}
					>
						Cerrar sesión
					</button>
				</div>
			</div>
		</aside>

		<!-- Contenido principal -->
		<div class="flex min-w-0 flex-1 flex-col">
			<!-- Topbar móvil fija -->
			<div class="sticky top-0 z-30 lg:hidden">
				<header
					class="flex items-center justify-between border-b border-slate-800 bg-[var(--bg-rail)] px-4 py-3 text-white"
				>
					<div class="flex items-center gap-2">
						<button
							type="button"
							class="rounded border border-slate-700 px-2.5 py-1 text-xs font-medium"
							onclick={() => (mobileMenuOpen = !mobileMenuOpen)}
						>
							Menú
						</button>
						<span class="font-semibold">FactuYa</span>
						<span class="rounded bg-amber-950 px-1.5 py-0.5 text-[10px] font-semibold text-amber-300">
							{sessionStore.user.ambiente}
						</span>
					</div>
					<a
						href="/copiloto"
						target="_blank"
						rel="noopener"
						class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 py-1 text-xs font-medium text-white"
						aria-label="Abrir Facturin en nueva pestaña"
					>
						<span>Facturin</span>
						<svg
							class="h-3 w-3"
							viewBox="0 0 16 16"
							fill="none"
							stroke="currentColor"
							stroke-width="1.75"
							aria-hidden="true"
						>
							<path d="M5.5 10.5L11 5M11 5H6.5M11 5V9.5" stroke-linecap="round" stroke-linejoin="round" />
						</svg>
					</a>
				</header>

				{#if mobileMenuOpen}
					<nav
						class="border-b border-slate-800 bg-[var(--bg-rail)] px-4 py-3 text-sm text-slate-200"
						aria-label="Menú móvil"
					>
						<div class="space-y-1">
							{#each navItems as item}
								<a
									href={item.href}
									class="block rounded px-3 py-2 {isActive(item.href)
										? 'bg-[var(--accent)] text-white'
										: 'hover:bg-slate-800'}"
									onclick={() => (mobileMenuOpen = false)}
								>
									{item.label}
								</a>
							{/each}
						</div>
						<div class="mt-3 flex items-center justify-between border-t border-slate-800 pt-2.5 text-xs">
							<span class="font-mono-num text-slate-400">RUC {sessionStore.user.emisor_ruc}</span>
							<button type="button" class="underline" onclick={cerrarSesion}>Cerrar sesión</button>
						</div>
					</nav>
				{/if}
			</div>

			<main class="flex-1 px-4 py-6 sm:px-6 lg:px-8">
				<div class="mx-auto max-w-6xl">
					{@render children()}
				</div>
			</main>
		</div>
	</div>
{/if}
