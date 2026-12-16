package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var toolsTypesLog = logger.New("workflow:tools_types")

type ToolsConfig = model.ToolsConfig

type Tools = model.Tools

// ParseToolsConfig creates a ToolsConfig from a map[string]any.
// This function provides backward compatibility for code that uses map[string]any.
// It parses all known tool types into their strongly-typed equivalents and stores
// unknown tools in the Custom map.
func ParseToolsConfig(toolsMap map[string]any) (*ToolsConfig, error) {
	toolsTypesLog.Printf("Parsing tools configuration: tool_count=%d", len(toolsMap))
	config := NewTools(toolsMap)
	if config.GitHub != nil && config.GitHub.ReposParseErr != nil {
		return nil, config.GitHub.ReposParseErr
	}
	if config.LedgerParseErr != nil {
		return nil, config.LedgerParseErr
	}
	toolNames := config.GetToolNames()
	toolsTypesLog.Printf("Parsed tools configuration: result_count=%d, tools=%v", len(toolNames), toolNames)
	return config, nil
}

func mcpServerConfigToMap(config MCPServerConfig) map[string]any {
	return model.MCPServerConfigToMap(config)
}

func decodeMCPServerInventory(servers map[string]any) map[string]*MCPServerConfig {
	inventory := make(map[string]*MCPServerConfig, len(servers))
	for name, value := range servers {
		if config, ok := value.(map[string]any); ok {
			parsed := parseMCPServerConfig(config)
			inventory[name] = &parsed
		} else {
			inventory[name] = nil
		}
	}
	return inventory
}

type (
	GitHubToolName     = model.GitHubToolName
	GitHubAllowedTools = model.GitHubAllowedTools
	GitHubToolset      = model.GitHubToolset
	GitHubToolsets     = model.GitHubToolsets
	GitHubMCPMode      = model.GitHubMCPMode
)

const (
	// GitHubMCPModeLocal runs the GitHub MCP server as a Docker container on the runner.
	GitHubMCPModeLocal GitHubMCPMode = "local"
	// GitHubMCPModeRemote connects to the hosted GitHub MCP service.
	GitHubMCPModeRemote GitHubMCPMode = "remote"
	// GitHubMCPModeGHProxy routes GitHub operations through the gh CLI proxy.
	GitHubMCPModeGHProxy GitHubMCPMode = "gh-proxy"
	// GitHubMCPModeCLI is a legacy alias for GitHubMCPModeGHProxy.
	GitHubMCPModeCLI GitHubMCPMode = "cli"
)

type GitHubIntegrityLevel = model.GitHubIntegrityLevel

const (
	// GitHubIntegrityNone allows access with no integrity requirements
	GitHubIntegrityNone GitHubIntegrityLevel = "none"
	// GitHubIntegrityUnapproved requires unapproved-level integrity
	GitHubIntegrityUnapproved GitHubIntegrityLevel = "unapproved"
	// GitHubIntegrityApproved requires approved-level integrity
	GitHubIntegrityApproved GitHubIntegrityLevel = "approved"
	// GitHubIntegrityMerged requires merged-level integrity
	GitHubIntegrityMerged GitHubIntegrityLevel = "merged"
)

type GitHubReposScope = model.GitHubReposScope

func parseGitHubReposScope(value any) (GitHubReposScope, error) {
	return model.ParseGitHubReposScope(value)
}

type (
	GitHubToolConfig           = model.GitHubToolConfig
	PlaywrightToolConfig       = model.PlaywrightToolConfig
	BashToolConfig             = model.BashToolConfig
	WebFetchToolConfig         = model.WebFetchToolConfig
	WebSearchToolConfig        = model.WebSearchToolConfig
	EditToolConfig             = model.EditToolConfig
	AgenticWorkflowsToolConfig = model.AgenticWorkflowsToolConfig
	CacheMemoryToolConfig      = model.CacheMemoryToolConfig
	DriveMemoryToolConfig      = model.DriveMemoryToolConfig
	CommentMemoryToolConfig    = model.CommentMemoryToolConfig
	MCPServerConfig            = model.MCPServerConfig
)

// MCPGatewayRuntimeConfig represents the configuration for the MCP gateway runtime execution
// The gateway routes MCP server calls through a unified HTTP endpoint
// Per MCP Gateway Specification v1.0.0: All stdio-based MCP servers MUST be containerized.
// Direct command execution is not supported.
type MCPGatewayRuntimeConfig struct {
	Container            string                           `yaml:"container,omitempty"`              // Container image for the gateway (required)
	Version              string                           `yaml:"version,omitempty"`                // Optional version/tag for the container
	Entrypoint           string                           `yaml:"entrypoint,omitempty"`             // Optional entrypoint override for the container
	Args                 []string                         `yaml:"args,omitempty"`                   // Arguments for docker run
	EntrypointArgs       []string                         `yaml:"entrypointArgs,omitempty"`         // Arguments passed to container entrypoint
	Env                  map[string]string                `yaml:"env,omitempty"`                    // Environment variables for the gateway
	Port                 int                              `yaml:"port,omitempty"`                   // Port for the gateway HTTP server (default: 8080)
	AgentID              string                           `yaml:"agent-id,omitempty"`               // Agent/session identifier for gateway authentication
	AgentIDs             []string                         `yaml:"-"`                                // Multiple isolated gateway agent identities
	AgentPolicies        map[string]MCPGatewayAgentPolicy `yaml:"-"`                                // Per-agent gateway access policies
	Domain               string                           `yaml:"domain,omitempty"`                 // Domain for gateway URL (localhost or host.docker.internal)
	Mounts               []string                         `yaml:"mounts,omitempty"`                 // Volume mounts for the gateway container (format: "source:dest:mode")
	PayloadDir           string                           `yaml:"payload-dir,omitempty"`            // Directory path for storing large payload JSON files (must be absolute path)
	PayloadPathPrefix    string                           `yaml:"payload-path-prefix,omitempty"`    // Path prefix to remap payload paths for agent containers (e.g., /workspace/payloads)
	PayloadSizeThreshold int                              `yaml:"payload-size-threshold,omitempty"` // Size threshold in bytes for storing payloads to disk (default: 524288 = 512KB)
	TrustedBots          []string                         `yaml:"trusted-bots,omitempty"`           // Additional bot identity strings to pass to the gateway, merged with its built-in list
	KeepaliveInterval    int                              `yaml:"keepalive-interval,omitempty"`     // Keepalive ping interval in seconds for HTTP MCP backends (0=default 1500s, -1=disabled, >0=custom)
	SessionTimeout       string                           `yaml:"session-timeout,omitempty"`        // Session timeout for MCP gateway sessions as a Go duration string (e.g. "4h", "30m"); empty = gateway default (precedence: stdin config > MCP_GATEWAY_SESSION_TIMEOUT env var > built-in default 6h)
	ToolTimeout          string                           `yaml:"tool-timeout,omitempty"`           // Timeout for individual MCP tool calls as a Go duration string (e.g. "2m", "30s"); empty = gateway built-in default (60s)
	StartupTimeout       int                              `yaml:"-"`                                // Startup timeout in seconds for all MCP backends; always emitted to override gateway's built-in 30s default (gh-aw default: 120s, from tools.startup-timeout)
	OTLPEndpoint         string                           `yaml:"-"`                                // OTLP collector endpoint (derived from observability.otlp, not user-settable)
	OTLPHeaders          string                           `yaml:"-"`                                // Raw OTLP HTTP headers string (derived from observability.otlp, not user-settable)
	// ForcePublicRepos controls the gateway's runtime public-repo override.
	// When set to a pointer to false, the compiler emits "forcePublicRepos": false in the gateway
	// JSON config, disabling the runtime check that restricts repos to "public" when the
	// workflow runs in a public repository. Set from tools.github.private-to-public-flows: allow.
	ForcePublicRepos *bool `yaml:"-"`
	// SinkVisibilityExemptServers is the list of MCP server IDs exempt from default
	// sink-visibility="public" enforcement. Emitted as gateway.sinkVisibilityExemptServers.
	// Set from tools.github.private-to-public-flows: [server-ids...].
	SinkVisibilityExemptServers []string `yaml:"-"`
}

type MCPGatewayAgentPolicy struct {
	Servers   []string            `json:"servers"`
	Tools     map[string][]string `json:"tools,omitempty"`
	AllowOnly map[string]any      `json:"allow-only,omitempty"`
}
