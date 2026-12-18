package parser

import "github.com/github/gh-aw/pkg/validationerror"

// ValidationError represents an input validation error in parser package checks.
// It embeds validationerror.Payload so callers can uniformly detect structured
// validation errors from any package via errors.As(err, &validationerror.ValidationError).
type ValidationError struct {
	validationerror.Payload
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	return validationerror.FormatFieldError(e.Payload, false)
}

// NewValidationError creates a new parser validation error with context.
func NewValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{Payload: validationerror.NewPayload(field, value, reason, suggestion)}
}
