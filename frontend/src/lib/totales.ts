import Decimal from 'decimal.js';
import { plazoMaximoDias, validarRUC } from './catalogos';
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

	if (req.tipo === '01' && req.cliente.tipo_doc !== '6') {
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
		} else if (req.referencia.tipo === '01' && req.cliente.tipo_doc !== '6') {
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
	if (req.retencion && req.moneda !== 'PEN') {
		errores.push('La retención solo se soporta en PEN.');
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
	const lineas: LineaDTO[] = [];

	req.items.forEach((it: ItemDTO, idx: number) => {
		const n = idx + 1;
		const cant = dec(it.cantidad, '0');
		const vu = dec(it.valor_unitario, '0');
		const desc = dec(it.descuento, '0');

		if (!it.descripcion.trim()) errores.push(`Ítem ${n}: ingrese una descripción.`);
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
		if (valorVenta.lte(0)) {
			errores.push(`Ítem ${n}: el valor de venta debe ser mayor a 0.`);
		}
		let igvLinea = new D(0);
		if (it.afectacion === '10') {
			igvLinea = valorVenta.mul(tasaIGV).toDecimalPlaces(2);
			gravada = gravada.add(valorVenta);
			igvLineas = igvLineas.add(igvLinea);
		} else if (it.afectacion === '20') {
			exonerada = exonerada.add(valorVenta);
		} else {
			inafecta = inafecta.add(valorVenta);
		}
		const totalLinea = valorVenta.add(igvLinea);
		const precioUnit = totalLinea.div(safeCant).toDecimalPlaces(10);
		const precioUnitStr = precioUnit.eq(precioUnit.toDecimalPlaces(2))
			? precioUnit.toFixed(2)
			: precioUnit.toString();
		lineas.push({
			valor_venta: valorVenta.toFixed(2),
			igv: igvLinea.toFixed(2),
			precio_unitario: precioUnitStr,
			total: totalLinea.toFixed(2)
		});
	});

	let dg = dec(req.descuento_global, '0');
	if (!dg.isFinite() || dg.lt(0)) {
		errores.push('El descuento global no puede ser negativo.');
		dg = new D(0);
	} else if (dg.gt(0)) {
		if (gravada.lte(0)) {
			errores.push('El descuento global requiere operaciones gravadas.');
		} else if (dg.gt(gravada)) {
			errores.push(`El descuento global (${dg.toFixed(2)}) excede la base gravada (${gravada.toFixed(2)}).`);
		}
	}

	const igv = dg.gt(0) ? Decimal.max(gravada.sub(dg), 0).mul(tasaIGV).toDecimalPlaces(2) : igvLineas;
	const total = gravada.sub(dg).add(exonerada).add(inafecta).add(igv);
	if (total.lte(0) && req.items.length > 0) {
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
