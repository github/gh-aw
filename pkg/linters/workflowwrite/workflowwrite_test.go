//go:build !integration

package workflowwrite

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestWorkflowWrite(t *testing.T) {
	t.Parallel()
	analysistest.Run(t, analysistest.TestData(), Analyzer, workflow)
}
