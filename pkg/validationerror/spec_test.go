//go:build !integration

package validationerror_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSpec_Types_PayloadAndValidationError validates the documented Payload
// fields, accessors, and ValidationError interface.
func TestSpec_Types_PayloadAndValidationError(t *testing.T) {
	payload := validationerror.Payload{
		Field:      "engine",
		Value:      "unknown",
		Reason:     "unsupported engine",
		Suggestion: "Use a supported engine.",
	}

	assert.Equal(t, payload.Field, payload.ValidationField(), "ValidationField()")
	assert.Equal(t, payload.Value, payload.ValidationValue(), "ValidationValue()")
	assert.Equal(t, payload.Reason, payload.ValidationReason(), "ValidationReason()")
	assert.Equal(t, payload.Suggestion, payload.ValidationSuggestion(), "ValidationSuggestion()")

	var target validationerror.ValidationError
	require.ErrorAs(t, &exampleError{Payload: payload}, &target,
		"Payload embedded in an error should implement ValidationError")
}

// TestSpec_Constants_MaxValueLength validates the documented truncation limit.
func TestSpec_Constants_MaxValueLength(t *testing.T) {
	assert.Equal(t, 100, validationerror.MaxValueLength, "MaxValueLength")
}

func TestSpec_PublicAPI_NewPayload(t *testing.T) {
	got := validationerror.NewPayload("engine", "unknown", "unsupported engine", "Use a supported engine.")
	assert.Equal(t, validationerror.Payload{
		Field:      "engine",
		Value:      "unknown",
		Reason:     "unsupported engine",
		Suggestion: "Use a supported engine.",
	}, got)
}

func TestSpec_PublicAPI_FormatFieldError(t *testing.T) {
	value := strings.Repeat("x", validationerror.MaxValueLength+1)
	payload := validationerror.NewPayload("engine", value, "unsupported engine", "Use a supported engine.")
	for _, truncate := range []bool{false, true} {
		wantValue := value
		if truncate {
			wantValue = strings.Repeat("x", validationerror.MaxValueLength-3) + "..."
		}
		want := fmt.Sprintf("Validation failed for field 'engine'\n\nValue: %s\nReason: unsupported engine\nSuggestion: Use a supported engine.", wantValue)
		assert.Equal(t, want, validationerror.FormatFieldError(payload, truncate))
	}
	assert.Equal(t, "Validation failed for field ''\nReason: missing value",
		validationerror.FormatFieldError(validationerror.NewPayload("", "", "missing value", ""), false))
}

// TestSpec_PublicAPI_Format validates the documented message shape, optional
// sections, and value truncation.
func TestSpec_PublicAPI_Format(t *testing.T) {
	t.Run("formats all payload fields", func(t *testing.T) {
		got := validationerror.Format("validation failed", validationerror.Payload{
			Value:      "unknown",
			Reason:     "unsupported engine",
			Suggestion: "Use a supported engine.",
		}, false)
		want := "validation failed\n\nValue: unknown\nReason: unsupported engine\nSuggestion: Use a supported engine."
		assert.Equal(t, want, got)
	})

	t.Run("omits empty optional fields", func(t *testing.T) {
		got := validationerror.Format("validation failed", validationerror.Payload{Reason: "missing value"}, false)
		want := "validation failed\nReason: missing value"
		assert.Equal(t, want, got)
	})

	t.Run("truncates values to MaxValueLength", func(t *testing.T) {
		got := validationerror.Format("validation failed", validationerror.Payload{
			Value:  strings.Repeat("x", validationerror.MaxValueLength+1),
			Reason: "too long",
		}, true)
		wantValue := strings.Repeat("x", validationerror.MaxValueLength-3) + "..."
		want := fmt.Sprintf("validation failed\n\nValue: %s\nReason: too long", wantValue)
		assert.Equal(t, want, got)
	})
}
