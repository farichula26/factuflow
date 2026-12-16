ALTER TABLE comprobantes ADD COLUMN IF NOT EXISTS cliente_direccion text;
ALTER TABLE comprobante_items ALTER COLUMN precio_unitario TYPE numeric(18, 10);
