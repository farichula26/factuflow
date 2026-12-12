-- Índices parciales para /api/estadisticas: con un año (~365k CPE, ~1,6 M intentos) cada sección pasa a leer solo
-- el índice, sin la tabla (aceptación 0,96 → 0,73 s; reintentos y fallos técnicos 1,2 → 0,6 s; latencia 0,52 → 0,30 s).
CREATE INDEX intentos_aceptado_idx ON intentos (comprobante_id, created_at) WHERE resultado = 'aceptado';
CREATE INDEX intentos_fallos_idx ON intentos (comprobante_id) INCLUDE (resultado, op, http_status)
	WHERE resultado IN ('transitorio', 'ambiguo', 'rechazado', 'dlq') OR op IN ('reenvio', 'edicion');
CREATE INDEX intentos_latencia_idx ON intentos (created_at) INCLUDE (duracion_ms)
	WHERE op IN ('send', 'poll') AND duracion_ms IS NOT NULL;
