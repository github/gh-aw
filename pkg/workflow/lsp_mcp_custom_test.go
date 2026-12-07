//go:build !integration

package workflow

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const customLSPMCPSource = `---
on: workflow_dispatch
engine: copilot
steps:
  - name: Install Vue language server
    run: npm install --prefix "${RUNNER_TEMP}/gh-aw/lsp-mcp/custom/vue" @vue/language-server
tools:
  lsp:
    languages: [typescript]
    agent: false
    mcp: true
    servers:
      vue:
        command: /lsp-mcp/custom/vue/node_modules/.bin/vue-language-server
        args: ["--stdio"]
        fileExtensions:
          ".vue": vue
---
Inspect symbols.
`

func TestLSPMCPCustomServerCompilation(t *testing.T) {
	lock, err := compileLSPMCPFixture(t, customLSPMCPSource)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")

	assert.Contains(t, agent, "Prepare custom LSP MCP server vue")
	assert.Contains(t, agent, "/gh-aw/lsp-mcp/custom/vue:/lsp-mcp/custom/vue:ro")
	assert.Contains(t, agent, "/lsp_mcp_custom.cjs:/runtime/lsp_mcp_custom.cjs:ro")
	assert.NotContains(t, agent, "lspServers", "custom MCP servers must not configure native agent LSP")
	requireLSPMCPExtensions(t, agent, `{".ts":"typescript",".tsx":"typescriptreact",".mts":"typescript",".cts":"typescript",".vue":"vue"}`)

	encoded := regexp.MustCompile(`custom:([A-Za-z0-9_-]+)`).FindStringSubmatch(agent)
	require.NotNil(t, encoded, "custom backend entrypoint argument must be rendered")
	decoded, err := base64.RawURLEncoding.DecodeString(encoded[1])
	require.NoError(t, err)
	var spec lspMCPCustomSpec
	require.NoError(t, json.Unmarshal(decoded, &spec))
	assert.Equal(t, lspMCPCustomSpec{
		Name: "vue", Command: "/lsp-mcp/custom/vue/node_modules/.bin/vue-language-server",
		Args: []string{"--stdio"}, Extensions: map[string]string{".vue": "vue"},
	}, spec)

	install := strings.Index(agent, "Install Vue language server")
	require.GreaterOrEqual(t, install, 0)
	assert.Less(t, install, strings.Index(agent, "Start MCP Gateway"), "user steps must install the server before the gateway starts")
}

func TestLSPMCPCustomServerWithoutLanguages(t *testing.T) {
	source := strings.Replace(customLSPMCPSource, "    languages: [typescript]\n", "", 1)
	lock, err := compileLSPMCPFixture(t, source)
	require.NoError(t, err)
	requireLSPMCPExtensions(t, extractJobSection(lock, "agent"), `{".vue":"vue"}`)
}

func TestLSPMCPCustomServerRejectsUnsafeConfiguration(t *testing.T) {
	server := func(name, body string) map[string]any {
		var config map[string]any
		require.NoError(t, json.Unmarshal([]byte(body), &config))
		return map[string]any{"agent": false, "mcp": true, "servers": map[string]any{name: config}}
	}
	for _, tc := range []struct {
		name    string
		config  map[string]any
		message string
	}{
		{"invalid name", server("Vue", `{"command":"vls","fileExtensions":{".vue":"vue"}}`), "custom LSP MCP server names"},
		{"host path", server("vue", `{"command":"/usr/bin/vls","fileExtensions":{".vue":"vue"}}`), "isolated container"},
		{"relative path", server("vue", `{"command":"./vls","fileExtensions":{".vue":"vue"}}`), "isolated container"},
		{"other mount", server("vue", `{"command":"/lsp-mcp/custom/other/vls","fileExtensions":{".vue":"vue"}}`), "isolated container"},
		{"traversal", server("vue", `{"command":"/lsp-mcp/custom/vue/../x/vls","fileExtensions":{".vue":"vue"}}`), "must be normalized"},
		{"multi-line argument", server("vue", `{"command":"vls","args":["a\nb"],"fileExtensions":{".vue":"vue"}}`), "single-line"},
		{"version", server("vue", `{"command":"vls","version":"1.0.0","fileExtensions":{".vue":"vue"}}`), "not installed by the compiler"},
		{"no extensions", server("vue", `{"command":"vls"}`), "at least one file extension"},
		{"uppercase extension", server("vue", `{"command":"vls","fileExtensions":{".VUE":"vue"}}`), "must be lowercase"},
		{"built-in overlap", func() map[string]any {
			config := server("ts", `{"command":"tsls","fileExtensions":{".ts":"typescript"}}`)
			config["languages"] = []any{"typescript"}
			return config
		}(), "already served by tools.lsp.languages"},
		{"no MCP", map[string]any{"agent": false, "servers": map[string]any{"vue": map[string]any{"command": "vls"}}}, "requires tools.lsp.mcp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolveWorkflowLSP(nil, map[string]any{"lsp": tc.config})
			require.ErrorContains(t, err, tc.message)
		})
	}
}
