package main

import (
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
