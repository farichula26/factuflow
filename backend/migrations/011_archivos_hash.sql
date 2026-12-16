ALTER TABLE comprobantes ADD COLUMN IF NOT EXISTS digest_value text;
ALTER TABLE comprobantes ADD COLUMN IF NOT EXISTS archivos_estado text NOT NULL DEFAULT 'NO_APLICA'
    CHECK (archivos_estado IN ('NO_APLICA', 'PENDIENTE', 'ARCHIVADO', 'FALLIDO'));

UPDATE comprobantes
   SET archivos_estado = 'PENDIENTE'
 WHERE archivos_estado = 'NO_APLICA'
   AND (xml_url IS NOT NULL OR cdr_url IS NOT NULL);

CREATE INDEX IF NOT EXISTS comprobantes_archivos_pendientes_idx
    ON comprobantes (updated_at)
 WHERE archivos_estado IN ('PENDIENTE', 'FALLIDO');

CREATE TABLE IF NOT EXISTS comprobante_archivos (
    comprobante_id    uuid PRIMARY KEY REFERENCES comprobantes(id) ON DELETE CASCADE,
    xml_gzip          bytea,
    xml_sha256        text,
    xml_disk_path     text,
    cdr_bytes         bytea,
    cdr_ext           text CHECK (cdr_ext IN ('.zip', '.xml')),
    cdr_sha256        text,
    cdr_disk_path     text,
    cdr_response_code text,
    cdr_description   text,
    intentos_archivo  int NOT NULL DEFAULT 0,
    ultimo_error      text,
    archived_at       timestamptz NOT NULL DEFAULT now()
);
