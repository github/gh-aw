//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// TestSpec_PublicAPI_Compare checks that the README usage example compiles.
// SPEC_AMBIGUITY: The README does not define a valid event envelope or an
// expected comparison result, so the example cannot assert runtime behavior.
func TestSpec_PublicAPI_Compare(t *testing.T) {
	tests := []struct {
		name    string
		compare func(context.Context, []uas.Event, []uas.Event) (uasdtw.Result, error)
	}{
		{
			name: "documented full profile usage",
			compare: func(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
				return uasdtw.Compare(ctx, left, right, "full", uasdtw.Options{
					IncludePath: true,
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotNil(t, tt.compare, "the documented Compare example should be available")
		})
	}
}
