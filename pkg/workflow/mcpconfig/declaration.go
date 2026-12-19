// Package mcpconfig reads custom MCP declarations without compiling a workflow.
package mcpconfig

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/model"
)

// DecodeInventory keeps non-map entries as nil, including explicit refusals.
func DecodeInventory(servers map[string]any) map[string]*model.MCPServerConfig {
	inventory := make(map[string]*model.MCPServerConfig, len(servers))
	for name, value := range servers {
		if config, ok := value.(map[string]any); ok {
			parsed := ReadDeclaration(config)
			inventory[name] = &parsed
		} else {
			inventory[name] = nil
		}
	}
	return inventory
}

// ReadDeclaration preserves custom fields for discovery and inspection without
// imposing connection restrictions or applying transport defaults.
func ReadDeclaration(val any) model.MCPServerConfig { //nolint:largefunc // Existing custom MCP parsing remains centralized.
	config := model.MCPServerConfig{
		CustomFields: make(map[string]any),
	}

	// If val is nil, return empty config
	if val == nil {
		return config
	}

	// If it's not a map, store it as a custom field
	configMap, ok := val.(map[string]any)
	if !ok {
		config.CustomFields["value"] = val
		return config
	}

	fields := MapToolConfig(configMap)
	config.Command, _ = fields.GetString("command")
	config.Mode, _ = fields.GetString("mode")
	config.Type, _ = fields.GetString("type")
	config.URL, _ = fields.GetString("url")
	config.CACertFile, _ = fields.GetString("ca-cert-file")
	config.Container, _ = fields.GetString("container")
	config.Entrypoint, _ = fields.GetString("entrypoint")
	config.Env, _ = fields.GetStringMap("env")
	config.Headers, _ = fields.GetStringMap("headers")
	switch version := configMap["version"].(type) {
	case string:
		config.Version = version
	case int, int64, uint, uint64:
		config.Version = fmt.Sprint(version)
	case float64:
		config.Version = fmt.Sprintf("%.0f", version)
	}

	// Preserve extensions and non-string payloads the typed descriptor cannot represent.
	lists := map[string]*[]string{
		"args": &config.Args, "toolsets": &config.Toolsets,
		"entrypointArgs": &config.EntrypointArgs, "mounts": &config.Mounts,
	}
	for key, value := range configMap {
		if target, found := lists[key]; found {
			*target, _ = fields.GetStringArray(key)
			if items, ok := value.([]any); ok && len(items) == len(*target) {
				continue
			}
		}
		switch key {
		case "command", "mode", "type", "version", "url", "ca-cert-file", "container", "entrypoint":
			if s, ok := value.(string); ok && s != "" {
				continue
			}
		case "env":
			if env, ok := value.(map[string]any); ok && len(env) == len(config.Env) {
				continue
			}
		case "headers":
			if headers, ok := value.(map[string]any); ok && len(headers) == len(config.Headers) {
				continue
			}
		}
		config.CustomFields[key] = value
	}

	return config
}
