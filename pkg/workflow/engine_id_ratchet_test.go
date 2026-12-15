//go:build !integration

package workflow

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEngineIDBranchRatchet(t *testing.T) {
	// Count each literal, including grouped cases and provider names shared with
	// engines. This intentionally conservative count was 132 before consolidation.
	const maxBranches = 53
	engineFile := regexp.MustCompile(`^(engine[_.]|agentic_engine\.|behavior_defined_engine[_.]|(claude|codex|copilot|gemini|agy|pi)_)`)
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	ids := GetGlobalEngineRegistry().GetSupportedEngines()
	var sites []string
	for _, file := range files {
		if engineFile.MatchString(file) || strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		src, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		count := func(expr ast.Expr) {
			if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				id, _ := strconv.Unquote(lit.Value)
				if slices.Contains(ids, id) {
					sites = append(sites, fset.Position(lit.Pos()).String())
				}
			}
		}
		for node := range ast.Preorder(src) {
			switch n := node.(type) {
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					count(n.X)
					count(n.Y)
				}
			case *ast.CaseClause:
				for _, expr := range n.List {
					count(expr)
				}
			}
		}
	}
	t.Logf("%d/%d literal engine comparisons", len(sites), maxBranches)
	require.LessOrEqual(t, len(sites), maxBranches, "Use engine definitions or capabilities; lower the cap when removing branches. Sites: %v", sites)
}
