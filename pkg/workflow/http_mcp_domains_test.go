//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileHTTPMCPAgentAllowlist(t *testing.T) {
	const workflow = `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
network: NETWORK
mcp-servers:
  example:
    type: http
    url: https://mcp.example.com/mcp
    allowed: [get_data]
---

Use the example tool.
`
	for _, tt := range []struct {
		name         string
		network      string
		allowDomains string
	}{
		{"empty network", "{}", `[]`},
		{"explicit domain", "{allowed: [mcp.example.com]}", `["mcp.example.com"]`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(testutil.TempDir(t, "http-mcp-allowlist"), "workflow.md")
			require.NoError(t, os.WriteFile(path, []byte(strings.Replace(workflow, "NETWORK", tt.network, 1)), 0644))
			require.NoError(t, NewCompiler().CompileWorkflow(path))

			compiled, err := os.ReadFile(stringutil.MarkdownToLockFile(path))
			require.NoError(t, err)
			lock := strings.ReplaceAll(string(compiled), `\"`, `"`)
			gateway, agent, ok := strings.Cut(lock, "- name: Execute GitHub Copilot CLI")
			require.True(t, ok, "expected the agent execution step")
			_, gateway, ok = strings.Cut(gateway, "- name: Start MCP Gateway")
			require.True(t, ok, "expected the MCP gateway setup step")
			assert.Contains(t, gateway, "https://mcp.example.com/mcp")
			match := regexp.MustCompile(`"allowDomains":(\[[^]]*\])`).FindStringSubmatch(agent)
			require.Len(t, match, 2, "expected the agent AWF allowlist")
			assert.Equal(t, tt.allowDomains, match[1])
		})
	}
}

func TestHTTPMCPDomainsOnlyAllowedForSanitization(t *testing.T) {
	for _, tt := range []struct {
		name   string
		tool   map[string]any
		domain string
	}{
		{"HTTP", map[string]any{"type": "http", "url": "https://mcp.example.com:8443/mcp"}, "mcp.example.com"},
		{"implicit HTTP", map[string]any{"url": "https://mcp.example.com/mcp"}, "mcp.example.com"},
		{"remote GitHub", map[string]any{"type": "remote"}, constants.GitHubCopilotMCPDomain},
		{"legacy remote GitHub", map[string]any{"mode": "remote"}, constants.GitHubCopilotMCPDomain},
		{"stdio", map[string]any{"type": "stdio", "url": "https://mcp.example.com/mcp"}, ""},
		{"empty URL", map[string]any{"type": "http", "url": ""}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			data := &WorkflowData{
				EngineConfig: &EngineConfig{ID: "copilot"},
				Slices:       FeatureSlices{Network: NetworkPermissions{ExplicitlyDefined: true}},
				Tools:        NewTools(map[string]any{"github": tt.tool}),
			}
			for range 2 {
				domains, err := compiler.computeAllowedDomainsForSanitization(data)
				require.NoError(t, err)
				assert.Equal(t, tt.domain, domains)
				assert.Empty(t, compiler.compileState.allowedDomains)
				firewall, err := compiler.computeAllowedDomainsForFirewall(data)
				require.NoError(t, err)
				assert.Empty(t, firewall, "sanitization must not widen agent egress")
			}
		})
	}
}

// TestExtractDomainFromURL tests domain extraction from various URL formats
func TestExtractDomainFromURL(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		expected string
	}{
		{
			name:     "HTTPS URL with path",
			url:      "https://mcp.tavily.com/mcp/",
			expected: "mcp.tavily.com",
		},
		{
			name:     "HTTP URL with port and path",
			url:      "http://api.example.com:8080/path",
			expected: "api.example.com",
		},
		{
			name:     "domain only",
			url:      "mcp.example.com",
			expected: "mcp.example.com",
		},
		{
			name:     "URL with port",
			url:      "https://api.example.com:3000",
			expected: "api.example.com",
		},
		{
			name:     "URL with subdomain",
			url:      "https://api.mcp.example.com/v1/endpoint",
			expected: "api.mcp.example.com",
		},
		{
			name:     "localhost URL",
			url:      "http://localhost:8080/api",
			expected: "localhost",
		},
		{
			name:     "empty string",
			url:      "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stringutil.ExtractDomainFromURL(tt.url)
			assert.Equal(t, tt.expected, result, "Extracted domain should match expected")
		})
	}
}

func TestGetCodexAllowedDomainsWithTools(t *testing.T) {
	network := &NetworkPermissions{
		Allowed: []string{"codex", "github"},
	}

	tools := map[string]any{
		"tavily": map[string]any{
			"type": "http",
			"url":  "https://mcp.tavily.com/mcp/",
		},
	}

	result := GetAllowedDomainsForEngine(constants.CodexEngine, network, tools, nil)

	require.NotContains(t, result, "mcp.tavily.com", "Gateway HTTP MCP servers do not need agent egress")
	require.NotContains(t, result, "api.openai.com", "Codex transport set must not grant direct model API egress")
	require.Contains(t, result, "github.githubassets.com", "Should include GitHub ecosystem")
}

func TestGetCopilotAllowedDomainsWithTools(t *testing.T) {
	network := &NetworkPermissions{
		Allowed: []string{"copilot", "python"},
	}

	tools := map[string]any{
		"custom": map[string]any{
			"url": "https://api.custom.com/mcp",
		},
		"github": map[string]any{
			"mode": "remote",
		},
	}

	result := GetAllowedDomainsForEngine(constants.CopilotEngine, network, tools, nil)

	require.NotContains(t, result, "api.custom.com", "Gateway HTTP MCP servers do not need agent egress")
	require.NotContains(t, result, constants.GitHubCopilotMCPDomain, "Remote GitHub MCP also uses the gateway")
	require.NotContains(t, result, "api.githubcopilot.com", "Copilot transport set must not grant direct model API egress")
	require.Contains(t, result, "pypi.org", "Should include Python ecosystem")
}

func TestGetClaudeAllowedDomainsWithTools(t *testing.T) {
	network := &NetworkPermissions{
		Allowed: []string{"claude", "node"},
	}

	tools := map[string]any{
		"example": map[string]any{
			"type": "http",
			"url":  "https://mcp.example.org:443/api/v1",
		},
	}

	result := GetAllowedDomainsForEngine(constants.ClaudeEngine, network, tools, nil)

	require.NotContains(t, result, "mcp.example.org", "Gateway HTTP MCP servers do not need agent egress")
	require.NotContains(t, result, "api.anthropic.com", "Static Claude domain set should exclude Anthropic's API")
	require.Contains(t, result, "registry.npmjs.org", "Should include Node ecosystem")
}

// TestExtractPlaywrightDomains tests extraction of Playwright ecosystem domains when Playwright tool is configured
func TestExtractPlaywrightDomains(t *testing.T) {
	tests := []struct {
		name     string
		tools    map[string]any
		expected []string
	}{
		{
			name: "playwright tool configured",
			tools: map[string]any{
				"playwright": map[string]any{},
			},
			expected: []string{"playwright.download.prss.microsoft.com", "cdn.playwright.dev"},
		},
		{
			name: "playwright tool with empty config",
			tools: map[string]any{
				"playwright": map[string]any{},
			},
			expected: []string{"playwright.download.prss.microsoft.com", "cdn.playwright.dev"},
		},
		{
			name: "playwright tool with null config",
			tools: map[string]any{
				"playwright": nil,
			},
			expected: []string{"playwright.download.prss.microsoft.com", "cdn.playwright.dev"},
		},
		{
			name: "no playwright tool",
			tools: map[string]any{
				"github": map[string]any{
					"mode": "local",
				},
			},
			expected: []string{},
		},
		{
			name:     "empty tools",
			tools:    map[string]any{},
			expected: []string{},
		},
		{
			name:     "nil tools",
			tools:    nil,
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractPlaywrightDomains(tt.tools)

			// Sort both slices for comparison
			sort.Strings(result)
			sort.Strings(tt.expected)

			assert.Equal(t, firewallDomains(tt.expected), result, "Extracted Playwright domains should match expected")
		})
	}
}

// TestGetCopilotAllowedDomainsWithPlaywright tests that Playwright domains are automatically included for Copilot engine
func TestGetCopilotAllowedDomainsWithPlaywright(t *testing.T) {
	network := &NetworkPermissions{
		Allowed: []string{"copilot", "defaults"},
	}

	tools := map[string]any{
		"playwright": map[string]any{},
	}

	result := GetAllowedDomainsForEngine(constants.CopilotEngine, network, tools, nil)

	// Should include explicitly requested Copilot domain set and Playwright ecosystem domains
	require.Contains(t, result, "playwright.download.prss.microsoft.com", "Should include Playwright download domain")
	require.Contains(t, result, "cdn.playwright.dev", "Should include Playwright CDN domain")
	require.NotContains(t, result, "api.githubcopilot.com", "Copilot transport set must not grant direct model API egress")
}

// TestGetCodexAllowedDomainsWithPlaywright tests that Playwright domains are automatically included for Codex engine
func TestGetCodexAllowedDomainsWithPlaywright(t *testing.T) {
	network := &NetworkPermissions{
		Allowed: []string{"codex", "defaults"},
	}

	tools := map[string]any{
		"playwright": map[string]any{},
	}

	result := GetAllowedDomainsForEngine(constants.CodexEngine, network, tools, nil)

	// Should include explicitly requested Codex domain set and Playwright ecosystem domains
	require.Contains(t, result, "playwright.download.prss.microsoft.com", "Should include Playwright download domain")
	require.Contains(t, result, "cdn.playwright.dev", "Should include Playwright CDN domain")
	require.NotContains(t, result, "api.openai.com", "Codex transport set must not grant direct model API egress")
}
