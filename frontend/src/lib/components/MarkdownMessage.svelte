<script lang="ts">
	import { isNumericCell, parseMarkdown, type MdBlock, type MdInline } from '$lib/markdown';

	let { content }: { content: string } = $props();

	const blocks = $derived(parseMarkdown(content));
	let copiedIdx = $state<number | null>(null);
	let copyTimer: ReturnType<typeof setTimeout> | null = null;

	$effect(() => {
		return () => {
			if (copyTimer) clearTimeout(copyTimer);
		};
	});

	async function copiarCodigo(code: string, idx: number) {
		if (typeof navigator === 'undefined' || !navigator.clipboard) return;
		try {
			await navigator.clipboard.writeText(code);
			copiedIdx = idx;
			if (copyTimer) clearTimeout(copyTimer);
			copyTimer = setTimeout(() => {
				copiedIdx = null;
				copyTimer = null;
			}, 1500);
		} catch {
			// Ignorar si el navegador bloquea el portapapeles sin foco.
		}
	}

	function alignClass(align: 'left' | 'center' | 'right', numeric = false): string {
		if (align === 'right' || numeric) return 'text-right font-mono-num';
		if (align === 'center') return 'text-center';
		return 'text-left';
	}

	function isNumericColumn(rows: MdInline[][][], colIdx: number): boolean {
		return rows.length > 0 && rows.every((r) => isNumericCell(r[colIdx] ?? []));
	}
</script>

{#snippet renderInlines(nodes: MdInline[])}
	{#each nodes as node}
		{#if node.type === 'text'}
			{node.value}
		{:else if node.type === 'linebreak'}
			<br />
		{:else if node.type === 'strong'}
			<strong class="font-semibold text-[var(--ink-primary)]">{@render renderInlines(node.children)}</strong>
		{:else if node.type === 'em'}
			<em class="italic">{@render renderInlines(node.children)}</em>
		{:else if node.type === 'del'}
			<del class="line-through text-[var(--ink-muted)]">{@render renderInlines(node.children)}</del>
		{:else if node.type === 'code'}
			<code
				class="font-mono-num rounded border border-[var(--border-subtle)] bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[13px] font-medium text-[var(--ink-primary)]"
			>
				{node.value}
			</code>
		{:else if node.type === 'link'}
			{@const external = /^https?:/i.test(node.href)}
			<a
				href={node.href}
				target={external ? '_blank' : undefined}
				rel={external ? 'noopener noreferrer' : undefined}
				class="font-medium text-[var(--accent)] underline decoration-[var(--accent)]/40 underline-offset-2 transition-colors hover:decoration-[var(--accent)]"
			>
				{@render renderInlines(node.label)}
			</a>
		{/if}
	{/each}
{/snippet}

{#snippet renderBlocks(list: MdBlock[], nested = false)}
	{#each list as block, idx}
		{#if block.type === 'heading'}
			{#if block.level === 1}
				<h1 class="mt-5 mb-2 first:mt-0 text-lg font-bold tracking-tight text-[var(--ink-primary)]">
					{@render renderInlines(block.children)}
				</h1>
			{:else if block.level === 2}
				<h2 class="mt-4 mb-1.5 first:mt-0 border-b border-[var(--border-subtle)] pb-1 text-base font-bold tracking-tight text-[var(--ink-primary)]">
					{@render renderInlines(block.children)}
				</h2>
			{:else if block.level === 3}
				<h3 class="mt-3.5 mb-1 first:mt-0 text-[15px] font-semibold text-[var(--ink-primary)]">
					{@render renderInlines(block.children)}
				</h3>
			{:else}
				<h4 class="mt-3 mb-1 first:mt-0 text-sm font-semibold text-[var(--ink-secondary)]">
					{@render renderInlines(block.children)}
				</h4>
			{/if}
		{:else if block.type === 'paragraph'}
			<p class="leading-[1.68] text-[var(--ink-primary)]">
				{@render renderInlines(block.children)}
			</p>
		{:else if block.type === 'list'}
			{#if block.ordered}
				<ol start={block.start} class="list-decimal space-y-1.5 pl-6 text-[var(--ink-primary)] marker:font-mono-num marker:text-xs marker:font-semibold marker:text-[var(--ink-muted)]">
					{#each block.items as item}
						<li class="pl-1 leading-[1.65]">
							{@render renderInlines(item.children)}
							{#if item.subitems}
								{#if item.subitems.ordered}
									<ol class="mt-1.5 list-decimal space-y-1 pl-5 text-[14px]">
										{#each item.subitems.items as sub}
											<li>{@render renderInlines(sub)}</li>
										{/each}
									</ol>
								{:else}
									<ul class="mt-1.5 list-disc space-y-1 pl-5 text-[14px]">
										{#each item.subitems.items as sub}
											<li>{@render renderInlines(sub)}</li>
										{/each}
									</ul>
								{/if}
							{/if}
						</li>
					{/each}
				</ol>
			{:else}
				{@const hasTaskItems = block.items.some((it) => it.checked !== undefined)}
				<ul class="{hasTaskItems ? 'list-none pl-1' : 'list-disc pl-5 marker:text-[var(--ink-muted)]'} space-y-1.5 text-[var(--ink-primary)]">
					{#each block.items as item}
						<li class="{item.checked !== undefined ? 'flex items-start gap-2' : 'pl-1'} leading-[1.65]">
							{#if item.checked !== undefined}
								<span
									class="mt-1 inline-flex h-4 w-4 shrink-0 items-center justify-center rounded border {item.checked
										? 'border-[var(--accent)] bg-[var(--accent)] text-white'
										: 'border-[var(--border-strong)] bg-[var(--bg-surface)]'}"
									aria-label={item.checked ? 'Completado' : 'Pendiente'}
								>
									{#if item.checked}
										<svg class="h-3 w-3" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
											<path d="M2.5 6.5L5 9L9.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
										</svg>
									{/if}
								</span>
							{/if}
							<div class="min-w-0 flex-1">
								{@render renderInlines(item.children)}
								{#if item.subitems}
									{#if item.subitems.ordered}
										<ol class="mt-1.5 list-decimal space-y-1 pl-5 text-[14px]">
											{#each item.subitems.items as sub}
												<li>{@render renderInlines(sub)}</li>
											{/each}
										</ol>
									{:else}
										<ul class="mt-1.5 list-disc space-y-1 pl-5 text-[14px]">
											{#each item.subitems.items as sub}
												<li>{@render renderInlines(sub)}</li>
											{/each}
										</ul>
									{/if}
								{/if}
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		{:else if block.type === 'blockquote'}
			<blockquote class="space-y-2 border-l-2 border-[var(--accent)] pl-3.5 py-0.5 text-[14px] text-[var(--ink-secondary)]">
				{@render renderBlocks(block.blocks, true)}
			</blockquote>
		{:else if block.type === 'code'}
			<div class="my-3 min-w-0 max-w-full overflow-hidden rounded-lg border border-slate-800 bg-[#0f172a] text-slate-100">
				<div class="flex items-center justify-between border-b border-slate-800 bg-slate-900/90 px-3.5 py-1.5 text-xs text-slate-400">
					<span class="font-mono-num">{block.lang || 'código'}</span>
					{#if !nested}
						<button
							type="button"
							class="copy-btn"
							onclick={() => copiarCodigo(block.code, idx)}
						>
							{copiedIdx === idx ? 'Copiado' : 'Copiar'}
						</button>
					{/if}
				</div>
				<pre class="max-w-full overflow-x-auto p-3.5 font-mono-num text-[13px] leading-relaxed text-slate-100"><code>{block.code}</code></pre>
			</div>
		{:else if block.type === 'table'}
			<div class="my-3 min-w-0 max-w-full overflow-x-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)]">
				<table class="w-full border-collapse text-[13px]">
					<thead class="bg-[var(--bg-subtle)] text-xs font-semibold text-[var(--ink-secondary)]">
						<tr class="border-b border-[var(--border-subtle)]">
							{#each block.headers as header, colIdx}
								{@const headerAlign = block.aligns[colIdx] ?? 'left'}
								<th class="px-3.5 py-2.5 font-semibold {alignClass(headerAlign, headerAlign === 'left' && isNumericColumn(block.rows, colIdx))}">
									{@render renderInlines(header)}
								</th>
							{/each}
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--border-subtle)]">
						{#each block.rows as row}
							<tr class="row-hover">
								{#each row as cell, colIdx}
									<td class="px-3.5 py-2.5 text-[var(--ink-primary)] {alignClass(block.aligns[colIdx] ?? 'left', isNumericCell(cell))}">
										{@render renderInlines(cell)}
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{:else if block.type === 'hr'}
			<hr class="my-4 border-t border-[var(--border-subtle)]" />
		{/if}
	{/each}
{/snippet}

<div class="md-prose min-w-0 max-w-full space-y-3.5 text-[15px] leading-[1.68] text-[var(--ink-primary)] break-words">
	{@render renderBlocks(blocks)}
</div>
