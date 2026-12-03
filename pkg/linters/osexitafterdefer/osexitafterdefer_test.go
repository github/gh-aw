//go:build !integration

package osexitafterdefer_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/github/gh-aw/pkg/linters/osexitafterdefer"
)

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), osexitafterdefer.Analyzer, "osexitafterdefer")
}
