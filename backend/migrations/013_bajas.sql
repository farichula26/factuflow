-- Etapa 4B: comunicación de baja (voidBill de APISUNAT). Una por comprobante; el comprobante sigue ACEPTADO
-- (estado terminal) y su anulación vive aquí.
CREATE TABLE bajas (
    comprobante_id       uuid PRIMARY KEY REFERENCES comprobantes(id) ON DELETE CASCADE,
    motivo               text NOT NULL CHECK (length(motivo) BETWEEN 3 AND 100),
    estado               text NOT NULL CHECK (estado IN ('ENCOLADO','ENVIANDO','PENDIENTE','ACEPTADO','RECHAZADO','EXCEPCION','ERROR','DLQ')),
    provider_document_id text,
    file_name            text,
    xml_url              text,
    cdr_url              text,
    faults               jsonb,
    notas                jsonb,
    lease_until          timestamptz,
    archivos_estado      text NOT NULL DEFAULT 'NO_APLICA' CHECK (archivos_estado IN ('NO_APLICA','PENDIENTE','ARCHIVADO','FALLIDO')),
    intentos_archivo     int NOT NULL DEFAULT 0,
    xml_gzip             bytea,
    xml_disk_path        text,
    cdr_bytes            bytea,
    cdr_ext              text,
    cdr_disk_path        text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bajas_archivos_pendientes_idx ON bajas (updated_at) WHERE archivos_estado IN ('PENDIENTE','FALLIDO');
