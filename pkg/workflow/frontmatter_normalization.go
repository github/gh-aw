package workflow

import "maps"

// normalizeFrontmatterConfig adapts schema-valid shorthands for typed JSON
// unmarshaling without changing the raw frontmatter used by other compiler paths.
func normalizeFrontmatterConfig(frontmatter map[string]any) map[string]any {
	normalized := maps.Clone(frontmatter)
	normalizeTriggerShorthand(normalized)
	normalizePermissionsShorthand(normalized)
	normalizeStringObjectShorthands(normalized)
	if isOTLPDisabled(frontmatter) {
		obs := maps.Clone(extractRawObservabilityMap(frontmatter))
		delete(obs, "otlp")
		normalized["observability"] = obs
	}
	return normalized
}

func normalizeTriggerShorthand(frontmatter map[string]any) {
	if trigger, ok := frontmatter["on"].(string); ok {
		frontmatter["on"] = map[string]any{trigger: nil}
	}
}

func normalizePermissionsShorthand(frontmatter map[string]any) {
	permission, ok := frontmatter["permissions"].(string)
	if ok {
		frontmatter["permissions"] = map[string]any{permission: permission}
	}
}

func normalizeStringObjectShorthands(frontmatter map[string]any) {
	if network, ok := frontmatter["network"].(string); ok {
		frontmatter["network"] = map[string]any{"allowed": []any{network}}
	}
	if environment, ok := frontmatter["environment"].(string); ok {
		frontmatter["environment"] = map[string]any{"name": environment}
	}
	if concurrency, ok := frontmatter["concurrency"].(string); ok {
		frontmatter["concurrency"] = map[string]any{"group": concurrency}
	}
	if container, ok := frontmatter["container"].(string); ok {
		frontmatter["container"] = map[string]any{"image": container}
	}
}
