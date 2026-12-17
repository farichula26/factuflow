# FactuYa (factuflow)

Facturación electrónica SUNAT (Perú) pensada para **un solo RUC**:

- Emisión de facturas, boletas y notas vía [APISUNAT](https://apisunat.com).
- Validación de comprobantes de terceros (Consulta Integrada SUNAT).
- Monitor de colas y reintentos sobre Kafka (`cpe.emit` → reintentos 1m/5m/30m → `cpe.dlq`).
- Asistente «Facturin» (Gemini): solo lectura; emitir es siempre una propuesta que confirmas en la UI.

Backend en Go + Postgres + Kafka; frontend SvelteKit 5 + Tailwind.

## Requisitos

- Go ≥ 1.25
- Node.js ≥ 20 y npm
- Docker (o Podman) con Compose
- Cuenta en APISUNAT: `persona id` y `persona token` (usa `APISUNAT_ENV=DESARROLLO` para probar)
- Opcional: `GEMINI_API_KEY` (asistente) y credenciales de Consulta Integrada SUNAT (`SUNAT_CLIENT_ID`, `SUNAT_CLIENT_SECRET`, `SUNAT_RUC`). Sin ellas, esas funciones no estarán activas o irán en modo simulado.

## Instalación paso a paso

1. **Clonar**

   ```bash
   git clone https://github.com/<tu-usuario>/factuflow.git
   cd factuflow
   ```

2. **Levantar Postgres 16 y Kafka**

   ```bash
   docker compose up -d
   ```

3. **Crear el `.env`**

   ```bash
   cp .env.example .env
   ```

   Variables **obligatorias** (la API no arranca sin ellas):

   | Variable | Descripción |
   |---|---|
   | `DATABASE_URL` | Ya viene lista para el compose |
   | `KAFKA_BROKERS` | Ya viene lista (`localhost:9092`) |
   | `EMISOR_RUC` | 11 dígitos |
   | `EMISOR_RAZON_SOCIAL`, `EMISOR_DIRECCION` | Datos del emisor |
   | `EMISOR_UBIGEO` | 6 dígitos |
   | `APISUNAT_PERSONA_ID`, `APISUNAT_PERSONA_TOKEN` | Credenciales de APISUNAT |
   | `ADMIN_USER` | Usuario para entrar a la web |
   | `ADMIN_PASSWORD_HASH` | Hash bcrypt (paso 4) |
   | `SESSION_SECRET` | Mínimo 32 caracteres (paso 5) |

   Opcionales: `APISUNAT_ENV` (`DESARROLLO` por defecto o `PRODUCCION`), `IGV_TASA` (0.18), `RETRY_DELAYS` (`1m,2m,5m`, exactamente 3), `ARCHIVE_DIR`, `HTTP_ADDR` (`:8080`), `GEMINI_API_KEY`, `GEMINI_MODEL`, `SUNAT_CLIENT_ID`, `SUNAT_CLIENT_SECRET`, `SUNAT_RUC`.

4. **Generar el hash de tu contraseña** (no queda en el historial del shell)

   ```bash
   cd backend
   read -rs CLAVE && printf '%s' "$CLAVE" | go run ./cmd/hashpass
   ```

   Pega el resultado en `ADMIN_PASSWORD_HASH` **entre comillas simples** (contiene `$`):
   `ADMIN_PASSWORD_HASH='$2a$10$...'`

5. **Generar el secreto de sesión**

   ```bash
   openssl rand -hex 32
   ```

   Pégalo en `SESSION_SECRET`.

6. **Iniciar la API** (migra la base de datos al arrancar; escucha en `:8080`)

   ```bash
   cd backend
   set -a; source ../.env; set +a
   go run ./cmd/api
   ```

7. **Iniciar el frontend** (en otra terminal; `:5173`, con proxy de `/api` → `:8080`)

   ```bash
   cd frontend
   npm install
   npm run dev
   ```

8. **Entrar** en <http://localhost:5173> con `ADMIN_USER` y la contraseña del paso 4.
   Antes de emitir hay que registrar las series (p. ej. `F001`, `B001`; `POST /api/series`): quedan bloqueadas hasta que la API las verifica con APISUNAT.

## Tests

```bash
cd backend && go test ./...    # los de integración requieren `docker compose up -d`
cd frontend && npm run check   # svelte-check + TypeScript
cd frontend && npm test
```

## Reglas de diseño

- Dinero con `shopspring/decimal` en Go y `numeric` en Postgres; nunca `float64`.
- Los correlativos se reservan con `SELECT … FOR UPDATE` sobre `series`, en la misma transacción que inserta el comprobante y la fila de `outbox`; nada se publica a Kafka desde un handler.
- `ACEPTADO` y `RECHAZADO` son estados finales; `ERROR` y `EXCEPCION` se pueden editar y reenviar conservando el número.
- Los secretos solo viven en el entorno del backend.

## Licencia

[MIT](LICENSE). Los catálogos de `backend/internal/domain/sunatdata/` tienen su propia nota en `LICENSE-SUNAT-DATA.md`.
