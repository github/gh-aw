package conditions

import (
	"fmt"

	"github.com/github/gh-aw/pkg/validationerror"
)

// ValidationError describes an invalid condition without compiler-specific metadata.
type ValidationError struct {
	validationerror.Payload
}

func (e *ValidationError) Error() string {
	return validationerror.Format(fmt.Sprintf("Validation failed for field '%s'", e.Field), e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{Payload: validationerror.Payload{
		Field:      field,
		Value:      value,
		Reason:     reason,
		Suggestion: suggestion,
	}}
}
