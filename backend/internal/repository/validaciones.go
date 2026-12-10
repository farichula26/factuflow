package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

type Validacion struct {
	ID            int64
	NumRUC        string
	CodComp       string
	Serie         string
	Numero        string
	FechaEmision  time.Time
	Monto         decimal.Decimal
	EstadoCp      string
	EstadoRuc     string
	CondDomiRuc   string
	Observaciones []string
	Simulado      bool
	CreatedAt     time.Time
}

func (r *Repo) GuardarValidacion(ctx context.Context, v Validacion) (Validacion, error) {
	obs := v.Observaciones
	if obs == nil {
		obs = []string{}
	}
	obsJSON, err := json.Marshal(obs)
	if err != nil {
		return Validacion{}, fmt.Errorf("serializar observaciones: %w", err)
	}
	err = r.Pool.QueryRow(ctx, `INSERT INTO validaciones
		(num_ruc, cod_comp, serie, numero, fecha_emision, monto, estado_cp, estado_ruc, cond_domi_ruc, observaciones, simulado)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING id, created_at`,
		v.NumRUC, v.CodComp, v.Serie, v.Numero, v.FechaEmision, v.Monto,
		v.EstadoCp, v.EstadoRuc, v.CondDomiRuc, obsJSON, v.Simulado).Scan(&v.ID, &v.CreatedAt)
	if err != nil {
		return Validacion{}, fmt.Errorf("guardar validación: %w", err)
	}
	v.Observaciones = obs
	return v, nil
}

func (r *Repo) ListarValidaciones(ctx context.Context, limit int) ([]Validacion, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := r.Pool.Query(ctx, `SELECT id, num_ruc, cod_comp, serie, numero, fecha_emision, monto,
		COALESCE(estado_cp,''), COALESCE(estado_ruc,''), COALESCE(cond_domi_ruc,''), observaciones, simulado, created_at
		FROM validaciones ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("listar validaciones: %w", err)
	}
	defer rows.Close()
	var out []Validacion
	for rows.Next() {
		var v Validacion
		var obsRaw []byte
		if err := rows.Scan(&v.ID, &v.NumRUC, &v.CodComp, &v.Serie, &v.Numero, &v.FechaEmision, &v.Monto,
			&v.EstadoCp, &v.EstadoRuc, &v.CondDomiRuc, &obsRaw, &v.Simulado, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("leer validación: %w", err)
		}
		v.Observaciones = decodeStringList(obsRaw)
		if v.Observaciones == nil {
			v.Observaciones = []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
