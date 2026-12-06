package aw

import (
	"strings"

	"github.com/goccy/go-yaml/ast"
	yamlparser "github.com/goccy/go-yaml/parser"
)

// Decoded documents have snapshot values, but constant anchors are a public
// interface for importing workflows. Preserve their names when emitting edits.
func preserveConstantAnchors(encoded []byte, sourceLines []string) ([]byte, error) {
	before, err := yamlparser.ParseBytes([]byte(strings.Join(sourceLines, "\n")), 0)
	if err != nil {
		return nil, err
	}
	after, err := yamlparser.ParseBytes(encoded, 0)
	if err != nil {
		return nil, err
	}
	if len(before.Docs) == 0 || len(after.Docs) == 0 {
		return encoded, nil
	}
	source := documentMappingField(before.Docs[0].Body, "constants")
	target := documentMappingField(after.Docs[0].Body, "constants")
	if source == nil || target == nil {
		return encoded, nil
	}
	target.Value = restoreConstantAnchors(source.Value, target.Value)
	return []byte(after.String()), nil
}

func documentMappingField(node ast.Node, name string) *ast.MappingValueNode {
	if mapping, ok := node.(*ast.MappingNode); ok {
		for _, field := range mapping.Values {
			if field.Key.GetToken().Value == name {
				return field
			}
		}
	}
	return nil
}

func restoreConstantAnchors(source, target ast.Node) ast.Node {
	switch value := source.(type) {
	case *ast.AnchorNode:
		value.AddColumn(target.GetToken().Position.Column - value.GetToken().Position.Column)
		value.Value = restoreConstantAnchors(value.Value, target)
		return value
	case *ast.MappingNode:
		for _, field := range value.Values {
			if replacement := documentMappingField(target, field.Key.GetToken().Value); replacement != nil {
				replacement.Value = restoreConstantAnchors(field.Value, replacement.Value)
			}
		}
	case *ast.SequenceNode:
		if replacement, ok := target.(*ast.SequenceNode); ok {
			for index, entry := range replacement.Values {
				if index >= 0 && index < len(value.Values) {
					replacement.Values[index] = restoreConstantAnchors(value.Values[index], entry)
				}
			}
		}
	}
	return target
}
