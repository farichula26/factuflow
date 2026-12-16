import Decimal from 'decimal.js';
import { esGratuita, FACTOR_ISC_PRECIO_PUBLICO, gratuitaGravada, plazoMaximoDias, TASA_ICBPER, TASA_IVAP, validarRUC } from './catalogos';
import { fechaLima } from './fechas';
import type { CPERequest, CuotaDTO, ItemDTO, LineaDTO, TotalesDTO } from './types';

const D = Decimal.clone({ rounding: Decimal.ROUND_HALF_UP, precision: 28 });
const UMBRAL_PEN = new D(700);
const DNI_RE = /^\d{8}$/;

function diasEntreFechasISO(a: string, b: string): number | null {
	const ma = /^(\d{4})-(\d{2})-(\d{2})$/.exec(a);
	const mb = /^(\d{4})-(\d{2})-(\d{2})$/.exec(b);
	if (!ma || !mb) return null;
	const ta = Date.UTC(Number(ma[1]), Number(ma[2]) - 1, Number(ma[3]));
	const tb = Date.UTC(Number(mb[1]), Number(mb[2]) - 1, Number(mb[3]));
	return Math.round((ta - tb) / 86_400_000);
}

export interface CalculoValidacion {
	totales: TotalesDTO;
	errores: string[];
	cuotasSuma: string;
}

function dec(v: string | number | undefined | null, fallback = '0'): Decimal {
	const raw = String(v ?? '').trim();
	if (!raw) return new D(fallback);
	try {
		return new D(raw);
	} catch {
		return new D(NaN);
	}
}

export function calcularTotales(req: CPERequest, tasaIGVStr = '0.18', hoyStr = fechaLima()): CalculoValidacion {
	const errores: string[] = [];
	const tasaIGV = dec(tasaIGVStr, '0.18');
	const esNota = req.tipo === '07' || req.tipo === '08';
	const motivo = req.referencia?.motivo_codigo ?? '';
	const nc13 = req.tipo === '07' && motivo === '13';
	const exportacion = req.items.length > 0 && req.items.every((i) => i.afectacion === '40');
	const anticipos = req.anticipos ?? [];

	if (!req.serie || req.serie.length !== 4) {
		errores.push('La serie debe tener 4 caracteres.');
	} else {
		let letraEsperada = 'F';
		if (req.tipo === '03') letraEsperada = 'B';
		else if (esNota && req.referencia?.tipo === '03') letraEsperada = 'B';
		if (!req.serie.startsWith(letraEsperada)) {
			errores.push(`La serie ${req.serie} debe empezar con ${letraEsperada}.`);
		}
	}

	if (req.tipo === '01' && req.cliente.tipo_doc !== '6' && !exportacion) {
		errores.push('La factura requiere cliente con RUC (tipo doc. 6).');
	}
	if (req.cliente.tipo_doc === '6' && !validarRUC(req.cliente.num_doc.trim())) {
		errores.push('El RUC del cliente debe tener 11 dígitos y dígito verificador válido.');
	}
	if (req.cliente.tipo_doc === '1' && !DNI_RE.test(req.cliente.num_doc.trim())) {
		errores.push('El DNI del cliente debe tener 8 dígitos.');
	}
	if (req.fecha_emision) {
		if (req.fecha_emision > hoyStr) {
			errores.push('La fecha de emisión no puede ser futura.');
		} else {
			const dias = diasEntreFechasISO(hoyStr, req.fecha_emision);
			const maxDias = plazoMaximoDias(req.tipo);
			if (dias !== null && dias > maxDias) {
				errores.push(`La fecha de emisión excede el plazo máximo de ${maxDias} días permitido por SUNAT.`);
			}
		}
	}
	if (req.cliente.tipo_doc !== '0' && !req.cliente.num_doc.trim()) {
		errores.push('Ingrese el número de documento del cliente.');
	}
	if (!req.cliente.nombre.trim()) {
		errores.push('Ingrese el nombre o razón social del cliente.');
	}

	if (esNota) {
		if (!req.referencia || !req.referencia.serie || req.referencia.correlativo <= 0) {
			errores.push('La nota requiere indicar serie y correlativo del comprobante modificado.');
		} else if (req.referencia.tipo === '01' && req.cliente.tipo_doc !== '6' && !exportacion) {
			errores.push('La nota sobre factura requiere cliente con RUC.');
		}
		if (!req.referencia?.motivo_codigo) {
			errores.push('Seleccione el motivo de la nota.');
		}
		if (!req.referencia?.motivo_desc?.trim()) {
			errores.push('Ingrese el sustento o descripción del motivo.');
		}
	}

	if (req.detraccion && req.percepcion) {
		errores.push('Detracción y percepción no pueden coexistir.');
	}
	if (req.retencion && (req.detraccion || req.percepcion)) {
		errores.push('Retención no puede coexistir con detracción ni percepción.');
	}
	if (req.detraccion && req.tipo === '03') {
		errores.push('La boleta no admite detracción.');
	}
	if (esNota && (req.detraccion || req.retencion || req.percepcion)) {
		errores.push('Las notas no admiten detracción, retención ni percepción.');
	}
	if (req.percepcion && req.moneda !== 'PEN') {
		errores.push('La percepción solo se soporta en PEN.');
	}
	if (req.percepcion && req.forma_pago !== 'Contado') {
		errores.push('La percepción solo se admite al contado (regla SUNAT 3330).');
	}
	if ((motivo === '11') && esNota && !exportacion) {
		errores.push('El motivo 11 exige que todos los ítems sean de exportación (40).');
	}
	if (req.tipo === '07' && motivo === '12' && !req.items.every((i) => i.afectacion === '17')) {
		errores.push('El motivo 12 exige que todos los ítems sean IVAP (17).');
	}
	if (nc13) {
		if (req.referencia?.tipo !== '01') errores.push('La nota de crédito 13 solo procede sobre una factura.');
		if (req.forma_pago !== 'Credito') errores.push('La nota de crédito 13 informa el nuevo cronograma: pago a crédito.');
	}
	if (req.items.some((i) => i.afectacion === '40') && !exportacion) {
		errores.push('En una exportación todos los ítems van con afectación 40.');
	}
	if (exportacion && req.tipo === '03') errores.push('La boleta no admite exportación.');
	if (exportacion && (req.detraccion || req.retencion || req.percepcion)) {
		errores.push('La exportación no admite detracción, retención ni percepción.');
	}
	if (req.items.some((i) => i.afectacion === '17') && !req.items.every((i) => i.afectacion === '17')) {
		errores.push('Con IVAP todos los ítems van con afectación 17.');
	}
	if (anticipos.length > 0) {
		if (req.tipo !== '01' && req.tipo !== '03') errores.push('Los anticipos solo se deducen en facturas o boletas.');
		anticipos.forEach((a, idx) => {
			const v = dec(a.valor, '0');
			if (a.tipo !== (req.tipo === '03' ? '03' : '02')) errores.push(`Anticipo ${idx + 1}: tipo de documento incorrecto.`);
			if (!a.serie.trim() || a.correlativo <= 0) errores.push(`Anticipo ${idx + 1}: indique serie y correlativo.`);
			if (!v.isFinite() || v.lte(0)) errores.push(`Anticipo ${idx + 1}: el valor debe ser mayor a 0.`);
		});
	}

	const tc = req.moneda === 'USD' ? dec(req.tipo_cambio, '0') : new D(1);
	if (req.moneda === 'USD' && (!tc.isFinite() || tc.lte(0))) {
		errores.push('USD requiere un tipo de cambio mayor a 0.');
	}

	if (req.items.length === 0) {
		errores.push('Agregue al menos un ítem.');
	}

	let gravada = new D(0);
	let exonerada = new D(0);
	let inafecta = new D(0);
	let igvLineas = new D(0);
	let exportacionBase = new D(0);
	let baseIVAP = new D(0);
	let ivap = new D(0);
	let gratuita = new D(0);
	let igvGratuita = new D(0);
	let isc = new D(0);
	let icbper = new D(0);
	const lineas: LineaDTO[] = [];

	req.items.forEach((it: ItemDTO, idx: number) => {
		const n = idx + 1;
		const cant = dec(it.cantidad, '0');
		const vu = dec(it.valor_unitario, '0');
		const desc = dec(it.descuento, '0');

		if (!it.descripcion.trim()) errores.push(`Ítem ${n}: ingrese una descripción.`);
		if (it.codigo_sunat && !/^\d{8}$/.test(it.codigo_sunat)) errores.push(`Ítem ${n}: el código SUNAT tiene 8 dígitos.`);
		if (it.afectacion === '40' && !it.codigo_sunat) errores.push(`Ítem ${n}: la exportación requiere código SUNAT.`);
		if (esGratuita(it.afectacion) && desc.gt(0)) errores.push(`Ítem ${n}: las gratuitas no admiten descuento.`);
		if (it.icbper) {
			if (it.afectacion !== '10' && it.afectacion !== '20' && it.afectacion !== '30') {
				errores.push(`Ítem ${n}: ICBPER solo en ítems onerosos nacionales.`);
			}
			if (it.unidad !== 'NIU' || !cant.isInteger()) errores.push(`Ítem ${n}: ICBPER requiere unidad NIU y cantidad entera.`);
			if (req.moneda !== 'PEN') errores.push(`Ítem ${n}: ICBPER solo se soporta en PEN.`);
		}
		if (it.isc && it.afectacion !== '10') errores.push(`Ítem ${n}: el ISC solo aplica a ítems gravados (10).`);
		if (!cant.isFinite() || cant.lte(0)) errores.push(`Ítem ${n}: cantidad debe ser mayor a 0.`);
		if (!vu.isFinite() || vu.lt(0)) errores.push(`Ítem ${n}: valor unitario inválido.`);
		if (!desc.isFinite() || desc.lt(0)) errores.push(`Ítem ${n}: descuento inválido.`);

		const safeCant = cant.isFinite() && cant.gt(0) ? cant : new D(1);
		const safeVu = vu.isFinite() && vu.gte(0) ? vu : new D(0);
		const safeDesc = desc.isFinite() && desc.gte(0) ? desc : new D(0);

		const bruto = safeCant.mul(safeVu);
		if (safeDesc.gt(bruto)) {
			errores.push(`Ítem ${n}: el descuento excede el valor del ítem.`);
		}
		const valorVenta = bruto.sub(safeDesc).toDecimalPlaces(2);
		if (nc13) {
			if (!safeVu.isZero()) errores.push(`Ítem ${n}: la nota de crédito 13 va con valor unitario 0.`);
		} else if (valorVenta.lte(0)) {
			errores.push(`Ítem ${n}: el valor de venta debe ser mayor a 0.`);
		}
		// ISC (Catálogo 08): 01 al valor, 02 monto fijo por unidad, 03 sobre el precio al público × 0.847.
		let iscLinea = new D(0);
		if (it.isc) {
			const tasa = dec(it.isc.tasa, '0').div(100);
			if (it.isc.sistema === '02') iscLinea = safeCant.mul(dec(it.isc.monto_fijo, '0')).toDecimalPlaces(2);
			else if (it.isc.sistema === '03') {
				const base = safeCant.mul(dec(it.isc.precio_publico, '0')).mul(FACTOR_ISC_PRECIO_PUBLICO).toDecimalPlaces(2);
				iscLinea = base.mul(tasa).toDecimalPlaces(2);
			} else iscLinea = valorVenta.mul(tasa).toDecimalPlaces(2);
			if (!iscLinea.isFinite()) iscLinea = new D(0);
			isc = isc.add(iscLinea);
		}
		let igvLinea = new D(0);
		const af = it.afectacion;
		if (af === '10') {
			igvLinea = valorVenta.add(iscLinea).mul(tasaIGV).toDecimalPlaces(2);
			gravada = gravada.add(valorVenta);
			igvLineas = igvLineas.add(igvLinea);
		} else if (af === '17') {
			igvLinea = valorVenta.mul(TASA_IVAP).toDecimalPlaces(2);
			baseIVAP = baseIVAP.add(valorVenta);
			ivap = ivap.add(igvLinea);
		} else if (af === '20') {
			exonerada = exonerada.add(valorVenta);
		} else if (af === '30') {
			inafecta = inafecta.add(valorVenta);
		} else if (af === '40') {
			exportacionBase = exportacionBase.add(valorVenta);
		} else if (esGratuita(af)) {
			if (gratuitaGravada(af)) igvLinea = valorVenta.mul(tasaIGV).toDecimalPlaces(2);
			gratuita = gratuita.add(valorVenta);
			igvGratuita = igvGratuita.add(igvLinea);
		}
		const icbperLinea = it.icbper ? safeCant.mul(TASA_ICBPER).toDecimalPlaces(2) : new D(0);
		icbper = icbper.add(icbperLinea);
		let totalLinea = new D(0);
		let precioUnit = safeVu; // gratuitas: valor referencial, no se cobra
		if (!esGratuita(af)) {
			const conTributos = valorVenta.add(iscLinea).add(igvLinea);
			totalLinea = conTributos.add(icbperLinea);
			precioUnit = conTributos.div(safeCant).toDecimalPlaces(10);
		}
		const precioUnitStr = precioUnit.eq(precioUnit.toDecimalPlaces(2))
			? precioUnit.toFixed(2)
			: precioUnit.toString();
		lineas.push({
			valor_venta: valorVenta.toFixed(2),
			igv: igvLinea.toFixed(2),
			isc: iscLinea.toFixed(2),
			icbper: icbperLinea.toFixed(2),
			precio_unitario: precioUnitStr,
			total: totalLinea.toFixed(2)
		});
	});

	let dg = dec(req.descuento_global, '0');
	if (!dg.isFinite() || dg.lt(0)) {
		errores.push('El descuento global no puede ser negativo.');
		dg = new D(0);
	} else if (dg.gt(0)) {
		const baseDesc = gravada.add(baseIVAP);
		if (baseDesc.lte(0)) {
			errores.push('El descuento global requiere operaciones gravadas.');
		} else if (dg.gt(baseDesc)) {
			errores.push(`El descuento global (${dg.toFixed(2)}) excede la base gravada (${baseDesc.toFixed(2)}).`);
		}
	}

	// Anticipos: se restan de su base; los gravados llevan su IGV dentro del total anticipado.
	const ant: Record<string, Decimal> = { '10': new D(0), '20': new D(0), '30': new D(0) };
	let anticiposTotal = new D(0);
	for (const a of anticipos) {
		const v = dec(a.valor, '0');
		if (!v.isFinite() || !(a.afectacion in ant)) continue;
		ant[a.afectacion] = ant[a.afectacion].add(v);
		anticiposTotal = anticiposTotal.add(v);
		if (a.afectacion === '10') anticiposTotal = anticiposTotal.add(v.mul(tasaIGV).toDecimalPlaces(2));
	}
	const dgGravada = baseIVAP.gt(0) ? new D(0) : dg;
	const bases: [string, string, Decimal][] = [
		['10', 'gravada', gravada.sub(dgGravada)],
		['20', 'exonerada', exonerada],
		['30', 'inafecta', inafecta]
	];
	for (const [af, nombre, base] of bases) {
		if (ant[af].gt(base)) {
			errores.push(`Los anticipos de base ${nombre} (${ant[af].toFixed(2)}) exceden esa base (${base.toFixed(2)}).`);
		}
	}
	let igv = igvLineas;
	if (dg.gt(0) || ant['10'].gt(0)) {
		if (baseIVAP.gt(0)) ivap = Decimal.max(baseIVAP.sub(dg), 0).mul(TASA_IVAP).toDecimalPlaces(2);
		else igv = Decimal.max(gravada.add(isc).sub(dg).sub(ant['10']), 0).mul(tasaIGV).toDecimalPlaces(2);
	}
	const total = gravada.add(baseIVAP).sub(dg).sub(ant['10'])
		.add(exonerada).sub(ant['20']).add(inafecta).sub(ant['30']).add(exportacionBase)
		.add(isc).add(igv).add(ivap).add(icbper);
	const todoGratuito = req.items.length > 0 && req.items.every((i) => esGratuita(i.afectacion));
	if (total.lte(0) && req.items.length > 0 && !nc13 && !todoGratuito) {
		errores.push('El total del comprobante debe ser mayor a 0.');
	}

	const safeTc = tc.isFinite() && tc.gt(0) ? tc : new D(1);
	const totalPEN = total.mul(safeTc).toDecimalPlaces(2);

	if (req.tipo === '03' && req.cliente.tipo_doc === '0' && totalPEN.gte(UMBRAL_PEN)) {
		errores.push('La boleta de S/ 700 o más requiere cliente identificado (DNI, RUC, CE o pasaporte).');
	}

	let detraccion = new D(0);
	let retencion = new D(0);
	let percepcion = new D(0);
	let totalConPercepcion = total;
	let netoPendiente = total;
	if (nc13) netoPendiente = (req.cuotas ?? []).reduce((s, q) => s.add(dec(q.monto, '0')), new D(0));

	if (req.detraccion) {
		if (!totalPEN.gt(UMBRAL_PEN)) {
			errores.push('La detracción solo procede en operaciones mayores a S/ 700.00.');
		}
		const pct = dec(req.detraccion.porcentaje, '0');
		if (!pct.isFinite() || pct.lte(0)) errores.push('El porcentaje de detracción debe ser mayor a 0.');
		if (!req.detraccion.cuenta_bn.trim()) {
			errores.push('Ingrese la cuenta del Banco de la Nación para la detracción.');
		}
		if (pct.isFinite() && pct.gt(0)) {
			detraccion = totalPEN.mul(pct.div(100)).toDecimalPlaces(0);
			const detMoneda = req.moneda === 'USD' ? detraccion.div(safeTc).toDecimalPlaces(2) : detraccion;
			netoPendiente = netoPendiente.sub(detMoneda);
		}
	}

	if (req.retencion) {
		if (!totalPEN.gt(UMBRAL_PEN)) {
			errores.push('La retención solo procede en operaciones mayores a S/ 700.00.');
		}
		const pct = dec(req.retencion.porcentaje, '0');
		if (!pct.isFinite() || pct.lte(0)) errores.push('El porcentaje de retención debe ser mayor a 0.');
		else {
			retencion = total.mul(pct.div(100)).toDecimalPlaces(2);
			netoPendiente = netoPendiente.sub(retencion);
		}
	}

	if (req.percepcion) {
		const pct = dec(req.percepcion.porcentaje, '0');
		if (!pct.isFinite() || pct.lte(0)) errores.push('El porcentaje de percepción debe ser mayor a 0.');
		else {
			percepcion = total.mul(pct.div(100)).toDecimalPlaces(2);
			totalConPercepcion = total.add(percepcion);
			netoPendiente = netoPendiente.add(percepcion);
		}
	}

	let cuotasSuma = new D(0);
	if (req.forma_pago === 'Credito') {
		if (req.tipo === '03') {
			errores.push('Las boletas de venta solo admiten pago al contado.');
		}
		const cuotas = req.cuotas ?? [];
		if (cuotas.length === 0) {
			errores.push('El pago a crédito requiere al menos una cuota.');
		}
		const emision = req.fecha_emision || fechaLima();
		cuotas.forEach((q: CuotaDTO, idx: number) => {
			const m = dec(q.monto, '0');
			if (!m.isFinite() || m.lte(0)) {
				errores.push(`Cuota ${idx + 1}: el monto debe ser mayor a 0.`);
			} else {
				cuotasSuma = cuotasSuma.add(m);
			}
			if (!q.vencimiento || q.vencimiento <= emision) {
				errores.push(`Cuota ${idx + 1}: el vencimiento debe ser posterior a la fecha de emisión.`);
			}
		});
		if (cuotas.length > 0 && !cuotasSuma.eq(netoPendiente)) {
			errores.push(
				`Las cuotas suman ${cuotasSuma.toFixed(2)} y el neto pendiente es ${netoPendiente.toFixed(2)}.`
			);
		}
	}

	return {
		totales: {
			gravada: gravada.toFixed(2),
			exonerada: exonerada.toFixed(2),
			inafecta: inafecta.toFixed(2),
			descuento_global: dg.toFixed(2),
			igv: igv.toFixed(2),
			total: total.toFixed(2),
			detraccion: detraccion.toFixed(2),
			retencion: retencion.toFixed(2),
			percepcion: percepcion.toFixed(2),
			total_con_percepcion: totalConPercepcion.toFixed(2),
			neto_pendiente: netoPendiente.toFixed(2),
			gratuita: gratuita.toFixed(2),
			igv_gratuita: igvGratuita.toFixed(2),
			exportacion: exportacionBase.toFixed(2),
			base_ivap: baseIVAP.toFixed(2),
			ivap: ivap.toFixed(2),
			isc: isc.toFixed(2),
			icbper: icbper.toFixed(2),
			anticipos: anticiposTotal.toFixed(2),
			lineas
		},
		errores,
		cuotasSuma: cuotasSuma.toFixed(2)
	};
}

export function distribuirCuotas(netoPendienteStr: string, cantidad: number, baseFecha: string): CuotaDTO[] {
	if (cantidad <= 0) return [];
	const total = dec(netoPendienteStr, '0');
	const n = new D(cantidad);
	const base = total.div(n).toDecimalPlaces(2);
	const baseDate = baseFecha ? new Date(baseFecha + 'T00:00:00') : new Date();
	const out: CuotaDTO[] = [];
	let acumulado = new D(0);

	for (let i = 0; i < cantidad; i++) {
		let monto = base;
		if (i === cantidad - 1) {
			monto = total.sub(acumulado).toDecimalPlaces(2);
		} else {
			acumulado = acumulado.add(base);
		}
		const v = new Date(baseDate);
		v.setDate(v.getDate() + 30 * (i + 1));
		out.push({
			numero: i + 1,
			monto: monto.toFixed(2),
			vencimiento: v.toISOString().slice(0, 10)
		});
	}
	return out;
}
