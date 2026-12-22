//go:build !integration

package stepyaml

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestStepYAML(t *testing.T) {
	t.Parallel()
	analyzer := *Analyzer
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		check(pass, "step sample.go duplicate 61e8ffc590edb2be", "job removed.go old 1234")
		return nil, nil
	}
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow)
}
