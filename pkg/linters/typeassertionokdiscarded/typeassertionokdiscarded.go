// Package typeassertionokdiscarded implements a Go analysis linter that flags
// type assertions in the two-value form where the ok return is explicitly
// discarded via blank identifier, which can silently accept a zero value.
package typeassertionokdiscarded

import (
	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/parentmap"
)

// Analyzer is the type-assertion-ok-discarded analysis pass.
var Analyzer = analyzerutil.New("typeassertionokdiscarded", "reports type assertions using the two-value form where the ok return is explicitly discarded via blank identifier, which can silently accept a zero value", run, parentmap.Analyzer)

func run(pass *analysis.Pass) (any, error) {
	return analyzerutil.ForEachTypeAssertion(pass, func(ta analyzerutil.TypeAssertion) {
		// Only flag two-value assertions where the ok is blank.
		okIdent, isTwoValue := ta.TwoValueOKIdent()
		if !isTwoValue || okIdent.Name != "_" {
			return
		}
		if ta.IsSuppressed("typeassertionokdiscarded") {
			return
		}

		t := pass.TypesInfo.TypeOf(ta.Expr.Type)
		if t == nil {
			return
		}

		pass.ReportRangef(
			ta.Expr,
			"type assertion ok value is explicitly discarded with blank identifier; use single-value form x.(%s) or check the ok value instead",
			t,
		)
	})
}
