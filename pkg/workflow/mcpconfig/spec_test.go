//go:build !integration

package mcpconfig_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/types"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

// TestSpec_PublicAPI_ReadDeclaration derives from the README's discovery
// contract: preserve authored commands and extensions without transport defaults.
func TestSpec_PublicAPI_ReadDeclaration(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]any
	}{
		{name: "authored command", config: map[string]any{
			"command": "npx", "args": []any{"@spec/server", "--verbose"},
			"spec-extension": map[string]any{"purpose": "inspection"},
		}},
		{name: "URL without declared type", config: map[string]any{
			"url":            "https://spec.example.invalid/mcp",
			"spec-extension": map[string]any{"purpose": "inspection"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mcpconfig.ReadDeclaration(tt.config)
			assert.Empty(t, got.Type, "declaration reading should leave an unauthored type unset")
			assert.Equal(t, tt.config["spec-extension"], got.CustomFields["spec-extension"],
				"declaration reading should preserve authored extensions")
			if command, ok := tt.config["command"]; ok {
				assert.Equal(t, command, got.Command, "declaration reading should preserve the authored command")
				assert.Equal(t, []string{"@spec/server", "--verbose"}, got.Args,
					"declaration reading should preserve authored arguments")
			} else {
				assert.Equal(t, tt.config["url"], got.URL, "declaration reading should preserve the authored URL")
			}
		})
	}
}

// TestSpec_PublicAPI_DecodeInventory derives from the README's requirement
// to preserve custom declarations even when their names match built-in tools.
func TestSpec_PublicAPI_DecodeInventory(t *testing.T) {
	for _, name := range []string{"spec-server", "github"} {
		t.Run(name, func(t *testing.T) {
			authored := map[string]any{
				"command": "npx", "args": []any{"@spec/server"},
				"spec-extension": "authored value",
			}
			inventory := mcpconfig.DecodeInventory(map[string]any{name: authored})
			require.Contains(t, inventory, name, "inventory should retain the authored server name")
			require.NotNil(t, inventory[name], "inventory should resolve the authored server declaration")
			assert.Equal(t, "npx", inventory[name].Command, "inventory should preserve the authored command")
			assert.Equal(t, []string{"@spec/server"}, inventory[name].Args,
				"inventory should preserve the authored arguments")
			assert.Equal(t, "authored value", inventory[name].CustomFields["spec-extension"],
				"inventory should preserve extensions for custom and built-in names")
		})
	}
}

// TestSpec_PublicAPI_DecodeConnection derives from the README's distinct
// startup normalization and declaration preservation contracts.
func TestSpec_PublicAPI_DecodeConnection(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]any
	}{
		{name: "URL infers HTTP", config: map[string]any{"url": "https://spec.example.invalid/mcp"}},
		{name: "npx becomes a container entrypoint", config: map[string]any{
			"command": "npx", "args": []any{"@spec/server", "--verbose"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := mcpconfig.ReadDeclaration(tt.config)
			got, err := mcpconfig.DecodeConnection(tt.config, "spec-server")
			require.NoError(t, err, "the documented connection form should decode")
			require.NotNil(t, got, "connection decoding should return startup settings")
			if _, ok := tt.config["url"]; ok {
				assert.Equal(t, "http", got.Type, "a URL should infer the HTTP connection type")
				assert.Equal(t, before.URL, got.URL, "connection decoding should retain the URL")
			} else {
				assert.NotEmpty(t, got.Entrypoint, "npx should become a container entrypoint")
				assert.Equal(t, before.Args, got.EntrypointArgs,
					"the container entrypoint should retain the original npx arguments")
			}
			assert.Equal(t, before, mcpconfig.ReadDeclaration(tt.config),
				"connection normalization should not modify the authored declaration")
		})
	}
}

// TestSpec_PublicAPI_DecodeConnection_Properties derives from the README's
// requirement that startup decoding checks supported properties.
func TestSpec_PublicAPI_DecodeConnection_Properties(t *testing.T) {
	_, err := mcpconfig.DecodeConnection(map[string]any{
		"url":                       "https://spec.example.invalid/mcp",
		"spec-unsupported-property": true,
	}, "spec-server")
	assert.Error(t, err, "connection decoding should reject unsupported properties")
}

// TestSpec_PublicAPI_ValidateServer_HTTPMount derives from the README's
// requirement that misplaced HTTP mounts receive a connection diagnostic.
func TestSpec_PublicAPI_ValidateServer_HTTPMount(t *testing.T) {
	_, err := mcpconfig.ValidateServer("spec-server", map[string]any{
		"type": "http", "url": "https://spec.example.invalid/mcp",
		"mounts": []any{"/spec/source:/spec/destination:ro"},
	})
	require.Error(t, err, "an HTTP server should reject a misplaced container mount")
	assert.Contains(t, err.Error(), "mount", "the diagnostic should identify the misplaced mount")
}

// TestSpec_PublicAPI_ExpressionBindings derives from the README's requirement
// to map runner variable names to Actions expressions rather than values.
func TestSpec_PublicAPI_ExpressionBindings(t *testing.T) {
	config := &parser.RegistryMCPServerConfig{BaseMCPServerConfig: types.BaseMCPServerConfig{
		Headers: map[string]string{"X-Spec-Actor": "${{ github.actor }}"},
		Env:     map[string]string{"SPEC_REF": "${{ github.ref }}"},
	}}
	bindings := mcpconfig.ExpressionBindings(config)
	values := make([]string, 0, len(bindings))
	for name, expression := range bindings {
		assert.NotEmpty(t, name, "each binding should have a runner variable name")
		values = append(values, expression)
	}
	assert.Contains(t, values, "${{ github.actor }}", "headers should bind the Actions expression itself")
	assert.Contains(t, values, "${{ github.ref }}", "environment fields should bind the Actions expression itself")
}

// TestSpec_PublicAPI_ExpressionBindings_ShellLiteral derives from the README's
// requirement that shell computations remain literal.
func TestSpec_PublicAPI_ExpressionBindings_ShellLiteral(t *testing.T) {
	literal := "$(printf spec)"
	config := &parser.RegistryMCPServerConfig{BaseMCPServerConfig: types.BaseMCPServerConfig{
		Env: map[string]string{"SPEC_LITERAL": literal},
	}}
	assert.Empty(t, mcpconfig.ExpressionBindings(config),
		"a literal shell computation should not become an Actions expression binding")
	assert.Equal(t, literal, config.Env["SPEC_LITERAL"], "the authored shell computation should remain literal")
}

// SPEC_AMBIGUITY: The README does not enumerate valid server-name rules,
// supported named references, escaped gateway syntax, or certificate diagnostics.
// These cases require specification detail before adding exact expectations.
