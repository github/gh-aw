package jobsteps

import (
	"fmt"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"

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
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(source.String()), &doc); err != nil {
		return List{err: fmt.Errorf("external engine steps: %w", err)}
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.SequenceNode {
		return List{err: fmt.Errorf("external engine steps must be a sequence")}
	}
	lines := strings.SplitAfter(source.String(), "\n")
	nodes := doc.Content[0].Content
	var list List
	start := 0
	for i, node := range nodes {
		var fields map[string]any
		if err := node.Decode(&fields); err != nil {
			return List{err: fmt.Errorf("external engine step %d: %w", i+1, err)}
		}
		end := len(lines)
		if i+1 < len(nodes) {
			end = nodes[i+1].Line - 1
			for end > start && !strings.HasPrefix(strings.TrimSpace(lines[end]), "-") {
				end--
			}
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
