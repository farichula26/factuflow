import assert from 'node:assert/strict';
import { mock, test } from 'node:test';
import { throttle } from './throttle.ts';

test('throttle: inmediata más una final por ventana', () => {
	mock.timers.enable({ apis: ['setTimeout'] });
	try {
		let n = 0;
		const f = throttle(() => n++, 2000);
		for (let i = 0; i < 5; i++) {
			f();
			mock.timers.tick(20);
		}
		assert.equal(n, 1, 'solo la primera es inmediata');
		mock.timers.tick(2000);
		assert.equal(n, 2, 'una llamada final al cerrar la ventana');
		mock.timers.tick(5000);
		assert.equal(n, 2, 'sin llamadas extra');
		f();
		assert.equal(n, 3, 'pasada la ventana vuelve a ser inmediata');
	} finally {
		mock.timers.reset();
	}
});
