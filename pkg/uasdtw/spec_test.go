//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// TestSpec_PublicAPI_CompareExample checks that the README example compiles
// with both documented options for a full comparison.
// SPEC_AMBIGUITY: The README does not define a valid event envelope or expected
// result, so this test cannot invoke the example with specified inputs.
func TestSpec_PublicAPI_CompareExample(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options uasdtw.Options
	}{
		{name: "full with path", options: uasdtw.Options{IncludePath: true}},
		{name: "full with shared path", options: uasdtw.Options{IncludePath: true, Shared: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compare := func(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
				return uasdtw.Compare(ctx, left, right, "full", tt.options)
			}
			assert.NotNil(t, compare, "the documented comparison example must have a usable function signature")
		})
	}
}
