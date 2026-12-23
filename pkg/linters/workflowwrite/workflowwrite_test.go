//go:build !integration

package workflowwrite

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestWorkflowWrite(t *testing.T) {
	t.Parallel()
	if count := len(strings.Fields(writes)) / 4; count > 239 {
		t.Fatalf("%d writes exceed the original 239; return a result instead", count)
	}
	analyzer := *Analyzer
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		return nil, check(pass, "write removed.go old 1234\nwrite sample.go duplicate aaa2846d798f8b94")
	}
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow)
}
