// Package uncheckedtypeassertion implements a Go analysis linter that flags
// single-value type assertions x.(T) that may panic at runtime if the dynamic
// type does not match, and where the two-value safe form x.(T) is not used.
package uncheckedtypeassertion

import (
	"golang.org/x/tools/go/analysis"

	"github.com/github/gh-aw/pkg/linters/internal/analyzerutil"
	"github.com/github/gh-aw/pkg/linters/internal/parentmap"
	"github.com/github/gh-aw/pkg/logger"
)

var pkgLog = logger.New("linters:uncheckedtypeassertion")

// Analyzer is the unchecked-type-assertion analysis pass.
var Analyzer = analyzerutil.New("uncheckedtypeassertion", "reports single-value type assertions that may panic if the dynamic type does not match", run, parentmap.Analyzer)

func run(pass *analysis.Pass) (any, error) {
	pkgLog.Printf("analyzing package %s", pass.Pkg.Path())
	return analyzerutil.ForEachTypeAssertion(pass, func(ta analyzerutil.TypeAssertion) {
		// Skip the safe two-value form:  v, ok := x.(T)  or  v, ok = x.(T)
		if _, isTwoValue := ta.TwoValueOKIdent(); isTwoValue {
			return
		}

		t := pass.TypesInfo.TypeOf(ta.Expr.Type)
		if t == nil {
			return
		}
		if ta.IsSuppressed("uncheckedtypeassertion") {
			return
		}

		pkgLog.Printf("flagging unchecked type assertion to %s at %s", t, ta.Pos)
		pass.ReportRangef(
			ta.Expr,
			"type assertion x.(%s) is unchecked and may panic; use the two-value form v, ok := x.(%s) instead",
			t, t,
		)
	})
}
