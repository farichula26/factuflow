ALTER TABLE intentos ADD COLUMN body_previo jsonb;
ALTER TABLE intentos ALTER COLUMN nivel TYPE text USING nivel::text;
ALTER TABLE comprobantes ADD COLUMN neto_pendiente numeric(14,2), ADD COLUMN total_con_percepcion numeric(14,2);
