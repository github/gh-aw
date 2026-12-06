//go:build !integration

package timeurlparseignorederror_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/github/gh-aw/pkg/linters/timeurlparseignorederror"
)

func TestAnalyzer(t *testing.T) {
	t.Parallel()
	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, timeurlparseignorederror.Analyzer, "timeurlparseignorederror")
}
