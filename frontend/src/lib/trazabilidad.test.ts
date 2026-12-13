import assert from 'node:assert/strict';
import { test } from 'node:test';
import { formatoDuracion, trazar } from './trazabilidad.ts';
import type { IntentoDTO } from './types.ts';

const t0 = Date.parse('2026-12-10T15:00:00Z');
const at = (s: number) => new Date(t0 + s * 1000).toISOString();
const it = (s: number, op: string, extra: Partial<IntentoDTO> = {}): IntentoDTO => ({ op, created_at: at(s), ...extra });

test('formatoDuracion', () => {
	assert.equal(formatoDuracion(45_000), '45 s');
	assert.equal(formatoDuracion(192_000), '3 min 12 s');
	assert.equal(formatoDuracion(7_500_000), '2 h 5 min');
	assert.equal(formatoDuracion(97_200_000), '1 d 3 h');
});

test('agrupa polls pendientes consecutivos', () => {
	const polls = Array.from({ length: 48 }, (_, i) => it(60 + i * 30, 'poll', { resultado: 'pendiente' }));
	const { eventos } = trazar({
		estado: 'ACEPTADO',
		origen: 'ui',
		intentos: [it(0, 'crear'), it(10, 'send', { resultado: 'ok' }), ...polls, it(1500, 'poll', { resultado: 'aceptado' })]
	});
	assert.equal(eventos.length, 4);
	assert.equal(eventos[0].titulo, 'Creado desde la interfaz');
	assert.equal(eventos[2].titulo, 'Esperando respuesta de SUNAT');
	assert.equal(eventos[2].agrupados, 48);
	assert.ok(eventos[2].detalle?.startsWith('48 consultas'), eventos[2].detalle);
	assert.equal(eventos[3].titulo, 'Aceptado por SUNAT');
	assert.equal(eventos[3].tono, 'ok');
	assert.equal(eventos[1].desdeAnteriorMs, 10_000);
});

test('transitorio conserva el error', () => {
	const { eventos } = trazar({
		estado: 'ENVIANDO',
		intentos: [it(0, 'send', { resultado: 'transitorio', error: 'timeout', http_status: 503 })]
	});
	assert.equal(eventos[0].detalle, 'timeout · HTTP 503');
});

test('origen POS', () => {
	const { eventos } = trazar({ estado: 'ENCOLADO', origen: 'caja-1', intentos: [it(0, 'crear')] });
	assert.equal(eventos[0].titulo, 'Creado desde la integración caja-1');
});

test('rechazo con códigos', () => {
	const { eventos } = trazar({
		estado: 'ERROR',
		intentos: [
			it(0, 'crear'),
			it(5, 'send', { resultado: 'rechazado', http_status: 400, codigos: ['2017'], faults: ['2017: RUC'], error: 'rechazado' })
		]
	});
	const e = eventos[1];
	assert.equal(e.titulo, 'APISUNAT rechazó el envío');
	assert.equal(e.tono, 'error');
	assert.deepEqual(e.codigos, ['2017']);
	assert.deepEqual(e.mensajes, ['2017: RUC']);
	assert.equal(e.detalle, 'HTTP 400', 'el error crudo no se repite si SUNAT trae mensajes');
});

test('resumen', () => {
	const { resumen } = trazar({
		estado: 'ACEPTADO',
		intentos: [
			it(0, 'crear'),
			it(5, 'send', { resultado: 'transitorio' }),
			it(60, 'edicion'),
			it(192, 'poll', { resultado: 'aceptado' })
		]
	});
	assert.equal(resumen.texto, 'Aceptado en 3 min 12 s · 1 reintento · 1 reproceso');
	assert.equal(resumen.duracionMs, 192_000);
	assert.equal(resumen.reintentos, 1);
	assert.equal(resumen.reprocesos, 1);
});

test('sin intentos', () => {
	const { eventos, resumen } = trazar({ estado: 'ENCOLADO', intentos: [] });
	assert.deepEqual(eventos, []);
	assert.equal(resumen.duracionMs, null);
	assert.equal(resumen.texto, 'Encolado');
});

test('el resumen nombra el estado en español legible', () => {
	const resumen = (estado: string) => trazar({ estado, intentos: [it(0, 'crear')] }).resumen.texto;
	assert.equal(resumen('EXCEPCION'), 'Excepción');
	assert.equal(resumen('DLQ'), 'En cuarentena (DLQ)');
	assert.equal(resumen('PENDIENTE'), 'Esperando a SUNAT');
});

const caida = (ini: number, fin: number | null) => ({
	inicio: at(ini),
	fin: fin === null ? null : at(fin),
	duracion_s: (fin ?? ini + 30) - ini
});

test('una caída cerrada se intercala en orden y explica la espera', () => {
	const { eventos, resumen } = trazar({
		estado: 'ACEPTADO',
		intentos: [it(0, 'crear'), it(42, 'send', { resultado: 'ok' }), it(100, 'poll', { resultado: 'aceptado' })],
		caidas: [caida(1, 41)]
	});
	assert.deepEqual(
		eventos.map((e) => e.titulo),
		['Creado desde la interfaz', 'APISUNAT no respondió: el envío esperó en cola', 'Enviado a APISUNAT', 'Aceptado por SUNAT']
	);
	assert.equal(eventos[1].tono, 'aviso');
	assert.equal(eventos[1].detalle, 'Caída de 40 s · no gastó reintentos');
	assert.equal(eventos[2].desdeAnteriorMs, 41_000);
	assert.equal(resumen.reintentos, 0);
});

test('una caída en curso se ve en el resumen', () => {
	const { eventos, resumen } = trazar({ estado: 'ENVIANDO', intentos: [it(0, 'crear')], caidas: [caida(1, null)] });
	assert.equal(eventos[1].titulo, 'APISUNAT no responde: el envío espera en cola');
	assert.equal(eventos[1].detalle, 'Se enviará solo cuando vuelva · no gasta reintentos');
	assert.equal(resumen.texto, 'Enviando · esperando a APISUNAT');
});

test('una caída mientras el caso estaba fuera de la cola no se le atribuye', () => {
	const { eventos } = trazar({
		estado: 'ACEPTADO',
		intentos: [
			it(0, 'crear'),
			it(5, 'send', { resultado: 'rechazado', codigos: ['2017'] }),
			it(300, 'edicion'),
			it(310, 'send', { resultado: 'ok' }),
			it(400, 'poll', { resultado: 'aceptado' })
		],
		caidas: [caida(100, 200)]
	});
	assert.ok(!eventos.some((e) => e.titulo.startsWith('APISUNAT no')));
});

test('una caída que ya venía de antes aparece al crear', () => {
	const { eventos } = trazar({ estado: 'ENVIANDO', intentos: [it(0, 'crear')], caidas: [caida(-600, null)] });
	assert.equal(eventos[0].titulo, 'Creado desde la interfaz');
	assert.equal(eventos[1].at, at(0));
});
