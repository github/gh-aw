package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
)

func mergeImportedCaches(frontmatter map[string]any, frontmatters []parser.ImportedFrontmatter) (string, error) {
	var caches []any
	hasImportedCache := false
	for _, imported := range frontmatters {
		rawCache, exists := imported.Frontmatter["cache"]
		if !exists {
			continue
		}
		if emptyMap, ok := rawCache.(map[string]any); ok && len(emptyMap) == 0 {
			continue
		}
		hasImportedCache = true
		var err error
		caches, err = appendCacheConfig(caches, rawCache)
		if err != nil {
			return "", fmt.Errorf("invalid imported cache configuration: %w", err)
		}
	}
	if !hasImportedCache {
		return renderTopLevelYAMLSection(frontmatter, "cache"), nil
	}
	if mainCache, exists := frontmatter["cache"]; exists {
		var err error
		caches, err = appendCacheConfig(caches, mainCache)
		if err != nil {
			return "", fmt.Errorf("invalid main cache configuration: %w", err)
		}
	}
	if len(caches) > 0 {
		return renderTopLevelYAMLSection(map[string]any{"cache": caches}, "cache"), nil
	}
	return renderTopLevelYAMLSection(frontmatter, "cache"), nil
}

func appendCacheConfig(caches []any, config any) ([]any, error) {
	switch value := config.(type) {
	case map[string]any:
		return append(caches, value), nil
	case []any:
		for _, entry := range value {
			if _, ok := entry.(map[string]any); !ok {
				return nil, fmt.Errorf("expected cache entry object, got %T", entry)
			}
			caches = append(caches, entry)
		}
		return caches, nil
	default:
		return nil, fmt.Errorf("expected cache object or array, got %T", config)
	}
}
