//go:build !integration

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedModelSelectionTablesMatchEngineDefinitions(t *testing.T) {
	root := filepath.Join("..", "..")
	generated, err := generate(root)
	require.NoError(t, err)

	for _, path := range []string{tablePath, "actions/setup/js/model_routing_engines.json"} {
		t.Run(path, func(t *testing.T) {
			committed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
			require.NoError(t, err)
			require.Equal(t, string(generated), strings.ReplaceAll(string(committed), "\r\n", "\n"), "regenerate with make sync-model-routing-engines")
		})
	}
}

func TestReadCapabilitiesRejectsMissingDeclaration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pi.md")
	require.NoError(t, os.WriteFile(path, []byte("---\nengine:\n  id: pi\n---\n"), 0600))
	_, err := readCapabilities(path, "pi")
	require.ErrorContains(t, err, "engine.options.model-selection must be a mapping")
}

func TestReadCapabilitiesRejectsInvalidSelectorValues(t *testing.T) {
	for _, tt := range []struct {
		name, endpoints, efforts, wantError string
	}{
		{"unknown endpoint", "[/chat/completion]", "[]", `endpoints contains unknown value "/chat/completion"`},
		{"unknown effort", "[/responses]", "[xhigh2]", `supported-efforts contains unknown value "xhigh2"`},
		{"duplicate endpoint", "[/responses, /responses]", "[]", `endpoints contains duplicate value "/responses"`},
		{"duplicate effort", "[/responses]", "[high, high]", `supported-efforts contains duplicate value "high"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pi.md")
			content := fmt.Sprintf(`---
engine:
  id: pi
  options:
    model-selection:
      endpoints: %s
      allow-endpoint-override: false
      supported-efforts: %s
---
`, tt.endpoints, tt.efforts)
			require.NoError(t, os.WriteFile(path, []byte(content), 0600))
			_, err := readCapabilities(path, "pi")
			require.ErrorContains(t, err, tt.wantError)
		})
	}
}
