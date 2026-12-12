package workflow

import "maps"

// normalizeFrontmatterConfig adapts schema-valid shorthands for typed JSON
// unmarshaling without changing the raw frontmatter used by other compiler paths.
func normalizeFrontmatterConfig(frontmatter map[string]any) map[string]any {
	normalized := maps.Clone(frontmatter)
	normalizeTriggerShorthand(normalized)
	normalizeStringObjectShorthands(normalized)
	return normalized
}

func normalizeTriggerShorthand(frontmatter map[string]any) {
	if trigger, ok := frontmatter["on"].(string); ok {
		frontmatter["on"] = map[string]any{trigger: nil}
	}
}

func normalizeStringObjectShorthands(frontmatter map[string]any) {
	if environment, ok := frontmatter["environment"].(string); ok {
		frontmatter["environment"] = map[string]any{"name": environment}
	}
	if container, ok := frontmatter["container"].(string); ok {
		frontmatter["container"] = map[string]any{"image": container}
	}
}
