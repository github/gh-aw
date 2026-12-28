//go:build !integration

package stepyaml

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestStepYAML(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), Analyzer, workflow, workflow+"/apptoken", workflow+"/lint")
}
