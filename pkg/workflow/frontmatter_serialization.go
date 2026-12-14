package workflow

// ExtractMapField is a convenience wrapper for extracting map[string]any fields
// from frontmatter. This maintains backward compatibility with existing extraction
// patterns while preserving original types (avoiding JSON conversion which would
// convert all numbers to float64).
//
// Returns an empty map if the key doesn't exist (for backward compatibility).
func ExtractMapField(frontmatter map[string]any, key string) map[string]any {
	// Check if key exists and value is not nil
	value, exists := frontmatter[key]
	if !exists || value == nil {
		frontmatterTypesLog.Printf("Field '%s' not found in frontmatter, returning empty map", key)
		return make(map[string]any)
	}

	// Direct type assertion to preserve original types (especially integers)
	// This avoids JSON marshaling which would convert integers to float64
	if valueMap, ok := value.(map[string]any); ok {
		frontmatterTypesLog.Printf("Extracted map field '%s' with %d entries", key, len(valueMap))
		return valueMap
	}

	// For backward compatibility, return empty map if not a map
	frontmatterTypesLog.Printf("Field '%s' is not a map type, returning empty map", key)
	return make(map[string]any)
}

// ToMap converts FrontmatterConfig back to map[string]any for backward compatibility
// This allows gradual migration from map[string]any to strongly-typed config
func (fc *FrontmatterConfig) ToMap() map[string]any { //nolint:largefunc // Serialization preserves backwards-compatible field ordering.
	frontmatterTypesLog.Printf("Converting FrontmatterConfig to map: name=%s", fc.Name)
	result := make(map[string]any)

	// Core fields
	if fc.Name != "" {
		result["name"] = fc.Name
	}
	if fc.Description != "" {
		result["description"] = fc.Description
	}
	if fc.Intent != "" {
		result["intent"] = fc.Intent
	}
	if fc.Engine != nil {
		result["engine"] = fc.Engine
	}
	if fc.Source != "" {
		result["source"] = fc.Source
	}
	if fc.Redirect != "" {
		result["redirect"] = fc.Redirect
	}
	if fc.TrackerID != "" {
		result["tracker-id"] = fc.TrackerID
	}
	if fc.TimeoutMinutes != nil {
		result["timeout-minutes"] = fc.TimeoutMinutes.ToValue()
	}
	if fc.Strict != nil {
		result["strict"] = *fc.Strict
	}
	if len(fc.Labels) > 0 {
		result["labels"] = fc.Labels
	}
	if fc.GitHubApp != nil {
		result["github-app"] = githubAppConfigToMap(fc.GitHubApp)
	}

	// Event and trigger configuration
	if fc.On != nil {
		result["on"] = fc.On
	}
	if fc.If != "" {
		result["if"] = fc.If
	}

	// Features and secrets
	if fc.Features != nil {
		result["features"] = fc.Features
	}
	if fc.Secrets != nil {
		result["secrets"] = fc.Secrets
	}

	// Execution settings
	if fc.RunName != "" {
		result["run-name"] = fc.RunName
	}
	if fc.Environment != nil {
		result["environment"] = fc.Environment
	}
	if fc.Container != nil {
		result["container"] = fc.Container
	}

	// Import and inclusion
	if fc.Imports != nil {
		result["imports"] = fc.Imports
	}

	// Metadata
	if fc.Metadata != nil {
		result["metadata"] = fc.Metadata
	}

	return result
}

func githubAppConfigToMap(app *GitHubAppConfig) map[string]any {
	result := make(map[string]any)
	if app.AppID != "" {
		result["client-id"] = app.AppID
	}
	if app.PrivateKey != "" {
		result["private-key"] = app.PrivateKey
	}
	if app.IgnoreIfMissing {
		result["ignore-if-missing"] = true
	}
	if app.Owner != "" {
		result["owner"] = app.Owner
	}
	if len(app.Repositories) > 0 {
		repositories := make([]any, 0, len(app.Repositories))
		for _, repository := range app.Repositories {
			repositories = append(repositories, repository)
		}
		result["repositories"] = repositories
	}
	if len(app.Permissions) > 0 {
		permissions := make(map[string]any, len(app.Permissions))
		for permission, level := range app.Permissions {
			permissions[permission] = level
		}
		result["permissions"] = permissions
	}
	return result
}
