import assert from 'node:assert/strict';
import test from 'node:test';
import { validarRUC } from './catalogos.ts';
import { fechaLima } from './fechas.ts';
import { calcularTotales, distribuirCuotas } from './totales.ts';
import type { CPERequest } from './types.ts';

function facturaBase(): CPERequest {
	return {
		tipo: '01',
		serie: 'F001',
		fecha_emision: fechaLima(),
		moneda: 'PEN',
		cliente: { tipo_doc: '6', num_doc: '20100070970', nombre: 'ACME SAC' },
		items: [
			{
				descripcion: 'Servicio',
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

test('calcula gravada + IGV exacto sin float', () => {
	const res = calcularTotales(facturaBase(), '0.18');
	assert.equal(res.errores.length, 0);
	assert.equal(res.totales.gravada, '1000.00');
	assert.equal(res.totales.igv, '180.00');
	assert.equal(res.totales.total, '1180.00');
	assert.equal(res.totales.neto_pendiente, '1180.00');
});

test('detracción redondea entero PEN y descuenta neto pendiente', () => {
	const req = facturaBase();
	req.detraccion = { codigo: '037', porcentaje: '12', cuenta_bn: '00-000-000001', medio_pago: '001' };
	const res = calcularTotales(req, '0.18');
	assert.equal(res.errores.length, 0);
	// 1180 * 12% = 141.6 -> Round(0) = 142
	assert.equal(res.totales.detraccion, '142.00');
	assert.equal(res.totales.neto_pendiente, '1038.00');
});

test('boleta >= S/ 700 rechaza cliente sin documento (tipo_doc 0)', () => {
	const req = facturaBase();
	req.tipo = '03';
	req.serie = 'B001';
	req.cliente = { tipo_doc: '0', num_doc: '-', nombre: 'Clientes varios' };
	req.items[0].cantidad = '1';
	req.items[0].valor_unitario = '600.00'; // total 708.00 >= 700
	const res = calcularTotales(req, '0.18');
	assert.ok(res.errores.some((e) => e.includes('700')));
});

test('mismas reglas que el backend: DNI de 8 dígitos y fecha no futura', () => {
	const req = facturaBase();
	req.tipo = '03';
	req.serie = 'B001';
	req.cliente = { tipo_doc: '1', num_doc: '1234567', nombre: 'Ana' };
	req.fecha_emision = '2999-01-01';
	const res = calcularTotales(req, '0.18');
	assert.ok(res.errores.some((e) => e.includes('DNI')));
	assert.ok(res.errores.some((e) => e.includes('futura')));
	req.cliente.num_doc = '12345678';
	req.fecha_emision = fechaLima();
	assert.equal(calcularTotales(req, '0.18').errores.length, 0);
});

test('distribuirCuotas cuadra al céntimo el neto pendiente', () => {
	const cuotas = distribuirCuotas('100.00', 3, '2026-12-10');
	assert.equal(cuotas.length, 3);
	assert.equal(cuotas[0].monto, '33.33');
	assert.equal(cuotas[1].monto, '33.33');
	assert.equal(cuotas[2].monto, '33.34');
	const req = facturaBase();
	req.items[0] = {
		descripcion: 'Item',
		unidad: 'NIU',
		cantidad: '1',
		valor_unitario: '84.75',
		descuento: '0.00',
		afectacion: '10'
	};
	req.forma_pago = 'Credito';
	req.cuotas = cuotas;
	const res = calcularTotales(req, '0.18');
	assert.equal(res.totales.total, '100.01'.replace('100.01', '100.01')); // 84.75 * 1.18 = 100.01
	assert.ok(res.errores.some((e) => e.includes('100.01')));
});

test('validarRUC, plazo máximo 2108, precio 10 decimales e IGV suma de líneas', () => {
	assert.equal(validarRUC('20100070970'), true);
	assert.equal(validarRUC('20123456789'), false);
	assert.equal(validarRUC('30100070970'), false);

	const req = facturaBase();
	req.fecha_emision = '2026-12-01';
	const vencida = calcularTotales(req, '0.18', '2026-12-10');
	assert.ok(vencida.errores.some((e) => e.includes('3 días')));

	req.fecha_emision = '2026-12-10';
	req.items = [
		{ descripcion: 'A', unidad: 'NIU', cantidad: '2.5', valor_unitario: '33.333333', descuento: '0.00', afectacion: '10' },
		{ descripcion: 'B', unidad: 'NIU', cantidad: '1', valor_unitario: '10.02', descuento: '0.00', afectacion: '10' },
		{ descripcion: 'C', unidad: 'NIU', cantidad: '1', valor_unitario: '10.02', descuento: '0.00', afectacion: '10' }
	];
	const ok = calcularTotales(req, '0.18', '2026-12-10');
	assert.equal(ok.errores.length, 0);
	assert.equal(ok.totales.lineas?.[0]?.precio_unitario, '39.332');
	// Suma exacta de IGVs: 15.00 + 1.80 + 1.80 = 18.60
	assert.equal(ok.totales.igv, '18.60');
});

// Espejo de domain/totales_test.go: mismos montos que el backend.
function con(items: Partial<CPERequest['items'][number]>[], extra: Partial<CPERequest> = {}): CPERequest {
	const base = facturaBase();
	return {
		...base,
		...extra,
		items: items.map((i) => ({ ...base.items[0], unidad: 'NIU', ...i }))
	};
}

test('gratuitas: no suman al total y llevan IGV referencial solo en 11–16', () => {
	const r = calcularTotales(
		con([
			{ cantidad: '1', valor_unitario: '100', afectacion: '11' },
			{ cantidad: '2', valor_unitario: '50', afectacion: '21' }
		])
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.gratuita, '200.00');
	assert.equal(r.totales.igv_gratuita, '18.00');
	assert.equal(r.totales.total, '0.00');
	assert.equal(r.totales.lineas?.[0].precio_unitario, '100.00');
	assert.equal(r.totales.lineas?.[0].total, '0.00');
});

test('bonificación junto a ítems onerosos', () => {
	const r = calcularTotales(
		con([
			{ cantidad: '2', valor_unitario: '100', afectacion: '10' },
			{ cantidad: '1', valor_unitario: '50', afectacion: '15' }
		])
	);
	assert.equal(r.totales.total, '236.00');
	assert.equal(r.totales.igv_gratuita, '9.00');
});

test('ICBPER: S/ 0.50 por bolsa fuera del precio unitario', () => {
	const r = calcularTotales(
		con([
			{ cantidad: '1', valor_unitario: '100', afectacion: '10' },
			{ cantidad: '3', valor_unitario: '0.10', afectacion: '10', icbper: true }
		])
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.icbper, '1.50');
	assert.equal(r.totales.igv, '18.05');
	assert.equal(r.totales.total, '119.85');
	assert.equal(r.totales.lineas?.[1].precio_unitario, '0.1166666667');
	assert.equal(r.totales.lineas?.[1].total, '1.85');
});

test('exportación: sin IGV, admite cliente sin RUC con código SUNAT', () => {
	const r = calcularTotales(
		con([{ cantidad: '2', valor_unitario: '500', afectacion: '40', codigo_sunat: '43211503' }], {
			moneda: 'USD',
			tipo_cambio: '3.75',
			cliente: { tipo_doc: '0', num_doc: '-', nombre: 'FOREIGN CUSTOMER INC' }
		})
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.exportacion, '1000.00');
	assert.equal(r.totales.total, '1000.00');
});

test('IVAP 4 % y descuento global sobre su base', () => {
	const r = calcularTotales(con([{ cantidad: '10', valor_unitario: '100', afectacion: '17' }], { descuento_global: '100' }));
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.ivap, '36.00');
	assert.equal(r.totales.total, '936.00');
});

test('ISC: los tres sistemas integran la base del IGV', () => {
	const casos: [CPERequest['items'][number]['isc'], string, string, string][] = [
		[{ sistema: '01', tasa: '10', monto_fijo: '0', precio_publico: '0' }, '1', '10.00', '129.80'],
		[{ sistema: '02', tasa: '0', monto_fijo: '1.50', precio_publico: '0' }, '2', '3.00', '239.54'],
		[{ sistema: '03', tasa: '10', monto_fijo: '0', precio_publico: '150' }, '1', '12.71', '133.00']
	];
	for (const [isc, cantidad, monto, total] of casos) {
		const r = calcularTotales(con([{ cantidad, valor_unitario: '100', afectacion: '10', isc }]));
		assert.equal(r.totales.isc, monto, isc?.sistema);
		assert.equal(r.totales.total, total, isc?.sistema);
	}
});

test('anticipo gravado se deduce de la base y del IGV', () => {
	const r = calcularTotales(
		con([{ cantidad: '1', valor_unitario: '1000', afectacion: '10' }], {
			anticipos: [{ tipo: '02', serie: 'F001', correlativo: 9, valor: '200', afectacion: '10' }]
		})
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.igv, '144.00');
	assert.equal(r.totales.anticipos, '236.00');
	assert.equal(r.totales.total, '944.00');
});

test('NC 13: total 0 y neto pendiente = suma de cuotas', () => {
	const r = calcularTotales(
		con([{ cantidad: '1', valor_unitario: '0', afectacion: '10' }], {
			tipo: '07',
			serie: 'FC01',
			forma_pago: 'Credito',
			referencia: { tipo: '01', serie: 'F001', correlativo: 1, motivo_codigo: '13', motivo_desc: 'Nuevo cronograma' },
			cuotas: [
				{ numero: 1, monto: '500', vencimiento: '2099-01-01' },
				{ numero: 2, monto: '300', vencimiento: '2099-02-01' }
			]
		})
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.total, '0.00');
	assert.equal(r.totales.neto_pendiente, '800.00');
});

test('retención en USD usa el umbral en soles', () => {
	const r = calcularTotales(
		con([{ cantidad: '1', valor_unitario: '200', afectacion: '10' }], {
			moneda: 'USD',
			tipo_cambio: '3.75',
			retencion: { porcentaje: '3' }
		})
	);
	assert.deepEqual(r.errores, []);
	assert.equal(r.totales.retencion, '7.08');
});
