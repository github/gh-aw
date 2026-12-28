package jobsteps

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

// External decodes the line-based engine API once. Keep each mapping's source
// for unchanged steps, including comments, scalar styles and block scripts.
func External[T ~[]string](blocks []T) List {
	var source strings.Builder
	for _, block := range blocks {
		for _, line := range block {
			source.WriteString(line)
			source.WriteByte('\n')
		}
	}
	if source.Len() == 0 {
		return List{}
	}
	doc, err := parser.ParseBytes([]byte(source.String()), 0)
	if err != nil {
		return List{err: fmt.Errorf("external engine steps: %w", err)}
	}
	if len(doc.Docs) != 1 {
		return List{err: fmt.Errorf("expected one external engine step sequence")}
	}
	sequence, ok := doc.Docs[0].Body.(*ast.SequenceNode)
	if !ok || sequence.IsFlowStyle {
		return List{err: fmt.Errorf("external engine steps must be a sequence")}
	}
	var mappings []map[string]any
	if err := yaml.NodeToValue(sequence, &mappings); err != nil {
		return List{err: fmt.Errorf("external engine steps: %w", err)}
	}
	lines := strings.SplitAfter(source.String(), "\n")
	var list List
	start := 0
	for i, fields := range mappings {
		end := len(lines)
		if i+1 < len(mappings) {
			end = sequence.Entries[i+1].GetToken().Position.Line - 1
		}
		text := strings.Join(lines[start:end], "")
		start = end
		list.Append(AuthoredWithRenderer(fields, func(_ actions.Step, updated map[string]any) (string, error) {
			if reflect.DeepEqual(fields, updated) {
				return text, nil
			}
			return actions.RenderStep(actions.RunStep{}, updated)
		}))
	}
	return list.AsFragment()
}
