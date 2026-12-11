-- Integraciones POS: solo se guarda el sha256 de la key (alta entropía), nunca la key.
CREATE TABLE api_keys (
	id bigserial PRIMARY KEY,
	nombre text NOT NULL UNIQUE,
	prefijo text NOT NULL,
	hash text NOT NULL UNIQUE,
	created_at timestamptz NOT NULL DEFAULT now(),
	last_used_at timestamptz,
	revoked_at timestamptz
);

-- origen: 'ui' o el nombre de la integración. Un POS que reintenta con el mismo Idempotency-Key recibe el mismo CPE.
ALTER TABLE comprobantes ADD COLUMN origen text NOT NULL DEFAULT 'ui', ADD COLUMN idempotency_key text;
CREATE UNIQUE INDEX comprobantes_idem_idx ON comprobantes (origen, idempotency_key) WHERE idempotency_key IS NOT NULL;
