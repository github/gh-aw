//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// TestSpec_PublicAPI_Compare checks that the README example compiles.
// SPEC_AMBIGUITY: The README does not define a valid event envelope or an
// expected comparison result, so it cannot establish a behavioral assertion.
func TestSpec_PublicAPI_Compare(t *testing.T) {
	_ = func(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
		return uasdtw.Compare(ctx, left, right, "full", uasdtw.Options{
			IncludePath: true,
		})
	}
	t.Skip("the README does not define a valid event envelope or expected result")
}
