package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

// Formas jsonb de detracción/retención/percepción: incluyen el monto calculado en Totales.
type detJSON struct {
	Codigo, CuentaBN, MedioPago string
	Porcentaje, Monto           decimal.Decimal
}
type retJSON struct{ Porcentaje, Monto decimal.Decimal }
type perJSON struct {
	Codigo            string
	Porcentaje, Monto decimal.Decimal
}

func jsonOpt(v any, ok bool) ([]byte, error) {
	if !ok {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("serializar jsonb: %w", err)
	}
	return b, nil
}

func jsonbs(c domain.Comprobante, t domain.Totales) (det, ret, per []byte, err error) {
	if c.Detraccion != nil {
		d := c.Detraccion
		if det, err = jsonOpt(detJSON{d.Codigo, d.CuentaBN, d.MedioPago, d.Porcentaje, t.Detraccion}, true); err != nil {
			return
		}
	}
	if c.Retencion != nil {
		if ret, err = jsonOpt(retJSON{c.Retencion.Porcentaje, t.Retencion}, true); err != nil {
			return
		}
	}
	if c.Percepcion != nil {
		p := c.Percepcion
		per, err = jsonOpt(perJSON{p.Codigo, p.Porcentaje, t.Percepcion}, true)
	}
	return
}

// guardarDetalle reemplaza ítems y cuotas del comprobante.
// guardarDetalle reemplaza ítems y cuotas en un solo viaje a la BD (pgx.Batch), por largo que sea el comprobante.
func guardarDetalle(ctx context.Context, tx pgx.Tx, id string, c domain.Comprobante, t domain.Totales) error {
	var anticipos []byte
	if len(c.Anticipos) > 0 {
		var err error
		if anticipos, err = json.Marshal(c.Anticipos); err != nil {
			return fmt.Errorf("serializar anticipos: %w", err)
		}
	}
	b := &pgx.Batch{}
	// Totales de la Etapa 4: aquí y no en el INSERT/UPDATE de cabecera para que crear y editar compartan un solo lugar.
	b.Queue(`UPDATE comprobantes SET gratuita=$2, igv_gratuita=$3, exportacion=$4, ivap_base=$5, ivap=$6, icbper=$7, isc=$8,
		base_isc=$9, anticipos=$10, anticipos_total=$11 WHERE id=$1`,
		id, t.Gratuita, t.IGVGratuita, t.Exportacion, t.BaseIVAP, t.IVAP, t.ICBPER, t.ISC, t.BaseISC, anticipos, t.Anticipos)
	b.Queue(`DELETE FROM comprobante_items WHERE comprobante_id=$1`, id)
	b.Queue(`DELETE FROM comprobante_cuotas WHERE comprobante_id=$1`, id)
	for i, l := range t.Lineas {
		var isc []byte
		if l.ISC != nil {
			var err error
			if isc, err = json.Marshal(l.ISC); err != nil {
				return fmt.Errorf("serializar ISC del ítem %d: %w", i+1, err)
			}
		}
		b.Queue(`INSERT INTO comprobante_items
			(comprobante_id, orden, descripcion, unidad, cantidad, valor_unitario, descuento, afectacion_igv, igv, valor_venta, precio_unitario,
			 icbper, monto_icbper, codigo_sunat, isc, base_isc, monto_isc)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NULLIF($14,''),$15,$16,$17)`,
			id, i+1, l.Descripcion, l.Unidad, l.Cantidad, l.ValorUnitario, l.Descuento, string(l.Afectacion), l.IGV, l.ValorVenta, l.PrecioUnitario,
			l.Item.ICBPER, l.MontoICBPER, l.CodigoSUNAT, isc, l.BaseISC, l.MontoISC)
	}
	for _, q := range c.Cuotas {
		b.Queue(`INSERT INTO comprobante_cuotas (comprobante_id, numero, monto, fecha_vencimiento) VALUES ($1,$2,$3,$4)`,
			id, q.Numero, q.Monto, q.Vencimiento)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return fmt.Errorf("guardar ítems y cuotas: %w", err)
	}
	return nil
}

func (r *Repo) CrearComprobante(ctx context.Context, c domain.Comprobante, t domain.Totales, ruc string,
	documentBody func(domain.Comprobante) ([]byte, error), outboxTopic string, outboxPayload func(id string, fileName string) []byte) (domain.Comprobante, error) {
	det, ret, per, err := jsonbs(c, t)
	if err != nil {
		return c, err
	}
	var existente string
	// Un reintento del POS ya registrado responde sin esperar el lock de la serie; la verificación bajo lock
	// (y el 23505 de comprobantes_idem_idx) cubre las carreras.
	if c.IdempotencyKey != "" {
		err := r.Pool.QueryRow(ctx, `SELECT id::text FROM comprobantes WHERE origen=$1 AND idempotency_key=$2`,
			cmp.Or(c.Origen, "ui"), c.IdempotencyKey).Scan(&existente)
		if err == nil {
			return domain.Comprobante{ID: existente}, ErrIdempotente
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return c, fmt.Errorf("buscar idempotency key: %w", err)
		}
	}
	err = r.inTx(ctx, func(tx pgx.Tx) error {
		var ultimo int
		var bloqueada, activa bool
		if err := tx.QueryRow(ctx, `SELECT ultimo_correlativo, bloqueada, activa FROM series WHERE tipo=$1 AND serie=$2 FOR UPDATE`,
			string(c.Tipo), c.Serie).Scan(&ultimo, &bloqueada, &activa); err != nil {
			return fmt.Errorf("reservar serie %s: %w", c.Serie, notFound(err))
		}
		if bloqueada || !activa { // una serie inactiva no se verifica al arrancar: emitir en ella podría chocar
			return fmt.Errorf("serie %s: %w", c.Serie, domain.ErrSerieBloqueada)
		}
		if c.Origen == "" {
			c.Origen = "ui"
		}
		// Bajo el lock de la serie: dos reintentos del mismo POS sobre la misma serie quedan serializados.
		if c.IdempotencyKey != "" {
			var id string
			err := tx.QueryRow(ctx, `SELECT id::text FROM comprobantes WHERE origen=$1 AND idempotency_key=$2`, c.Origen, c.IdempotencyKey).Scan(&id)
			if err == nil {
				existente = id
				return ErrIdempotente
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("buscar idempotency key: %w", err)
			}
		}
		c.Correlativo = ultimo + 1
		body, err := documentBody(c)
		if err != nil {
			return fmt.Errorf("construir documentBody: %w", err)
		}
		fileName := domain.FileName(ruc, c.Tipo, c.Serie, c.Correlativo)
		var refTipo, refSerie, motCod, motDesc *string
		var refCorr *int
		if r := c.Referencia; r != nil {
			rt := string(r.Tipo)
			refTipo, refSerie, refCorr, motCod, motDesc = &rt, &r.Serie, &r.Correlativo, &r.MotivoCodigo, &r.MotivoDesc
		}
		var tc *decimal.Decimal
		if c.TipoCambio.IsPositive() {
			tc = &c.TipoCambio
		}
		if err := tx.QueryRow(ctx, `INSERT INTO comprobantes
			(tipo, serie, correlativo, file_name, fecha_emision, moneda, cliente_tipo_doc, cliente_num_doc, cliente_nombre, cliente_email, cliente_direccion,
			 gravada, exonerada, inafecta, igv, total, estado, document_body, ref_tipo, ref_serie, ref_correlativo, motivo_codigo, motivo_desc,
			 tipo_operacion, tipo_cambio, forma_pago, descuento_global, detraccion, retencion, percepcion, neto_pendiente, total_con_percepcion,
			 origen, idempotency_key)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),NULLIF($11,''),$12,$13,$14,$15,$16,'ENCOLADO',$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
			 $32,NULLIF($33,''))
			RETURNING id::text`,
			string(c.Tipo), c.Serie, c.Correlativo, fileName, c.FechaEmision, c.Moneda, c.Cliente.TipoDoc, c.Cliente.NumDoc, c.Cliente.Nombre, c.Cliente.Email, c.Cliente.Direccion,
			t.Gravada, t.Exonerada, t.Inafecta, t.IGV, t.Total, body, refTipo, refSerie, refCorr, motCod, motDesc,
			c.TipoOperacion(), tc, c.FormaPago, t.DescuentoGlobal, det, ret, per, t.NetoPendiente, t.TotalConPercepcion,
			c.Origen, c.IdempotencyKey).Scan(&c.ID); err != nil {
			return fmt.Errorf("insertar comprobante: %w", err)
		}
		if err := guardarDetalle(ctx, tx, c.ID, c, t); err != nil {
			return err
		}
		if err := insertOutbox(ctx, tx, outboxTopic, fileName, outboxPayload(c.ID, fileName)); err != nil {
			return err
		}
		if err := insertIntento(ctx, tx, c.ID, Intento{Op: "crear"}, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE series SET ultimo_correlativo=$1 WHERE tipo=$2 AND serie=$3`, c.Correlativo, string(c.Tipo), c.Serie); err != nil {
			return fmt.Errorf("actualizar correlativo: %w", err)
		}
		c.Estado = domain.EstadoEncolado
		c.Version = 1
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "comprobantes_idem_idx" {
		// Carrera entre series distintas con la misma clave: la otra transacción ganó.
		if err := r.Pool.QueryRow(ctx, `SELECT id::text FROM comprobantes WHERE origen=$1 AND idempotency_key=$2`,
			cmp.Or(c.Origen, "ui"), c.IdempotencyKey).Scan(&existente); err != nil {
			return domain.Comprobante{}, fmt.Errorf("leer comprobante idempotente: %w", err)
		}
		err = ErrIdempotente
	}
	if errors.Is(err, ErrIdempotente) {
		return domain.Comprobante{ID: existente}, ErrIdempotente
	}
	if err != nil {
		return domain.Comprobante{}, err
	}
	return c, nil
}

// ErrIdempotente: ya existe un CPE con el mismo (origen, Idempotency-Key). CrearComprobante lo devuelve junto con un
// Comprobante que solo trae el ID del existente; no se reservó correlativo.
var ErrIdempotente = errors.New("idempotency-key ya usada")

const selectCols = `id::text, tipo, serie, correlativo, fecha_emision, moneda, COALESCE(tipo_cambio,0), cliente_tipo_doc, cliente_num_doc,
	cliente_nombre, COALESCE(cliente_email,''), COALESCE(cliente_direccion,''), gravada, exonerada, inafecta, igv, total, descuento_global, forma_pago, estado,
	COALESCE(provider_document_id,''), COALESCE(xml_url,''), COALESCE(cdr_url,''), COALESCE(digest_value,''), archivos_estado, version,
	ref_tipo, ref_serie, ref_correlativo, motivo_codigo, motivo_desc, detraccion, retencion, percepcion, COALESCE(neto_pendiente,0), COALESCE(total_con_percepcion,0), faults, notas, origen,
	gratuita, igv_gratuita, exportacion, ivap_base, ivap, icbper, isc, base_isc, anticipos, anticipos_total`

func (r *Repo) Obtener(ctx context.Context, id string) (domain.Comprobante, domain.Totales, error) {
	var c domain.Comprobante
	var t domain.Totales
	var tipo, estado string
	var refTipo, refSerie, motCod, motDesc *string
	var refCorr *int
	var det, ret, per, faults, notas, anticipos []byte
	err := r.Pool.QueryRow(ctx, `SELECT `+selectCols+` FROM comprobantes WHERE id=$1`, id).Scan(
		&c.ID, &tipo, &c.Serie, &c.Correlativo, &c.FechaEmision, &c.Moneda, &c.TipoCambio, &c.Cliente.TipoDoc, &c.Cliente.NumDoc,
		&c.Cliente.Nombre, &c.Cliente.Email, &c.Cliente.Direccion, &t.Gravada, &t.Exonerada, &t.Inafecta, &t.IGV, &t.Total, &c.DescuentoGlobal, &c.FormaPago, &estado,
		&c.ProviderDocumentID, &c.XMLURL, &c.CDRURL, &c.DigestValue, &c.ArchivosEstado, &c.Version, &refTipo, &refSerie, &refCorr, &motCod, &motDesc, &det, &ret, &per, &t.NetoPendiente, &t.TotalConPercepcion, &faults, &notas, &c.Origen,
		&t.Gratuita, &t.IGVGratuita, &t.Exportacion, &t.BaseIVAP, &t.IVAP, &t.ICBPER, &t.ISC, &t.BaseISC, &anticipos, &t.Anticipos)
	if err != nil {
		return c, t, fmt.Errorf("obtener comprobante %s: %w", id, notFound(err))
	}
	c.Tipo, c.Estado, t.DescuentoGlobal = domain.TipoComprobante(tipo), domain.Estado(estado), c.DescuentoGlobal
	if refTipo != nil {
		c.Referencia = &domain.Referencia{Tipo: domain.TipoComprobante(*refTipo), Serie: *refSerie, Correlativo: *refCorr, MotivoCodigo: *motCod, MotivoDesc: *motDesc}
	}
	if anticipos != nil {
		if err := json.Unmarshal(anticipos, &c.Anticipos); err != nil {
			return c, t, fmt.Errorf("leer anticipos: %w", err)
		}
	}
	c.Faults = decodeStringList(faults)
	c.Notas = decodeStringList(notas)
	if det != nil {
		var d detJSON
		if err := json.Unmarshal(det, &d); err != nil {
			return c, t, fmt.Errorf("leer detracción: %w", err)
		}
		c.Detraccion, t.Detraccion = &domain.Detraccion{Codigo: d.Codigo, Porcentaje: d.Porcentaje, CuentaBN: d.CuentaBN, MedioPago: d.MedioPago}, d.Monto
	}
	if ret != nil {
		var d retJSON
		if err := json.Unmarshal(ret, &d); err != nil {
			return c, t, fmt.Errorf("leer retención: %w", err)
		}
		c.Retencion, t.Retencion = &domain.Retencion{Porcentaje: d.Porcentaje}, d.Monto
	}
	if per != nil {
		var d perJSON
		if err := json.Unmarshal(per, &d); err != nil {
			return c, t, fmt.Errorf("leer percepción: %w", err)
		}
		c.Percepcion, t.Percepcion = &domain.Percepcion{Codigo: d.Codigo, Porcentaje: d.Porcentaje}, d.Monto
	}

	rows, err := r.Pool.Query(ctx, `SELECT descripcion, unidad, cantidad, valor_unitario, descuento, afectacion_igv, igv, valor_venta, precio_unitario,
		icbper, monto_icbper, COALESCE(codigo_sunat,''), isc, base_isc, monto_isc
		FROM comprobante_items WHERE comprobante_id=$1 ORDER BY orden`, id)
	if err != nil {
		return c, t, fmt.Errorf("leer ítems: %w", err)
	}
	for rows.Next() {
		var l domain.Linea
		var af string
		var isc []byte
		if err := rows.Scan(&l.Descripcion, &l.Unidad, &l.Cantidad, &l.ValorUnitario, &l.Descuento, &af, &l.IGV, &l.ValorVenta, &l.PrecioUnitario,
			&l.Item.ICBPER, &l.MontoICBPER, &l.CodigoSUNAT, &isc, &l.BaseISC, &l.MontoISC); err != nil {
			rows.Close()
			return c, t, fmt.Errorf("leer ítem: %w", err)
		}
		if isc != nil {
			if err := json.Unmarshal(isc, &l.ISC); err != nil {
				rows.Close()
				return c, t, fmt.Errorf("leer ISC del ítem: %w", err)
			}
		}
		l.Afectacion = domain.Afectacion(af)
		if !l.Afectacion.EsGratuita() { // las gratuitas no se cobran
			l.Total = l.ValorVenta.Add(l.MontoISC).Add(l.IGV).Add(l.MontoICBPER)
		}
		c.Items = append(c.Items, l.Item)
		t.Lineas = append(t.Lineas, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, t, fmt.Errorf("leer ítems: %w", err)
	}
	crows, err := r.Pool.Query(ctx, `SELECT numero, monto, fecha_vencimiento FROM comprobante_cuotas WHERE comprobante_id=$1 ORDER BY numero`, id)
	if err != nil {
		return c, t, fmt.Errorf("leer cuotas: %w", err)
	}
	defer crows.Close()
	for crows.Next() {
		var q domain.Cuota
		if err := crows.Scan(&q.Numero, &q.Monto, &q.Vencimiento); err != nil {
			return c, t, fmt.Errorf("leer cuota: %w", err)
		}
		c.Cuotas = append(c.Cuotas, q)
	}
	return c, t, crows.Err()
}

func (r *Repo) DocumentBody(ctx context.Context, id string) (string, []byte, error) {
	var fn string
	var body []byte
	if err := r.Pool.QueryRow(ctx, `SELECT file_name, document_body FROM comprobantes WHERE id=$1`, id).Scan(&fn, &body); err != nil {
		return "", nil, fmt.Errorf("obtener documentBody %s: %w", id, notFound(err))
	}
	return fn, body, nil
}

// Resumen es una fila del listado: el comprobante sin ítems más su total.
type Resumen struct {
	domain.Comprobante
	Total      decimal.Decimal
	Reprocesos int    // reenvíos + ediciones (intentos 'reenvio'/'edicion')
	EstadoBaja string // "" si no se pidió la baja
}

// Listar devuelve la página pedida (sin ítems) y el total que cumple el filtro.
func (r *Repo) Listar(ctx context.Context, f Filtro) ([]Resumen, int, error) {
	var where []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.Tipo != "" {
		add("tipo=$%d", f.Tipo)
	}
	if f.Serie != "" {
		add("serie=$%d", f.Serie)
	}
	if f.Estado != "" { // uno o varios separados por coma (bandejas)
		add("estado = ANY(string_to_array($%d, ','))", f.Estado)
	}
	if f.Cliente != "" {
		add("(cliente_nombre ILIKE '%%'||$%[1]d||'%%' OR cliente_num_doc=$%[1]d)", f.Cliente)
	}
	if f.Desde != nil {
		add("fecha_emision>=$%d", *f.Desde)
	}
	if f.Hasta != nil {
		add("fecha_emision<=$%d", *f.Hasta)
	}
	if f.Codigo != "" {
		add("EXISTS (SELECT 1 FROM intentos i WHERE i.comprobante_id=c.id AND i.codigos @> ARRAY[$%d]::text[])", f.Codigo)
	}
	if f.Resultado != "" {
		add("EXISTS (SELECT 1 FROM intentos i WHERE i.comprobante_id=c.id AND i.resultado=$%d)", f.Resultado)
	}
	if f.ReprocesosMin > 0 {
		add("(SELECT count(*) FROM intentos i WHERE i.comprobante_id=c.id AND i.op IN ('reenvio','edicion')) >= $%d", f.ReprocesosMin)
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := r.Pool.QueryRow(ctx, `SELECT count(*) FROM comprobantes c`+w, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("contar comprobantes: %w", err)
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.Pool.Query(ctx, fmt.Sprintf(`SELECT id::text, tipo, serie, correlativo, fecha_emision, moneda, cliente_tipo_doc, cliente_num_doc,
		cliente_nombre, COALESCE(cliente_direccion,''), estado, version, COALESCE(provider_document_id,''), COALESCE(xml_url,''), COALESCE(cdr_url,''), COALESCE(digest_value,''), archivos_estado, total,
		(SELECT count(*) FROM intentos i WHERE i.comprobante_id=c.id AND i.op IN ('reenvio','edicion')),
		COALESCE((SELECT b.estado FROM bajas b WHERE b.comprobante_id=c.id),'') FROM comprobantes c%s ORDER BY created_at DESC, correlativo DESC LIMIT $%d OFFSET $%d`, w, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listar comprobantes: %w", err)
	}
	defer rows.Close()
	var out []Resumen
	for rows.Next() {
		var c Resumen
		var tipo, estado string
		if err := rows.Scan(&c.ID, &tipo, &c.Serie, &c.Correlativo, &c.FechaEmision, &c.Moneda, &c.Cliente.TipoDoc, &c.Cliente.NumDoc, &c.Cliente.Nombre, &c.Cliente.Direccion, &estado, &c.Version, &c.ProviderDocumentID, &c.XMLURL, &c.CDRURL, &c.DigestValue, &c.ArchivosEstado, &c.Total, &c.Reprocesos, &c.EstadoBaja); err != nil {
			return nil, 0, fmt.Errorf("leer comprobante: %w", err)
		}
		c.Tipo, c.Estado = domain.TipoComprobante(tipo), domain.Estado(estado)
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// lockEstado bloquea la fila y verifica que su estado esté en desde.
// Los estados finales (ACEPTADO, RECHAZADO) solo admiten "transición" a sí mismos.
func lockEstado(ctx context.Context, tx pgx.Tx, id string, desde []domain.Estado, a domain.Estado) error {
	var cur string
	if err := tx.QueryRow(ctx, `SELECT estado FROM comprobantes WHERE id=$1 FOR UPDATE`, id).Scan(&cur); err != nil {
		return fmt.Errorf("bloquear comprobante %s: %w", id, notFound(err))
	}
	if (cur == string(domain.EstadoAceptado) || cur == string(domain.EstadoRechazado)) && string(a) != cur {
		return fmt.Errorf("estado final %s: %w", cur, domain.ErrEstadoInvalido)
	}
	for _, d := range desde {
		if string(d) == cur {
			return nil
		}
	}
	return fmt.Errorf("estado %s: %w", cur, domain.ErrEstadoInvalido)
}

func (r *Repo) Transicionar(ctx context.Context, id string, desde []domain.Estado, a domain.Estado, set Cambios, in Intento) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockEstado(ctx, tx, id, desde, a); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE comprobantes SET estado=$2,
			provider_document_id=COALESCE($3,provider_document_id), xml_url=COALESCE($4,xml_url), cdr_url=COALESCE($5,cdr_url),
			notas=COALESCE($6,notas), faults=COALESCE($7,faults), primer_poll_at=COALESCE($8,primer_poll_at),
			archivos_estado=COALESCE($9,archivos_estado), digest_value=COALESCE($10,digest_value), updated_at=now(),
			lease_until=NULL
			WHERE id=$1`, id, string(a), set.ProviderDocumentID, set.XMLURL, set.CDRURL, set.Notas, set.Faults, set.PrimerPollAt, set.ArchivosEstado, set.DigestValue); err != nil {
			return fmt.Errorf("actualizar estado: %w", err)
		}
		return insertIntento(ctx, tx, id, in, nil)
	})
}

// Reclamar toma el envío de un CPE (ENCOLADO|ENVIANDO → ENVIANDO) por lease, si nadie más lo tiene vigente.
// Transicionar libera el lease. ok=false si el estado no es reclamable o hay un lease vigente.
func (r *Repo) Reclamar(ctx context.Context, id string, lease time.Duration) (bool, error) {
	tag, err := r.Pool.Exec(ctx, `UPDATE comprobantes SET estado='ENVIANDO', lease_until=now() + $2 * interval '1 millisecond', updated_at=now()
		WHERE id=$1 AND estado IN ('ENCOLADO','ENVIANDO') AND (lease_until IS NULL OR lease_until < now())`, id, lease.Milliseconds())
	if err != nil {
		return false, fmt.Errorf("reclamar %s: %w", id, err)
	}
	return tag.RowsAffected() == 1, nil
}

// Liberar suelta el lease de un CPE en ENVIANDO sin cambiar su estado: lo usa el processor cuando APISUNAT no
// responde, para que el reintento del mismo registro pueda volver a reclamarlo.
func (r *Repo) Liberar(ctx context.Context, id string) error {
	if _, err := r.Pool.Exec(ctx, `UPDATE comprobantes SET lease_until=NULL WHERE id=$1 AND estado='ENVIANDO'`, id); err != nil {
		return fmt.Errorf("liberar %s: %w", id, err)
	}
	return nil
}

// reenviables restringe desde a {ERROR, EXCEPCION, DLQ}, sin importar lo que pase el llamador.
func reenviables(desde []domain.Estado) []domain.Estado {
	var out []domain.Estado
	for _, d := range desde {
		if d == domain.EstadoError || d == domain.EstadoExcepcion || d == domain.EstadoDLQ {
			out = append(out, d)
		}
	}
	return out
}

// Reencolar vuelve a ENCOLADO conservando el número y deja el mensaje en outbox.
// Desde ERROR|EXCEPCION olvida el documento del proveedor (se reenvía); desde DLQ lo conserva (sigue el poll).
func (r *Repo) Reencolar(ctx context.Context, id string, desde []domain.Estado, outboxTopic string, payload []byte) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockEstado(ctx, tx, id, reenviables(desde), domain.EstadoEncolado); err != nil {
			return err
		}
		var fn string
		if err := tx.QueryRow(ctx, `UPDATE comprobantes SET estado='ENCOLADO', updated_at=now(),
			provider_document_id=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE provider_document_id END,
			xml_url=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE xml_url END,
			cdr_url=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE cdr_url END,
			notas=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE notas END,
			faults=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE faults END,
			primer_poll_at=CASE WHEN estado IN ('ERROR','EXCEPCION') THEN NULL ELSE primer_poll_at END
			WHERE id=$1 RETURNING file_name`, id).Scan(&fn); err != nil {
			return fmt.Errorf("reencolar: %w", err)
		}
		if err := insertOutbox(ctx, tx, outboxTopic, fn, payload); err != nil {
			return err
		}
		return insertIntento(ctx, tx, id, Intento{Op: "reenvio"}, nil)
	})
}

// Editar reemplaza contenido de un CPE en ERROR|EXCEPCION y lo reencola con el mismo número.
func (r *Repo) Editar(ctx context.Context, id string, c domain.Comprobante, t domain.Totales, body []byte, outboxTopic string, payload []byte) error {
	det, ret, per, err := jsonbs(c, t)
	if err != nil {
		return err
	}
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockEstado(ctx, tx, id, []domain.Estado{domain.EstadoError, domain.EstadoExcepcion}, domain.EstadoEncolado); err != nil {
			return err
		}
		var prev []byte
		var fn string
		if err := tx.QueryRow(ctx, `SELECT file_name, document_body FROM comprobantes WHERE id=$1`, id).Scan(&fn, &prev); err != nil {
			return fmt.Errorf("leer body previo: %w", err)
		}
		var tc *decimal.Decimal
		if c.TipoCambio.IsPositive() {
			tc = &c.TipoCambio
		}
		var refTipo, refSerie, motCod, motDesc *string
		var refCorr *int
		if r := c.Referencia; r != nil {
			rt := string(r.Tipo)
			refTipo, refSerie, refCorr, motCod, motDesc = &rt, &r.Serie, &r.Correlativo, &r.MotivoCodigo, &r.MotivoDesc
		}
		if _, err := tx.Exec(ctx, `UPDATE comprobantes SET estado='ENCOLADO', version=version+1, updated_at=now(), document_body=$2,
			provider_document_id=NULL, xml_url=NULL, cdr_url=NULL, notas=NULL, faults=NULL, primer_poll_at=NULL,
			digest_value=NULL, archivos_estado='NO_APLICA',
			fecha_emision=$3, moneda=$4, cliente_tipo_doc=$5, cliente_num_doc=$6, cliente_nombre=$7, cliente_email=NULLIF($8,''), cliente_direccion=NULLIF($9,''),
			gravada=$10, exonerada=$11, inafecta=$12, igv=$13, total=$14, descuento_global=$15, forma_pago=$16, tipo_cambio=$17,
			tipo_operacion=$18, detraccion=$19, retencion=$20, percepcion=$21, neto_pendiente=$22, total_con_percepcion=$23,
			ref_tipo=$24, ref_serie=$25, ref_correlativo=$26, motivo_codigo=$27, motivo_desc=$28
			WHERE id=$1`, id, body, c.FechaEmision, c.Moneda, c.Cliente.TipoDoc, c.Cliente.NumDoc, c.Cliente.Nombre, c.Cliente.Email, c.Cliente.Direccion,
			t.Gravada, t.Exonerada, t.Inafecta, t.IGV, t.Total, t.DescuentoGlobal, c.FormaPago, tc, c.TipoOperacion(), det, ret, per, t.NetoPendiente, t.TotalConPercepcion, refTipo, refSerie, refCorr, motCod, motDesc); err != nil {
			return fmt.Errorf("actualizar comprobante: %w", err)
		}
		if err := guardarDetalle(ctx, tx, id, c, t); err != nil {
			return err
		}
		if err := insertOutbox(ctx, tx, outboxTopic, fn, payload); err != nil {
			return err
		}
		return insertIntento(ctx, tx, id, Intento{Op: "edicion"}, prev)
	})
}

// IDsDLQParaReenvio devuelve IDs en DLQ aptos para reencolar (más antiguos primero). Los que aún no fueron enviados
// a APISUNAT y ya vencieron el plazo SUNAT (código 2108) se excluyen y se contabilizan en vencidos.
func (r *Repo) IDsDLQParaReenvio(ctx context.Context, hoy time.Time, limit int) (ids []string, vencidos int, err error) {
	rows, err := r.Pool.Query(ctx, `SELECT id::text, tipo, fecha_emision, COALESCE(provider_document_id,'')
		FROM comprobantes WHERE estado='DLQ' ORDER BY created_at ASC`)
	if err != nil {
		return nil, 0, fmt.Errorf("listar DLQ para reenvío: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, tipo, provID string
		var fecha time.Time
		if err := rows.Scan(&id, &tipo, &fecha, &provID); err != nil {
			return nil, 0, fmt.Errorf("leer DLQ: %w", err)
		}
		if provID == "" && domain.ValidarPlazoEmision(domain.TipoComprobante(tipo), fecha, hoy) != nil {
			vencidos++
			continue
		}
		if limit <= 0 || len(ids) < limit {
			ids = append(ids, id)
		}
	}
	return ids, vencidos, rows.Err()
}
