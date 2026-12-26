package parser

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	yamlparser "github.com/goccy/go-yaml/parser"
)

// FrontmatterOption supplies the import context needed to resolve exported constants.
type FrontmatterOption struct {
	baseDir        string
	cache          *ImportCache
	importer       *importQueueItem
	resolvedRemote map[string]string
}

func WithFrontmatterImports(baseDir string, cache *ImportCache) FrontmatterOption {
	return FrontmatterOption{baseDir: baseDir, cache: cache}
}

func validateConstantAnchorScope(source string, options []FrontmatterOption) error {
	root, err := constantFrontmatterNode(source)
	if err != nil {
		return err
	}
	nodes, err := collectConstantNodes(root, source, options, true)
	if err != nil {
		return err
	}
	names := make(map[string]struct{})
	for _, node := range nodes {
		if constants := constantField(node, "constants"); constants != nil {
			if err := checkConstantAnchors(constants, names); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only anchors declared under constants are exported across file boundaries.
// Ordinary YAML anchors remain local to their document.
func parseFrontmatterWithConstants(source string, options []FrontmatterOption, parseErr error) (map[string]any, string, error) {
	root, err := constantFrontmatterNode(source)
	if err != nil {
		return nil, "", parseErr
	}
	orderedNodes, err := collectConstantNodes(root, source, options, false)
	if err != nil {
		return nil, "", err
	}
	var readers []io.Reader
	var definitions strings.Builder
	definitions.WriteString("__gh_aw_constants:\n")
	names := make(map[string]struct{})
	for _, node := range orderedNodes {
		constants := constantField(node, "constants")
		if constants == nil {
			continue
		}
		if err := checkConstantAnchors(constants, names); err != nil {
			return nil, "", err
		}
		readers = append(readers, strings.NewReader(constants.String()))
		definitions.WriteString("  -\n")
		indent := strings.Repeat(" ", constants.GetToken().Position.Column-1)
		for line := range strings.SplitSeq(strings.TrimSuffix(constants.String(), "\n"), "\n") {
			definitions.WriteString("    " + strings.TrimPrefix(line, indent) + "\n")
		}
	}
	if len(readers) == 0 {
		return nil, "", parseErr
	}
	var frontmatter map[string]any
	if err := yaml.NewDecoder(strings.NewReader(source), yaml.ReferenceReaders(readers...)).Decode(&frontmatter); err != nil {
		return nil, "", fmt.Errorf("resolving constants: %w", err)
	}
	return frontmatter, definitions.String() + source, nil
}

func collectConstantNodes(root ast.Node, source string, options []FrontmatterOption, deferMissing bool) ([]ast.Node, error) {
	state := newImportBFSState()
	if len(options) > 0 {
		if options[0].resolvedRemote != nil {
			state.resolvedRemote = options[0].resolvedRemote
		}
		var inputs map[string]any
		if options[0].importer != nil {
			inputs = options[0].importer.inputs
		}
		specs, err := constantImportSpecs(root, source, inputs)
		if err != nil {
			return nil, err
		}
		if options[0].importer == nil {
			for index, spec := range specs {
				if err := seedSingleImportSpec(spec, index, options[0].baseDir, options[0].cache, "", "", state); err != nil {
					if !deferMissing || !errors.Is(err, os.ErrNotExist) {
						return nil, err
					}
				}
			}
		} else {
			for _, spec := range specs {
				if err := enqueueNestedImportEntry(nestedImportEntry{path: spec.Path, inputs: spec.Inputs}, *options[0].importer, options[0].baseDir, options[0].cache, "", "", state); err != nil {
					if !deferMissing || !errors.Is(err, os.ErrNotExist) {
						return nil, err
					}
				}
			}
		}
	}
	nodes := make(map[string]ast.Node)
	priorities := make(map[string]int)
	for len(state.queue) > 0 {
		item := state.queue[0]
		state.queue = state.queue[1:]
		if !strings.HasSuffix(strings.ToLower(item.fullPath), ".md") {
			continue
		}
		content, err := readFileFunc(item.fullPath)
		if err != nil {
			if deferMissing && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading constants from %q: %w", item.importPath, err)
		}
		text, _, err := extractFrontmatterAndBodyText(string(content))
		if err != nil {
			return nil, fmt.Errorf("reading constants from %q: %w", item.importPath, err)
		}
		node, err := constantFrontmatterNode(text)
		if err != nil {
			return nil, fmt.Errorf("reading constants from %q: %w", item.importPath, err)
		}
		nodes[item.fullPath] = node
		priorities[item.fullPath] = item.priority
		state.processedOrder = append(state.processedOrder, item.fullPath)
		state.importPaths[item.fullPath] = item.importPath
		specs, err := constantImportSpecs(node, text, item.inputs)
		if err != nil {
			return nil, err
		}
		for _, spec := range specs {
			entry := nestedImportEntry{path: spec.Path, inputs: spec.Inputs}
			if err := enqueueNestedImportEntry(entry, item, options[0].baseDir, options[0].cache, "", "", state); err != nil {
				if !deferMissing || !errors.Is(err, os.ErrNotExist) {
					return nil, err
				}
			}
		}
	}
	order, err := topologicalSortImports(state.processedOrder, state.dependencies, state.importPaths, priorities, "")
	if err != nil {
		return nil, err
	}
	orderedNodes := make([]ast.Node, 0, len(order)+1)
	for _, path := range order {
		orderedNodes = append(orderedNodes, nodes[path])
	}
	return append(orderedNodes, root), nil
}

func constantFrontmatterNode(source string) (ast.Node, error) {
	if strings.TrimSpace(source) == "" {
		return nil, nil
	}
	file, err := yamlparser.ParseBytes([]byte(strings.ReplaceAll(source, "\u00A0", " ")), 0)
	if err != nil {
		return nil, err
	}
	if len(file.Docs) != 1 {
		return nil, errors.New("constants require a single YAML document")
	}
	return file.Docs[0].Body, nil
}

func constantField(node ast.Node, name string) ast.Node {
	if mapping, ok := node.(*ast.MappingNode); ok {
		for _, field := range mapping.Values {
			if field.Key.GetToken().Value == name {
				return field.Value
			}
		}
	}
	return nil
}

// Import discovery reads paths only. Parameters are validated and substituted by
// the normal import stage, after constant references have become literal values.
func constantImportSpecs(node ast.Node, source string, inputs map[string]any) ([]ImportSpec, error) {
	if frontmatter, err := parseFrontmatterYAML(source); err == nil {
		inputs = applyImportSchemaDefaultsFromFrontmatter(frontmatter, inputs)
		if substituted := substituteImportInputsInContent(source, inputs); substituted != source {
			if parsed, err := parseFrontmatterYAML(substituted); err == nil {
				frontmatter = parsed
			}
		}
		if imports, ok := frontmatter["imports"]; ok {
			return parseImportSpecsFromField(imports)
		}
		return nil, nil
	}
	imports := constantField(node, "imports")
	if imports == nil {
		return nil, nil
	}
	anchors := make(map[string]ast.Node)
	collectImportAnchors(node, anchors)
	imports = resolveImportAlias(imports, anchors)
	if mapping, ok := imports.(*ast.MappingNode); ok {
		imports = constantField(mapping, "aw")
		if imports == nil {
			return nil, nil
		}
		imports = resolveImportAlias(imports, anchors)
	}
	sequence, ok := imports.(*ast.SequenceNode)
	if !ok {
		return nil, errors.New("constant resolution requires literal imports")
	}
	var specs []ImportSpec
	for _, entry := range sequence.Values {
		entry = resolveImportAlias(entry, anchors)
		if _, ok := entry.(*ast.MappingNode); ok {
			path := constantField(entry, "path")
			if path == nil {
				path = constantField(entry, "uses")
			}
			entry = resolveImportAlias(path, anchors)
		}
		path, ok := entry.(*ast.StringNode)
		if !ok || strings.Contains(path.Value, "${{") {
			return nil, errors.New("constant resolution requires literal import paths")
		}
		specs = append(specs, ImportSpec{Path: path.Value})
	}
	return specs, nil
}

func collectImportAnchors(node ast.Node, anchors map[string]ast.Node) {
	switch value := node.(type) {
	case *ast.AnchorNode:
		anchors[value.Name.GetToken().Value] = value.Value
		collectImportAnchors(value.Value, anchors)
	case *ast.MappingNode:
		for _, field := range value.Values {
			collectImportAnchors(field.Value, anchors)
		}
	case *ast.SequenceNode:
		for _, entry := range value.Values {
			collectImportAnchors(entry, anchors)
		}
	case *ast.TagNode:
		collectImportAnchors(value.Value, anchors)
	}
}

func resolveImportAlias(node ast.Node, anchors map[string]ast.Node) ast.Node {
	seen := make(map[string]struct{})
	for {
		switch value := node.(type) {
		case *ast.AnchorNode:
			node = value.Value
		case *ast.AliasNode:
			name := value.Value.GetToken().Value
			if _, duplicate := seen[name]; duplicate {
				return nil
			}
			seen[name] = struct{}{}
			node = anchors[name]
		default:
			return node
		}
	}
}

func checkConstantAnchors(node ast.Node, names map[string]struct{}) error {
	switch value := node.(type) {
	case *ast.AnchorNode:
		name := value.Name.GetToken().Value
		if _, exists := names[name]; exists {
			return fmt.Errorf("duplicate constant anchor %q; use a unique anchor name across imports", name)
		}
		names[name] = struct{}{}
		return checkConstantAnchors(value.Value, names)
	case *ast.MappingNode:
		for _, field := range value.Values {
			if strings.Contains(field.Key.GetToken().Value, "${{") {
				return errors.New("constants must be compile-time literals, not ${{ }} expressions")
			}
			if err := checkConstantAnchors(field.Value, names); err != nil {
				return err
			}
		}
	case *ast.SequenceNode:
		for _, entry := range value.Values {
			if err := checkConstantAnchors(entry, names); err != nil {
				return err
			}
		}
	case *ast.StringNode:
		if strings.Contains(value.Value, "${{") {
			return errors.New("constants must be compile-time literals, not ${{ }} expressions")
		}
	case *ast.LiteralNode:
		return checkConstantAnchors(value.Value, names)
	case *ast.TagNode:
		return checkConstantAnchors(value.Value, names)
	}
	return nil
}

func validateConstants(frontmatter map[string]any) error {
	value, exists := frontmatter["constants"]
	if !exists {
		return nil
	}
	constants, ok := value.(map[string]any)
	if !ok {
		return errors.New("constants must be a mapping of compile-time literals")
	}
	if constantValueContainsExpression(constants) {
		return errors.New("constants must be compile-time literals, not ${{ }} expressions")
	}
	return nil
}

func constantValueContainsExpression(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, "${{")
	case map[string]any:
		for key, item := range value {
			if strings.Contains(key, "${{") || constantValueContainsExpression(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(value, constantValueContainsExpression)
	}
	return false
}
