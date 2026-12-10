<script lang="ts">
	import { ApiError, streamAgentChat } from '$lib/api';
	import ConfirmCard from '$lib/components/ConfirmCard.svelte';
	import MarkdownMessage from '$lib/components/MarkdownMessage.svelte';
	import { pillFloat } from '$lib/motion.svelte';
	import { COPILOT_STORAGE_KEY, sessionStore } from '$lib/session.svelte';
	import { sseStore } from '$lib/sse.svelte';
	import type { AgentChatMessage, DraftPayload } from '$lib/types';

	interface ToolRun {
		tool: string;
		status: 'running' | 'ok' | 'error';
		summary?: string;
	}

	interface ChatTurn {
		id: string;
		role: 'user' | 'assistant';
		content: string;
		tools: ToolRun[];
		drafts: DraftPayload[];
		error?: string;
	}

	const sugerencias = [
		{
			categoria: 'Emisión',
			titulo: 'Preparar borrador de factura',
			prompt:
				'Prepara un borrador de factura en F001 para RUC 20100070970 ACME SAC por 2 consultorías a S/ 500'
		},
		{
			categoria: 'Resumen',
			titulo: 'Estado del mes actual',
			prompt: 'Resume los comprobantes emitidos este mes y sus estados en una tabla'
		},
		{
			categoria: 'Validador SUNAT',
			titulo: 'Consultar CPE de tercero',
			prompt:
				'Valida ante SUNAT la factura F001-749 del RUC 20100066603 por S/ 236.00 del 2026-12-09'
		},
		{
			categoria: 'Resiliencia Kafka',
			titulo: 'Diagnóstico de colas y DLQ',
			prompt: 'Revisa el estado actual de las colas Kafka, outbox pendiente y comprobantes en DLQ'
		}
	];

	let turns = $state<ChatTurn[]>([]);
	let input = $state('');
	let streaming = $state(false);
	let stickToBottom = $state(true);
	let hydrated = false;
	let abortCtrl: AbortController | null = null;
	let listEl = $state<HTMLDivElement | null>(null);
	let textareaEl = $state<HTMLTextAreaElement | null>(null);

	function cargarHistorial(): ChatTurn[] {
		if (typeof sessionStorage === 'undefined') return [];
		try {
			const raw = sessionStorage.getItem(COPILOT_STORAGE_KEY);
			if (!raw) return [];
			const parsed = JSON.parse(raw) as unknown;
			if (!Array.isArray(parsed)) return [];
			return parsed.map((t) => ({
				id: typeof t.id === 'string' ? t.id : crypto.randomUUID(),
				role: t.role === 'user' ? 'user' : 'assistant',
				content: typeof t.content === 'string' ? t.content : '',
				tools: Array.isArray(t.tools)
					? t.tools.map((tr: ToolRun) =>
							tr.status === 'running'
								? { ...tr, status: 'error' as const, summary: 'Interrumpido al recargar' }
								: tr
						)
					: [],
				drafts: Array.isArray(t.drafts) ? t.drafts : [],
				error: typeof t.error === 'string' ? t.error : undefined
			}));
		} catch {
			return [];
		}
	}

	function guardarHistorial() {
		if (typeof sessionStorage === 'undefined') return;
		try {
			if (turns.length === 0) {
				sessionStorage.removeItem(COPILOT_STORAGE_KEY);
			} else {
				sessionStorage.setItem(COPILOT_STORAGE_KEY, JSON.stringify(turns));
			}
		} catch {
			// Ignorar si sessionStorage está lleno o restringido.
		}
	}

	function ajustarTextarea() {
		if (!textareaEl) return;
		textareaEl.style.height = 'auto';
		textareaEl.style.height = `${Math.min(160, Math.max(44, textareaEl.scrollHeight))}px`;
	}

	function handleScroll() {
		if (!listEl) return;
		const dist = listEl.scrollHeight - listEl.scrollTop - listEl.clientHeight;
		stickToBottom = dist < 96;
	}

	function scrollBottom(force = false) {
		if (!force && !stickToBottom) return;
		requestAnimationFrame(() => {
			if (!listEl) return;
			listEl.scrollTop = listEl.scrollHeight;
			stickToBottom = true;
		});
	}

	$effect(() => {
		if (!hydrated) {
			hydrated = true;
			const saved = cargarHistorial();
			if (saved.length > 0) {
				turns = saved;
				scrollBottom(true);
			}
		}
		return () => {
			abortCtrl?.abort();
		};
	});

	async function enviar(texto?: string) {
		const content = (texto ?? input).trim();
		if (!content || streaming) return;
		if (!texto) {
			input = '';
			requestAnimationFrame(ajustarTextarea);
		}

		const userTurn: ChatTurn = {
			id: crypto.randomUUID(),
			role: 'user',
			content,
			tools: [],
			drafts: []
		};
		const assistantTurn: ChatTurn = {
			id: crypto.randomUUID(),
			role: 'assistant',
			content: '',
			tools: [],
			drafts: []
		};
		turns = [...turns, userTurn, assistantTurn];
		const targetIdx = turns.length - 1;
		stickToBottom = true;
		guardarHistorial();
		scrollBottom(true);

		const history: AgentChatMessage[] = turns
			.slice(0, -1)
			.filter((t) => t.content.trim() !== '')
			.map((t) => ({ role: t.role, content: t.content }));

		streaming = true;
		abortCtrl = new AbortController();

		try {
			await streamAgentChat(
				history,
				{
					onToken: (text) => {
						turns[targetIdx].content += text;
						scrollBottom();
					},
					onToolStart: (tool) => {
						turns[targetIdx].tools = [
							...turns[targetIdx].tools,
							{ tool, status: 'running' }
						];
						scrollBottom();
					},
					onToolResult: (tool, ok, summary) => {
						const list = [...turns[targetIdx].tools];
						const idx = list.findLastIndex((x) => x.tool === tool && x.status === 'running');
						if (idx >= 0) {
							list[idx] = { tool, status: ok ? 'ok' : 'error', summary };
						} else {
							list.push({ tool, status: ok ? 'ok' : 'error', summary });
						}
						turns[targetIdx].tools = list;
						guardarHistorial();
						scrollBottom();
					},
					onDraftReady: (draft) => {
						turns[targetIdx].drafts = [...turns[targetIdx].drafts, draft];
						guardarHistorial();
						scrollBottom();
					},
					onError: (msg) => {
						turns[targetIdx].error = msg;
					},
					onDone: () => {}
				},
				abortCtrl.signal
			);
		} catch (e) {
			if ((e as Error).name !== 'AbortError') {
				turns[targetIdx].error =
					e instanceof ApiError ? e.message : 'No se pudo conectar con el copiloto IA.';
			}
		} finally {
			streaming = false;
			abortCtrl = null;
			guardarHistorial();
			scrollBottom();
		}
	}

	function detener() {
		abortCtrl?.abort();
	}

	function limpiarConversacion() {
		if (streaming) return;
		turns = [];
		stickToBottom = true;
		guardarHistorial();
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			enviar();
		}
	}
</script>

<svelte:head>
	<title>Copiloto Fiscal IA · FactuFlow</title>
</svelte:head>

<div class="flex h-dvh flex-col bg-[var(--bg-canvas)] text-[var(--ink-primary)]">
	<!-- Barra superior compacta -->
	<header class="shrink-0 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 sm:px-6">
		<div class="mx-auto flex h-14 max-w-5xl items-center justify-between gap-2 sm:gap-3">
			<div class="flex min-w-0 flex-1 items-center gap-2.5 sm:gap-3">
				<div
					class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-[var(--bg-rail)] text-xs font-bold text-white"
				>
					FF
				</div>
				<div class="min-w-0">
					<div class="flex items-center gap-2">
						<h1 class="truncate text-sm font-bold tracking-tight text-[var(--ink-primary)]">
							Copiloto Fiscal IA
						</h1>
						{#if sessionStore.user}
							<span
								class="hidden shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold sm:inline-block {sessionStore.user.ambiente === 'PRODUCCION'
									? 'border border-emerald-200 bg-emerald-50 text-emerald-800'
									: 'border border-amber-200 bg-amber-50 text-amber-800'}"
							>
								{sessionStore.user.ambiente}
							</span>
						{/if}
					</div>
					{#if sessionStore.user}
						<p class="hidden truncate text-xs text-[var(--ink-muted)] sm:block">
							{sessionStore.user.emisor_razon_social} ·
							<span class="font-mono-num">RUC {sessionStore.user.emisor_ruc}</span>
						</p>
					{/if}
				</div>
			</div>

			<div class="flex shrink-0 items-center gap-1.5 sm:gap-3">
				<span class="hidden items-center gap-1.5 text-xs text-[var(--ink-muted)] md:inline-flex">
					<span
						class="h-2 w-2 rounded-full {sseStore.status === 'conectado'
							? 'bg-emerald-500'
							: sseStore.status === 'reconectando'
								? 'bg-amber-500'
								: 'bg-slate-400'}"
					></span>
					{sseStore.status === 'conectado'
						? 'En vivo'
						: sseStore.status === 'reconectando'
							? 'Reconectando'
							: 'Inactivo'}
				</span>

				{#if turns.length > 0 && !streaming}
					<button
						type="button"
						class="btn-secondary min-h-0 px-2.5 py-1.5 text-xs sm:px-3"
						onclick={limpiarConversacion}
					>
						<span class="sm:hidden">Nuevo</span>
						<span class="hidden sm:inline">Nueva conversación</span>
					</button>
				{/if}

				<a href="/" class="btn-secondary min-h-0 px-2.5 py-1.5 text-xs sm:px-3">
					<span class="sm:hidden">Panel</span>
					<span class="hidden sm:inline">Ir al panel</span>
				</a>
			</div>
		</div>
	</header>

	<!-- Área central de conversación -->
	<div class="relative flex-1 overflow-hidden">
		<div
			bind:this={listEl}
			onscroll={handleScroll}
			class="h-full overflow-y-auto overflow-x-hidden"
		>
			<div class="mx-auto w-full min-w-0 max-w-3xl px-4 py-6 sm:px-6 sm:py-8">
				{#if sessionStore.user && !sessionStore.user.copiloto_activo}
					<div
						class="mb-6 rounded-md border border-[#fde68a] bg-[#fffbeb] px-4 py-3 text-xs text-[#92400e]"
						role="status"
					>
						El copiloto IA no está activo porque falta <code class="font-mono-num">GEMINI_API_KEY</code> en el entorno del backend.
					</div>
				{/if}

				{#if turns.length === 0}
					<div class="py-6 sm:py-12">
						<h2 class="text-2xl font-bold tracking-tight text-[var(--ink-primary)]">
							¿Qué revisamos hoy en tu facturación?
						</h2>
						<p class="mt-2 max-w-2xl text-sm leading-relaxed text-[var(--ink-secondary)]">
							Consulta comprobantes, analiza rechazos SUNAT, revisa el estado de Kafka o prepara borradores listos para confirmar en emisión.
						</p>

						<div class="mt-7 grid grid-cols-1 gap-3 sm:grid-cols-2">
							{#each sugerencias as sug}
								<button
									type="button"
									class="surface-card surface-interactive flex flex-col items-start gap-1.5 p-4 text-left"
									onclick={() => enviar(sug.prompt)}
								>
									<span class="font-mono-num text-[11px] font-semibold text-[var(--accent)]">
										{sug.categoria}
									</span>
									<span class="text-sm font-semibold text-[var(--ink-primary)]">
										{sug.titulo}
									</span>
									<span class="text-xs leading-relaxed text-[var(--ink-muted)]">
										{sug.prompt}
									</span>
								</button>
							{/each}
						</div>
					</div>
				{:else}
					<div class="space-y-8 pb-6">
						{#each turns as turn (turn.id)}
							{#if turn.role === 'user'}
								<div class="flex justify-end">
									<div
										class="max-w-[82%] rounded-2xl rounded-br-md bg-[var(--bg-rail)] px-4 py-2.5 text-[15px] leading-relaxed text-white"
									>
										<p class="whitespace-pre-wrap">{turn.content}</p>
									</div>
								</div>
							{:else}
								<article class="min-w-0 space-y-3" aria-label="Respuesta del Copiloto Fiscal">
									<div class="flex items-center gap-2 text-xs font-semibold text-[var(--ink-secondary)]">
										<span class="h-2 w-2 rounded-full bg-[var(--accent)]"></span>
										<span>Copiloto Fiscal</span>
									</div>

									{#if turn.tools.length > 0}
										<div class="flex flex-wrap gap-1.5">
											{#each turn.tools as t}
												<span
													class="inline-flex max-w-full items-center gap-1.5 rounded border px-2.5 py-0.5 text-[11px] font-medium {t.status === 'running'
														? 'status-pulse border-[#fde68a] bg-[#fffbeb] text-[#92400e]'
														: t.status === 'ok'
															? 'border-[#a7f3d0] bg-[#ecfdf5] text-[#065f46]'
															: 'border-[#fecaca] bg-[#fef2f2] text-[#991b1b]'}"
													title={t.summary ?? ''}
												>
													<span class="font-mono-num shrink-0">{t.tool}</span>
													{#if t.summary}
														<span class="min-w-0 max-w-[240px] truncate font-normal opacity-85">
															· {t.summary}
														</span>
													{/if}
												</span>
											{/each}
										</div>
									{/if}

									{#if turn.content}
										<MarkdownMessage content={turn.content} />
									{:else if streaming && turns[turns.length - 1]?.id === turn.id && !turn.error}
										<p class="status-pulse text-sm text-[var(--ink-muted)]">
											Consultando información fiscal...
										</p>
									{/if}

									{#if turn.drafts.length > 0}
										<div class="max-w-xl space-y-3">
											{#each turn.drafts as draft}
												<ConfirmCard {draft} openLinksInNewTab={true} />
											{/each}
										</div>
									{/if}

									{#if turn.error}
										<div
											class="rounded-md border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2.5 text-xs font-medium text-[#991b1b]"
											role="alert"
										>
											{turn.error}
										</div>
									{/if}
								</article>
							{/if}
						{/each}
					</div>
				{/if}
			</div>
		</div>

		{#if !stickToBottom && turns.length > 0}
			<button
				type="button"
				transition:pillFloat={{ duration: 160 }}
				class="btn-secondary absolute bottom-4 left-1/2 min-h-0 -translate-x-1/2 rounded-full px-3.5 py-1.5 text-xs shadow-sm"
				onclick={() => scrollBottom(true)}
			>
				↓ Ir al final
			</button>
		{/if}
	</div>

	<!-- Compositor inferior -->
	<footer class="shrink-0 border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-4 py-3 sm:px-6 sm:py-4">
		<div class="mx-auto max-w-3xl">
			<form
				class="surface-card flex items-end gap-2 p-2"
				onsubmit={(e) => {
					e.preventDefault();
					enviar();
				}}
			>
				<textarea
					bind:this={textareaEl}
					bind:value={input}
					rows={1}
					placeholder="Escribe tu consulta o instrucción fiscal (Enter para enviar, Shift+Enter para nueva línea)..."
					aria-label="Instrucción para el Copiloto Fiscal"
					class="min-h-[44px] max-h-[160px] flex-1 resize-none border-0 bg-transparent px-2.5 py-2 text-sm leading-relaxed text-[var(--ink-primary)] placeholder:text-[var(--ink-muted)] focus:outline-none"
					disabled={streaming}
					oninput={ajustarTextarea}
					onkeydown={handleKeydown}
				></textarea>

				{#if streaming}
					<button
						type="button"
						class="btn-secondary min-h-[38px] shrink-0 px-3.5 py-1.5 text-xs"
						onclick={detener}
					>
						Detener
					</button>
				{:else}
					<button
						type="submit"
						class="btn-primary min-h-[38px] shrink-0 px-4 py-1.5 text-xs"
						disabled={!input.trim()}
					>
						Enviar
					</button>
				{/if}
			</form>
			<p class="mt-2 text-center text-[11px] text-[var(--ink-muted)]">
				Solo lectura · Toda emisión o reencolado requiere tu confirmación explícita.
			</p>
		</div>
	</footer>
</div>
