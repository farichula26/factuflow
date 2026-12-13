import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fechaLima } from './fechas.ts';

test('fechaLima usa el día calendario de Lima, no el de UTC', () => {
	assert.equal(fechaLima(new Date('2026-12-13T04:26:00Z')), '2026-12-12'); // 23:26 del 12 en Lima
	assert.equal(fechaLima(new Date('2026-12-13T05:00:00Z')), '2026-12-13');
	assert.equal(fechaLima(new Date('2027-01-01T03:00:00Z')), '2026-12-31');
});
