package actions

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// EngineMapping exposes the fields without detaching the source anchor.
func EngineMapping(node ast.Node) map[string]*ast.MappingValueNode {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		node = anchor.Value
	}
	return sourceMapping(node)
}

// OverrideEngineAction updates only existing action fields in a public engine
// callback. Keep the renderer's pin comments and input scalar styles.
func OverrideEngineAction(lines, overrides []string) ([]string, error) {
	first := func(lines []string) (*ast.File, map[string]*ast.MappingValueNode, error) {
		file, doc, err := sourceSyntax(strings.Join(lines, "\n"))
		if err != nil {
			return nil, nil, err
		}
		seq, ok := doc.Body.(*ast.SequenceNode)
		if !ok || len(seq.Values) == 0 {
			return nil, nil, errors.New("expected an engine action sequence")
		}
		return file, EngineMapping(seq.Values[0]), nil
	}
	file, target, err := first(lines)
	if err != nil {
		return nil, err
	}
	_, changes, err := first(overrides)
	if err != nil {
		return nil, err
	}
	if dst, src := target["uses"], changes["uses"]; dst != nil && src != nil {
		dst.Value = src.Value
	}
	if dst, src := target["with"], changes["with"]; dst != nil && src != nil {
		inputs := EngineMapping(dst.Value)
		for key, input := range EngineMapping(src.Value) {
			if original := inputs[key]; original != nil {
				original.Value = input.Value
			}
		}
	}
	return strings.Split(strings.TrimSuffix(file.String(), "\n"), "\n"), nil
}

// EditSource applies semantic YAML changes using the same source-preserving
// syntax merger as the Actions AST. It also supports AW frontmatter mappings.
func EditSource(content string, before, after any) (string, error) {
	oldYAML, err := snapshotSourceEditValue(before)
	if err != nil {
		return "", err
	}
	newYAML, err := snapshotSourceEditValue(after)
	if err != nil {
		return "", err
	}
	source := &workflowSource{text: content, lowered: oldYAML}
	return source.emitWithValidation(newYAML, func(content, expected string) error {
		actual, err := snapshotYAMLSource(content)
		if err != nil {
			return err
		}
		wanted, err := snapshotYAMLSource(expected)
		if err != nil {
			return err
		}
		if actual != wanted {
			return errors.New("edited YAML source does not match the requested AST")
		}
		return nil
	})
}

func snapshotSourceEditValue(value any) (string, error) {
	// Retain block-style mappings and plain keys for inserted syntax, but quote
	// multiline scalars so the block encoder cannot discard suffix whitespace.
	content, err := yaml.MarshalWithOptions(value, yaml.CustomMarshaler[string](func(text string) ([]byte, error) {
		if strings.ContainsAny(text, "\r\n") {
			return json.Marshal(text)
		}
		return yaml.Marshal(text)
	}))
	if err != nil {
		return "", fmt.Errorf("serializing YAML source snapshot: %w", err)
	}
	return string(content), nil
}

func snapshotYAMLSource(content string) (string, error) {
	var value any
	if err := yaml.Unmarshal([]byte(content), &value); err != nil {
		return "", fmt.Errorf("validating edited YAML source: %w", err)
	}
	return snapshotYAMLValue(value)
}
