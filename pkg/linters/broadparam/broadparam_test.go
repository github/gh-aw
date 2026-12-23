//go:build !integration

package broadparam

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestBaselineOnlyShrinks(t *testing.T) {
	t.Parallel()
	if count := len(strings.Fields(exceptions)); count > 2*1774 {
		t.Fatal("remove new broadparam exceptions")
	}
}

func TestBroadParam(t *testing.T) {
	t.Parallel()
	analyzer := *Analyzer
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		check(pass, "sample.go existing\nsample.go stillNeeded\nsample.go narrowed\nsample.go removed\nsample.go package.callback.func1\nsample.go callbacks.report.func1", false)
		return nil, nil
	}
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow)
}

func TestListFailures(t *testing.T) {
	t.Parallel()
	analyzer := *Analyzer
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		check(pass, "model/sample.go tools\nmodel/sample.go both", true)
		return nil, nil
	}
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow+"/model")
}
