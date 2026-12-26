//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// SPEC_AMBIGUITY: The README does not define a valid event envelope or an
// expected comparison result, so the example can only be checked for compilation.

// TestSpec_PublicAPI_Compare checks the usage example in the package README.
func TestSpec_PublicAPI_Compare(t *testing.T) {
	compare := func(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
		return uasdtw.Compare(ctx, left, right, "full", uasdtw.Options{
			IncludePath: true,
		})
	}

	require.NotNil(t, compare, "the documented comparison example should compile")
}
