export type MdAlign = 'left' | 'center' | 'right';

export type MdInline =
	| { type: 'text'; value: string }
	| { type: 'strong'; children: MdInline[] }
	| { type: 'em'; children: MdInline[] }
	| { type: 'del'; children: MdInline[] }
	| { type: 'code'; value: string }
	| { type: 'link'; label: MdInline[]; href: string }
	| { type: 'linebreak' };

export interface MdListItem {
	children: MdInline[];
	checked?: boolean;
	subitems?: { ordered: boolean; items: MdInline[][] };
}

export type MdBlock =
	| { type: 'heading'; level: 1 | 2 | 3 | 4; children: MdInline[] }
	| { type: 'paragraph'; children: MdInline[] }
	| { type: 'code'; lang: string; code: string; incomplete?: boolean }
	| { type: 'blockquote'; blocks: MdBlock[] }
	| { type: 'list'; ordered: boolean; start: number; items: MdListItem[] }
	| { type: 'table'; headers: MdInline[][]; aligns: MdAlign[]; rows: MdInline[][][] }
	| { type: 'hr' };

const RE_HEADING = /^ {0,3}(#{1,6})\s+(.+?)\s*#*\s*$/;
const RE_FENCE = /^ {0,3}(`{3,}|~{3,})(.*)$/;
const RE_HR = /^ {0,3}(?:-\s*){3,}$|^ {0,3}(?:\*\s*){3,}$|^ {0,3}(?:_\s*){3,}$/;
const RE_TABLE_SEP = /^\s*\|?\s*:?-{1,}:?(?:\s*\|\s*:?-{1,}:?)+\s*\|?\s*$/;
const RE_LIST_UL = /^(\s*)([-*+])\s+(.*)$/;
const RE_LIST_OL = /^(\s*)(\d+)[.)]\s+(.*)$/;
const RE_ALNUM = /[\p{L}\p{N}]/u;
const RE_NUMERIC_CELL = /^(?:(?:S\/|US\$|PEN|USD)\s*)?[-+]?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?%?$/i;

function sanitizeHref(raw: string): string | null {
	const href = raw.trim();
	if (!href) return null;
	if (href.startsWith('/') && !href.startsWith('//')) return href;
	if (/^(?:https?:|mailto:)/i.test(href)) return href;
	return null;
}

function isWordChar(ch: string | undefined): boolean {
	return ch !== undefined && RE_ALNUM.test(ch);
}

function findMatchingDelimiter(src: string, start: number, delim: string, checkBoundary: boolean): number {
	let i = start;
	while (i < src.length) {
		if (src[i] === '\\' && i + 1 < src.length) {
			i += 2;
			continue;
		}
		if (src[i] === '`') {
			const endTick = src.indexOf('`', i + 1);
			i = endTick === -1 ? src.length : endTick + 1;
			continue;
		}
		if (src.startsWith(delim, i)) {
			if (checkBoundary) {
				const prev = src[i - 1];
				const next = src[i + delim.length];
				// En `_texto_`, el cierre no debe preceder a un espacio ni quedar dentro de snake_case.
				if (prev === ' ' || (isWordChar(prev) && isWordChar(next))) {
					i += delim.length;
					continue;
				}
			}
			return i;
		}
		i++;
	}
	return -1;
}

function pushText(out: MdInline[], text: string) {
	if (!text) return;
	const prev = out[out.length - 1];
	if (prev && prev.type === 'text') {
		prev.value += text;
	} else {
		out.push({ type: 'text', value: text });
	}
}

export function parseInlines(input: string): MdInline[] {
	const out: MdInline[] = [];
	let i = 0;

	while (i < input.length) {
		const ch = input[i];

		if (ch === '\n') {
			out.push({ type: 'linebreak' });
			i++;
			continue;
		}

		if (ch === '\\' && i + 1 < input.length && /[\\`*_{}[\]()#+\-.!|~]/.test(input[i + 1])) {
			pushText(out, input[i + 1]);
			i += 2;
			continue;
		}

		if (ch === '`') {
			const end = input.indexOf('`', i + 1);
			if (end !== -1) {
				out.push({ type: 'code', value: input.slice(i + 1, end) });
				i = end + 1;
			} else {
				// Streaming tolerante: un backtick aún sin cerrar no rompe el párrafo.
				out.push({ type: 'code', value: input.slice(i + 1) });
				i = input.length;
			}
			continue;
		}

		if (ch === '[') {
			const closeBracket = findMatchingDelimiter(input, i + 1, ']', false);
			if (closeBracket !== -1 && input[closeBracket + 1] === '(') {
				const closeParen = findMatchingDelimiter(input, closeBracket + 2, ')', false);
				if (closeParen !== -1) {
					const labelNodes = parseInlines(input.slice(i + 1, closeBracket));
					const href = sanitizeHref(input.slice(closeBracket + 2, closeParen));
					if (href) {
						out.push({ type: 'link', label: labelNodes, href });
					} else {
						out.push(...labelNodes);
					}
					i = closeParen + 1;
					continue;
				}
			}
		}

		if (input.startsWith('**', i) || input.startsWith('__', i)) {
			const delim = input.slice(i, i + 2);
			const end = findMatchingDelimiter(input, i + 2, delim, delim === '__');
			if (end !== -1 && end > i + 2) {
				out.push({ type: 'strong', children: parseInlines(input.slice(i + 2, end)) });
				i = end + 2;
				continue;
			}
		}

		if (input.startsWith('~~', i)) {
			const end = findMatchingDelimiter(input, i + 2, '~~', false);
			if (end !== -1 && end > i + 2) {
				out.push({ type: 'del', children: parseInlines(input.slice(i + 2, end)) });
				i = end + 2;
				continue;
			}
		}

		if (ch === '*' || ch === '_') {
			const prev = input[i - 1];
			const next = input[i + 1];
			const blockedSnakeCase = ch === '_' && isWordChar(prev) && isWordChar(next);
			if (!blockedSnakeCase && next && next !== ' ') {
				const end = findMatchingDelimiter(input, i + 1, ch, ch === '_');
				if (end !== -1 && end > i + 1) {
					out.push({ type: 'em', children: parseInlines(input.slice(i + 1, end)) });
					i = end + 1;
					continue;
				}
			}
		}

		pushText(out, ch);
		i++;
	}

	return out;
}

function splitTableRow(line: string): string[] {
	let trimmed = line.trim();
	if (trimmed.startsWith('|')) trimmed = trimmed.slice(1);
	if (trimmed.endsWith('|') && !trimmed.endsWith('\\|')) trimmed = trimmed.slice(0, -1);

	const cells: string[] = [];
	let cur = '';
	let inCode = false;

	for (let i = 0; i < trimmed.length; i++) {
		const ch = trimmed[i];
		if (ch === '\\' && trimmed[i + 1] === '|') {
			cur += '|';
			i++;
			continue;
		}
		if (ch === '`') {
			inCode = !inCode;
			cur += ch;
			continue;
		}
		if (ch === '|' && !inCode) {
			cells.push(cur.trim());
			cur = '';
			continue;
		}
		cur += ch;
	}
	cells.push(cur.trim());
	return cells;
}

function parseAligns(sepLine: string): MdAlign[] {
	return splitTableRow(sepLine).map((cell) => {
		const left = cell.startsWith(':');
		const right = cell.endsWith(':');
		if (left && right) return 'center';
		if (right) return 'right';
		return 'left';
	});
}

function isTableStart(lines: string[], idx: number): boolean {
	if (idx + 1 >= lines.length) return false;
	return lines[idx].includes('|') && RE_TABLE_SEP.test(lines[idx + 1]);
}

function matchListItem(line: string): { indent: number; ordered: boolean; start: number; text: string } | null {
	const ul = RE_LIST_UL.exec(line);
	if (ul) {
		return { indent: ul[1].length, ordered: false, start: 1, text: ul[3] };
	}
	const ol = RE_LIST_OL.exec(line);
	if (ol) {
		return { indent: ol[1].length, ordered: true, start: Number(ol[2]), text: ol[3] };
	}
	return null;
}

function isBlockStart(lines: string[], idx: number): boolean {
	const line = lines[idx];
	return (
		RE_FENCE.test(line) ||
		RE_HEADING.test(line) ||
		RE_HR.test(line) ||
		/^ {0,3}>/.test(line) ||
		matchListItem(line) !== null ||
		isTableStart(lines, idx)
	);
}

/** Parsea Markdown estilo GFM a bloques estructurados sin generar HTML crudo. */
export function parseMarkdown(input: string): MdBlock[] {
	const lines = input.replace(/\r\n?/g, '\n').split('\n');
	const blocks: MdBlock[] = [];
	let i = 0;

	while (i < lines.length) {
		const line = lines[i];

		if (line.trim() === '') {
			i++;
			continue;
		}

		// 1. Bloque de código cercado (tolerante a cierre pendiente durante streaming)
		const fenceMatch = RE_FENCE.exec(line);
		if (fenceMatch) {
			const fenceChar = fenceMatch[1][0];
			const fenceLen = fenceMatch[1].length;
			const lang = fenceMatch[2].trim().split(/\s+/)[0] ?? '';
			const codeLines: string[] = [];
			i++;
			let closed = false;
			while (i < lines.length) {
				const closeRe = new RegExp(`^ {0,3}${fenceChar}{${fenceLen},}\\s*$`);
				if (closeRe.test(lines[i])) {
					closed = true;
					i++;
					break;
				}
				codeLines.push(lines[i]);
				i++;
			}
			blocks.push({ type: 'code', lang, code: codeLines.join('\n'), incomplete: !closed });
			continue;
		}

		// 2. Encabezado #..###### (acotado a h1..h4)
		const headMatch = RE_HEADING.exec(line);
		if (headMatch) {
			const level = Math.min(4, headMatch[1].length) as 1 | 2 | 3 | 4;
			blocks.push({ type: 'heading', level, children: parseInlines(headMatch[2]) });
			i++;
			continue;
		}

		// 3. Regla horizontal
		if (RE_HR.test(line)) {
			blocks.push({ type: 'hr' });
			i++;
			continue;
		}

		// 4. Cita (>)
		if (/^ {0,3}>/.test(line)) {
			const quoteLines: string[] = [];
			while (i < lines.length && (/^ {0,3}>/.test(lines[i]) || (lines[i].trim() !== '' && !isBlockStart(lines, i)))) {
				quoteLines.push(lines[i].replace(/^ {0,3}>\s?/, ''));
				i++;
			}
			blocks.push({ type: 'blockquote', blocks: parseMarkdown(quoteLines.join('\n')) });
			continue;
		}

		// 5. Tabla GFM
		if (isTableStart(lines, i)) {
			const headerCells = splitTableRow(lines[i]);
			const aligns = parseAligns(lines[i + 1]);
			const cols = Math.max(headerCells.length, aligns.length);
			const headers = Array.from({ length: cols }, (_, c) => parseInlines(headerCells[c] ?? ''));
			const normAligns: MdAlign[] = Array.from({ length: cols }, (_, c) => aligns[c] ?? 'left');
			i += 2;

			const rows: MdInline[][][] = [];
			while (i < lines.length && lines[i].trim() !== '' && lines[i].includes('|') && !RE_FENCE.test(lines[i])) {
				const rawRow = splitTableRow(lines[i]);
				rows.push(Array.from({ length: cols }, (_, c) => parseInlines(rawRow[c] ?? '')));
				i++;
			}
			blocks.push({ type: 'table', headers, aligns: normAligns, rows });
			continue;
		}

		// 6. Lista ordenada / no ordenada (continua entre líneas en blanco del mismo tipo)
		const firstItem = matchListItem(line);
		if (firstItem) {
			const baseIndent = firstItem.indent;
			const ordered = firstItem.ordered;
			const start = firstItem.start;
			const items: MdListItem[] = [];

			while (i < lines.length) {
				if (lines[i].trim() === '') {
					// Mantiene la lista continua si el siguiente bloque no vacío es otro ítem del mismo tipo.
					let k = i + 1;
					while (k < lines.length && lines[k].trim() === '') k++;
					const nextAfterBlank = k < lines.length ? matchListItem(lines[k]) : null;
					if (nextAfterBlank && nextAfterBlank.indent <= baseIndent + 1 && nextAfterBlank.ordered === ordered) {
						i = k;
						continue;
					}
					break;
				}

				const itemMatch = matchListItem(lines[i]);
				if (!itemMatch || itemMatch.indent > baseIndent + 1 || itemMatch.ordered !== ordered) {
					break;
				}

				let itemText = itemMatch.text;
				let checked: boolean | undefined;
				if (!ordered) {
					const task = /^\[( |x|X)\]\s+(.*)$/.exec(itemText);
					if (task) {
						checked = task[1].toLowerCase() === 'x';
						itemText = task[2];
					}
				}
				const textParts = [itemText];
				let subitems: MdListItem['subitems'] | undefined;
				i++;

				while (i < lines.length) {
					const cur = lines[i];
					if (cur.trim() === '') break;
					const sub = matchListItem(cur);
					if (sub) {
						if (sub.indent >= baseIndent + 2) {
							if (!subitems) subitems = { ordered: sub.ordered, items: [] };
							subitems.items.push(parseInlines(sub.text));
							i++;
							continue;
						}
						break;
					}
					if (isBlockStart(lines, i)) break;
					textParts.push(cur.trim());
					i++;
				}

				items.push({ children: parseInlines(textParts.join(' ')), checked, subitems });
			}

			blocks.push({ type: 'list', ordered, start, items });
			continue;
		}

		// 7. Párrafo
		const paraLines: string[] = [];
		while (i < lines.length && lines[i].trim() !== '' && !isBlockStart(lines, i)) {
			paraLines.push(lines[i]);
			i++;
		}
		if (paraLines.length > 0) {
			blocks.push({ type: 'paragraph', children: parseInlines(paraLines.join('\n')) });
		}
	}

	return blocks;
}

function inlinePlainText(nodes: MdInline[]): string {
	return nodes
		.map((n) => {
			if (n.type === 'text' || n.type === 'code') return n.value;
			if (n.type === 'linebreak') return ' ';
			if (n.type === 'link') return inlinePlainText(n.label);
			return inlinePlainText(n.children);
		})
		.join('');
}

/** Detecta celdas numéricas/monetarias para alinearlas a la derecha con fuente tabular. */
export function isNumericCell(inlines: MdInline[]): boolean {
	const text = inlinePlainText(inlines).trim();
	if (!text) return false;
	return RE_NUMERIC_CELL.test(text);
}
