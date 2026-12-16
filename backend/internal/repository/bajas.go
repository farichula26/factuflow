package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/farid/factuflow/internal/domain"
)

// Baja es la comunicación de baja (voidBill) de un comprobante ACEPTADO. El comprobante conserva su estado
// terminal; la anulación tiene aquí su propio ciclo ENCOLADO → ENVIANDO → PENDIENTE → ACEPTADO|RECHAZADO|...
type Baja struct {
	ComprobanteID, Motivo                        string
	Estado                                       domain.Estado
	ProviderDocumentID, FileName, XMLURL, CDRURL string
	ArchivosEstado                               string
	Faults, Notas                                []string
	CreatedAt, UpdatedAt                         time.Time
}

// bajaReintentable: desde estos estados se puede volver a pedir la baja (la anterior no quedó aceptada).
var bajaReintentable = []string{"ERROR", "RECHAZADO", "EXCEPCION", "DLQ"}

// SolicitarBaja registra (o reactiva) la baja de un CPE ACEPTADO y deja su mensaje en el outbox, en una sola tx.
// ErrEstadoInvalido si el CPE no está ACEPTADO o ya tiene una baja en curso o aceptada. fileName es la key del outbox.
func (r *Repo) SolicitarBaja(ctx context.Context, id, motivo, fileName, outboxTopic string, payload []byte) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		var estado string
		if err := tx.QueryRow(ctx, `SELECT estado FROM comprobantes WHERE id=$1 FOR UPDATE`, id).Scan(&estado); err != nil {
			return fmt.Errorf("bloquear comprobante %s: %w", id, notFound(err))
		}
		if estado != string(domain.EstadoAceptado) {
			return fmt.Errorf("estado %s: %w", estado, domain.ErrEstadoInvalido)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO bajas (comprobante_id, motivo, estado) VALUES ($1, $2, 'ENCOLADO')
			ON CONFLICT (comprobante_id) DO UPDATE SET motivo=EXCLUDED.motivo, estado='ENCOLADO', provider_document_id=NULL,
				file_name=NULL, xml_url=NULL, cdr_url=NULL, faults=NULL, notas=NULL, lease_until=NULL, archivos_estado='NO_APLICA',
				updated_at=now()
			WHERE bajas.estado = ANY($3)`, id, motivo, bajaReintentable)
		if err != nil {
			return fmt.Errorf("registrar baja %s: %w", id, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("baja ya solicitada: %w", domain.ErrEstadoInvalido)
		}
		if err := insertOutbox(ctx, tx, outboxTopic, fileName, payload); err != nil {
			return err
		}
		return insertIntento(ctx, tx, id, Intento{Op: "baja", Resultado: "solicitada", Error: motivo}, nil)
	})
}

// ObtenerBaja devuelve la baja del comprobante, o nil si nunca se pidió.
func (r *Repo) ObtenerBaja(ctx context.Context, id string) (*Baja, error) {
	var b Baja
	var estado string
	var faults, notas []byte
	err := r.Pool.QueryRow(ctx, `SELECT comprobante_id::text, motivo, estado, COALESCE(provider_document_id,''), COALESCE(file_name,''),
		COALESCE(xml_url,''), COALESCE(cdr_url,''), archivos_estado, faults, notas, created_at, updated_at
		FROM bajas WHERE comprobante_id=$1`, id).Scan(&b.ComprobanteID, &b.Motivo, &estado, &b.ProviderDocumentID, &b.FileName,
		&b.XMLURL, &b.CDRURL, &b.ArchivosEstado, &faults, &notas, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		if notFound(err) == domain.ErrNoEncontrado {
			return nil, nil
		}
		return nil, fmt.Errorf("obtener baja %s: %w", id, err)
	}
	b.Estado, b.Faults, b.Notas = domain.Estado(estado), decodeStringList(faults), decodeStringList(notas)
	return &b, nil
}

// ReclamarBaja toma el envío de la baja por lease (ENCOLADO|ENVIANDO → ENVIANDO), como Reclamar con el CPE.
func (r *Repo) ReclamarBaja(ctx context.Context, id string, lease time.Duration) (bool, error) {
	tag, err := r.Pool.Exec(ctx, `UPDATE bajas SET estado='ENVIANDO', lease_until=now() + $2 * interval '1 millisecond', updated_at=now()
		WHERE comprobante_id=$1 AND estado IN ('ENCOLADO','ENVIANDO') AND (lease_until IS NULL OR lease_until < now())`, id, lease.Milliseconds())
	if err != nil {
		return false, fmt.Errorf("reclamar baja %s: %w", id, err)
	}
	return tag.RowsAffected() == 1, nil
}

// LiberarBaja suelta el lease sin cambiar el estado (APISUNAT no respondió).
func (r *Repo) LiberarBaja(ctx context.Context, id string) error {
	if _, err := r.Pool.Exec(ctx, `UPDATE bajas SET lease_until=NULL WHERE comprobante_id=$1 AND estado='ENVIANDO'`, id); err != nil {
		return fmt.Errorf("liberar baja %s: %w", id, err)
	}
	return nil
}

// TransicionarBaja cambia el estado de la baja si está en desde y registra el intento en el historial del comprobante.
func (r *Repo) TransicionarBaja(ctx context.Context, id string, desde []domain.Estado, a domain.Estado, set Cambios, in Intento) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		var cur string
		if err := tx.QueryRow(ctx, `SELECT estado FROM bajas WHERE comprobante_id=$1 FOR UPDATE`, id).Scan(&cur); err != nil {
			return fmt.Errorf("bloquear baja %s: %w", id, notFound(err))
		}
		ok := false
		for _, d := range desde {
			ok = ok || string(d) == cur
		}
		if !ok {
			return fmt.Errorf("baja en estado %s: %w", cur, domain.ErrEstadoInvalido)
		}
		if _, err := tx.Exec(ctx, `UPDATE bajas SET estado=$2,
			provider_document_id=COALESCE($3,provider_document_id), file_name=COALESCE($4,file_name), xml_url=COALESCE($5,xml_url),
			cdr_url=COALESCE($6,cdr_url), notas=COALESCE($7,notas), faults=COALESCE($8,faults),
			archivos_estado=COALESCE($9,archivos_estado), lease_until=NULL, updated_at=now()
			WHERE comprobante_id=$1`, id, string(a), set.ProviderDocumentID, set.FileName, set.XMLURL, set.CDRURL, set.Notas, set.Faults,
			set.ArchivosEstado); err != nil {
			return fmt.Errorf("actualizar baja %s: %w", id, err)
		}
		return insertIntento(ctx, tx, id, in, nil)
	})
}

// BajasArchivoPendiente lista bajas finales con XML/CDR por respaldar (< 10 intentos). ID es el del comprobante.
func (r *Repo) BajasArchivoPendiente(ctx context.Context, limit int) ([]ArchivoPendiente, error) {
	rows, err := r.Pool.Query(ctx, `SELECT c.id::text, c.tipo, c.serie, c.correlativo, c.fecha_emision, COALESCE(b.xml_url,''), COALESCE(b.cdr_url,'')
		FROM bajas b JOIN comprobantes c ON c.id = b.comprobante_id
		WHERE b.archivos_estado IN ('PENDIENTE','FALLIDO') AND b.intentos_archivo < 10
		  AND (b.xml_url IS NOT NULL OR b.cdr_url IS NOT NULL)
		ORDER BY b.updated_at LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("listar bajas por archivar: %w", err)
	}
	defer rows.Close()
	var out []ArchivoPendiente
	for rows.Next() {
		var p ArchivoPendiente
		var tipo string
		if err := rows.Scan(&p.ID, &tipo, &p.Serie, &p.Correlativo, &p.FechaEmision, &p.XMLURL, &p.CDRURL); err != nil {
			return nil, fmt.Errorf("leer baja por archivar: %w", err)
		}
		p.Tipo = domain.TipoComprobante(tipo)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) GuardarArchivoBaja(ctx context.Context, id string, a ArchivoGuardado) error {
	if _, err := r.Pool.Exec(ctx, `UPDATE bajas SET archivos_estado='ARCHIVADO', intentos_archivo=intentos_archivo+1,
		xml_gzip=COALESCE($2,xml_gzip), xml_disk_path=COALESCE(NULLIF($3,''),xml_disk_path),
		cdr_bytes=COALESCE($4,cdr_bytes), cdr_ext=COALESCE(NULLIF($5,''),cdr_ext), cdr_disk_path=COALESCE(NULLIF($6,''),cdr_disk_path),
		updated_at=now() WHERE comprobante_id=$1`, id, a.XMLGzip, a.XMLDiskPath, a.CDRBytes, a.CDRExt, a.CDRDiskPath); err != nil {
		return fmt.Errorf("guardar archivo de baja %s: %w", id, err)
	}
	return nil
}

func (r *Repo) MarcarArchivoBajaFallido(ctx context.Context, id string) error {
	if _, err := r.Pool.Exec(ctx, `UPDATE bajas SET archivos_estado='FALLIDO', intentos_archivo=intentos_archivo+1, updated_at=now()
		WHERE comprobante_id=$1`, id); err != nil {
		return fmt.Errorf("marcar archivo de baja fallido %s: %w", id, err)
	}
	return nil
}

// ObtenerArchivoBaja devuelve la copia en PostgreSQL del XML (gzip) y CDR de la baja; nil si no hay baja.
func (r *Repo) ObtenerArchivoBaja(ctx context.Context, id string) (*ArchivoGuardado, error) {
	var a ArchivoGuardado
	err := r.Pool.QueryRow(ctx, `SELECT xml_gzip, COALESCE(xml_disk_path,''), cdr_bytes, COALESCE(cdr_ext,''), COALESCE(cdr_disk_path,'')
		FROM bajas WHERE comprobante_id=$1`, id).Scan(&a.XMLGzip, &a.XMLDiskPath, &a.CDRBytes, &a.CDRExt, &a.CDRDiskPath)
	if err != nil {
		if notFound(err) == domain.ErrNoEncontrado {
			return nil, nil
		}
		return nil, fmt.Errorf("obtener archivo de baja %s: %w", id, err)
	}
	return &a, nil
}
