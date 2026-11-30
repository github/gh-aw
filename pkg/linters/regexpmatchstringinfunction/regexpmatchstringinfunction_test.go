//go:build !integration

package regexpmatchstringinfunction_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/github/gh-aw/pkg/linters/regexpmatchstringinfunction"
)

func TestAnalyzer(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), regexpmatchstringinfunction.Analyzer, "regexpmatchstringinfunction")
}
