//go:build !integration

package workflow

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/github/gh-aw/pkg/types"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestMCPServerConfigLegacyStructEncoding(t *testing.T) {
	decl := types.MCPServerConfig{
		BaseMCPServerConfig: types.BaseMCPServerConfig{Command: "npx"},
		Mode:                "stdio",
		Toolsets:            []string{"issues"},
		GuardPolicies:       map[string]any{"readonly": true},
		CustomFields:        map[string]any{"extension": true},
	}
	data, err := json.Marshal(decl)
	require.NoError(t, err)
	require.JSONEq(t, `{"command":"npx","Mode":"stdio","Toolsets":["issues"],"GuardPolicies":{"readonly":true},"CustomFields":{"extension":true}}`, string(data))

	data, err = yaml.Marshal(decl)
	require.NoError(t, err)
	require.YAMLEq(t, `
basemcpserverconfig:
  command: npx
mode: stdio
toolsets: [issues]
guard-policies: {readonly: true}
extension: true`, string(data))
	var decoded MCPServerConfig
	require.NoError(t, yaml.Unmarshal(data, &decoded))
	require.Equal(t, decl, decoded)
}

func TestGitHubReposScopeUnmarshalYAML(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    GitHubReposScope
		wantErr bool
	}{
		{name: "scalar", input: "all", want: GitHubReposScope{"all"}},
		{name: "array", input: "[owner/repo, owner/*]", want: GitHubReposScope{"owner/repo", "owner/*"}},
		{name: "non-string array item", input: "[owner/repo, 42]", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var scope GitHubReposScope
			err := yaml.Unmarshal([]byte(tt.input), &scope)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected unmarshal error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unmarshal GitHubReposScope: %v", err)
			}
			if !reflect.DeepEqual(tt.want, scope) {
				t.Errorf("scope = %v, want %v", scope, tt.want)
			}
		})
	}
}

func TestNewTools(t *testing.T) {
	t.Run("creates empty tools from nil map", func(t *testing.T) {
		tools := NewTools(nil)
		if tools == nil {
			t.Fatal("expected non-nil tools")
		}
		if tools.Custom == nil {
			t.Error("expected non-nil Custom map")
		}
		if len(tools.GetToolNames()) != 0 {
			t.Errorf("expected 0 tools, got %d", len(tools.GetToolNames()))
		}
	})

	t.Run("creates empty tools from empty map", func(t *testing.T) {
		tools := NewTools(map[string]any{})
		if tools == nil {
			t.Fatal("expected non-nil tools")
		}
		if len(tools.GetToolNames()) != 0 {
			t.Errorf("expected 0 tools, got %d", len(tools.GetToolNames()))
		}
	})

	t.Run("preserves invalid ledger configuration errors", func(t *testing.T) {
		tools := NewTools(map[string]any{"ledger": map[string]any{"findings": "invalid"}})
		if err := tools.ParseError(); err == nil {
			t.Fatal("expected NewTools to preserve the ledger parse error")
		}
		if _, err := ParseToolsConfig(map[string]any{"ledger": map[string]any{"findings": "invalid"}}); err == nil {
			t.Fatal("expected ParseToolsConfig to return the ledger parse error")
		}
	})

	t.Run("parses known tools", func(t *testing.T) {
		toolsMap := map[string]any{
			"github":    map[string]any{"allowed": []any{"issue_read"}},
			"bash":      []any{"echo", "ls"},
			"edit":      nil,
			"web-fetch": nil,
		}

		tools := NewTools(toolsMap)
		if tools == nil {
			t.Fatal("expected non-nil tools")
		}

		if !tools.HasTool("github") {
			t.Error("expected GitHub tool to be set")
		}
		if !tools.HasTool("bash") {
			t.Error("expected Bash tool to be set")
		}
		if !tools.HasTool("edit") {
			t.Error("expected Edit tool to be set")
		}
		if !tools.HasTool("web-fetch") {
			t.Error("expected WebFetch tool to be set")
		}

		names := tools.GetToolNames()
		if len(names) != 4 {
			t.Errorf("expected 4 tools, got %d: %v", len(names), names)
		}
	})

	t.Run("parses custom MCP tools", func(t *testing.T) {
		toolsMap := map[string]any{
			"github":      nil,
			"my-custom":   map[string]any{"command": "node", "args": []any{"server.js"}},
			"another-mcp": map[string]any{"type": "http", "url": "http://localhost:8080"},
		}

		tools := NewTools(toolsMap)
		if tools == nil {
			t.Fatal("expected non-nil tools")
		}

		if len(tools.Custom) != 2 {
			t.Errorf("expected 2 custom tools, got %d", len(tools.Custom))
		}

		myCustom, exists := tools.Custom["my-custom"]
		if !exists {
			t.Error("expected my-custom tool in Custom map")
		} else {
			if myCustom.Command != "node" {
				t.Errorf("expected my-custom command to be 'node', got %q", myCustom.Command)
			}
		}

		anotherMCP, exists := tools.Custom["another-mcp"]
		if !exists {
			t.Error("expected another-mcp tool in Custom map")
		} else {
			if anotherMCP.URL != "http://localhost:8080" {
				t.Errorf("expected another-mcp URL to be 'http://localhost:8080', got %q", anotherMCP.URL)
			}
		}

		names := tools.GetToolNames()
		if len(names) != 3 {
			t.Errorf("expected 3 tools, got %d: %v", len(names), names)
		}
	})
}

func TestHasTool(t *testing.T) {
	toolsMap := map[string]any{
		"github":    nil,
		"bash":      []any{"echo"},
		"edit":      false,
		"my-custom": map[string]any{"command": "node"},
	}

	tools := NewTools(toolsMap)

	tests := []struct {
		name     string
		toolName string
		expected bool
	}{
		{"github exists", "github", true},
		{"bash exists", "bash", true},
		{"custom exists", "my-custom", true},
		{"edit explicitly false", "edit", false},
		{"web-fetch doesn't exist", "web-fetch", false},
		{"unknown doesn't exist", "unknown", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tools.HasTool(tt.toolName)
			if result != tt.expected {
				t.Errorf("HasTool(%q) = %v, want %v", tt.toolName, result, tt.expected)
			}
		})
	}

	t.Run("nil tools returns false", func(t *testing.T) {
		var tools *Tools
		if tools.HasTool("github") {
			t.Error("expected false for nil tools")
		}
	})
}

func TestGetToolNames(t *testing.T) {
	t.Run("empty tools returns empty list", func(t *testing.T) {
		tools := NewTools(nil)
		names := tools.GetToolNames()
		if len(names) != 0 {
			t.Errorf("expected 0 names, got %d", len(names))
		}
	})

	t.Run("returns all tool names", func(t *testing.T) {
		toolsMap := map[string]any{
			"github":    nil,
			"bash":      []any{"echo"},
			"edit":      nil,
			"my-custom": map[string]any{},
		}

		tools := NewTools(toolsMap)
		names := tools.GetToolNames()

		if len(names) != 4 {
			t.Errorf("expected 4 names, got %d", len(names))
		}

		// Check that all expected names are present
		expectedNames := map[string]struct{}{
			"github":    {},
			"bash":      {},
			"edit":      {},
			"my-custom": {},
		}

		for _, name := range names {
			delete(expectedNames, name)
		}

		for name := range expectedNames {
			t.Errorf("expected to find tool %q in names list", name)
		}
	})

	t.Run("nil tools returns empty list", func(t *testing.T) {
		var tools *Tools
		names := tools.GetToolNames()
		if len(names) != 0 {
			t.Errorf("expected 0 names, got %d", len(names))
		}
	})
}

func TestGitHubConfigParsing(t *testing.T) {
	t.Run("returns nil when github not set", func(t *testing.T) {
		tools := NewTools(map[string]any{})
		if tools.GitHub != nil {
			t.Error("expected nil GitHub config when github not set")
		}
	})

	t.Run("parses github config map", func(t *testing.T) {
		toolsMap := map[string]any{
			"github": map[string]any{
				"allowed":      []any{"issue_read", "create_issue"},
				"mode":         "remote",
				"version":      "v1.0.0",
				"args":         []any{"--verbose"},
				"read-only":    true,
				"github-token": "${{ secrets.MY_TOKEN }}",
				"toolset":      []any{"repos", "issues"},
			},
		}

		tools := NewTools(toolsMap)
		config := tools.GitHub

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if len(config.Allowed) != 2 {
			t.Errorf("expected 2 allowed tools, got %d", len(config.Allowed))
		}
		if config.Allowed[0] != "issue_read" {
			t.Errorf("expected first allowed tool to be 'issue_read', got %q", config.Allowed[0])
		}

		if config.Mode != "remote" {
			t.Errorf("expected mode 'remote', got %q", config.Mode)
		}

		if config.Version != "v1.0.0" {
			t.Errorf("expected version 'v1.0.0', got %q", config.Version)
		}

		if len(config.Args) != 1 {
			t.Errorf("expected 1 arg, got %d", len(config.Args))
		}

		if !config.ReadOnly {
			t.Error("expected ReadOnly to be true")
		}

		if config.GitHubToken != "${{ secrets.MY_TOKEN }}" {
			t.Errorf("expected github-token to be '${{ secrets.MY_TOKEN }}', got %q", config.GitHubToken)
		}

		if len(config.Toolset) != 2 {
			t.Errorf("expected 2 toolsets, got %d", len(config.Toolset))
		}
	})

	t.Run("normalizes repository scopes", func(t *testing.T) {
		tests := []struct {
			name  string
			value any
			want  GitHubReposScope
		}{
			{name: "scalar", value: "all", want: GitHubReposScope{"all"}},
			{name: "array", value: []any{"owner/repo", "owner/*"}, want: GitHubReposScope{"owner/repo", "owner/*"}},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				tools := NewTools(map[string]any{
					"github": map[string]any{"allowed-repos": tt.value},
				})
				if !reflect.DeepEqual(tt.want, tools.GitHub.AllowedRepos) {
					t.Errorf("AllowedRepos = %v, want %v", tools.GitHub.AllowedRepos, tt.want)
				}
			})
		}

		t.Run("rejects malformed repository scopes", func(t *testing.T) {
			toolsMap := map[string]any{
				"github": map[string]any{"allowed-repos": []any{"owner/repo", 42}},
			}
			const want = "github.allowed-repos: repository scope entries must be strings, got int"

			tools := NewTools(toolsMap)
			if err := validateGitHubGuardPolicy(tools, "test-workflow"); err == nil || err.Error() != want {
				t.Errorf("validateGitHubGuardPolicy() error = %v, want %q", err, want)
			}

			_, err := ParseToolsConfig(toolsMap)
			if err == nil || err.Error() != want {
				t.Errorf("ParseToolsConfig() error = %v, want %q", err, want)
			}
		})
	})

	t.Run("coerces single string toolsets to slice", func(t *testing.T) {
		toolsMap := map[string]any{
			"github": map[string]any{
				"toolsets": "default",
			},
		}

		tools := NewTools(toolsMap)
		config := tools.GitHub

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if len(config.Toolset) != 1 {
			t.Fatalf("expected 1 toolset, got %d", len(config.Toolset))
		}
		if config.Toolset[0] != "default" {
			t.Errorf("expected toolset 'default', got %q", config.Toolset[0])
		}

		// Verify ToMap() emits an array so compiled YAML always renders an array
		resultMap := tools.ToMap()
		githubMap, ok := resultMap["github"].(map[string]any)
		if !ok {
			t.Fatalf("expected ToMap()[github] to be map[string]any, got %T", resultMap["github"])
		}
		normalized, ok := githubMap["toolsets"].([]any)
		if !ok {
			t.Errorf("expected ToMap()[github][toolsets] to be []any after coercion, got %T", githubMap["toolsets"])
		} else if len(normalized) != 1 || normalized[0] != "default" {
			t.Errorf("expected normalized toolsets to be [default], got %v", normalized)
		}
	})

	t.Run("coerces single string toolset (singular) to slice", func(t *testing.T) {
		toolsMap := map[string]any{
			"github": map[string]any{
				"toolset": "repos",
			},
		}

		tools := NewTools(toolsMap)
		config := tools.GitHub

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if len(config.Toolset) != 1 {
			t.Fatalf("expected 1 toolset, got %d", len(config.Toolset))
		}
		if config.Toolset[0] != "repos" {
			t.Errorf("expected toolset 'repos', got %q", config.Toolset[0])
		}

		// Verify ToMap() emits an array so compiled YAML always renders an array
		resultMap := tools.ToMap()
		githubMap, ok := resultMap["github"].(map[string]any)
		if !ok {
			t.Fatalf("expected ToMap()[github] to be map[string]any, got %T", resultMap["github"])
		}
		normalized, ok := githubMap["toolset"].([]any)
		if !ok {
			t.Errorf("expected ToMap()[github][toolset] to be []any after coercion, got %T", githubMap["toolset"])
		} else if len(normalized) != 1 || normalized[0] != "repos" {
			t.Errorf("expected normalized toolset to be [repos], got %v", normalized)
		}
	})
}

func TestPlaywrightConfigParsing(t *testing.T) {
	t.Run("returns nil when playwright not set", func(t *testing.T) {
		tools := NewTools(map[string]any{})
		if tools.Playwright != nil {
			t.Error("expected nil Playwright config when playwright not set")
		}
	})

	t.Run("parses playwright config map", func(t *testing.T) {
		toolsMap := map[string]any{
			"playwright": map[string]any{
				"version": "0.1.18",
				"mode":    "cli",
			},
		}

		tools := NewTools(toolsMap)
		config := tools.Playwright

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if config.Version != "0.1.18" {
			t.Errorf("expected version '0.1.18', got %q", config.Version)
		}

		if !config.IsCLIMode() {
			t.Error("expected CLI mode")
		}
	})
}

func TestExtractToolsMapFromFrontmatter(t *testing.T) {
	frontmatter := map[string]any{
		"tools": map[string]any{
			"github": nil,
			"bash":   []any{"echo"},
		},
		"mcp-servers": map[string]any{
			"my-server": map[string]any{"command": "node"},
		},
	}

	result := extractToolsMapFromFrontmatter(frontmatter)

	if len(result) != 2 {
		t.Errorf("expected 2 tools, got %d", len(result))
	}

	if _, ok := result["github"]; !ok {
		t.Error("expected 'github' key in result")
	}

	if _, ok := result["bash"]; !ok {
		t.Error("expected 'bash' key in result")
	}

	// Should not include mcp-servers
	if _, ok := result["my-server"]; ok {
		t.Error("unexpected 'my-server' key in result")
	}
}

func TestExtractMCPServersMapFromFrontmatter(t *testing.T) {
	frontmatter := map[string]any{
		"tools": map[string]any{
			"github": nil,
		},
		"mcp-servers": map[string]any{
			"my-server":      map[string]any{"command": "node"},
			"another-server": map[string]any{"command": "python"},
		},
	}

	result := extractMCPServersMapFromFrontmatter(frontmatter)

	if len(result) != 2 {
		t.Errorf("expected 2 MCP servers, got %d", len(result))
	}

	if _, ok := result["my-server"]; !ok {
		t.Error("expected 'my-server' key in result")
	}

	if _, ok := result["another-server"]; !ok {
		t.Error("expected 'another-server' key in result")
	}

	// Should not include tools
	if _, ok := result["github"]; ok {
		t.Error("unexpected 'github' key in result")
	}
}

func TestParseToolsConfig(t *testing.T) {
	t.Run("parses valid tools map", func(t *testing.T) {
		toolsMap := map[string]any{
			"github":    map[string]any{"allowed": []any{"issue_read"}},
			"bash":      []any{"echo", "ls"},
			"edit":      nil,
			"my-custom": map[string]any{"command": "node"},
		}

		config, err := ParseToolsConfig(toolsMap)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if !config.HasTool("github") {
			t.Error("expected GitHub tool to be set")
		}
		if !config.HasTool("bash") {
			t.Error("expected Bash tool to be set")
		}
		if !config.HasTool("edit") {
			t.Error("expected Edit tool to be set")
		}
		if !config.HasTool("my-custom") {
			t.Error("expected my-custom tool to be set")
		}
	})

	t.Run("handles nil map", func(t *testing.T) {
		config, err := ParseToolsConfig(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if config == nil {
			t.Fatal("expected non-nil config")
		}

		if len(config.GetToolNames()) != 0 {
			t.Errorf("expected 0 tools, got %d", len(config.GetToolNames()))
		}
	})
}

func TestToolsConfigToMap(t *testing.T) {
	t.Run("converts ToolsConfig back to map", func(t *testing.T) {
		toolsMap := map[string]any{
			"github": map[string]any{
				"allowed": []any{"issue_read", "create_issue"},
				"mode":    "remote",
			},
			"bash":      []any{"echo"},
			"edit":      nil,
			"my-custom": map[string]any{"command": "node"},
		}

		config, _ := ParseToolsConfig(toolsMap)
		result := config.ToMap()

		if result == nil {
			t.Fatal("expected non-nil result")
		}

		// GitHub should be present
		if _, ok := result["github"]; !ok {
			t.Error("expected 'github' key in result")
		}

		// Bash should be present
		if _, ok := result["bash"]; !ok {
			t.Error("expected 'bash' key in result")
		}

		// Edit should be present
		if _, ok := result["edit"]; !ok {
			t.Error("expected 'edit' key in result")
		}

		// Custom tool should be present
		if _, ok := result["my-custom"]; !ok {
			t.Error("expected 'my-custom' key in result")
		}
	})

	t.Run("handles nil ToolsConfig", func(t *testing.T) {
		var config *ToolsConfig
		result := config.ToMap()

		if result == nil {
			t.Fatal("expected non-nil result")
		}

		if len(result) != 0 {
			t.Errorf("expected empty map, got %d entries", len(result))
		}
	})

	t.Run("derives policy anew without rewriting the input", func(t *testing.T) {
		github := map[string]any{"toolsets": "repos", "read-only": false, "lockdown": false}
		config := NewTools(map[string]any{"github": github, "bash": []any{"ls"}})
		config.GitHub.ReadOnly = true
		config.GitHub.Toolset = GitHubToolsets{"issues"}
		config.Bash.AllowedCommands = []string{"cat"}
		first := config.ToMap()
		first["github"].(map[string]any)["read-only"] = false
		first["bash"].([]any)[0] = "*"
		want := map[string]any{
			"github": map[string]any{"toolsets": []any{"issues"}, "read-only": true, "lockdown": false},
			"bash":   []any{"cat"},
		}
		if got := config.ToMap(); !reflect.DeepEqual(got, want) {
			t.Fatalf("projected tools = %#v, want %#v", got, want)
		}
		if github["toolsets"] != "repos" || github["read-only"] != false {
			t.Fatalf("modified authored tools: %#v", github)
		}
	})

	t.Run("preserves custom MCP extensions and YAML shapes", func(t *testing.T) {
		server := map[string]any{
			"command": "node", "args": []any{"server.js"}, "env": map[string]any{"LANG": "C"},
			"version": 2, "mounts": []any{}, "allowed": []any{map[string]any{"name": "lookup", "max-calls": 3}},
			"x-extra": map[string]any{"nested": []any{true, nil, 17}},
		}
		input := map[string]any{"docs": server, "playwright": server, "edit": server, "web-fetch": server, "web-search": server}
		tools := NewTools(input)
		view := tools.ToMap()
		if !reflect.DeepEqual(view, input) {
			t.Fatalf("projected servers = %#v, want %#v", view, input)
		}
		for name := range input {
			view[name].(map[string]any)["allowed"].([]any)[0].(map[string]any)["max-calls"] = 1
		}
		if server["allowed"].([]any)[0].(map[string]any)["max-calls"] != 3 {
			t.Fatal("projected server mutated authored limits")
		}
		if got := tools.ToMap(); !reflect.DeepEqual(got, input) {
			t.Fatalf("projected servers = %#v, want %#v", got, input)
		}
	})
}

func TestParseMCPServerConfig(t *testing.T) {
	t.Run("parses stdio MCP server config", func(t *testing.T) {
		configMap := map[string]any{
			"command": "node",
			"args":    []any{"server.js", "--port", "3000"},
			"env": map[string]any{
				"NODE_ENV": "production",
			},
			"mode":    "stdio",
			"version": "1.0.0",
		}

		config := mcpconfig.ReadDeclaration(configMap)

		if config.Command != "node" {
			t.Errorf("expected command 'node', got %q", config.Command)
		}

		if len(config.Args) != 3 {
			t.Errorf("expected 3 args, got %d", len(config.Args))
		}

		if config.Args[0] != "server.js" {
			t.Errorf("expected first arg 'server.js', got %q", config.Args[0])
		}

		if config.Env["NODE_ENV"] != "production" {
			t.Errorf("expected NODE_ENV 'production', got %q", config.Env["NODE_ENV"])
		}

		if config.Mode != "stdio" {
			t.Errorf("expected mode 'stdio', got %q", config.Mode)
		}

		if config.Version != "1.0.0" {
			t.Errorf("expected version '1.0.0', got %q", config.Version)
		}
	})

	t.Run("parses HTTP MCP server config", func(t *testing.T) {
		configMap := map[string]any{
			"type": "http",
			"url":  "http://localhost:8080",
			"headers": map[string]any{
				"Authorization": "Bearer token123",
			},
			"toolsets": []any{"repos", "issues"},
		}

		config := mcpconfig.ReadDeclaration(configMap)

		if config.Type != "http" {
			t.Errorf("expected type 'http', got %q", config.Type)
		}

		if config.URL != "http://localhost:8080" {
			t.Errorf("expected URL 'http://localhost:8080', got %q", config.URL)
		}

		if config.Headers["Authorization"] != "Bearer token123" {
			t.Errorf("expected Authorization header, got %q", config.Headers["Authorization"])
		}

		if len(config.Toolsets) != 2 {
			t.Errorf("expected 2 toolsets, got %d", len(config.Toolsets))
		}
	})

	t.Run("parses container MCP server config", func(t *testing.T) {
		configMap := map[string]any{
			"container":      "ghcr.io/example/mcp-server:latest",
			"entrypointArgs": []any{"--config", "/etc/config.json"},
		}

		config := mcpconfig.ReadDeclaration(configMap)

		if config.Container != "ghcr.io/example/mcp-server:latest" {
			t.Errorf("expected container image, got %q", config.Container)
		}

		if len(config.EntrypointArgs) != 2 {
			t.Errorf("expected 2 entrypoint args, got %d", len(config.EntrypointArgs))
		}
	})

	t.Run("preserves custom fields", func(t *testing.T) {
		configMap := map[string]any{
			"command":      "node",
			"customField1": "value1",
			"customField2": 42,
		}

		config := mcpconfig.ReadDeclaration(configMap)

		if config.Command != "node" {
			t.Errorf("expected command 'node', got %q", config.Command)
		}

		if config.CustomFields["customField1"] != "value1" {
			t.Errorf("expected customField1 'value1', got %v", config.CustomFields["customField1"])
		}

		if config.CustomFields["customField2"] != 42 {
			t.Errorf("expected customField2 42, got %v", config.CustomFields["customField2"])
		}
	})

	t.Run("handles nil config", func(t *testing.T) {
		config := mcpconfig.ReadDeclaration(nil)

		if config.Command != "" {
			t.Errorf("expected empty command, got %q", config.Command)
		}

		if len(config.CustomFields) != 0 {
			t.Errorf("expected empty CustomFields, got %d entries", len(config.CustomFields))
		}
	})

	t.Run("handles numeric version", func(t *testing.T) {
		configMap := map[string]any{
			"version": 2.0,
		}

		config := mcpconfig.ReadDeclaration(configMap)

		if config.Version != "2" {
			t.Errorf("expected version '2', got %q", config.Version)
		}
	})
}

func TestMCPServerConfigToMap(t *testing.T) {
	t.Run("converts MCPServerConfig to map", func(t *testing.T) {
		config := MCPServerConfig{
			BaseMCPServerConfig: types.BaseMCPServerConfig{
				Command: "node",
				Args:    []string{"server.js"},
				Env: map[string]string{
					"NODE_ENV": "production",
				},
				Version: "1.0.0",
			},
			Mode:     "stdio",
			Toolsets: []string{"default"},
		}

		result := mcpServerConfigToMap(config)

		if result["command"] != "node" {
			t.Errorf("expected command 'node', got %v", result["command"])
		}

		args, ok := result["args"].([]any)
		if !ok {
			t.Error("expected args to be []any")
		} else if len(args) != 1 {
			t.Errorf("expected 1 arg, got %d", len(args))
		}

		if result["mode"] != "stdio" {
			t.Errorf("expected mode 'stdio', got %v", result["mode"])
		}
	})

	t.Run("includes HTTP fields when set", func(t *testing.T) {
		config := MCPServerConfig{
			BaseMCPServerConfig: types.BaseMCPServerConfig{
				Type: "http",
				URL:  "http://localhost:8080",
				Headers: map[string]string{
					"Authorization": "Bearer token",
				},
			},
		}

		result := mcpServerConfigToMap(config)

		if result["type"] != "http" {
			t.Errorf("expected type 'http', got %v", result["type"])
		}

		if result["url"] != "http://localhost:8080" {
			t.Errorf("expected URL, got %v", result["url"])
		}

		headers, ok := result["headers"].(map[string]any)
		if !ok || len(headers) != 1 {
			t.Error("expected headers map")
		}
	})

	t.Run("includes custom fields", func(t *testing.T) {
		config := MCPServerConfig{
			BaseMCPServerConfig: types.BaseMCPServerConfig{
				Command: "node",
			},
			CustomFields: map[string]any{
				"customField": "customValue",
			},
		}

		result := mcpServerConfigToMap(config)

		if result["customField"] != "customValue" {
			t.Errorf("expected customField, got %v", result["customField"])
		}
	})

	t.Run("includes auth field when set", func(t *testing.T) {
		config := MCPServerConfig{
			BaseMCPServerConfig: types.BaseMCPServerConfig{
				Type: "http",
				URL:  "https://my-server.example.com/mcp",
				Auth: &types.MCPAuthConfig{
					Type:     "github-oidc",
					Audience: "https://my-server.example.com",
				},
			},
		}

		result := mcpServerConfigToMap(config)

		authVal, hasAuth := result["auth"]
		if !hasAuth {
			t.Fatal("expected 'auth' key in result map, but it was absent")
		}

		authConfig, ok := authVal.(*types.MCPAuthConfig)
		if !ok {
			t.Fatalf("expected auth to be *types.MCPAuthConfig, got %T", authVal)
		}

		if authConfig.Type != "github-oidc" {
			t.Errorf("expected auth.Type = 'github-oidc', got %q", authConfig.Type)
		}
		if authConfig.Audience != "https://my-server.example.com" {
			t.Errorf("expected auth.Audience = 'https://my-server.example.com', got %q", authConfig.Audience)
		}
	})

	t.Run("omits auth field when nil", func(t *testing.T) {
		config := MCPServerConfig{
			BaseMCPServerConfig: types.BaseMCPServerConfig{
				Type: "http",
				URL:  "https://my-server.example.com/mcp",
				Auth: nil,
			},
		}

		result := mcpServerConfigToMap(config)

		if _, hasAuth := result["auth"]; hasAuth {
			t.Error("expected 'auth' key to be absent when Auth is nil")
		}
	})
}
