package jobsteps

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

// External shares YAML anchors between callbacks for one job only.
type External[T ~[]string] struct {
	decoder *yaml.Decoder
}

// Steps decodes the line-based engine API once. Keep each mapping's source
// for unchanged steps, including comments, scalar styles and block scripts.
func (external *External[T]) Steps(blocks []T) List {
	return external.Execution(blocks, nil)
}

// Execution attaches launch settings after decoding, preserving the engine's
// comments and scalar layout for unchanged fields.
func (external *External[T]) Execution(blocks []T, decorate func(map[string]any) error) List {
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
	doc, err := parser.ParseBytes([]byte(source.String()), parser.ParseComments)
	if err != nil {
		return List{err: fmt.Errorf("external engine steps: %w", err)}
	}
	if len(doc.Docs) != 1 {
		return List{err: errors.New("expected one external engine step sequence")}
	}
	sequence, ok := doc.Docs[0].Body.(*ast.SequenceNode)
	if !ok || sequence.IsFlowStyle {
		return List{err: errors.New("external engine steps must be a sequence")}
	}
	if external.decoder == nil {
		external.decoder = yaml.NewDecoder(strings.NewReader(""))
	}
	var mappings []map[string]any
	if err := external.decoder.DecodeFromNode(sequence, &mappings); err != nil {
		return List{err: fmt.Errorf("external engine steps: %w", err)}
	}
	lines := strings.SplitAfter(source.String(), "\n")
	var list List
	start := 0
	materializeAliases := false
	for i, fields := range mappings {
		var pinComment string
		if mapping, ok := sequence.Values[i].(*ast.MappingNode); ok {
			for _, pair := range mapping.Values {
				if pair.Key.GetToken().Value != "uses" {
					continue
				}
				comment := pair.Value.GetComment()
				if comment == nil {
					comment = pair.GetComment()
				}
				if comment != nil {
					pinComment = strings.TrimSpace(strings.TrimPrefix(comment.String(), "#"))
				}
			}
		}
		end := len(lines)
		if i+1 < len(mappings) {
			end = sequence.Entries[i+1].GetToken().Position.Line - 1
		}
		text := strings.Join(lines[start:end], "")
		start = end
		aliased := len(ast.Filter(ast.AliasType, sequence.Values[i])) != 0
		anchored := len(ast.Filter(ast.AnchorType, sequence.Values[i])) != 0
		edited := false
		if decorate != nil {
			updated := maps.Clone(fields)
			if err := decorate(updated); err != nil {
				return List{err: err}
			}
			// Launch decoration can remove an anchor used by a later step.
			// Resolve aliases from the original callback before changing it.
			edited = !reflect.DeepEqual(updated, fields)
			if edited && !aliased && !anchored {
				text, err = actions.EditSource(text, []map[string]any{fields}, []map[string]any{updated})
				if err != nil {
					return List{err: fmt.Errorf("editing external engine launch: %w", err)}
				}
			}
			fields = updated
		}
		if ref, ok := fields["uses"].(string); ok && pinComment != "" {
			fields["uses"] = ref + " # " + pinComment
		}
		if edited && anchored {
			materializeAliases = true
		}
		if edited && anchored || aliased && (edited || materializeAliases) {
			list.Append(AuthoredWithRenderer(fields, actions.RenderStep))
			continue
		}
		preserve := aliased || anchored || !edited && !actions.ExternalLayoutChanges(sequence.Values[i])
		blank := strings.HasSuffix(text, "\n\n")
		item := SourceStep(fields, blank, func(_ actions.Step, current map[string]any) (string, error) {
			if reflect.DeepEqual(fields, current) {
				if preserve {
					if blank {
						return strings.TrimSuffix(text, "\n"), nil
					}
					return text, nil
				}
				current = nil
			}
			return actions.RenderExternalStep(text, current)
		})
		item.steps[0].sourceLayout = externalSource
		if aliased {
			item.steps[0].sourceLayout = aliasedSource
		}
		list.Append(item)
	}
	return list.AsFragment()
}

// InstallationFields reads only the external callback's scalar metadata.
// Aliases are resolved when the full job is assembled, not during planning.
func InstallationFields(lines []string) (name, condition, command string) {
	doc, err := parser.ParseBytes([]byte(strings.Join(lines, "\n")), 0)
	if err != nil || len(doc.Docs) != 1 {
		return
	}
	sequence, ok := doc.Docs[0].Body.(*ast.SequenceNode)
	if !ok || len(sequence.Values) == 0 {
		return
	}
	mapping, ok := sequence.Values[0].(*ast.MappingNode)
	if !ok {
		return
	}
	for _, pair := range mapping.Values {
		switch pair.Key.GetToken().Value {
		case "name":
			name = pair.Value.GetToken().Value
		case "if":
			condition = pair.Value.GetToken().Value
		case "run":
			command = pair.Value.String()
		}
	}
	return
}
