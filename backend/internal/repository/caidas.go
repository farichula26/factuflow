package repository

import (
	"context"
	"fmt"
	"time"
)

// Caida es un periodo en que APISUNAT no respondió; Fin nil = en curso.
type Caida struct {
	Inicio time.Time
	Fin    *time.Time
}

// AbrirCaida registra el inicio de una caída si no hay otra abierta.
func (r *Repo) AbrirCaida(ctx context.Context, inicio time.Time) error {
	if _, err := r.Pool.Exec(ctx, `INSERT INTO caidas_apisunat (inicio)
		SELECT $1 WHERE NOT EXISTS (SELECT 1 FROM caidas_apisunat WHERE fin IS NULL)`, inicio); err != nil {
		return fmt.Errorf("abrir caída: %w", err)
	}
	return nil
}

// CerrarCaida cierra las caídas abiertas.
func (r *Repo) CerrarCaida(ctx context.Context, fin time.Time) error {
	if _, err := r.Pool.Exec(ctx, `UPDATE caidas_apisunat SET fin=$1 WHERE fin IS NULL`, fin); err != nil {
		return fmt.Errorf("cerrar caída: %w", err)
	}
	return nil
}

// Caidas devuelve las caídas que se solapan con [desde, hasta), la más antigua primero.
func (r *Repo) Caidas(ctx context.Context, desde, hasta time.Time) ([]Caida, error) {
	rows, err := r.Pool.Query(ctx, `SELECT inicio, fin FROM caidas_apisunat
		WHERE inicio < $2 AND (fin IS NULL OR fin > $1) ORDER BY inicio`, desde, hasta)
	if err != nil {
		return nil, fmt.Errorf("listar caídas: %w", err)
	}
	defer rows.Close()
	out := []Caida{}
	for rows.Next() {
		var c Caida
		if err := rows.Scan(&c.Inicio, &c.Fin); err != nil {
			return nil, fmt.Errorf("leer caída: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
