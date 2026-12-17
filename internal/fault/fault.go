package fault

import "errors"

var (
	ErrInvalid             = errors.New("invalid_request")
	ErrNotFound            = errors.New("not_found")
	ErrConflict            = errors.New("conflict")
	ErrUnavailable         = errors.New("temporarily_unavailable")
	ErrProviderUnavailable = errors.New("provider_unavailable")
	ErrProviderError       = errors.New("provider_error")
)
