//go:build !integration

package ctxutil_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/ctxutil"
)

// TestSpec_PublicAPI_OrBackground validates the documented behavior of
// OrBackground as described in the ctxutil README.md specification.
func TestSpec_PublicAPI_OrBackground(t *testing.T) {
	t.Parallel()
	type key string
	const testKey key = "spec-key"

	t.Run("returns context.Background() when ctx is nil", func(t *testing.T) {
		t.Parallel()
		var nilCtx context.Context

		got := ctxutil.OrBackground(nilCtx)
		assert.NotNil(t, got, "OrBackground should never return a nil context")
		assert.Equal(t, context.Background(), got, "OrBackground should fall back to context.Background() for a nil input")
	})

	t.Run("returns the context unchanged when ctx is non-nil", func(t *testing.T) {
		t.Parallel()
		ctx := context.WithValue(context.Background(), testKey, "value")

		got := ctxutil.OrBackground(ctx)

		assert.Same(t, ctx, got, "OrBackground should return the exact same non-nil context instance")
		assert.Equal(t, "value", got.Value(testKey), "OrBackground should preserve values carried by the input context")
	})

	t.Run("preserves cancellation of the input context", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())

		got := ctxutil.OrBackground(ctx)
		cancel()

		assert.ErrorIs(t, got.Err(), context.Canceled, "OrBackground should not detach the input context from its cancellation")
	})
}

// TestSpec_PublicAPI_StartOperation validates the Public API contracts for
// StartOperation and WithOperationReporter in the ctxutil README.md.
func TestSpec_PublicAPI_StartOperation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		operation string
		err       error
	}{
		{name: "successful operation", operation: "compile workflow"},
		{name: "failed operation", operation: "validate workflow", err: errors.New("spec validation failure")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var started []string
			var completed []error
			ctx := ctxutil.WithOperationReporter(context.Background(), func(operation string) func(error) {
				started = append(started, operation)
				return func(err error) {
					completed = append(completed, err)
				}
			})

			finish := ctxutil.StartOperation(ctx, tt.operation)
			assert.Contains(t, started, tt.operation, "StartOperation should report the supplied operation to the attached observer")
			require.NotNil(t, finish, "StartOperation should return the observer completion callback")
			assert.Empty(t, completed, "completion should wait for the caller to invoke the returned callback")
			finish(tt.err)
			assert.Contains(t, completed, tt.err, "the returned completion callback should receive the supplied operation error, including nil")
		})
	}
}

// SPEC_AMBIGUITY: The README does not define operation-reporting behavior for
// a missing observer, a nil context, or a nil reporter/completion callback.
