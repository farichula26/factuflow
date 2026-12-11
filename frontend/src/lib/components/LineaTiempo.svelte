<script lang="ts">
	import { formatoDuracion, trazar, type Tono } from '$lib/trazabilidad';
	import type { CPEResponse } from '$lib/types';

	let { cpe }: { cpe: CPEResponse } = $props();

	const traza = $derived(trazar(cpe));

	const hora = (iso: string) =>
		new Date(iso).toLocaleTimeString('es-PE', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
	const dia = (iso: string) => new Date(iso).toLocaleDateString('es-PE', { day: '2-digit', month: 'short' });

	const puntos: Record<Tono, string> = {
		neutro: 'bg-[var(--bg-surface)] border-[var(--border-strong)]',
		ok: 'bg-[#059669] border-[#059669]',
		aviso: 'bg-[#fffbeb] border-[#d97706]',
		error: 'bg-[#dc2626] border-[#dc2626]'
	};
	const titulos: Record<Tono, string> = {
		neutro: 'text-[var(--ink-primary)]',
		ok: 'text-[#065f46]',
		aviso: 'text-[#92400e]',
		error: 'text-[#991b1b]'
	};
</script>

{#if traza.eventos.length > 0}
	<section aria-labelledby="traza-titulo">
		<div class="mb-3 flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
			<h3 id="traza-titulo" class="text-xs font-semibold text-[var(--ink-secondary)]">Trazabilidad</h3>
			<p class="text-sm font-semibold text-[var(--ink-primary)]">{traza.resumen.texto}</p>
		</div>

		<ol class="traza">
			{#each traza.eventos as ev, i (ev.clave)}
				{@const nuevoDia = i === 0 || dia(ev.at) !== dia(traza.eventos[i - 1].at)}
				<li class="traza-fila">
					<div class="traza-hora font-mono-num">
						<time datetime={ev.at}>{hora(ev.at)}</time>
						{#if nuevoDia}
							<span class="block text-[10px] text-[var(--ink-muted)]">{dia(ev.at)}</span>
						{:else if ev.desdeAnteriorMs >= 1000}
							<span class="block text-[10px] text-[var(--ink-muted)]">+{formatoDuracion(ev.desdeAnteriorMs)}</span>
						{/if}
					</div>
					<span class="traza-punto {puntos[ev.tono]}" aria-hidden="true"></span>
					<div class="min-w-0 pb-4">
						<p class="text-xs font-semibold {titulos[ev.tono]}">{ev.titulo}</p>
						{#if ev.detalle}
							<p class="mt-0.5 break-words text-[11px] text-[var(--ink-muted)]">{ev.detalle}</p>
						{/if}
						{#if ev.codigos.length > 0}
							<div class="mt-1.5 flex flex-wrap gap-1.5">
								{#each ev.codigos as c (c)}
									<a
										href={`/comprobantes?codigo=${c}`}
										class="badge badge-neutral font-mono-num hover:border-[var(--accent)] hover:text-[var(--accent)]"
										title="Ver todos los comprobantes con el código {c}"
									>
										{c}
									</a>
								{/each}
							</div>
						{/if}
						{#if ev.mensajes.length > 0 && ev.mensajes.length <= 2}
							<ul class="mt-1.5 space-y-0.5 text-[11px] text-[var(--ink-secondary)]">
								{#each ev.mensajes as m, j (j)}
									<li class="break-words">{m}</li>
								{/each}
							</ul>
						{:else if ev.mensajes.length > 2}
							<details class="mt-1.5 text-[11px] text-[var(--ink-secondary)]">
								<summary class="cursor-pointer text-[var(--accent)]">
									Ver {ev.mensajes.length} mensajes de SUNAT
								</summary>
								<ul class="mt-1 space-y-0.5">
									{#each ev.mensajes as m, j (j)}
										<li class="break-words">{m}</li>
									{/each}
								</ul>
							</details>
						{/if}
					</div>
				</li>
			{/each}
		</ol>
	</section>
{/if}

<style>
	.traza-fila {
		display: grid;
		grid-template-columns: 4.75rem 0.625rem minmax(0, 1fr);
		column-gap: 0.75rem;
		position: relative;
	}
	/* El riel une los puntos; el último evento no lo prolonga. */
	.traza-fila:not(:last-child)::before {
		content: '';
		position: absolute;
		left: calc(4.75rem + 0.75rem + 0.3125rem - 0.5px);
		top: 0.875rem;
		bottom: 0;
		width: 1px;
		background: var(--border-subtle);
	}
	.traza-hora {
		text-align: right;
		font-size: 11px;
		line-height: 1.25rem;
		color: var(--ink-secondary);
	}
	.traza-punto {
		margin-top: 0.3125rem;
		width: 0.625rem;
		height: 0.625rem;
		border-radius: 9999px;
		border-width: 2px;
		position: relative;
		z-index: 1;
	}
</style>
