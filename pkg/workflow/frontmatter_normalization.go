package workflow

import "maps"

// normalizeFrontmatterConfig adapts schema-valid shorthands for typed JSON
// unmarshaling without changing the raw frontmatter used by other compiler paths.
func normalizeFrontmatterConfig(frontmatter map[string]any) map[string]any {
	normalized := maps.Clone(frontmatter)
	normalizeTriggerShorthand(normalized)
	normalizeToolsShorthands(normalized)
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

func normalizeToolsShorthands(frontmatter map[string]any) {
	tools, ok := frontmatter["tools"].(map[string]any)
	if !ok {
		return
	}
	normalized := maps.Clone(tools)
	changed := false
	for name, value := range normalized {
		switch name {
		case "github":
			if enabled, ok := value.(bool); ok {
				if enabled {
					normalized[name] = map[string]any{}
				} else {
					normalized[name] = nil
				}
				changed = true
				continue
			}
			if mode, ok := value.(string); ok {
				normalized[name] = map[string]any{"mode": mode}
				changed = true
			}
		case "bash", "edit":
			if enabled, ok := value.(bool); ok {
				if enabled {
					normalized[name] = map[string]any{}
				} else {
					normalized[name] = nil
				}
				changed = true
			}
		}
	}
	if changed {
		frontmatter["tools"] = normalized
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
