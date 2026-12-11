import assert from 'node:assert/strict';
import { test } from 'node:test';
import { apilar, tasa } from './estadisticas.ts';

test('apilar acumula las series', () => {
	assert.deepEqual(apilar([[1, 2], [3, 0], [1, 1]]), [[1, 2], [4, 2], [5, 3]]);
	assert.deepEqual(apilar([]), []);
});

test('tasa', () => {
	assert.equal(tasa(0, 0), null);
	assert.equal(tasa(3, 4), 0.75);
});
