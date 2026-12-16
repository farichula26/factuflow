package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"

	"github.com/farid/factuflow/internal/domain"
)

// Periodo agrega los CPE por fecha de emisión (Inicio = primer día del día/semana/mes, como fecha).
type Periodo struct {
	Inicio                                                            time.Time
	Emitidos, Aceptados, Rechazados, Error, Excepcion, DLQ, EnProceso int
	ImportePEN                                                        decimal.Decimal // solo ACEPTADO; USD convertido con su tipo de cambio
}

// ErrorFrecuente es un código SUNAT visto en los intentos del rango. Tipo: rechazo|excepcion|observacion.
type ErrorFrecuente struct {
	Codigo, Tipo, UltimoMensaje string
	Cantidad, Comprobantes      int
	UltimaVez                   time.Time
}

// Tiempos: aceptación en segundos desde la creación; latencia de APISUNAT (send/poll) en ms. nil = sin datos.
type Tiempos struct {
	AceptacionP50, AceptacionP90, AceptacionMax *float64
	Finalizados, ConReintentos, ConReprocesos   int
	LatenciaP50, LatenciaP90                    *float64
}

type Dimension struct {
	Clave                         string
	Emitidos, Aceptados, Fallidos int
}

type Estadisticas struct {
	Serie                        []Periodo
	Errores                      []ErrorFrecuente
	PorResultado, PorHTTP        map[string]int
	Tiempos                      Tiempos
	PorOrigen, PorTipo, PorSerie []Dimension
	Caidas                       []Caida
}

// Estadisticas resume los CPE con fecha_emision en [desde, hasta] (errores y fallos técnicos incluidos, aunque el
// intento caiga después) y, por hora real, la latencia de APISUNAT y sus caídas en esos días.
// trunc: "day" | "week" | "month".
// shortcut: consultas en vivo, 1–3 s para un año; pasar a vistas materializadas si crece
func (r *Repo) Estadisticas(ctx context.Context, desde, hasta time.Time, trunc string) (Estadisticas, error) {
	fin := hasta.AddDate(0, 0, 1) // latencia y caídas se filtran por instante: [desde, hasta+1día)
	// Las secciones son independientes: en paralelo, el tiempo total es el de la más lenta y no la suma.
	// Cada goroutine escribe campos distintos de e (también de e.Tiempos).
	e := Estadisticas{}
	g, ctx := errgroup.WithContext(ctx)
	// Con más consultas a la vez, varios usuarios agotan el /dev/shm de 64 MB que Docker da por defecto a Postgres
	// (consultas paralelas → "could not resize shared memory segment"): medido con 5 usuarios y un año de datos.
	g.SetLimit(3)
	// Las más pesadas primero (medido con un año, ~365k CPE): así ninguna queda sola al final.
	g.Go(func() error { return r.aceptacion(ctx, desde, hasta, &e.Tiempos) })
	g.Go(func() error { return r.reintentos(ctx, desde, hasta, &e.Tiempos) })
	g.Go(func() (err error) { e.Errores, err = r.errores(ctx, desde, hasta); return })
	g.Go(func() error { return r.latencia(ctx, desde, fin, &e.Tiempos) })
	g.Go(func() (err error) { e.Serie, err = r.serie(ctx, desde, hasta, trunc); return })
	g.Go(func() (err error) { e.PorOrigen, e.PorTipo, e.PorSerie, err = r.dimensiones(ctx, desde, hasta); return })
	g.Go(func() (err error) { e.PorResultado, e.PorHTTP, err = r.tecnicos(ctx, desde, hasta); return })
	g.Go(func() (err error) { e.Caidas, err = r.Caidas(ctx, desde, fin); return })
	err := g.Wait()
	return e, err
}

func (r *Repo) serie(ctx context.Context, desde, hasta time.Time, trunc string) ([]Periodo, error) {
	// Los periodos sin emisiones salen en cero: la gráfica no debe juntar días que no son consecutivos.
	rows, err := r.Pool.Query(ctx, `WITH p AS (
			SELECT generate_series(date_trunc($3, $1::date::timestamp), $2::date::timestamp, ('1 ' || $3)::interval)::date AS inicio),
		c AS (SELECT date_trunc($3, fecha_emision::timestamp)::date AS inicio, count(*) AS n,
			count(*) FILTER (WHERE c.estado='ACEPTADO') AS ac, count(*) FILTER (WHERE c.estado='RECHAZADO') AS re,
			count(*) FILTER (WHERE c.estado='ERROR') AS er, count(*) FILTER (WHERE c.estado='EXCEPCION') AS ex,
			count(*) FILTER (WHERE c.estado='DLQ') AS dl, count(*) FILTER (WHERE c.estado IN ('ENCOLADO','ENVIANDO','PENDIENTE')) AS pr,
			sum(round((CASE WHEN tipo='07' THEN -total ELSE total END)*CASE WHEN moneda='USD' THEN COALESCE(tipo_cambio,1) ELSE 1 END,2))
				FILTER (WHERE c.estado='ACEPTADO' AND b.comprobante_id IS NULL) AS imp
			FROM comprobantes c LEFT JOIN bajas b ON b.comprobante_id=c.id AND b.estado='ACEPTADO'
			WHERE fecha_emision BETWEEN $1 AND $2 GROUP BY 1)
		SELECT p.inicio, COALESCE(n,0), COALESCE(ac,0), COALESCE(re,0), COALESCE(er,0), COALESCE(ex,0), COALESCE(dl,0), COALESCE(pr,0), COALESCE(imp,0)
		FROM p LEFT JOIN c USING (inicio) ORDER BY 1`, desde, hasta, trunc)
	if err != nil {
		return nil, fmt.Errorf("estadísticas por periodo: %w", err)
	}
	defer rows.Close()
	out := []Periodo{}
	for rows.Next() {
		var p Periodo
		if err := rows.Scan(&p.Inicio, &p.Emitidos, &p.Aceptados, &p.Rechazados, &p.Error, &p.Excepcion, &p.DLQ, &p.EnProceso, &p.ImportePEN); err != nil {
			return nil, fmt.Errorf("leer periodo: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) errores(ctx context.Context, desde, hasta time.Time) ([]ErrorFrecuente, error) {
	rows, err := r.Pool.Query(ctx, `WITH x AS (
			SELECT unnest(codigos) AS codigo,
				CASE resultado WHEN 'rechazado' THEN 'rechazo' WHEN 'excepcion' THEN 'excepcion' ELSE 'observacion' END AS tipo,
				i.comprobante_id, i.created_at, i.sunat
			FROM intentos i JOIN comprobantes c ON c.id = i.comprobante_id
			WHERE i.codigos IS NOT NULL AND c.fecha_emision BETWEEN $1 AND $2)
		SELECT codigo, tipo, count(*), count(DISTINCT comprobante_id), max(created_at), (array_agg(sunat ORDER BY created_at DESC))[1]
		FROM x GROUP BY 1, 2 ORDER BY 3 DESC, 1 LIMIT 15`, desde, hasta)
	if err != nil {
		return nil, fmt.Errorf("errores frecuentes: %w", err)
	}
	defer rows.Close()
	out := []ErrorFrecuente{}
	for rows.Next() {
		var x ErrorFrecuente
		var sunat []byte
		if err := rows.Scan(&x.Codigo, &x.Tipo, &x.Cantidad, &x.Comprobantes, &x.UltimaVez, &sunat); err != nil {
			return nil, fmt.Errorf("leer error frecuente: %w", err)
		}
		x.UltimoMensaje = mensajeDe(x.Codigo, sunat)
		out = append(out, x)
	}
	return out, rows.Err()
}

// mensajeDe devuelve el primer mensaje SUNAT que menciona el código; si ninguno lo nombra, el único mensaje que
// haya, o "" (con varios no se le atribuye el de otro código).
func mensajeDe(codigo string, sunat []byte) string {
	var s struct{ Faults, Notas []string }
	_ = json.Unmarshal(sunat, &s) // lo escribe el processor; si no es legible no hay mensaje
	msgs := domain.MensajesSUNAT(append(s.Faults, s.Notas...))
	for _, m := range msgs {
		if strings.Contains(m, codigo) {
			return m
		}
	}
	if len(msgs) == 1 {
		return msgs[0]
	}
	return ""
}

func (r *Repo) tecnicos(ctx context.Context, desde, hasta time.Time) (map[string]int, map[string]int, error) {
	var tr, am, dlq, h4, h5, red int
	err := r.Pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE resultado='transitorio'), count(*) FILTER (WHERE resultado='ambiguo'),
		count(*) FILTER (WHERE resultado='dlq'), count(*) FILTER (WHERE http_status BETWEEN 400 AND 499),
		count(*) FILTER (WHERE http_status >= 500), count(*) FILTER (WHERE http_status IS NULL AND resultado IN ('transitorio','ambiguo'))
		FROM intentos i JOIN comprobantes c ON c.id = i.comprobante_id
		WHERE c.fecha_emision BETWEEN $1 AND $2 AND i.resultado IN ('transitorio','ambiguo','rechazado','dlq')`,
		desde, hasta).Scan(&tr, &am, &dlq, &h4, &h5, &red)
	if err != nil {
		return nil, nil, fmt.Errorf("fallos técnicos: %w", err)
	}
	return map[string]int{"transitorio": tr, "ambiguo": am, "dlq": dlq}, map[string]int{"4xx": h4, "5xx": h5, "red": red}, nil
}

// aceptacion llena los percentiles de segundos desde la creación hasta el primer intento aceptado.
func (r *Repo) aceptacion(ctx context.Context, desde, hasta time.Time, t *Tiempos) error {
	if err := r.Pool.QueryRow(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY s), percentile_cont(0.9) WITHIN GROUP (ORDER BY s), max(s)
		FROM (SELECT extract(epoch FROM min(i.created_at) - c.created_at)::float8 AS s
			FROM comprobantes c JOIN intentos i ON i.comprobante_id=c.id AND i.resultado='aceptado'
			WHERE c.fecha_emision BETWEEN $1 AND $2 GROUP BY c.id, c.created_at) x`, desde, hasta).
		Scan(&t.AceptacionP50, &t.AceptacionP90, &t.AceptacionMax); err != nil {
		return fmt.Errorf("tiempos de aceptación: %w", err)
	}
	return nil
}

// reintentos cuenta los CPE finalizados, los que tuvieron reintentos automáticos y los reprocesados a mano.
func (r *Repo) reintentos(ctx context.Context, desde, hasta time.Time, t *Tiempos) error {
	// Una agregación de los intentos relevantes de los CPE del rango, en vez de dos EXISTS por CPE (1,9 s → 0,4 s en un año).
	if err := r.Pool.QueryRow(ctx, `WITH c AS (SELECT id, estado FROM comprobantes WHERE fecha_emision BETWEEN $1 AND $2),
		r AS (SELECT i.comprobante_id, bool_or(i.resultado IN ('transitorio','ambiguo')) AS reintento,
				bool_or(i.op IN ('reenvio','edicion')) AS reproceso
			FROM intentos i JOIN c ON c.id = i.comprobante_id
			WHERE i.resultado IN ('transitorio','ambiguo') OR i.op IN ('reenvio','edicion') GROUP BY 1)
		SELECT count(*) FILTER (WHERE c.estado IN ('ACEPTADO','RECHAZADO','ERROR','EXCEPCION','DLQ')),
			count(*) FILTER (WHERE r.reintento), count(*) FILTER (WHERE r.reproceso)
		FROM c LEFT JOIN r ON r.comprobante_id = c.id`, desde, hasta).
		Scan(&t.Finalizados, &t.ConReintentos, &t.ConReprocesos); err != nil {
		return fmt.Errorf("reintentos: %w", err)
	}
	return nil
}

// latencia llena los percentiles de duración de send/poll a APISUNAT, por hora real en [desde, fin).
func (r *Repo) latencia(ctx context.Context, desde, fin time.Time, t *Tiempos) error {
	if err := r.Pool.QueryRow(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY duracion_ms), percentile_cont(0.9) WITHIN GROUP (ORDER BY duracion_ms)
		FROM intentos WHERE op IN ('send','poll') AND duracion_ms IS NOT NULL AND created_at >= $1 AND created_at < $2`, desde, fin).
		Scan(&t.LatenciaP50, &t.LatenciaP90); err != nil {
		return fmt.Errorf("latencia de APISUNAT: %w", err)
	}
	return nil
}

// dimension agrupa por una columna fija (origen, tipo o serie; nunca entrada del usuario).
// dimensiones agrupa los CPE del rango por origen, tipo y serie en un solo recorrido (GROUPING SETS).
func (r *Repo) dimensiones(ctx context.Context, desde, hasta time.Time) (origen, tipo, serie []Dimension, err error) {
	rows, err := r.Pool.Query(ctx, `SELECT CASE WHEN GROUPING(origen) = 0 THEN 'origen' WHEN GROUPING(tipo) = 0 THEN 'tipo' ELSE 'serie' END,
		COALESCE(origen, tipo::text, serie::text), count(*), count(*) FILTER (WHERE estado='ACEPTADO'),
		count(*) FILTER (WHERE estado IN ('RECHAZADO','ERROR','EXCEPCION','DLQ'))
		FROM comprobantes WHERE fecha_emision BETWEEN $1 AND $2
		GROUP BY GROUPING SETS ((origen), (tipo), (serie)) ORDER BY 1, 3 DESC, 2`, desde, hasta)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("estadísticas por dimensión: %w", err)
	}
	defer rows.Close()
	origen, tipo, serie = []Dimension{}, []Dimension{}, []Dimension{}
	for rows.Next() {
		var dim string
		var d Dimension
		if err := rows.Scan(&dim, &d.Clave, &d.Emitidos, &d.Aceptados, &d.Fallidos); err != nil {
			return nil, nil, nil, fmt.Errorf("leer dimensión: %w", err)
		}
		switch dim {
		case "origen":
			origen = append(origen, d)
		case "tipo":
			tipo = append(tipo, d)
		default:
			serie = append(serie, d)
		}
	}
	return origen, tipo, serie, rows.Err()
}
