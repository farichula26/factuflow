import assert from 'node:assert/strict';
import { test } from 'node:test';
import { apilar, soles, tasa } from './estadisticas.ts';

test('apilar acumula las series', () => {
	assert.deepEqual(apilar([[1, 2], [3, 0], [1, 1]]), [[1, 2], [4, 2], [5, 3]]);
	assert.deepEqual(apilar([]), []);
});

test('tasa', () => {
	assert.equal(tasa(0, 0), null);
	assert.equal(tasa(3, 4), 0.75);
});

test('soles: siempre 2 decimales y sin pasar por float', () => {
	assert.equal(soles('1234.5'), '1,234.50');
	assert.equal(soles('0'), '0.00');
	assert.equal(soles('9007199254740993.10'), '9,007,199,254,740,993.10', 'más allá de 2^53 no pierde dígitos');
});
