import assert from 'node:assert/strict';
import test from 'node:test';
import { calcularTotales, distribuirCuotas } from './totales.ts';
import type { CPERequest } from './types.ts';

function facturaBase(): CPERequest {
	return {
		tipo: '01',
		serie: 'F001',
		fecha_emision: '2026-12-10',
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
