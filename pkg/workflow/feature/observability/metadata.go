package observability

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
)

// resolveMetadataReferencesInPlace replaces whole-value
// ${{ github.aw.metadata.<key> }} references in a resolver-owned attribute map
// against rootMetadata without mutating rootMetadata or any caller input map.
func resolveMetadataReferencesInPlace(attrs map[string]string, rootMetadata map[string]any, field string) error {
	if len(attrs) == 0 {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		value := attrs[name]
		if !containsMetadataAccess(value) {
			continue
		}
		scope := "observability.otlp." + field + "." + name
		resolvedVal, err := resolveMetadataValue(value, rootMetadata, scope)
		if err != nil {
			return err
		}
		attrs[name] = resolvedVal
	}
	return nil
}

func resolveMetadataValue(text string, metadata map[string]any, scope string) (string, error) {
	expression, ok := actionslanguageservice.WrappedExpression(text)
	path, reference := actionslanguageservice.Reference(expression)
	if !ok || !reference || len(path) != 4 || !referenceHasPrefix(path, []string{"github", "aw", "metadata"}) {
		return "", fmt.Errorf("%s must be a whole-value reference in the form ${{ github.aw.metadata.<key> }}", scope)
	}
	key := path[3]
	if metadata == nil {
		return "", fmt.Errorf("%s references metadata key %q, but the root workflow has no metadata map", scope, key)
	}
	metadataValue, exists := metadata[key]
	if !exists {
		return "", fmt.Errorf("%s references missing metadata key %q", scope, key)
	}
	resolved, ok := metadataValue.(string)
	if !ok {
		return "", fmt.Errorf("%s references metadata key %q, which must be a string", scope, key)
	}
	if strings.Contains(resolved, "${{") || strings.Contains(resolved, "}}") {
		return "", fmt.Errorf("%s cannot resolve metadata key %q because its value contains GitHub Actions expression delimiters", scope, key)
	}
	return resolved, nil
}

func containsMetadataAccess(value string) bool {
	spans, _ := actionslanguageservice.ExtractExpressions(value)
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil {
			continue
		}
		for _, path := range actionslanguageservice.References(expression) {
			if referenceHasPrefix(path, []string{"github", "aw", "metadata"}) {
				return true
			}
		}
	}
	return false
}

func referenceHasPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i, part := range prefix {
		if !strings.EqualFold(path[i], part) {
			return false
		}
	}
	return true
}
