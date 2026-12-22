//go:build !integration

package stepyaml

import (
	"strings"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestBaselineOnlyShrinks(t *testing.T) {
	t.Parallel()
	for _, list := range []struct {
		name string
		text string
		max  int
	}{
		{"steps", steps, 1830},
		{"jobs", jobs, 58},
	} {
		if count := strings.Count(list.text, "\n"); count > list.max {
			t.Errorf("%s: %d exceptions exceed the original %d; convert the new writer instead", list.name, count, list.max)
		}
	}
}

func TestStepYAML(t *testing.T) {
	t.Parallel()
	analyzer := *Analyzer
	analyzer.Run = func(pass *analysis.Pass) (any, error) {
		check(pass, "step sample.go duplicate 61e8ffc590edb2be", "job removed.go old 1234")
		return nil, nil
	}
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow)
	analysistest.Run(t, analysistest.TestData(), &analyzer, workflow+"/apptoken")
}
