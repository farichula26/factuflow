package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/farid/factuflow/internal/domain"
)

type ArchivoPendiente struct {
	ID           string
	Tipo         domain.TipoComprobante
	Serie        string
	Correlativo  int
	FechaEmision time.Time
	XMLURL       string
	CDRURL       string
}

type ArchivoGuardado struct {
	XMLGzip         []byte
	XMLSHA256       string
	XMLDiskPath     string
	CDRBytes        []byte
	CDRExt          string
	CDRSHA256       string
	CDRDiskPath     string
	CDRResponseCode string
	CDRDescription  string
}

// ReclamarArchivosPendientes devuelve comprobantes con respaldo local pendiente o reintentable (< 10 intentos).
func (r *Repo) ReclamarArchivosPendientes(ctx context.Context, limit int) ([]ArchivoPendiente, error) {
	if limit <= 0 {
		limit = 25
	}
	rows, err := r.Pool.Query(ctx, `SELECT c.id::text, c.tipo, c.serie, c.correlativo, c.fecha_emision, COALESCE(c.xml_url,''), COALESCE(c.cdr_url,'')
		FROM comprobantes c
		LEFT JOIN comprobante_archivos ca ON ca.comprobante_id = c.id
		WHERE c.archivos_estado IN ('PENDIENTE', 'FALLIDO')
		  AND (c.xml_url IS NOT NULL OR c.cdr_url IS NOT NULL)
		  AND COALESCE(ca.intentos_archivo, 0) < 10
		ORDER BY c.updated_at ASC
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("listar archivos pendientes: %w", err)
	}
	defer rows.Close()
	var out []ArchivoPendiente
	for rows.Next() {
		var p ArchivoPendiente
		var tipo string
		if err := rows.Scan(&p.ID, &tipo, &p.Serie, &p.Correlativo, &p.FechaEmision, &p.XMLURL, &p.CDRURL); err != nil {
			return nil, fmt.Errorf("leer archivo pendiente: %w", err)
		}
		p.Tipo = domain.TipoComprobante(tipo)
		out = append(out, p)
	}
	return out, rows.Err()
}

// GuardarArchivoComprobante persiste el respaldo binario en PostgreSQL, registra rutas en disco y actualiza digest_value.
func (r *Repo) GuardarArchivoComprobante(ctx context.Context, id, digestValue string, a ArchivoGuardado) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO comprobante_archivos
			(comprobante_id, xml_gzip, xml_sha256, xml_disk_path, cdr_bytes, cdr_ext, cdr_sha256, cdr_disk_path, cdr_response_code, cdr_description, intentos_archivo, ultimo_error, archived_at)
			VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),1,NULL,now())
			ON CONFLICT (comprobante_id) DO UPDATE SET
				xml_gzip=COALESCE(EXCLUDED.xml_gzip, comprobante_archivos.xml_gzip),
				xml_sha256=COALESCE(EXCLUDED.xml_sha256, comprobante_archivos.xml_sha256),
				xml_disk_path=COALESCE(EXCLUDED.xml_disk_path, comprobante_archivos.xml_disk_path),
				cdr_bytes=COALESCE(EXCLUDED.cdr_bytes, comprobante_archivos.cdr_bytes),
				cdr_ext=COALESCE(EXCLUDED.cdr_ext, comprobante_archivos.cdr_ext),
				cdr_sha256=COALESCE(EXCLUDED.cdr_sha256, comprobante_archivos.cdr_sha256),
				cdr_disk_path=COALESCE(EXCLUDED.cdr_disk_path, comprobante_archivos.cdr_disk_path),
				cdr_response_code=COALESCE(EXCLUDED.cdr_response_code, comprobante_archivos.cdr_response_code),
				cdr_description=COALESCE(EXCLUDED.cdr_description, comprobante_archivos.cdr_description),
				intentos_archivo=comprobante_archivos.intentos_archivo+1,
				ultimo_error=NULL,
				archived_at=now()`,
			id, a.XMLGzip, a.XMLSHA256, a.XMLDiskPath, a.CDRBytes, a.CDRExt, a.CDRSHA256, a.CDRDiskPath, a.CDRResponseCode, a.CDRDescription); err != nil {
			return fmt.Errorf("guardar archivo comprobante %s: %w", id, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE comprobantes
			SET archivos_estado='ARCHIVADO', digest_value=COALESCE(NULLIF($2,''), digest_value), updated_at=now()
			WHERE id=$1`, id, digestValue); err != nil {
			return fmt.Errorf("actualizar estado archivo %s: %w", id, err)
		}
		return nil
	})
}

// MarcarArchivoFallido incrementa el contador de intentos y deja el comprobante disponible para reintento o diagnóstico.
func (r *Repo) MarcarArchivoFallido(ctx context.Context, id, errMsg string) error {
	return r.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO comprobante_archivos (comprobante_id, intentos_archivo, ultimo_error, archived_at)
			VALUES ($1, 1, $2, now())
			ON CONFLICT (comprobante_id) DO UPDATE SET
				intentos_archivo=comprobante_archivos.intentos_archivo+1,
				ultimo_error=EXCLUDED.ultimo_error,
				archived_at=now()`, id, errMsg); err != nil {
			return fmt.Errorf("registrar fallo archivo %s: %w", id, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE comprobantes SET archivos_estado='FALLIDO', updated_at=now() WHERE id=$1`, id); err != nil {
			return fmt.Errorf("marcar archivo fallido %s: %w", id, err)
		}
		return nil
	})
}

// ObtenerArchivoComprobante recupera la copia archivada en PostgreSQL; devuelve (nil, nil) si aún no existe.
func (r *Repo) ObtenerArchivoComprobante(ctx context.Context, id string) (*ArchivoGuardado, error) {
	var a ArchivoGuardado
	err := r.Pool.QueryRow(ctx, `SELECT xml_gzip, COALESCE(xml_sha256,''), COALESCE(xml_disk_path,''),
		cdr_bytes, COALESCE(cdr_ext,''), COALESCE(cdr_sha256,''), COALESCE(cdr_disk_path,''),
		COALESCE(cdr_response_code,''), COALESCE(cdr_description,'')
		FROM comprobante_archivos WHERE comprobante_id=$1`, id).Scan(
		&a.XMLGzip, &a.XMLSHA256, &a.XMLDiskPath,
		&a.CDRBytes, &a.CDRExt, &a.CDRSHA256, &a.CDRDiskPath,
		&a.CDRResponseCode, &a.CDRDescription)
	if err != nil {
		if notFound(err) == domain.ErrNoEncontrado {
			return nil, nil
		}
		return nil, fmt.Errorf("obtener archivo comprobante %s: %w", id, err)
	}
	return &a, nil
}
