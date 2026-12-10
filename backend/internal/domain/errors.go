package domain

import "errors"

var (
	ErrValidacion     = errors.New("validación")
	ErrSerieBloqueada = errors.New("serie bloqueada")
	ErrEstadoInvalido = errors.New("estado inválido para la operación")
	ErrNoEncontrado   = errors.New("no encontrado")
)
