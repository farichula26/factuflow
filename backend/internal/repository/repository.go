package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/farid/factuflow/internal/domain"
)

type Repo struct{ Pool *pgxpool.Pool }

type Intento struct {
	ComprobanteID, Op, Nivel, Resultado, Error string
	HTTPStatus, DuracionMs                     int
	CreatedAt                                  time.Time
	Codigos                                    []string // códigos SUNAT del rechazo o del CDR
	SUNAT                                      []byte   // {"faults":[...],"notas":[...]} tal como llegaron, o nil
}

type OutboxMsg struct {
	ID         int64
	Topic, Key string
	Payload    []byte
}

type Filtro struct {
	Tipo, Serie, Estado, Cliente string
	Desde, Hasta                 *time.Time
	Limit, Offset                int
	Codigo, Resultado            string // algún intento con ese código SUNAT / ese resultado
	ReprocesosMin                int    // reenvíos + ediciones ≥ esto
}

type Serie struct {
	ID                int
	Tipo              domain.TipoComprobante
	Serie             string
	UltimoCorrelativo int
	Activa, Bloqueada bool
	MotivoBloqueo     string
}

type Cambios struct {
	ProviderDocumentID, XMLURL, CDRURL *string
	ArchivosEstado, DigestValue        *string
	Notas, Faults                      []byte
	PrimerPollAt                       *time.Time
	FileName                           *string // solo bajas: el RA/RC que arma APISUNAT
}

// inTx ejecuta fn en una tx; rollback ante cualquier error.
func (r *Repo) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciar tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func insertIntento(ctx context.Context, tx pgx.Tx, id string, in Intento, bodyPrevio []byte) error {
	var codigos []string
	if len(in.Codigos) > 0 {
		codigos = in.Codigos
	}
	_, err := tx.Exec(ctx, `INSERT INTO intentos (comprobante_id, op, nivel, resultado, http_status, error, duracion_ms, body_previo, codigos, sunat)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,0),NULLIF($6,''),NULLIF($7,0),$8,$9,$10)`,
		id, in.Op, in.Nivel, in.Resultado, in.HTTPStatus, in.Error, in.DuracionMs, bodyPrevio, codigos, in.SUNAT)
	if err != nil {
		return fmt.Errorf("insertar intento: %w", err)
	}
	return nil
}

func insertOutbox(ctx context.Context, tx pgx.Tx, topic, key string, payload []byte) error {
	if _, err := tx.Exec(ctx, `INSERT INTO outbox (topic, key, payload) VALUES ($1,$2,$3)`, topic, key, payload); err != nil {
		return fmt.Errorf("insertar outbox: %w", err)
	}
	return nil
}

func notFound(err error) error {
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") { // 22P02: id que no es UUID
		return domain.ErrNoEncontrado
	}
	return err
}

func (r *Repo) Intentos(ctx context.Context, id string) ([]Intento, error) {
	rows, err := r.Pool.Query(ctx, `SELECT comprobante_id::text, op, COALESCE(nivel::text,''), COALESCE(resultado,''),
		COALESCE(http_status,0), COALESCE(error,''), COALESCE(duracion_ms,0), created_at, COALESCE(codigos,'{}'), sunat
		FROM intentos WHERE comprobante_id=$1 ORDER BY id`, id)
	if err != nil {
		return nil, fmt.Errorf("listar intentos: %w", err)
	}
	defer rows.Close()
	var out []Intento
	for rows.Next() {
		var i Intento
		if err := rows.Scan(&i.ComprobanteID, &i.Op, &i.Nivel, &i.Resultado, &i.HTTPStatus, &i.Error, &i.DuracionMs, &i.CreatedAt, &i.Codigos, &i.SUNAT); err != nil {
			return nil, fmt.Errorf("leer intento: %w", err)
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// decodeStringList decodifica JSON de faults/notas/observaciones de forma tolerante para evitar
// reintentos infinitos si el proveedor devuelve objetos o escalares en lugar de []string.
func decodeStringList(raw []byte) []string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var ss []string
	if err := json.Unmarshal(trimmed, &ss); err == nil {
		return ss
	}
	var anyList []any
	if err := json.Unmarshal(trimmed, &anyList); err == nil {
		out := make([]string, 0, len(anyList))
		for _, item := range anyList {
			switch v := item.(type) {
			case string:
				out = append(out, v)
			case map[string]any:
				if code, ok := v["code"]; ok {
					if msg, ok := v["message"]; ok {
						out = append(out, fmt.Sprintf("%v: %v", code, msg))
						continue
					}
				}
				b, err := json.Marshal(v)
				if err == nil {
					out = append(out, string(b))
				} else {
					out = append(out, fmt.Sprint(v))
				}
			default:
				out = append(out, fmt.Sprint(v))
			}
		}
		return out
	}
	return []string{string(trimmed)}
}
