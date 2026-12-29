//go:build !integration

package uasdtw_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/uasdtw"
)

// TestSpec_PublicAPI_CompareUsage checks that the README example compiles
// against the public API.
func TestSpec_PublicAPI_CompareUsage(t *testing.T) {
	// SPEC_AMBIGUITY: The README does not provide concrete inputs or an
	// expected result for exercising this example.
	compare := func(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
		return uasdtw.Compare(ctx, left, right, "full", uasdtw.Options{
			IncludePath: true,
		})
	}
	require.NotNil(t, compare, "the documented Compare example must be usable")
}
