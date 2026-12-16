-- Etapa 4: Catálogo 07 completo, ICBPER, ISC, código de producto SUNAT, gratuitas, exportación, IVAP y anticipos.
ALTER TABLE comprobante_items DROP CONSTRAINT comprobante_items_afectacion_igv_check;
ALTER TABLE comprobante_items ADD CONSTRAINT comprobante_items_afectacion_igv_check CHECK (afectacion_igv IN
    ('10','11','12','13','14','15','16','17','20','21','30','31','32','33','34','35','36','40'));
ALTER TABLE comprobante_items
    ADD COLUMN icbper       boolean NOT NULL DEFAULT false,
    ADD COLUMN monto_icbper numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN codigo_sunat text,
    ADD COLUMN isc          jsonb,
    ADD COLUMN base_isc     numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN monto_isc    numeric(14,2) NOT NULL DEFAULT 0;
ALTER TABLE comprobantes
    ADD COLUMN gratuita        numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN igv_gratuita    numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN exportacion     numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN ivap_base       numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN ivap            numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN icbper          numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN isc             numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN base_isc        numeric(14,2) NOT NULL DEFAULT 0,
    ADD COLUMN anticipos       jsonb,
    ADD COLUMN anticipos_total numeric(14,2) NOT NULL DEFAULT 0;
