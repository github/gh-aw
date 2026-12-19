package mcpconfig

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/types"
)

var mcpCustomLog = logger.New("workflow:mcp-config-custom")

// validateMCPKnownProperties checks that all keys in toolConfig are in the known set.
func validateMCPKnownProperties(toolConfig map[string]any, toolName string) error {
	knownProperties := map[string]struct{}{
		"type":           {},
		"mode":           {},
		"command":        {},
		"container":      {},
		"version":        {},
		"args":           {},
		"entrypoint":     {},
		"entrypointArgs": {},
		"mounts":         {},
		"env":            {},
		"proxy-args":     {},
		"url":            {},
		"headers":        {},
		"auth":           {},
		"ca-cert-file":   {},
		"registry":       {},
		"allowed":        {},
		"toolsets":       {},
		"required":       {},
	}
	for key := range toolConfig {
		if !setutil.Contains(knownProperties, key) {
			mcpCustomLog.Printf("Unknown property '%s' in MCP config for tool '%s'", key, toolName)
			validProps := sliceutil.SortedKeys(knownProperties)
			return fmt.Errorf(
				"unknown property '%s' in MCP configuration for tool '%s'. Valid properties are: %s. "+
					"Example:\nmcp-servers:\n  %s:\n    command: \"npx @my/tool\"\n    args: [\"--port\", \"3000\"]",
				key, toolName, strings.Join(validProps, ", "), toolName)
		}
	}
	return nil
}

// resolveMCPType determines the MCP server type from explicit or inferred fields.
func resolveMCPType(config MapToolConfig, toolName string) (string, error) {
	if typeStr, hasType := config.GetString("type"); hasType {
		mcpCustomLog.Printf("MCP type explicitly set to: %s", typeStr)
		if typeStr == "local" {
			return "stdio", nil
		}
		return typeStr, nil
	}
	mcpCustomLog.Print("No explicit MCP type, inferring from fields")
	if _, hasURL := config.GetString("url"); hasURL {
		mcpCustomLog.Printf("Inferred MCP type as http (has url field)")
		return "http", nil
	}
	if _, hasCommand := config.GetString("command"); hasCommand {
		mcpCustomLog.Printf("Inferred MCP type as stdio (has command field)")
		return "stdio", nil
	}
	if _, hasContainer := config.GetString("container"); hasContainer {
		mcpCustomLog.Printf("Inferred MCP type as stdio (has container field)")
		return "stdio", nil
	}
	mcpCustomLog.Printf("Unable to determine MCP type for tool '%s': missing type, url, command, or container", toolName)
	return "", fmt.Errorf(
		"unable to determine MCP type for tool '%s': missing type, url, command, or container. "+
			"Must specify one of: 'type' (stdio/http), 'url' (for HTTP MCP), 'command' (for command-based), or 'container' (for Docker-based). "+
			"Example:\nmcp-servers:\n  %s:\n    command: \"npx @my/tool\"\n    args: [\"--port\", \"3000\"]",
		toolName, toolName)
}

// extractMCPStdioFields populates stdio-specific fields on result.
func extractMCPStdioFields(config MapToolConfig, result *parser.RegistryMCPServerConfig) {
	if command, ok := config.GetString("command"); ok {
		result.Command = command
	}
	if container, ok := config.GetString("container"); ok {
		result.Container = container
	}
	if version, ok := config.GetString("version"); ok {
		result.Version = version
	}
	if args, ok := config.GetStringArray("args"); ok {
		result.Args = args
	}
	if entrypoint, ok := config.GetString("entrypoint"); ok {
		result.Entrypoint = entrypoint
	}
	if entrypointArgs, ok := config.GetStringArray("entrypointArgs"); ok {
		result.EntrypointArgs = entrypointArgs
	}
	if mounts, ok := config.GetStringArray("mounts"); ok {
		result.Mounts = mounts
	}
	if env, ok := config.GetStringMap("env"); ok {
		result.Env = env
	}
	if proxyArgs, ok := config.GetStringArray("proxy-args"); ok {
		result.ProxyArgs = proxyArgs
	}
}

// extractMCPHTTPFields populates HTTP-specific fields on result.
func extractMCPHTTPFields(config MapToolConfig, toolName string, result *parser.RegistryMCPServerConfig) error {
	if url, hasURL := config.GetString("url"); hasURL {
		result.URL = url
	} else {
		mcpCustomLog.Printf("HTTP MCP tool '%s' missing required 'url' field", toolName)
		return fmt.Errorf(
			"http MCP tool '%s' missing required 'url' field. HTTP MCP servers must specify a URL endpoint. "+
				"Example:\nmcp-servers:\n  %s:\n    type: http\n    url: \"https://api.example.com/mcp\"\n    headers:\n      Authorization: \"****** secrets.API_KEY }}\"",
			toolName, toolName)
	}
	if headers, ok := config.GetStringMap("headers"); ok {
		result.Headers = headers
	}
	if authVal, hasAuth := config.GetAny("auth"); hasAuth {
		if authCfg, ok := authVal.(*types.MCPAuthConfig); ok {
			result.Auth = authCfg
		} else {
			auth, err := parser.ParseMCPAuthConfig(authVal, toolName)
			if err != nil {
				return err
			}
			result.Auth = auth
		}
	}
	return nil
}

// postProcessMCPConfig applies auto-container assignment and version merging for stdio configs.
func postProcessMCPConfig(result *parser.RegistryMCPServerConfig) {
	if result.Type == "stdio" && result.Container == "" && result.Command != "" {
		if containerConfig := getWellKnownContainer(result.Command); containerConfig != nil {
			mcpCustomLog.Printf("Auto-assigning container for command '%s': %s", result.Command, containerConfig.Image)
			result.Container = containerConfig.Image
			result.Entrypoint = containerConfig.Entrypoint
			// The command becomes the container entrypoint; original args become entrypointArgs.
			// Do NOT prepend the command to entrypointArgs — the entrypoint field already carries it.
			result.EntrypointArgs = result.Args
			result.Args = nil
			result.Command = ""
		}
	}
	// Combine container and version into a single image reference.
	if result.Type == "stdio" && result.Container != "" && result.Version != "" {
		result.Container = result.Container + ":" + result.Version
		result.Version = ""
	}
}

// DecodeConnection checks server properties and prepares transport settings for startup.
func DecodeConnection(toolConfig map[string]any, toolName string) (*parser.RegistryMCPServerConfig, error) {
	mcpCustomLog.Printf("Extracting MCP config for tool: %s", toolName)

	config := MapToolConfig(toolConfig)
	result := &parser.RegistryMCPServerConfig{
		BaseMCPServerConfig: types.BaseMCPServerConfig{
			Env:     make(map[string]string),
			Headers: make(map[string]string),
		},
		Name: toolName,
	}

	if err := validateMCPKnownProperties(toolConfig, toolName); err != nil {
		return nil, err
	}

	mcpType, err := resolveMCPType(config, toolName)
	if err != nil {
		return nil, err
	}
	result.Type = mcpType
	result.CACertFile, err = parser.ParseMCPCACertFile(toolConfig, result.Type, toolName)
	if err != nil {
		return nil, err
	}

	if registry, ok := config.GetString("registry"); ok {
		result.Registry = registry
	}

	mcpCustomLog.Printf("Extracting fields for MCP type: %s", result.Type)
	switch result.Type {
	case "stdio":
		extractMCPStdioFields(config, result)
	case "http":
		if err := extractMCPHTTPFields(config, toolName, result); err != nil {
			return nil, err
		}
	default:
		mcpCustomLog.Printf("Unsupported MCP type '%s' for tool '%s'", result.Type, toolName)
		return nil, fmt.Errorf(
			"unsupported MCP type '%s' for tool '%s'. Valid types are: stdio, http. "+
				"Example:\nmcp-servers:\n  %s:\n    type: stdio\n    command: \"npx @my/tool\"\n    args: [\"--port\", \"3000\"]",
			result.Type, toolName, toolName)
	}

	if allowed, ok := config.GetStringArray("allowed"); ok {
		result.Allowed = allowed
	}
	if requiredVal, ok := config.GetAny("required"); ok {
		if requiredBool, ok := requiredVal.(bool); ok {
			result.Required = &requiredBool
		}
	}

	postProcessMCPConfig(result)
	return result, nil
}
