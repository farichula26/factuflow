import { test } from 'node:test';
import assert from 'node:assert/strict';
import { turnos } from './turnos.ts';

test('solo la última carga sigue vigente aunque la anterior responda después', async () => {
	const turno = turnos();
	const lenta = turno();
	const rapida = turno();
	assert.equal(rapida(), true);
	assert.equal(lenta(), false, 'la respuesta de la carga anterior debe descartarse');
});
