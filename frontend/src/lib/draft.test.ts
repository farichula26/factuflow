import assert from 'node:assert/strict';
import test from 'node:test';
import { DraftStore } from './draft.svelte.ts';
import type { CPERequest } from './types.ts';

function crearStorageMock() {
	const map = new Map<string, string>();
	return {
		getItem(key: string) {
			return map.has(key) ? (map.get(key) ?? null) : null;
		},
		setItem(key: string, value: string) {
			map.set(key, value);
		},
		removeItem(key: string) {
			map.delete(key);
		},
		clear() {
			map.clear();
		}
	};
}

function borradorEjemplo(): CPERequest {
	return {
		tipo: '01',
		serie: 'F001',
		fecha_emision: '2026-12-10',
		moneda: 'PEN',
		cliente: {
			tipo_doc: '6',
			num_doc: '20100070970',
			nombre: 'ACME SAC'
		},
		items: [
			{
				descripcion: 'Consultoría',
				unidad: 'ZZ',
				cantidad: '2',
				valor_unitario: '500.00',
				descuento: '0.00',
				afectacion: '10'
			}
		],
		descuento_global: '0.00',
		forma_pago: 'Contado'
	};
}

test('comparte borrador entre instancias vía localStorage y lo consume una sola vez', () => {
	const mock = crearStorageMock();
	const original = (globalThis as { localStorage?: unknown }).localStorage;
	Object.defineProperty(globalThis, 'localStorage', { value: mock, configurable: true });
	try {
		const tabCopiloto = new DraftStore();
		const tabEmitir = new DraftStore();
		const req = borradorEjemplo();

		tabCopiloto.set(req);
		const raw = mock.getItem('factuflow.pending_draft.v1');
		assert.ok(raw, 'debe persistir el borrador en localStorage');

		const parsed = JSON.parse(raw);
		assert.equal(typeof parsed.ts, 'number');
		assert.equal(parsed.req.serie, 'F001');

		const consumed = tabEmitir.consume();
		assert.deepEqual(consumed, req);
		assert.equal(mock.getItem('factuflow.pending_draft.v1'), null);
		assert.equal(tabEmitir.consume(), null);
	} finally {
		Object.defineProperty(globalThis, 'localStorage', { value: original, configurable: true });
	}
});

test('descarta borrador expirado (> 10 min) o JSON corrupto sin lanzar error', () => {
	const mock = crearStorageMock();
	const original = (globalThis as { localStorage?: unknown }).localStorage;
	Object.defineProperty(globalThis, 'localStorage', { value: mock, configurable: true });
	try {
		const store = new DraftStore();
		mock.setItem(
			'factuflow.pending_draft.v1',
			JSON.stringify({ ts: Date.now() - 10 * 60 * 1000 - 1, req: borradorEjemplo() })
		);
		assert.equal(store.consume(), null);
		assert.equal(mock.getItem('factuflow.pending_draft.v1'), null);

		mock.setItem('factuflow.pending_draft.v1', '{json-invalido');
		assert.equal(store.consume(), null);
		assert.equal(mock.getItem('factuflow.pending_draft.v1'), null);
	} finally {
		Object.defineProperty(globalThis, 'localStorage', { value: original, configurable: true });
	}
});
