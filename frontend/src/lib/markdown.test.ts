import assert from 'node:assert/strict';
import test from 'node:test';
import { isNumericCell, parseMarkdown, type MdBlock, type MdInline } from './markdown.ts';

function plainText(nodes: MdInline[]): string {
	return nodes
		.map((n) => {
			if (n.type === 'text' || n.type === 'code') return n.value;
			if (n.type === 'linebreak') return '\n';
			if (n.type === 'link') return plainText(n.label);
			return plainText(n.children);
		})
		.join('');
}

test('parsea encabezados #..###### acotando nivel 1..4 y limpiando símbolos #', () => {
	const blocks = parseMarkdown('# Título 1\n## **Subtítulo** `F001`\n##### Nivel 5 ###');
	assert.equal(blocks.length, 3);
	assert.equal(blocks[0].type, 'heading');
	if (blocks[0].type === 'heading') {
		assert.equal(blocks[0].level, 1);
		assert.equal(plainText(blocks[0].children), 'Título 1');
	}
	assert.equal(blocks[1].type, 'heading');
	if (blocks[1].type === 'heading') {
		assert.equal(blocks[1].level, 2);
		assert.equal(blocks[1].children[0].type, 'strong');
		assert.equal(plainText(blocks[1].children), 'Subtítulo F001');
	}
	assert.equal(blocks[2].type, 'heading');
	if (blocks[2].type === 'heading') {
		assert.equal(blocks[2].level, 4);
		assert.equal(plainText(blocks[2].children), 'Nivel 5');
	}
});

test('parsea bloques de código cercados cerrados y abiertos durante streaming SSE', () => {
	const closed = parseMarkdown('```json\n{"serie": "F001"}\n```');
	assert.deepEqual(closed, [
		{ type: 'code', lang: 'json', code: '{"serie": "F001"}', incomplete: false }
	]);

	const streaming = parseMarkdown('~~~sql\nSELECT * FROM comprobantes');
	assert.deepEqual(streaming, [
		{ type: 'code', lang: 'sql', code: 'SELECT * FROM comprobantes', incomplete: true }
	]);
});

test('parsea tablas GFM con pipes escapados, código inline y detección numérica', () => {
	const md = [
		'| Serie | Cliente | Moneda | Total |',
		'|:---|---|:---:|---:|',
		'| `F001-0001` | ACME \\| PERU | PEN | S/ 1,180.00 |',
		'| `B001-0002` | `A|B` SAC | USD | -45.20 |'
	].join('\n');

	const blocks = parseMarkdown(md);
	assert.equal(blocks.length, 1);
	const tbl = blocks[0];
	assert.equal(tbl.type, 'table');
	if (tbl.type === 'table') {
		assert.deepEqual(tbl.aligns, ['left', 'left', 'center', 'right']);
		assert.equal(tbl.headers.length, 4);
		assert.equal(tbl.rows.length, 2);
		assert.equal(plainText(tbl.rows[0][1]), 'ACME | PERU');
		assert.equal(plainText(tbl.rows[1][1]), 'A|B SAC');
		assert.equal(isNumericCell(tbl.rows[0][3]), true);
		assert.equal(isNumericCell(tbl.rows[1][3]), true);
		assert.equal(isNumericCell(tbl.rows[0][1]), false);
		assert.equal(isNumericCell([{ type: 'text', value: '18%' }]), true);
	}
});

test('mantiene listas ordenadas continuas aunque haya líneas en blanco entre ítems y soporta subítems', () => {
	const md = [
		'3. Primer paso',
		'  - Detalle A',
		'  - Detalle B',
		'',
		'4. Segundo paso'
	].join('\n');

	const blocks = parseMarkdown(md);
	assert.equal(blocks.length, 1);
	const list = blocks[0];
	assert.equal(list.type, 'list');
	if (list.type === 'list') {
		assert.equal(list.ordered, true);
		assert.equal(list.start, 3);
		assert.equal(list.items.length, 2);
		assert.equal(plainText(list.items[0].children), 'Primer paso');
		assert.equal(list.items[0].subitems?.ordered, false);
		assert.equal(list.items[0].subitems?.items.length, 2);
		assert.equal(plainText(list.items[1].children), 'Segundo paso');
	}
});

test('no rompe identificadores snake_case como cursiva y conserva saltos de línea en párrafo', () => {
	const blocks = parseMarkdown(
		'Usa `buscar_comprobantes` con file_name y RUC_20100070970.\nSegunda línea con _énfasis real_ y ~~tachado~~.'
	) as MdBlock[];
	assert.equal(blocks.length, 1);
	const p = blocks[0];
	assert.equal(p.type, 'paragraph');
	if (p.type === 'paragraph') {
		assert.ok(p.children.some((n) => n.type === 'linebreak'));
		assert.ok(p.children.some((n) => n.type === 'em' && plainText(n.children) === 'énfasis real'));
		assert.ok(p.children.some((n) => n.type === 'del' && plainText(n.children) === 'tachado'));
		assert.ok(
			p.children.some((n) => n.type === 'text' && n.value.includes('file_name') && n.value.includes('RUC_20100070970'))
		);
	}
});

test('sanitiza URLs peligrosas y trata HTML crudo como texto inerte (anti-XSS)', () => {
	const md = [
		'> Nota: <script>alert(1)</script> y <img src=x onerror=alert(1)>',
		'',
		'Enlaces: [seguro](https://sunat.gob.pe) · [interno](/comprobantes?ver=1) · [malo](javascript:alert(1)) · [proto-rel](//evil.com)'
	].join('\n');

	const blocks = parseMarkdown(md);
	assert.equal(blocks.length, 2);
	assert.equal(blocks[0].type, 'blockquote');
	if (blocks[0].type === 'blockquote') {
		const inner = blocks[0].blocks[0];
		assert.equal(inner.type, 'paragraph');
		if (inner.type === 'paragraph') {
			assert.ok(plainText(inner.children).includes('<script>alert(1)</script>'));
		}
	}
	const linksPara = blocks[1];
	assert.equal(linksPara.type, 'paragraph');
	if (linksPara.type === 'paragraph') {
		const links = linksPara.children.filter((n) => n.type === 'link');
		assert.equal(links.length, 2);
		assert.equal(links[0].type === 'link' && links[0].href, 'https://sunat.gob.pe');
		assert.equal(links[1].type === 'link' && links[1].href, '/comprobantes?ver=1');
		const textJoined = plainText(linksPara.children);
		assert.ok(textJoined.includes('malo'));
		assert.ok(textJoined.includes('proto-rel'));
	}
});

test('parsea listas de tareas GFM [x] y [ ]', () => {
	const blocks = parseMarkdown('- [x] RUC válido\n- [ ] Confirmar envío');
	assert.equal(blocks.length, 1);
	const list = blocks[0];
	assert.equal(list.type, 'list');
	if (list.type === 'list') {
		assert.equal(list.items[0].checked, true);
		assert.equal(plainText(list.items[0].children), 'RUC válido');
		assert.equal(list.items[1].checked, false);
		assert.equal(plainText(list.items[1].children), 'Confirmar envío');
	}
});
