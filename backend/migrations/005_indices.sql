-- KPIs y filtros por fecha, y el orden del listado, a ~2,5 M de comprobantes por año.
CREATE INDEX comprobantes_fecha_emision_idx ON comprobantes (fecha_emision);
CREATE INDEX comprobantes_created_at_idx ON comprobantes (created_at DESC);
