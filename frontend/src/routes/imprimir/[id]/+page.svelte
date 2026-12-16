<script lang="ts">
	import { page } from '$app/state';
	import { tick } from 'svelte';
	import { api, ApiError } from '$lib/api';
	import { TIPOS_DOC_IDENTIDAD } from '$lib/catalogos';
	import QR from '$lib/components/QR.svelte';
	import type { ImpresionDTO } from '$lib/types';

	type Formato = 'ticket80mm' | 'A4';

	const id = $derived(page.params.id ?? '');
	const formato = $derived<Formato>(page.url.searchParams.get('formato') === 'A4' ? 'A4' : 'ticket80mm');
	const auto = $derived(page.url.searchParams.get('auto') === '1');

	let data = $state<ImpresionDTO | null>(null);
	let error = $state('');

	$effect(() => {
		const cpeId = id;
		const imprimir = auto;
		let alive = true;
		data = null;
		error = '';
		api
			.impresion(cpeId)
			.then(async (d) => {
				if (!alive) return;
				data = d;
				if (imprimir) {
					await tick(); // el QR y las líneas ya están en el DOM
					window.print();
				}
			})
			.catch((e) => {
				if (alive) error = e instanceof ApiError ? e.message : 'No se pudo cargar el comprobante para imprimir.';
			});
		return () => {
			alive = false;
		};
	});

	const pageCss = $derived(
		formato === 'A4'
			? '@page { size: A4; margin: 12mm; }'
			: '@page { size: 80mm auto; margin: 0; }'
	);

	const cpe = $derived(data?.comprobante);
	const simbolo = $derived(cpe?.moneda === 'USD' ? 'US$' : 'S/');
	// Filas de la Etapa 4 que solo aparecen cuando tienen importe.
	const extras = $derived(
		[
			['Op. exportación', cpe?.totales?.exportacion],
			['Op. IVAP', cpe?.totales?.base_ivap],
			['Op. gratuitas', cpe?.totales?.gratuita],
			['Anticipos', cpe?.totales?.anticipos ? `-${cpe.totales.anticipos}` : undefined],
			['ISC', cpe?.totales?.isc],
			['IVAP', cpe?.totales?.ivap],
			['ICBPER', cpe?.totales?.icbper]
		].filter(([, v]) => v && Number(String(v).replace('-', '')) !== 0) as [string, string][]
	);

	function fecha(iso: string): string {
		const [y, m, d] = iso.split('-');
		return `${d}/${m}/${y}`;
	}

	function docCliente(tipo: string): string {
		return tipo === '6' ? 'RUC' : tipo === '1' ? 'DNI' : (TIPOS_DOC_IDENTIDAD[tipo] ?? 'Doc.');
	}

	// Muestra al menos 2 decimales sin pasar por float (el backend manda el decimal como texto).
	function dosDecimales(v: string): string {
		const [ent, dec = ''] = v.split('.');
		return `${ent}.${dec.padEnd(2, '0')}`;
	}

	function distintoDeCero(m?: string): boolean {
		return !!m && Number(m) !== 0;
	}

	function cambiarFormato(f: Formato) {
		const u = new URL(page.url);
		u.searchParams.set('formato', f);
		u.searchParams.delete('auto');
		window.location.replace(u);
	}
</script>

<svelte:head>
	<title>{data ? `${data.numero} · imprimir` : 'Imprimir comprobante'}</title>
	{@html `<style>${pageCss}</style>`}
</svelte:head>

<div class="pantalla">
	<div class="barra no-print">
		<div class="formatos" role="group" aria-label="Formato de impresión">
			<button type="button" class:activo={formato === 'ticket80mm'} onclick={() => cambiarFormato('ticket80mm')}>
				Ticket 80mm
			</button>
			<button type="button" class:activo={formato === 'A4'} onclick={() => cambiarFormato('A4')}>A4</button>
		</div>
		<button type="button" class="btn-primary text-xs" disabled={!data} onclick={() => window.print()}>Imprimir</button>
	</div>

	{#if error}
		<p class="aviso no-print" role="alert">{error}</p>
	{:else if !data || !cpe}
		<p class="aviso no-print">Preparando el comprobante…</p>
	{:else if formato === 'ticket80mm'}
		<article class="ticket" class:anulado={cpe.baja?.estado === 'ACEPTADO'} aria-label={`Ticket ${data.numero}`}>
			<header class="centro">
				<p class="fuerte">{data.emisor.razon_social}</p>
				<p>RUC {data.emisor.ruc}</p>
				<p>{data.emisor.direccion}</p>
			</header>
			<hr />
			<p class="centro fuerte">{data.tipo_nombre}</p>
			<p class="centro fuerte">{data.numero}</p>
			<hr />
			<p>Fecha: {fecha(cpe.fecha_emision)}</p>
			<p>Cliente: {docCliente(cpe.cliente.tipo_doc)} {cpe.cliente.num_doc}</p>
			<p>{cpe.cliente.nombre}</p>
			{#if cpe.cliente.direccion}
				<p>Dir.: {cpe.cliente.direccion}</p>
			{/if}
			{#if data.documento_modificado}
				<p>Modifica a: {data.documento_modificado}</p>
				<p>Motivo: {cpe.referencia?.motivo_desc}</p>
			{/if}
			<hr />
			<table>
				<thead>
					<tr><th class="izq">CANT DESCRIPCIÓN</th><th class="der">IMPORTE</th></tr>
				</thead>
				<tbody>
					{#each cpe.items ?? [] as it, i (i)}
						<tr>
							<td>{Number(it.cantidad)} {it.descripcion}</td>
							<td class="der">{cpe.totales?.lineas?.[i]?.total ?? ''}</td>
						</tr>
					{/each}
				</tbody>
			</table>
			<hr />
			<table>
				<tbody>
					{#if distintoDeCero(cpe.totales?.descuento_global)}
						<tr><td>DESCUENTO</td><td class="der">-{cpe.totales?.descuento_global}</td></tr>
					{/if}
					{#if distintoDeCero(cpe.totales?.gravada)}
						<tr><td>OP. GRAVADA</td><td class="der">{cpe.totales?.gravada}</td></tr>
					{/if}
					{#if distintoDeCero(cpe.totales?.exonerada)}
						<tr><td>OP. EXONERADA</td><td class="der">{cpe.totales?.exonerada}</td></tr>
					{/if}
					{#if distintoDeCero(cpe.totales?.inafecta)}
						<tr><td>OP. INAFECTA</td><td class="der">{cpe.totales?.inafecta}</td></tr>
					{/if}
					{#each extras as [label, v] (label)}
						<tr><td>{label.toUpperCase()}</td><td class="der">{v}</td></tr>
					{/each}
					<tr><td>IGV</td><td class="der">{cpe.totales?.igv}</td></tr>
					<tr class="fuerte"><td>TOTAL {simbolo}</td><td class="der">{cpe.totales?.total}</td></tr>
				</tbody>
			</table>
			<p>SON: {data.monto_letras}</p>
			{#each data.leyendas ?? [] as l (l)}
				<p class="chico">{l}</p>
			{/each}
			<p>Forma de pago: {cpe.forma_pago ?? 'Contado'}</p>
			{#if cpe.forma_pago === 'Credito' && cpe.cuotas && cpe.cuotas.length > 0}
				<p class="chico">Neto pendiente: {simbolo} {cpe.totales?.neto_pendiente}</p>
				<table class="chico">
					<tbody>
						{#each cpe.cuotas as q (q.numero)}
							<tr><td>Cuota {String(q.numero).padStart(3, '0')} · {fecha(q.vencimiento)}</td><td class="der">{simbolo} {q.monto}</td></tr>
						{/each}
					</tbody>
				</table>
			{/if}
			{#if cpe.detraccion}
				<p class="chico">Detracción ({cpe.detraccion.codigo} · {cpe.detraccion.porcentaje}%): S/ {cpe.totales?.detraccion} · Cta. BN {cpe.detraccion.cuenta_bn}</p>
			{/if}
			{#if cpe.retencion}
				<p class="chico">Retención ({cpe.retencion.porcentaje}%): {simbolo} {cpe.totales?.retencion} · Neto: {simbolo} {cpe.totales?.neto_pendiente}</p>
			{/if}
			{#if cpe.percepcion}
				<p class="chico">Percepción ({cpe.percepcion.porcentaje}%): {simbolo} {cpe.totales?.percepcion} · Total c/ perc.: {simbolo} {cpe.totales?.total_con_percepcion}</p>
			{/if}
			<div class="qr-centro"><QR texto={data.qr_texto} size="26mm" /></div>
			{#if data.digest_value}
				<p class="centro chico">Hash: {data.digest_value}</p>
			{/if}
			<p class="centro chico">{data.leyenda}</p>
			{#if data.correo_enmascarado}
				<p class="centro chico">El comprobante oficial se enviará a: {data.correo_enmascarado}</p>
			{/if}
		</article>
	{:else}
		<article class="a4" class:anulado={cpe.baja?.estado === 'ACEPTADO'} aria-label={`Comprobante ${data.numero}`}>
			<header class="a4-cabecera">
				<div>
					<p class="a4-emisor">{data.emisor.razon_social}</p>
					<p>{data.emisor.direccion}</p>
				</div>
				<div class="a4-recuadro">
					<p>RUC {data.emisor.ruc}</p>
					<p class="a4-tipo">{data.tipo_nombre}</p>
					<p class="a4-numero">{data.numero}</p>
				</div>
			</header>

			<dl class="a4-datos">
				<div><dt>Cliente</dt><dd>{cpe.cliente.nombre}</dd></div>
				<div><dt>{docCliente(cpe.cliente.tipo_doc)}</dt><dd>{cpe.cliente.num_doc}</dd></div>
				{#if cpe.cliente.direccion}
					<div class="a4-dir"><dt>Dirección</dt><dd>{cpe.cliente.direccion}</dd></div>
				{/if}
				<div><dt>Fecha de emisión</dt><dd>{fecha(cpe.fecha_emision)}</dd></div>
				<div><dt>Moneda</dt><dd>{cpe.moneda === 'USD' ? 'Dólares americanos' : 'Soles'}</dd></div>
				<div><dt>Forma de pago</dt><dd>{cpe.forma_pago ?? 'Contado'}</dd></div>
				{#if data.documento_modificado}
					<div><dt>Documento que modifica</dt><dd>{data.documento_modificado}</dd></div>
					<div class="a4-motivo"><dt>Motivo</dt><dd>{cpe.referencia?.motivo_desc}</dd></div>
				{/if}
			</dl>

			<table class="a4-items">
				<thead>
					<tr>
						<th class="der">Cant.</th>
						<th>Unidad</th>
						<th>Descripción</th>
						<th class="der">V. unitario</th>
						<th class="der">Importe</th>
					</tr>
				</thead>
				<tbody>
					{#each cpe.items ?? [] as it, i (i)}
						<tr>
							<td class="der num">{Number(it.cantidad)}</td>
							<td>{it.unidad}</td>
							<td>{it.descripcion}</td>
							<td class="der num">{dosDecimales(it.valor_unitario)}</td>
							<td class="der num">{cpe.totales?.lineas?.[i]?.total ?? ''}</td>
						</tr>
					{/each}
				</tbody>
			</table>

			<div class="a4-pie">
				<div class="a4-legal">
					<QR texto={data.qr_texto} size="28mm" />
					<div>
						<p class="a4-letras">Son: {data.monto_letras}</p>
						{#each data.leyendas ?? [] as l (l)}
							<p>{l}</p>
						{/each}
						{#if data.digest_value}
							<p class="num">Resumen / Hash: {data.digest_value}</p>
						{/if}
						<p>{data.leyenda}</p>
						{#if data.correo_enmascarado}
							<p>El comprobante oficial se enviará a: {data.correo_enmascarado}</p>
						{/if}
						{#if cpe.detraccion}
							<p>
								Operación sujeta a Detracción ({cpe.detraccion.codigo} · {cpe.detraccion.porcentaje}%):
								S/ {cpe.totales?.detraccion} · Cta. Banco de la Nación {cpe.detraccion.cuenta_bn}
							</p>
						{/if}
						{#if cpe.retencion}
							<p>Retención ({cpe.retencion.porcentaje}%): {simbolo} {cpe.totales?.retencion}</p>
						{/if}
						{#if cpe.percepcion}
							<p>Percepción ({cpe.percepcion.porcentaje}%): {simbolo} {cpe.totales?.percepcion}</p>
						{/if}
						{#if cpe.forma_pago === 'Credito' && cpe.cuotas && cpe.cuotas.length > 0}
							<table class="a4-cuotas">
								<thead>
									<tr><th>Cuota</th><th>Vencimiento</th><th class="der">Monto ({simbolo})</th></tr>
								</thead>
								<tbody>
									{#each cpe.cuotas as q (q.numero)}
										<tr>
											<td class="num">{String(q.numero).padStart(3, '0')}</td>
											<td class="num">{fecha(q.vencimiento)}</td>
											<td class="der num">{q.monto}</td>
										</tr>
									{/each}
								</tbody>
							</table>
						{/if}
					</div>
				</div>
				<table class="a4-totales">
					<tbody>
						{#if distintoDeCero(cpe.totales?.descuento_global)}
							<tr><th>Descuento global</th><td class="num">-{cpe.totales?.descuento_global}</td></tr>
						{/if}
						{#if distintoDeCero(cpe.totales?.gravada)}
							<tr><th>Op. gravada</th><td class="num">{cpe.totales?.gravada}</td></tr>
						{/if}
						{#if distintoDeCero(cpe.totales?.exonerada)}
							<tr><th>Op. exonerada</th><td class="num">{cpe.totales?.exonerada}</td></tr>
						{/if}
						{#if distintoDeCero(cpe.totales?.inafecta)}
							<tr><th>Op. inafecta</th><td class="num">{cpe.totales?.inafecta}</td></tr>
						{/if}
						{#each extras as [label, v] (label)}
							<tr><th>{label}</th><td class="num">{v}</td></tr>
						{/each}
						<tr><th>IGV</th><td class="num">{cpe.totales?.igv}</td></tr>
						<tr class="a4-total"><th>Total {simbolo}</th><td class="num">{cpe.totales?.total}</td></tr>
						{#if distintoDeCero(cpe.totales?.percepcion)}
							<tr><th>Total c/ percepción</th><td class="num">{cpe.totales?.total_con_percepcion}</td></tr>
						{/if}
						{#if cpe.detraccion || cpe.retencion || cpe.percepcion || cpe.forma_pago === 'Credito'}
							<tr><th>Neto pendiente</th><td class="num">{cpe.totales?.neto_pendiente}</td></tr>
						{/if}
					</tbody>
				</table>
			</div>
		</article>
	{/if}
</div>

<style>
	.pantalla {
		min-height: 100vh;
		background: var(--bg-canvas);
		padding: 1.25rem 1rem 3rem;
	}
	.barra {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		max-width: 210mm;
		margin: 0 auto 1rem;
	}
	.formatos {
		display: inline-flex;
		border: 1px solid var(--border-strong);
		border-radius: 0.375rem;
		overflow: hidden;
		background: var(--bg-surface);
	}
	.formatos button {
		padding: 0.4375rem 0.875rem;
		font-size: 0.8125rem;
		font-weight: 500;
		color: var(--ink-secondary);
		transition: background-color var(--dur-ui) var(--ease-out), color var(--dur-ui) var(--ease-out);
	}
	.formatos button + button {
		border-left: 1px solid var(--border-strong);
	}
	.formatos button.activo {
		background: var(--accent-tint);
		color: var(--accent);
		font-weight: 600;
	}
	.aviso {
		max-width: 210mm;
		margin: 2rem auto;
		text-align: center;
		font-size: 0.875rem;
		color: var(--ink-muted);
	}

	/* Ticket térmico: 72 mm imprimibles en papel de 80 mm, solo negro. */
	/* Sello de la baja aceptada: el documento sigue siendo legible debajo. */
	.anulado {
		position: relative;
	}
	.anulado::after {
		content: 'ANULADO';
		position: absolute;
		inset: 0;
		display: grid;
		place-items: center;
		transform: rotate(-30deg);
		color: rgba(185, 28, 28, 0.28);
		font-size: 22mm;
		font-weight: 800;
		letter-spacing: 0.08em;
		pointer-events: none;
	}
	.ticket.anulado::after {
		font-size: 12mm;
	}
	.ticket {
		width: 72mm;
		margin: 0 auto;
		padding: 4mm 3mm 6mm;
		background: #fff;
		color: #000;
		font-family: 'JetBrains Mono', ui-monospace, Menlo, Consolas, monospace;
		font-size: 11px;
		line-height: 1.4;
		box-shadow: 0 1px 3px rgba(11, 19, 36, 0.18);
	}
	.ticket p {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.ticket hr {
		border: 0;
		border-top: 1px dashed #000;
		margin: 2mm 0;
	}
	.ticket table {
		width: 100%;
		border-collapse: collapse;
	}
	.ticket th {
		font-weight: 400;
	}
	.ticket td,
	.ticket th {
		padding: 0.25mm 0;
		vertical-align: top;
	}
	.ticket .chico {
		font-size: 10px;
	}
	.centro {
		text-align: center;
	}
	.fuerte {
		font-weight: 700;
	}
	.izq {
		text-align: left;
	}
	.der {
		text-align: right;
		white-space: nowrap;
		padding-left: 2mm;
	}
	.qr-centro {
		display: flex;
		justify-content: center;
		margin: 3mm 0 2mm;
	}

	/* A4: disposición peruana habitual, recuadro de RUC y número arriba a la derecha. */
	.a4 {
		width: 210mm;
		min-height: 297mm;
		margin: 0 auto;
		padding: 14mm 14mm 16mm;
		background: #fff;
		color: var(--ink-primary);
		font-size: 10pt;
		line-height: 1.45;
		box-shadow: 0 1px 3px rgba(11, 19, 36, 0.18);
	}
	.a4 p {
		margin: 0;
	}
	.a4-cabecera {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 10mm;
	}
	.a4-emisor {
		font-size: 14pt;
		font-weight: 700;
		letter-spacing: -0.01em;
	}
	.a4-recuadro {
		flex: none;
		width: 72mm;
		border: 1.5px solid var(--ink-primary);
		border-radius: 2mm;
		padding: 4mm;
		text-align: center;
	}
	.a4-tipo {
		margin: 1.5mm 0 !important;
		font-weight: 700;
		letter-spacing: 0.01em;
	}
	.a4-numero {
		font-family: 'JetBrains Mono', ui-monospace, Menlo, monospace;
		font-size: 13pt;
		font-weight: 600;
	}
	.a4-datos {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 3mm 8mm;
		margin: 9mm 0 7mm;
		padding: 4mm 0;
		border-top: 1px solid var(--border-strong);
		border-bottom: 1px solid var(--border-strong);
	}
	.a4-datos div:first-child {
		grid-column: span 2;
	}
	.a4-datos .a4-motivo,
	.a4-datos .a4-dir {
		grid-column: span 2;
	}
	.a4-cuotas {
		width: 100%;
		margin-top: 2.5mm;
		border-collapse: collapse;
		font-size: 8pt;
	}
	.a4-cuotas th,
	.a4-cuotas td {
		padding: 1mm 1.5mm;
		border-bottom: 1px solid var(--border-subtle);
		text-align: left;
	}
	.a4-cuotas .der {
		text-align: right;
	}
	.a4-datos dt {
		font-size: 8.5pt;
		color: var(--ink-muted);
	}
	.a4-datos dd {
		margin: 0;
		font-weight: 600;
	}
	.a4-items {
		width: 100%;
		border-collapse: collapse;
	}
	.a4-items th {
		text-align: left;
		font-size: 8.5pt;
		font-weight: 600;
		color: var(--ink-secondary);
		padding: 2mm 2mm;
		background: var(--bg-subtle);
	}
	.a4-items td {
		padding: 2mm;
		border-bottom: 1px solid var(--border-subtle);
		vertical-align: top;
	}
	.a4-items .der,
	.a4-totales td {
		text-align: right;
	}
	.num {
		font-family: 'JetBrains Mono', ui-monospace, Menlo, monospace;
		font-variant-numeric: tabular-nums;
	}
	.a4-pie {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 10mm;
		margin-top: 8mm;
	}
	.a4-legal {
		display: flex;
		gap: 5mm;
		align-items: flex-start;
		max-width: 105mm;
		font-size: 8.5pt;
		color: var(--ink-secondary);
	}
	.a4-legal p + p {
		margin-top: 1.5mm;
	}
	.a4-letras {
		font-weight: 600;
		color: var(--ink-primary);
	}
	.a4-totales {
		width: 70mm;
		border-collapse: collapse;
	}
	.a4-totales th {
		text-align: left;
		font-weight: 500;
		color: var(--ink-secondary);
		padding: 1mm 0;
	}
	.a4-total th,
	.a4-total td {
		padding-top: 2mm;
		border-top: 1.5px solid var(--ink-primary);
		font-weight: 700;
		color: var(--ink-primary);
		font-size: 11.5pt;
	}

	@media print {
		.no-print {
			display: none !important;
		}
		.pantalla {
			padding: 0;
			background: #fff;
			min-height: 0;
		}
		.ticket,
		.a4 {
			box-shadow: none;
			margin: 0;
		}
		.a4 {
			width: auto;
			min-height: 0;
			padding: 0;
		}
		.a4-items th {
			-webkit-print-color-adjust: exact;
			print-color-adjust: exact;
		}
	}
</style>
