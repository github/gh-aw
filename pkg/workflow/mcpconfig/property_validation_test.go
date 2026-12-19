//go:build !integration

package mcpconfig

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateServer(t *testing.T) {
	var fieldErr *ValidationError
	err := ValidateServerNames(map[string]any{"constructor": nil, "__proto__": nil})
	require.ErrorAs(t, err, &fieldErr)
	require.Equal(t, "mcp-servers.__proto__", fieldErr.Field)

	config := map[string]any{"url": "https://example.com", "mounts": []any{"invalid"}}
	_, err = ValidateServer("remote", config)
	require.ErrorAs(t, err, &fieldErr)
	require.Equal(t, "mcp-servers.remote.mounts", fieldErr.Field)

	config = map[string]any{"container": "example/server", "mounts": []any{"/a:/b:ro", "invalid"}}
	_, err = ValidateServer("local", config)
	require.ErrorContains(t, err, "mounts[1]")

	config = map[string]any{"command": "node", "env": map[string]any{"HOME_DIR": "${HOME:-/tmp}"}}
	warnings, err := ValidateServer("local", config)
	require.NoError(t, err)
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], "mcp-servers.local")
	config["args"] = false
	warnings, err = ValidateServer("local", config)
	require.ErrorContains(t, err, "invalid MCP configuration")
	require.Empty(t, warnings)
}

func TestValidateStringProperty_ReturnsValidationErrorWithYAMLSuggestion(t *testing.T) {
	err := validateStringProperty("test-server", "url", nil, false)
	if err == nil {
		t.Fatal("expected missing property error")
	}

	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected ValidationError, got %T", err)
	}
	if validationErr.Suggestion == "" {
		t.Fatal("expected non-empty suggestion")
	}
	if !strings.Contains(validationErr.Suggestion, "tools:") || !strings.Contains(validationErr.Suggestion, "url:") {
		t.Fatalf("expected YAML suggestion, got: %s", validationErr.Suggestion)
	}
}

func TestValidateMCPRequirements_ReturnsValidationErrorWithYAMLSuggestion(t *testing.T) {
	err := validateMCPRequirements("test-server", map[string]any{"type": "stdio"})
	if err == nil {
		t.Fatal("expected stdio missing command/container error")
	}

	var validationErr *ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected ValidationError, got %T", err)
	}
	if validationErr.Suggestion == "" {
		t.Fatal("expected non-empty suggestion")
	}
	if !strings.Contains(validationErr.Suggestion, "tools:") || !strings.Contains(validationErr.Suggestion, "command:") {
		t.Fatalf("expected YAML suggestion, got: %s", validationErr.Suggestion)
	}
}

func TestMCPCACertFileValidation(t *testing.T) {
	for _, value := range []any{"", false, "../ca.pem", "$(id)", "${{ secrets.CA }}"} {
		config := map[string]any{"type": "http", "url": "https://example.com", "ca-cert-file": value}
		require.ErrorContains(t, validateMCPRequirements("private", config), "ca-cert-file")
	}
	config := map[string]any{"container": "example/server", "ca-cert-file": "ca.pem"}
	require.ErrorContains(t, validateMCPRequirements("private", config), "only supported for HTTP")
	config = map[string]any{"url": "http://example.com", "ca-cert-file": "ca.pem"}
	require.ErrorContains(t, validateMCPRequirements("private", config), "requires an HTTPS URL")
	config["url"] = "https://example.com"
	require.NoError(t, validateMCPRequirements("private", config))
	require.Equal(t, "ca.pem", buildSchemaMCPConfig(config)["ca-cert-file"])
	_, err := ValidateServer("private", config)
	require.NoError(t, err)
}
