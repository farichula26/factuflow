-- Índice parcial para contar reprocesos (alerta de recurrentes y columna del listado) sin recorrer todos los intentos.
CREATE INDEX IF NOT EXISTS intentos_reproceso_idx ON intentos (comprobante_id) WHERE op IN ('reenvio', 'edicion');
