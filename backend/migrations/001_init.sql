CREATE TABLE series (
    id                 serial PRIMARY KEY,
    tipo               char(2) NOT NULL,
    serie              char(4) NOT NULL,
    ultimo_correlativo int NOT NULL DEFAULT 0,
    activa             boolean NOT NULL DEFAULT true,
    bloqueada          boolean NOT NULL DEFAULT false,
    motivo_bloqueo     text,
    UNIQUE (tipo, serie)
);

CREATE TABLE comprobantes (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tipo                 char(2) NOT NULL,
    serie                char(4) NOT NULL,
    correlativo          int NOT NULL,
    file_name            text NOT NULL UNIQUE,
    fecha_emision        date NOT NULL,
    moneda               char(3) NOT NULL DEFAULT 'PEN',
    cliente_tipo_doc     text NOT NULL,
    cliente_num_doc      text NOT NULL,
    cliente_nombre       text NOT NULL,
    cliente_email        text,
    gravada              numeric(14,2) NOT NULL DEFAULT 0,
    exonerada            numeric(14,2) NOT NULL DEFAULT 0,
    inafecta             numeric(14,2) NOT NULL DEFAULT 0,
    igv                  numeric(14,2) NOT NULL DEFAULT 0,
    total                numeric(14,2) NOT NULL DEFAULT 0,
    estado               text NOT NULL CHECK (estado IN ('ENCOLADO','ENVIANDO','PENDIENTE','ACEPTADO','RECHAZADO','EXCEPCION','ERROR','DLQ')),
    provider_document_id text,
    xml_url              text,
    cdr_url              text,
    notas                jsonb,
    faults               jsonb,
    document_body        jsonb,
    ref_tipo             char(2),
    ref_serie            char(4),
    ref_correlativo      int,
    motivo_codigo        text,
    motivo_desc          text,
    tipo_operacion       text NOT NULL DEFAULT '0101',
    tipo_cambio          numeric(10,6),
    forma_pago           text NOT NULL DEFAULT 'Contado' CHECK (forma_pago IN ('Contado','Credito')),
    descuento_global     numeric(14,2) NOT NULL DEFAULT 0,
    detraccion           jsonb,
    retencion            jsonb,
    percepcion           jsonb,
    primer_poll_at       timestamptz,
    version              int NOT NULL DEFAULT 1,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tipo, serie, correlativo)
);

CREATE INDEX comprobantes_estado_idx ON comprobantes (estado);

CREATE TABLE comprobante_cuotas (
    comprobante_id    uuid NOT NULL REFERENCES comprobantes(id) ON DELETE CASCADE,
    numero            int NOT NULL,
    monto             numeric(14,2) NOT NULL,
    fecha_vencimiento date NOT NULL,
    PRIMARY KEY (comprobante_id, numero)
);

CREATE TABLE comprobante_items (
    id               bigserial PRIMARY KEY,
    comprobante_id   uuid NOT NULL REFERENCES comprobantes(id) ON DELETE CASCADE,
    orden            int NOT NULL,
    descripcion      text NOT NULL,
    unidad           text NOT NULL,
    cantidad         numeric(14,3) NOT NULL,
    valor_unitario   numeric(18,6) NOT NULL,
    descuento        numeric(14,2) NOT NULL DEFAULT 0,
    afectacion_igv   char(2) NOT NULL CHECK (afectacion_igv IN ('10','20','30')),
    igv              numeric(14,2) NOT NULL DEFAULT 0,
    valor_venta      numeric(14,2) NOT NULL,
    precio_unitario  numeric(18,6) NOT NULL,
    UNIQUE (comprobante_id, orden)
);

CREATE TABLE intentos (
    id             bigserial PRIMARY KEY,
    comprobante_id uuid NOT NULL REFERENCES comprobantes(id) ON DELETE CASCADE,
    op             text NOT NULL,
    nivel          int,
    resultado      text,
    http_status    int,
    error          text,
    duracion_ms    int,
    created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX intentos_comprobante_idx ON intentos (comprobante_id);

CREATE TABLE outbox (
    id           bigserial PRIMARY KEY,
    topic        text NOT NULL,
    key          text NOT NULL,
    payload      jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);

CREATE INDEX outbox_pendientes_idx ON outbox (id) WHERE published_at IS NULL;

CREATE TABLE validaciones (
    id            bigserial PRIMARY KEY,
    num_ruc       text NOT NULL,
    cod_comp      text NOT NULL,
    serie         text NOT NULL,
    numero        text NOT NULL,
    fecha_emision date NOT NULL,
    monto         numeric(14,2) NOT NULL,
    estado_cp     text,
    estado_ruc    text,
    cond_domi_ruc text,
    observaciones jsonb,
    simulado      boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now()
);
