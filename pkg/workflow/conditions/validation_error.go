package conditions

import (
	"github.com/github/gh-aw/pkg/validationerror"
)

// ValidationError describes an invalid condition without compiler-specific metadata.
type ValidationError struct {
	validationerror.FieldError
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{FieldError: validationerror.NewFieldError(field, value, reason, suggestion)}
}
