import assert from 'node:assert/strict';
import { test } from 'node:test';
import { destinoTrasLogin, urlLogin } from './redireccion.ts';

test('urlLogin recuerda dónde estabas', () => {
	assert.equal(urlLogin('/comprobantes?estado=ERROR'), '/login?volver=%2Fcomprobantes%3Festado%3DERROR');
});

test('destinoTrasLogin solo vuelve a rutas propias', () => {
	assert.equal(destinoTrasLogin('/comprobantes/abc?x=1'), '/comprobantes/abc?x=1');
	for (const malo of ['//evil.com', '/\\evil.com', 'https://evil.com', '/login', '/login?volver=/x', '', null]) {
		assert.equal(destinoTrasLogin(malo), '/', String(malo));
	}
});
