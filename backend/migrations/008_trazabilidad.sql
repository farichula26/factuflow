-- Trazabilidad: cada intento guarda los códigos y mensajes de SUNAT (faults/notes del CDR) para que editar el CPE no
-- borre su historia; caidas_apisunat guarda las caídas que antes solo vivían en memoria.
ALTER TABLE intentos ADD COLUMN codigos text[], ADD COLUMN sunat jsonb; -- sunat: {"faults":[...],"notas":[...]}
CREATE INDEX intentos_created_at_idx ON intentos (created_at);
CREATE INDEX intentos_codigos_idx ON intentos USING gin (codigos) WHERE codigos IS NOT NULL;
CREATE TABLE caidas_apisunat (id bigserial PRIMARY KEY, inicio timestamptz NOT NULL, fin timestamptz);
