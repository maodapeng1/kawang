package application

import "errors"

var (
	ErrDisabled           = errors.New("autoteam integration disabled")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrInvalidInput       = errors.New("invalid input")
	ErrNotFound           = errors.New("not found")
	ErrConflict           = errors.New("conflict")
	ErrAlreadySold        = errors.New("card secret already sold")
	ErrHolderMismatch     = errors.New("registration holder mismatch")
	ErrProductScope          = errors.New("product out of autoteam scope")
	ErrTargetSKUUnavailable  = errors.New("target product has no usable sku")
)