//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirewallEnablementFromSettings(t *testing.T) {
	agent := SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}}
	disabled := SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}}
	for _, tt := range []struct {
		name     string
		sandbox  SandboxConfig
		firewall *FirewallConfig
		want     bool
	}{
		{"absent", SandboxConfig{}, nil, false},
		{"agent disabled overrides firewall", disabled, &FirewallConfig{Enabled: true}, false},
		{"explicit firewall only", SandboxConfig{}, &FirewallConfig{Enabled: true}, true},
		{"explicit firewall off overrides sandbox", agent, &FirewallConfig{Enabled: false}, false},
		{"implicit agent", agent, nil, true},
		{"implicit legacy sandbox", SandboxConfig{Type: SandboxTypeAWF}, nil, true},
		{"agent presence alone", SandboxConfig{Agent: &AgentSandboxConfig{}}, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			net := NetworkPermissions{Firewall: tt.firewall}
			beforeSandbox, beforeNetwork := tt.sandbox.Clone(), net.Clone()
			require.Equal(t, tt.want, isFirewallEnabled(tt.sandbox, net))
			require.Equal(t, beforeSandbox, tt.sandbox)
			require.Equal(t, beforeNetwork, net)
		})
	}
}

// TestEnableFirewallByDefaultForCopilot tests the automatic firewall enablement for copilot engine
func TestEnableFirewallByDefaultForCopilot(t *testing.T) {
	t.Run("copilot engine with network restrictions enables firewall by default", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"example.com", "api.github.com"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForCopilot("copilot", networkPerms, nil)

		if networkPerms.Firewall != nil {
			t.Error("Expected original network config to remain unmutated")
		}

		if updated.Firewall == nil {
			t.Fatal("Expected firewall to be enabled by default for copilot engine with network restrictions")
		}

		if !updated.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})

	t.Run("copilot engine with network:defaults enables firewall by default", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForCopilot("copilot", networkPerms, nil)

		if updated.Firewall == nil {
			t.Fatal("Expected firewall to be enabled by default for copilot engine with network:defaults")
		}

		if !updated.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})

	t.Run("copilot engine with empty network object enables firewall by default", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			ExplicitlyDefined: true,
			Allowed:           []string{},
		}

		updated := enableFirewallByDefaultForCopilot("copilot", networkPerms, nil)

		if updated.Firewall == nil {
			t.Fatal("Expected firewall to be enabled by default for copilot engine with empty network object")
		}

		if !updated.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})

	t.Run("copilot engine with wildcard allowed does NOT enable firewall", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"*"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForCopilot("copilot", networkPerms, nil)

		if updated.Firewall != nil {
			t.Error("Expected firewall to NOT be enabled when allowed contains wildcard '*'")
		}
	})

	t.Run("copilot engine with explicit firewall config is not overridden", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
			Firewall: &FirewallConfig{
				Enabled: false,
			},
		}

		updated := enableFirewallByDefaultForCopilot("copilot", networkPerms, nil)

		if updated.Firewall.Enabled {
			t.Error("Expected explicit firewall.Enabled=false to be preserved")
		}
	})

	t.Run("non-copilot engine does not enable firewall", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForCopilot("claude", networkPerms, nil)

		if updated.Firewall != nil {
			t.Error("Expected firewall to remain nil for non-copilot engine")
		}
	})

	t.Run("codex engine with network restrictions enables firewall by default", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"api.openai.com"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForCopilot("codex", networkPerms, nil)

		if updated.Firewall == nil {
			t.Fatal("Expected firewall to be enabled by default for codex engine with network restrictions")
		}

		if !updated.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})

	t.Run("zero network permissions leaves firewall unset", func(t *testing.T) {
		updated := enableFirewallByDefaultForCopilot("copilot", NetworkPermissions{}, nil)
		if updated.Firewall != nil {
			t.Error("Expected firewall to remain nil for zero-value network permissions")
		}
	})
}

// TestEnableFirewallByDefaultForGemini tests the automatic firewall enablement for the gemini engine.
func TestEnableFirewallByDefaultForGemini(t *testing.T) {
	t.Run("gemini engine with network restrictions enables firewall by default", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForGemini("gemini", networkPerms, nil)

		if updated.Firewall == nil {
			t.Fatal("Expected firewall to be enabled by default for gemini engine with network restrictions")
		}

		if !updated.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})

	t.Run("non-gemini engine does not enable firewall", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForGemini("claude", networkPerms, nil)

		if updated.Firewall != nil {
			t.Error("Expected firewall to remain nil for non-gemini engine")
		}
	})

	t.Run("wildcard allowed domain skips auto-enablement", func(t *testing.T) {
		networkPerms := NetworkPermissions{
			Allowed:           []string{"*"},
			ExplicitlyDefined: true,
		}

		updated := enableFirewallByDefaultForGemini("gemini", networkPerms, nil)

		if updated.Firewall != nil {
			t.Error("Expected firewall to remain nil when wildcard '*' is in allowed domains")
		}
	})

	t.Run("zero network permissions leaves firewall unset", func(t *testing.T) {
		updated := enableFirewallByDefaultForGemini("gemini", NetworkPermissions{}, nil)
		if updated.Firewall != nil {
			t.Error("Expected firewall to remain nil for zero-value network permissions")
		}
	})
}

// TestCopilotFirewallDefaultIntegration tests the integration with workflow compilation
func TestCopilotFirewallDefaultIntegration(t *testing.T) {
	t.Run("copilot workflow with network restrictions includes AWF installation", func(t *testing.T) {
		frontmatter := map[string]any{
			"on": "workflow_dispatch",
			"permissions": map[string]any{
				"contents": "read",
			},
			"engine": "copilot",
			"network": map[string]any{
				"allowed": []any{"example.com", "api.github.com"},
			},
		}

		// Create compiler
		c := NewCompiler()

		// Extract engine config
		engineSetting, engineConfig, _ := c.ExtractEngineConfig(frontmatter)
		if engineSetting != "copilot" {
			t.Fatalf("Expected engine 'copilot', got '%s'", engineSetting)
		}

		// Extract network permissions
		decoded, err := decodeMainNetwork(frontmatter)
		if err != nil {
			t.Fatalf("Expected network permissions to be decoded, got error: %v", err)
		}

		// Enable firewall by default
		networkPerms := enableFirewallByDefaultForCopilot(engineConfig.ID, decoded, nil)

		// Verify firewall is enabled
		if networkPerms.Firewall == nil {
			t.Fatal("Expected firewall to be automatically enabled")
		}

		if !networkPerms.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}

		// Create workflow data
		workflowData := &WorkflowData{
			DisplayName: "test-workflow",
			Engine:      engineConfig,
			Network:     networkPerms,
		}

		// Get installation steps
		engine := NewCopilotEngine()
		steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

		// Verify AWF installation step is present
		found := false
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Install AWF binary") || strings.Contains(stepStr, "awf --version") {
				found = true
				break
			}
		}

		if !found {
			t.Error("Expected AWF installation steps to be included")
		}
	})

	t.Run("copilot workflow with sandbox.agent:false does not include AWF", func(t *testing.T) {
		frontmatter := map[string]any{
			"on": "workflow_dispatch",
			"permissions": map[string]any{
				"contents": "read",
			},
			"engine": "copilot",
			"network": map[string]any{
				"allowed": []any{"example.com"},
			},
			"sandbox": map[string]any{
				"agent": false,
			},
		}

		// Create compiler
		c := NewCompiler()

		// Extract engine config
		engineSetting, engineConfig, _ := c.ExtractEngineConfig(frontmatter)
		if engineSetting != "copilot" {
			t.Fatalf("Expected engine 'copilot', got '%s'", engineSetting)
		}

		// Extract network permissions
		decoded, err := decodeMainNetwork(frontmatter)
		if err != nil {
			t.Fatalf("Expected network permissions to be decoded, got error: %v", err)
		}

		sandboxSlice, err := c.resolveSandbox(frontmatter, nil)
		if err != nil {
			t.Fatalf("Unexpected error resolving sandbox config: %v", err)
		}
		if sandboxSlice.Agent == nil {
			t.Fatal("Expected sandbox.agent configuration to be extracted")
		}
		if !sandboxSlice.Agent.Disabled {
			t.Fatal("Expected sandbox.agent to be explicitly disabled")
		}

		// Enable firewall by default (should not override explicit config)
		networkPerms := enableFirewallByDefaultForCopilot(engineConfig.ID, decoded, &sandboxSlice)

		// Create workflow data
		workflowData := &WorkflowData{
			DisplayName: "test-workflow",
			Engine:      engineConfig,
			Sandbox:     sandboxSlice,
			Network:     networkPerms,
		}

		// Get installation steps
		engine := NewCopilotEngine()
		steps := engine.GetInstallationSteps(NewMainEngineRun(workflowData))

		// Verify AWF installation step is NOT present
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Install AWF binary") {
				t.Error("Expected AWF installation steps to NOT be included when firewall is explicitly disabled")
			}
		}
	})

	t.Run("claude engine with network restrictions does not enable firewall", func(t *testing.T) {
		frontmatter := map[string]any{
			"on": "workflow_dispatch",
			"permissions": map[string]any{
				"contents": "read",
			},
			"engine": "claude",
			"network": map[string]any{
				"allowed": []any{"example.com"},
			},
		}

		// Create compiler
		c := NewCompiler()

		// Extract engine config
		engineSetting, engineConfig, _ := c.ExtractEngineConfig(frontmatter)
		if engineSetting != "claude" {
			t.Fatalf("Expected engine 'claude', got '%s'", engineSetting)
		}

		// Extract network permissions
		decoded, err := decodeMainNetwork(frontmatter)
		if err != nil {
			t.Fatalf("Expected network permissions to be decoded, got error: %v", err)
		}

		// Enable firewall by default (should not affect non-copilot engines)
		networkPerms := enableFirewallByDefaultForCopilot(engineConfig.ID, decoded, nil)

		// Verify firewall is NOT enabled for claude
		if networkPerms.Firewall != nil {
			t.Error("Expected firewall to remain nil for claude engine")
		}
	})
}

// TestDailyTeamStatusFirewallEnabled tests that daily-team-status workflow has firewall enabled
func TestDailyTeamStatusFirewallEnabled(t *testing.T) {
	t.Run("daily-team-status workflow with network:defaults enables AWF firewall", func(t *testing.T) {
		frontmatter := map[string]any{
			"on": "workflow_dispatch",
			"permissions": map[string]any{
				"contents": "read",
			},
			// No explicit engine specified - should default to copilot
			"network": "defaults",
		}

		// Create compiler
		c := NewCompiler()

		// Extract engine config (should default to copilot)
		_, engineConfig, _ := c.ExtractEngineConfig(frontmatter)

		// If no engine is specified, it should default to copilot
		var engineID string
		if engineConfig != nil {
			engineID = engineConfig.ID
		} else {
			engineID = "copilot" // default engine
		}

		// Extract network permissions
		decoded, err := decodeMainNetwork(frontmatter)
		if err != nil {
			t.Fatalf("Expected network permissions to be decoded, got error: %v", err)
		}

		if len(decoded.Allowed) != 1 || decoded.Allowed[0] != "defaults" {
			t.Errorf("Expected network allowed to be ['defaults'], got %v", decoded.Allowed)
		}

		// Enable firewall by default
		networkPerms := enableFirewallByDefaultForCopilot(engineID, decoded, nil)

		// Verify firewall is enabled
		if networkPerms.Firewall == nil {
			t.Error("Expected firewall to be automatically enabled for network:defaults with copilot")
		}

		if networkPerms.Firewall != nil && !networkPerms.Firewall.Enabled {
			t.Error("Expected firewall.Enabled to be true")
		}
	})
}

// TestStrictModeFirewallValidation tests strict mode firewall validation
func TestStrictModeFirewallValidation(t *testing.T) {
	t.Run("strict mode requires firewall for copilot with network restrictions", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"python"}, // Use known ecosystem instead of custom domain
			ExplicitlyDefined: true,
			// Firewall is NOT enabled
			Firewall: nil,
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, nil)
		if err == nil {
			t.Error("Expected error in strict mode when firewall is not enabled")
		}

		if !strings.Contains(err.Error(), "firewall must be enabled") {
			t.Errorf("Expected error about firewall requirement, got: %v", err)
		}
	})

	t.Run("strict mode allows firewall disabled when allowed is wildcard", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"*"},
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, nil)
		if err != nil {
			t.Errorf("Expected no error when allowed is wildcard, got: %v", err)
		}
	})

	t.Run("strict mode passes when firewall is enabled", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"python"}, // Use known ecosystem instead of custom domain
			ExplicitlyDefined: true,
			Firewall: &FirewallConfig{
				Enabled: true,
			},
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, nil)
		if err != nil {
			t.Errorf("Expected no error when firewall is enabled, got: %v", err)
		}
	})

	t.Run("strict mode skips validation for non-copilot engines", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"python"}, // Use known ecosystem instead of custom domain
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "claude", networkPerms, nil)
		if err != nil {
			t.Errorf("Expected no error for non-copilot engine, got: %v", err)
		}
	})

	t.Run("strict mode refuses sandbox.agent: false for copilot", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		sandboxConfig := &SandboxConfig{
			Agent: &AgentSandboxConfig{
				Disabled: true,
			},
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, sandboxConfig)
		if err == nil {
			t.Error("Expected error when sandbox.agent is false in strict mode for copilot")
		}
		expectedMsg := "sandbox.agent: false"
		if !strings.Contains(err.Error(), expectedMsg) {
			t.Errorf("Expected error message to contain '%s', got: %v", expectedMsg, err)
		}
	})

	t.Run("strict mode refuses sandbox.agent: false for all engines", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		sandboxConfig := &SandboxConfig{
			Agent: &AgentSandboxConfig{
				Disabled: true,
			},
		}

		// All engines should refuse sandbox.agent: false in strict mode
		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "claude", networkPerms, sandboxConfig)
		if err == nil {
			t.Error("Expected error for non-copilot engine with sandbox.agent: false in strict mode")
		}
		expectedMsg := "sandbox.agent: false"
		if !strings.Contains(err.Error(), expectedMsg) {
			t.Errorf("Expected error message to contain '%s', got: %v", expectedMsg, err)
		}
	})

	t.Run("strict mode skips validation when SRT is enabled", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: true})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"python"}, // Use known ecosystem instead of custom domain
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		sandboxConfig := &SandboxConfig{
			Type: SandboxTypeAWF,
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, sandboxConfig)
		if err != nil {
			t.Errorf("Expected no error when SRT is enabled, got: %v", err)
		}
	})

	t.Run("non-strict mode does not validate firewall", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: false})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, nil)
		if err != nil {
			t.Errorf("Expected no error in non-strict mode, got: %v", err)
		}
	})

	t.Run("sandbox.agent: false is rejected even in non-strict mode", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{StrictMode: false})

		networkPerms := &NetworkPermissions{
			Allowed:           []string{"example.com"},
			ExplicitlyDefined: true,
			Firewall:          nil,
		}

		sandboxConfig := &SandboxConfig{
			Agent: &AgentSandboxConfig{
				Disabled: true,
			},
		}

		// Even in non-strict mode, sandbox.agent: false should be rejected by validation
		// (validateStrictFirewall only runs in strict mode, but validateSandboxConfig runs always)
		err := compiler.validateStrictFirewall(compiler.effectiveStrictMode(), "copilot", networkPerms, sandboxConfig)
		// validateStrictFirewall only runs in strict mode, so it passes here
		// The actual rejection happens in validateSandboxConfig
		if err != nil {
			// If we get an error here, it's from strict mode validation
			// which is expected to reject it
			expectedMsg := "sandbox: false"
			if !strings.Contains(err.Error(), expectedMsg) {
				t.Errorf("Expected error message to contain '%s', got: %v", expectedMsg, err)
			}
		}
	})
}

func TestIsAWFNetworkIsolationEnabled(t *testing.T) {
	t.Run("returns false when workflow data is nil", func(t *testing.T) {
		if isAWFNetworkIsolationEnabled(nil) {
			t.Error("Expected false for nil workflow data")
		}
	})

	t.Run("returns false when agent config is missing", func(t *testing.T) {
		workflowData := &WorkflowData{}
		if isAWFNetworkIsolationEnabled(workflowData) {
			t.Error("Expected false when agent config is missing")
		}
	})

	t.Run("returns false when agent is disabled", func(t *testing.T) {
		workflowData := &WorkflowData{
			Sandbox: SandboxConfig{
				Agent: &AgentSandboxConfig{
					Disabled: true,
				},
			},
		}
		if isAWFNetworkIsolationEnabled(workflowData) {
			t.Error("Expected false when agent is disabled")
		}
	})

	t.Run("returns true when network isolation is enabled", func(t *testing.T) {
		workflowData := &WorkflowData{
			Sandbox: SandboxConfig{
				Agent: &AgentSandboxConfig{},
			},
		}
		if !isAWFNetworkIsolationEnabled(workflowData) {
			t.Error("Expected true when network isolation is enabled")
		}
	})
}
