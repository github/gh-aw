//go:build !integration

package bytesnewbufferstringreadonly_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	bytesnewbufferstringreadonly "github.com/github/gh-aw/pkg/linters/bytes-newbufferstring-read-only"
)

func TestAnalyzer(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), bytesnewbufferstringreadonly.Analyzer, "bytesnewbufferstringreadonly")
}
