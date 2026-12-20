package workflow

import (
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var mcpCustomLog = logger.New("workflow:mcp-config-custom")

// renderCustomMCPConfigWrapperWithContext generates custom MCP server configuration wrapper with workflow context
// This version includes workflowData to determine if localhost URLs should be rewritten
func renderCustomMCPConfigWrapperWithContext(yaml *strings.Builder, toolName string, toolConfig map[string]any, isLast bool, workflowData *WorkflowData, pins actionPinServices) error {
	mcpCustomLog.Printf("Rendering custom MCP config wrapper with context for tool: %s", toolName)
	fmt.Fprintf(yaml, "              \"%s\": {\n", toolName)

	// Determine if localhost URLs should be rewritten to host.docker.internal
	// This is needed when firewall is enabled (agent is not disabled)
	rewriteLocalhost := shouldRewriteLocalhostToDocker(workflowData)

	// Use the shared MCP config renderer with JSON format
	renderer := MCPConfigRenderer{
		IndentLevel:              "                ",
		Format:                   "json",
		RewriteLocalhostToDocker: rewriteLocalhost,
		GuardPolicies:            deriveWriteSinkGuardPolicyFromWorkflow(workflowData),
		ContainerPinMappings:     pins.containers,
		actionPins:               pins,
	}

	err := renderSharedMCPConfig(yaml, toolName, toolConfig, renderer)
	if err != nil {
		return err
	}

	if isLast {
		yaml.WriteString("              }\n")
	} else {
		yaml.WriteString("              },\n")
	}

	return nil
}

// TOML expects shell references. JSON headers and env use gateway references
// that are escaped for the expanding heredoc only after JSON serialization.
func renderCustomMCPEnvVars(env map[string]string, tomlFormat bool) map[string]string {
	renderedEnv := make(map[string]string, len(env))
	for envKey, envValue := range env {
		if tomlFormat {
			secrets := ExtractSecretsFromValue(envValue)
			envValue = conditions.ReplaceEnvExpressionsWithPrefix(envValue, "${")
			envValue = ReplaceSecretsWithShellEnvVars(envValue, secrets)
			envValue = strings.ReplaceAll(envValue, "${{ github.workspace }}", "${GITHUB_WORKSPACE}")
		} else {
			envKey = normalizeMCPHeredocEscapes(envKey)
			envValue, _ = mcpconfig.ReplaceExpressions(envValue, true)
			envValue = normalizeMCPHeredocEscapes(mcpconfig.NormalizeShellReferences(envValue))
		}
		renderedEnv[envKey] = envValue
	}

	return renderedEnv
}

// renderSharedMCPConfig generates MCP server configuration for a single tool using shared logic
// This function handles the common logic for rendering MCP configurations across different engines
func renderSharedMCPConfig(yaml *strings.Builder, toolName string, toolConfig map[string]any, renderer MCPConfigRenderer) error {
	mcpCustomLog.Printf("Rendering MCP config for tool: %s, format: %s", toolName, renderer.Format)
	mcpConfig, headerSecrets, err := loadSharedMCPConfig(toolConfig, toolName)
	if err != nil {
		return err
	}
	if renderer.Format == "toml" {
		renderCustomMCPTOML(yaml, mcpConfig, renderer, headerSecrets)
		return nil
	}
	server := customGatewayServer(mcpConfig, renderer, headerSecrets)
	fields, err := marshalMCPFields(server, renderer.IndentLevel)
	if err != nil {
		return err
	}
	// Only guard policies contain shell-expanded JSON. All server data must
	// survive Bash verbatim for the gateway's post-parse expression resolver.
	yaml.WriteString(escapeMCPHeredocJSON(fields))
	yaml.WriteString(renderMCPComma(len(renderer.GuardPolicies) == 0) + "\n")
	renderGuardPoliciesJSON(yaml, renderer.GuardPolicies, renderer.IndentLevel)
	return nil
}

func loadSharedMCPConfig(toolConfig map[string]any, toolName string) (*parser.RegistryMCPServerConfig, map[string]string, error) {
	mcpConfig, err := mcpconfig.DecodeConnection(toolConfig, toolName)
	if err != nil {
		mcpCustomLog.Printf("Failed to parse MCP config for tool %s: %v", toolName, err)
		return nil, nil, fmt.Errorf("failed to parse MCP config for tool '%s': %w", toolName, err)
	}
	if err := validateSharedMCPConfig(toolName, mcpConfig); err != nil {
		return nil, nil, err
	}
	headerSecrets := map[string]string(nil)
	if mcpConfig.Type == "http" {
		headerSecrets = ExtractSecretsFromMap(mcpConfig.Headers)
	}
	return mcpConfig, headerSecrets, nil
}

func validateSharedMCPConfig(toolName string, mcpConfig *parser.RegistryMCPServerConfig) error {
	if mcpConfig.Type != "stdio" || mcpConfig.Command == "" || mcpConfig.Command == "docker" {
		return nil
	}
	return fmt.Errorf(
		"tool '%s' stdio MCP server uses command %q which is not supported by MCP Gateway. "+
			"Stdio servers must be containerized (use 'container' with 'entrypoint'), "+
			"or switch to HTTP transport for servers that run directly on the runner.\n\n"+
			"Example (container):\ntools:\n  %s:\n    container: \"my-registry/my-tool:latest\"\n    entrypoint: \"my-tool\"\n    args: [\"--verbose\"]\n\n"+
			"Example (HTTP — for Python/Node servers installed on the runner):\ntools:\n  %s:\n    type: http\n    url: \"http://localhost:8765/mcp\"",
		toolName, mcpConfig.Command, toolName, toolName,
	)
}

// Field order and spelling belong to the gateway wire format, not frontmatter.
type mcpGatewayServer struct {
	Type           string            `json:"type"`
	Container      string            `json:"container,omitempty"`
	Entrypoint     string            `json:"entrypoint,omitempty"`
	EntrypointArgs []string          `json:"entrypointArgs,omitempty"`
	Mounts         []string          `json:"mounts,omitempty"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	URL            string            `json:"url,omitempty"`
	CACertFile     string            `json:"caCertFile,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	Auth           *mcpGatewayAuth   `json:"auth,omitempty"`
	Tools          []string          `json:"tools,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	ProxyArgs      []string          `json:"proxy-args,omitempty"`
	Registry       string            `json:"registry,omitempty"`
	Required       *bool             `json:"required,omitempty"`
}

type mcpGatewayAuth struct {
	Type          string `json:"type,omitempty"`
	Provider      string `json:"provider,omitempty"`
	Audience      string `json:"audience,omitempty"`
	AzureTenantID string `json:"azureTenantId,omitempty"`
	AzureClientID string `json:"azureClientId,omitempty"`
	AzureScope    string `json:"azureScope,omitempty"`
	AzureCloud    string `json:"azureCloud,omitempty"`
}

func mcpGatewayValue(value string) string {
	value, _ = mcpconfig.ReplaceExpressions(value, false)
	return normalizeMCPHeredocEscapes(mcpconfig.NormalizeShellReferences(value))
}

func customGatewayServer(config *parser.RegistryMCPServerConfig, renderer MCPConfigRenderer, headerSecrets map[string]string) mcpGatewayServer {
	server := mcpGatewayServer{
		Type:  config.Type,
		Tools: sliceutil.Map(config.Allowed, mcpGatewayValue),
		Env:   renderCustomMCPEnvVars(config.Env, false),
	}
	if renderer.RequiresCopilotFields && len(server.Tools) == 0 {
		server.Tools = []string{"*"}
	}
	if config.Required != nil && !*config.Required {
		server.Required = config.Required
	}
	for name := range headerSecrets {
		if _, exists := server.Env[name]; !exists {
			server.Env[name] = "${" + name + "}"
		}
	}
	if config.Type == "stdio" {
		server.Container = mcpGatewayValue(renderer.actionPins.resolveGatewayContainerFromMappings(config.Container, renderer.ContainerPinMappings))
		server.Entrypoint = mcpGatewayValue(config.Entrypoint)
		server.EntrypointArgs = sliceutil.Map(config.EntrypointArgs, mcpGatewayValue)
		server.Mounts = sliceutil.Map(config.Mounts, mcpGatewayValue)
		server.Command = mcpGatewayValue(config.Command)
		server.Args = sliceutil.Map(config.Args, mcpGatewayValue)
		server.ProxyArgs = sliceutil.Map(config.ProxyArgs, mcpGatewayValue)
		server.Registry = mcpGatewayValue(config.Registry)
		return server
	}
	server.URL = mcpGatewayValue(customMCPURL(config.URL, renderer))
	server.CACertFile = normalizeMCPHeredocEscapes(mcpconfig.NormalizeShellReferences(mcpconfig.CertificatePath(config.CACertFile)))
	server.Headers = renderCustomMCPEnvVars(config.Headers, false)
	if auth := config.Auth; auth != nil {
		server.Auth = &mcpGatewayAuth{
			Type: mcpGatewayValue(auth.Type), Provider: mcpGatewayValue(auth.Provider),
			Audience: mcpGatewayValue(auth.Audience), AzureTenantID: mcpGatewayValue(auth.AzureTenantID),
			AzureClientID: mcpGatewayValue(auth.AzureClientID), AzureScope: mcpGatewayValue(auth.AzureScope),
			AzureCloud: mcpGatewayValue(auth.AzureCloud),
		}
	}
	return server
}

func customMCPURL(url string, renderer MCPConfigRenderer) string {
	if renderer.RewriteLocalhostToDocker {
		return rewriteLocalhostToDockerHost(url)
	}
	return url
}

func renderCustomMCPTOML(yaml *strings.Builder, config *parser.RegistryMCPServerConfig, renderer MCPConfigRenderer, headerSecrets map[string]string) {
	scalar := func(key, value string) {
		if value != "" {
			fmt.Fprintf(yaml, "%s%s = \"%s\"\n", renderer.IndentLevel, key, value)
		}
	}
	if config.Type == "http" {
		scalar("url", customMCPURL(config.URL, renderer))
		scalar("ca_cert_file", mcpconfig.CertificatePath(config.CACertFile))
		if len(config.Headers) > 0 {
			writeTOMLInlineStringMapSection(yaml, renderer.IndentLevel, "http_headers", renderCustomMCPHeadersTOML(config.Headers, headerSecrets))
		}
	} else {
		scalar("container", renderer.actionPins.resolveGatewayContainerFromMappings(config.Container, renderer.ContainerPinMappings))
		scalar("entrypoint", config.Entrypoint)
		renderMCPTOMLArray(yaml, renderer, "entrypointArgs", config.EntrypointArgs)
		renderMCPTOMLArray(yaml, renderer, "mounts", config.Mounts)
		scalar("command", config.Command)
		renderMCPTOMLArray(yaml, renderer, "args", config.Args)
		if len(config.Env) > 0 {
			writeTOMLInlineStringMapSection(yaml, renderer.IndentLevel, "env", renderCustomMCPEnvVars(config.Env, true))
		}
		renderMCPTOMLArray(yaml, renderer, "proxy-args", config.ProxyArgs)
		scalar("registry", config.Registry)
	}
	renderGuardPoliciesToml(yaml, renderer.GuardPolicies, config.Name)
}

func renderMCPTOMLArray(yaml *strings.Builder, renderer MCPConfigRenderer, key string, values []string) {
	if len(values) == 0 {
		return
	}
	tomlKey := strings.ReplaceAll(key, "-", "_")
	if key == "entrypointArgs" || key == "mounts" {
		fmt.Fprintf(yaml, "%s%s = [", renderer.IndentLevel, tomlKey)
		for i, value := range values {
			if i > 0 {
				yaml.WriteString(", ")
			}
			fmt.Fprintf(yaml, "\"%s\"", value)
		}
		yaml.WriteString("]\n")
		return
	}
	fmt.Fprintf(yaml, "%s%s = [\n", renderer.IndentLevel, tomlKey)
	for _, value := range values {
		fmt.Fprintf(yaml, "%s  \"%s\",\n", renderer.IndentLevel, value)
	}
	fmt.Fprintf(yaml, "%s]\n", renderer.IndentLevel)
}

// renderCustomMCPHeadersTOML normalizes HTTP MCP header values for TOML output.
//
// The TOML config is written inside an expanding heredoc in a `run:` block, so any
// `${{ secrets.* }}` expression left in a header value would be interpolated into the
// shell script source before execution, making the raw secret bytes part of the script
// text (RGS-008). Rewriting the expression as a ${VAR} shell reference keeps the secret
// out of the script: it is resolved by the shell from the step's `env:` mapping, which
// already carries every secret referenced by HTTP MCP headers.
func renderCustomMCPHeadersTOML(headers map[string]string, headerSecrets map[string]string) map[string]string {
	renderedHeaders := make(map[string]string, len(headers))
	for headerKey, headerValue := range headers {
		headerValue = ReplaceSecretsWithShellEnvVars(headerValue, headerSecrets)
		renderedHeaders[headerKey] = conditions.ReplaceEnvExpressionsWithPrefix(headerValue, "${")
	}
	return renderedHeaders
}

func renderMCPComma(isLast bool) string {
	if isLast {
		return ""
	}
	return ","
}

// collectHTTPMCPHeaderSecrets collects all secrets from HTTP MCP tool headers
// Returns a map of environment variable names to their secret expressions
func collectHTTPMCPHeaderSecrets(tools map[string]any) map[string]string {
	allSecrets := make(map[string]string)

	for toolName, toolValue := range tools {
		// Check if this is an MCP tool configuration
		if toolConfig, ok := toolValue.(map[string]any); ok {
			if hasMcp, mcpType := hasMCPConfig(toolConfig); hasMcp && mcpType == "http" {
				// Extract MCP config to get headers
				if mcpConfig, err := mcpconfig.DecodeConnection(toolConfig, toolName); err == nil {
					secrets := ExtractSecretsFromMap(mcpConfig.Headers)
					maps.Copy(allSecrets, secrets)
				}
			}
		}
	}

	return allSecrets
}

func hasMCPConfig(toolConfig map[string]any) (bool, string) { return model.HasMCPConfig(toolConfig) }
