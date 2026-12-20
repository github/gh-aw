//go:build !integration

package workflow

import (
	"testing"
)

func TestExtractSafeOutputsConfigWithAgentTask(t *testing.T) {
	compiler := NewCompiler()
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"create-agent-session": map[string]any{
				"base": "develop",
			},
		},
	}

	config := compiler.extractSafeOutputsConfig(frontmatter)

	if config == nil {
		t.Fatal("extractSafeOutputsConfig() returned nil")
	}

	if config.CreateAgentSessions == nil {
		t.Fatal("extractSafeOutputsConfig().CreateAgentSessions is nil")
	}

	if config.CreateAgentSessions.Base != "develop" {
		t.Errorf("extractSafeOutputsConfig().CreateAgentSessions.Base = %v, want 'develop'", config.CreateAgentSessions.Base)
	}
}

func TestHasSafeOutputsEnabledWithAgentTask(t *testing.T) {
	config := &SafeOutputsConfig{
		CreateAgentSessions: &CreateAgentSessionConfig{},
	}

	if !HasSafeOutputsEnabled(config) {
		t.Error("HasSafeOutputsEnabled() = false, want true when CreateAgentSessions is set")
	}

	emptyConfig := &SafeOutputsConfig{}
	if HasSafeOutputsEnabled(emptyConfig) {
		t.Error("HasSafeOutputsEnabled() = true, want false when no safe outputs are configured")
	}
}
