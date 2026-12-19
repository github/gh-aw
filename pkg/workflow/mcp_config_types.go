package workflow

import "github.com/github/gh-aw/pkg/workflow/mcpconfig"

type MapToolConfig = mcpconfig.MapToolConfig
type WellKnownContainer = mcpconfig.WellKnownContainer

// MCPConfigRenderer contains configuration options for rendering MCP config
type MCPConfigRenderer struct {
	// IndentLevel controls the indentation level for properties (e.g., "                " for JSON, "          " for TOML)
	IndentLevel string
	// Format specifies the output format ("json" for JSON-like, "toml" for TOML-like)
	Format string
	// RequiresCopilotFields indicates if the engine requires "type" and "tools" fields (true for copilot engine)
	RequiresCopilotFields bool
	// RewriteLocalhostToDocker indicates if localhost URLs should be rewritten to host.docker.internal
	// This is needed when the agent runs inside a firewall container and needs to access MCP servers on the host
	RewriteLocalhostToDocker bool
	// GuardPolicies contains the write-sink guard policies to render at the end of the MCP server configuration.
	// For JSON format, they are added as the last field inside the server object.
	// For TOML format, they are added as a separate TOML section after the server config.
	// Nil when no guard policies should be applied.
	GuardPolicies map[string]any
	// ContainerPinMappings maps source container image references to their SHA-pinned
	// replacements from aw.json container_pins. Used to redirect the container field
	// to a private registry mirror. Nil when no container_pins are configured.
	ContainerPinMappings map[string]string
	actionPins           actionPinServices
}

// ToolConfig represents a tool configuration interface for type safety
type ToolConfig interface {
	GetString(key string) (string, bool)
	GetStringArray(key string) ([]string, bool)
	GetStringMap(key string) (map[string]string, bool)
	GetAny(key string) (any, bool)
}
