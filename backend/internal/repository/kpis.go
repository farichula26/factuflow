package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/farid/factuflow/internal/domain"
)

type TotalDia struct {
	Fecha time.Time
	Total decimal.Decimal // en PEN; USD convertido con el tipo de cambio del CPE
}

type KPIs struct {
	PorEstado          map[string]int
	TotalPEN, TotalUSD decimal.Decimal // solo ACEPTADO
	Cantidad           int             // ACEPTADO
	PorDia             []TotalDia      // ACEPTADO por fecha de emisión
}

// KPIs resume los CPE con fecha_emision en [desde, hasta] (las Notas de Crédito 07 restan en importes).
func (r *Repo) KPIs(ctx context.Context, desde, hasta time.Time) (KPIs, error) {
	// Un CPE con baja ACEPTADA cuenta como ANULADO: sigue ACEPTADO para SUNAT, pero ya no suma ventas.
	rows, err := r.Pool.Query(ctx, `SELECT CASE WHEN b.comprobante_id IS NULL THEN c.estado ELSE 'ANULADO' END, moneda, fecha_emision, count(*),
		sum(CASE WHEN tipo='07' THEN -total ELSE total END),
		sum(round((CASE WHEN tipo='07' THEN -total ELSE total END)*CASE WHEN moneda='USD' THEN COALESCE(tipo_cambio,1) ELSE 1 END,2))
		FROM comprobantes c LEFT JOIN bajas b ON b.comprobante_id=c.id AND b.estado='ACEPTADO'
		WHERE fecha_emision BETWEEN $1 AND $2 GROUP BY 1,2,3 ORDER BY 3`, desde, hasta)
	if err != nil {
		return KPIs{}, fmt.Errorf("kpis: %w", err)
	}
	defer rows.Close()
	k := KPIs{PorEstado: map[string]int{}}
	for rows.Next() {
		var estado, moneda string
		var fecha time.Time
		var n int
		var total, totalPEN decimal.Decimal
		if err := rows.Scan(&estado, &moneda, &fecha, &n, &total, &totalPEN); err != nil {
			return KPIs{}, fmt.Errorf("leer kpis: %w", err)
		}
		k.PorEstado[estado] += n
		if estado != string(domain.EstadoAceptado) {
			continue
		}
		k.Cantidad += n
		if moneda == "USD" {
			k.TotalUSD = k.TotalUSD.Add(total)
		} else {
			k.TotalPEN = k.TotalPEN.Add(total)
		}
		if l := len(k.PorDia); l > 0 && k.PorDia[l-1].Fecha.Equal(fecha) {
			k.PorDia[l-1].Total = k.PorDia[l-1].Total.Add(totalPEN)
		} else {
			k.PorDia = append(k.PorDia, TotalDia{fecha, totalPEN})
		}
	}
	return k, rows.Err()
}

func (r *Repo) OutboxPendiente(ctx context.Context) (int, error) {
	var n int
	if err := r.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
		return 0, fmt.Errorf("contar outbox: %w", err)
	}
	return n, nil
}

// Atascado es un CPE en un estado no final con su último intento.
type Atascado struct {
	ID, FileName, Estado, Nivel, Resultado, LastError string
	UpdatedAt                                         time.Time
	Reprocesos                                        int // solo lo llena Recurrentes
}

// ConteoPorEstado cuenta los CPE por estado (para las bandejas); los estados sin filas no aparecen.
func (r *Repo) ConteoPorEstado(ctx context.Context) (map[domain.Estado]int, error) {
	rows, err := r.Pool.Query(ctx, `SELECT estado, count(*) FROM comprobantes GROUP BY estado`)
	if err != nil {
		return nil, fmt.Errorf("contar por estado: %w", err)
	}
	defer rows.Close()
	out := map[domain.Estado]int{}
	for rows.Next() {
		var e string
		var n int
		if err := rows.Scan(&e, &n); err != nil {
			return nil, fmt.Errorf("leer conteo: %w", err)
		}
		out[domain.Estado(e)] = n
	}
	return out, rows.Err()
}

// IDsEnEstado devuelve hasta limit ids en el estado dado, el más antiguo primero (FIFO para reencolar).
func (r *Repo) IDsEnEstado(ctx context.Context, e domain.Estado, limit int) ([]string, error) {
	rows, err := r.Pool.Query(ctx, `SELECT id::text FROM comprobantes WHERE estado=$1 ORDER BY updated_at, correlativo LIMIT $2`, string(e), limit)
	if err != nil {
		return nil, fmt.Errorf("ids en %s: %w", e, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("leer id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// UmbralReprocesos: un CPE reprocesado más veces que esto se lista en Recurrentes para buscar la causa común.
const UmbralReprocesos = 3

// Recurrentes lista los CPE con más de UmbralReprocesos reprocesos (los 200 más recientes) con su último intento.
func (r *Repo) Recurrentes(ctx context.Context) ([]Atascado, error) {
	// Parte de los intentos de reproceso (pocos, con índice parcial) y no de toda la tabla de comprobantes.
	rows, err := r.Pool.Query(ctx, `WITH r AS (SELECT comprobante_id, count(*) AS n FROM intentos
			WHERE op IN ('reenvio','edicion') GROUP BY comprobante_id HAVING count(*) > $1)
		SELECT c.id::text, c.file_name, c.estado, COALESCE(u.nivel,''), COALESCE(u.resultado,''), COALESCE(u.error,''), c.updated_at, r.n
		FROM r JOIN comprobantes c ON c.id = r.comprobante_id
		LEFT JOIN LATERAL (SELECT nivel, resultado, error FROM intentos WHERE comprobante_id=c.id ORDER BY id DESC LIMIT 1) u ON true
		ORDER BY c.updated_at DESC LIMIT 200`, UmbralReprocesos)
	if err != nil {
		return nil, fmt.Errorf("listar recurrentes: %w", err)
	}
	defer rows.Close()
	out := []Atascado{}
	for rows.Next() {
		var a Atascado
		if err := rows.Scan(&a.ID, &a.FileName, &a.Estado, &a.Nivel, &a.Resultado, &a.LastError, &a.UpdatedAt, &a.Reprocesos); err != nil {
			return nil, fmt.Errorf("leer recurrente: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Atascados lista los CPE en los estados dados (los 200 más recientes) con su último intento.
func (r *Repo) Atascados(ctx context.Context, estados ...domain.Estado) ([]Atascado, error) {
	es := make([]string, len(estados))
	for i, e := range estados {
		es[i] = string(e)
	}
	rows, err := r.Pool.Query(ctx, `SELECT c.id::text, c.file_name, c.estado, COALESCE(u.nivel,''), COALESCE(u.resultado,''), COALESCE(u.error,''), c.updated_at
		FROM comprobantes c
		LEFT JOIN LATERAL (SELECT nivel, resultado, error FROM intentos WHERE comprobante_id=c.id ORDER BY id DESC LIMIT 1) u ON true
		WHERE c.estado = ANY($1) ORDER BY c.updated_at DESC LIMIT 200`, es)
	if err != nil {
		return nil, fmt.Errorf("listar atascados: %w", err)
	}
	defer rows.Close()
	var out []Atascado
	for rows.Next() {
		var a Atascado
		if err := rows.Scan(&a.ID, &a.FileName, &a.Estado, &a.Nivel, &a.Resultado, &a.LastError, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("leer atascado: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
