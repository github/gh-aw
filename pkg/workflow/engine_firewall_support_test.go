//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHasNetworkRestrictions(t *testing.T) {
	t.Run("nil permissions have no restrictions", func(t *testing.T) {
		if hasNetworkRestrictions(nil) {
			t.Error("nil permissions should not have restrictions")
		}
	})

	t.Run("defaults mode has no restrictions", func(t *testing.T) {
		perms := &NetworkPermissions{
			Allowed: []string{"defaults"},
		}
		if hasNetworkRestrictions(perms) {
			t.Error("defaults mode should not have restrictions")
		}
	})

	t.Run("blocked domains restrict defaults mode", func(t *testing.T) {
		perms := &NetworkPermissions{
			Allowed: []string{"defaults"},
			Blocked: []string{"tracker.example.com"},
		}
		if !hasNetworkRestrictions(perms) {
			t.Error("blocked domains should restrict defaults mode")
		}
	})

	t.Run("allowed domains define restrictions", func(t *testing.T) {
		perms := &NetworkPermissions{
			Allowed: []string{"example.com", "api.github.com"},
		}
		if !hasNetworkRestrictions(perms) {
			t.Error("allowed domains should indicate restrictions")
		}
	})

	t.Run("empty allowed list with no mode is a restriction", func(t *testing.T) {
		perms := &NetworkPermissions{
			Allowed:           []string{},
			ExplicitlyDefined: true,
		}
		if !hasNetworkRestrictions(perms) {
			t.Error("empty object {} should indicate deny-all restriction")
		}
	})
}

func TestCheckNetworkSupport_NoRestrictions(t *testing.T) {
	compiler := NewCompiler()

	t.Run("no restrictions with copilot engine", func(t *testing.T) {
		engine := NewCopilotEngine()
		perms := &NetworkPermissions{Allowed: []string{"defaults"}}
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
	})

	t.Run("no restrictions with claude engine", func(t *testing.T) {
		engine := NewClaudeEngine()
		perms := &NetworkPermissions{Allowed: []string{"defaults"}}
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
	})

	t.Run("nil permissions with any engine", func(t *testing.T) {
		engine := NewCodexEngine()
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, nil)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
	})
}

func TestCheckNetworkSupport_WithRestrictions(t *testing.T) {
	t.Run("copilot engine with restrictions - no warning without web tools", func(t *testing.T) {
		compiler := NewCompiler()
		engine := NewCopilotEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com", "api.github.com"},
		}

		initialWarnings := compiler.BatchReport().WarningCount
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
		if compiler.BatchReport().WarningCount != initialWarnings {
			t.Error("Should not emit warning for copilot engine without enabled web tools")
		}
	})

	t.Run("claude engine with restrictions - no warning (supports firewall)", func(t *testing.T) {
		compiler := NewCompiler()
		engine := NewClaudeEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
		}

		initialWarnings := compiler.BatchReport().WarningCount
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
		if compiler.BatchReport().WarningCount != initialWarnings {
			t.Error("Should not emit warning for claude engine with network restrictions (supports firewall)")
		}
	})

	t.Run("codex engine with restrictions - no warning", func(t *testing.T) {
		compiler := NewCompiler()
		engine := NewCodexEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"api.openai.com"},
		}

		initialWarnings := compiler.BatchReport().WarningCount
		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error, got: %v", err)
		}
		if compiler.BatchReport().WarningCount != initialWarnings {
			t.Error("Should not emit warning for codex engine with network restrictions")
		}
	})

}

func TestCheckNetworkSupport_StrictMode(t *testing.T) {
	t.Run("strict mode: copilot engine with restrictions - no error without web tools", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.strictMode = true
		engine := NewCopilotEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
		}

		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		require.NoError(t, err)
	})

	t.Run("strict mode: claude engine with restrictions - no error (claude supports firewall)", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.strictMode = true
		engine := NewClaudeEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
		}

		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error for claude in strict mode (supports firewall), got: %v", err)
		}
	})

	t.Run("strict mode: codex engine with restrictions - no error", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.strictMode = true
		engine := NewCodexEngine()
		perms := &NetworkPermissions{
			Allowed: []string{"api.openai.com"},
		}

		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error for codex in strict mode, got: %v", err)
		}
	})

	t.Run("strict mode: no restrictions - no error", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.strictMode = true
		engine := NewClaudeEngine()
		perms := &NetworkPermissions{Allowed: []string{"defaults"}}

		err := compiler.checkNetworkSupport(compiler.effectiveStrictMode(), engine, perms)
		if err != nil {
			t.Errorf("Expected no error when no restrictions in strict mode, got: %v", err)
		}
	})
}

func TestValidateCopilotWebToolsSupport(t *testing.T) {
	type testCase struct {
		name         string
		engine       CodingAgentEngine
		engineConfig *EngineConfig
		tools        map[string]any
		strictMode   bool
		wantErr      bool
		wantWarnings int
		errContains  []string
	}
	tests := []testCase{
		{
			name:   "non-strict web-fetch can use the MCP fallback",
			engine: NewCopilotEngine(),
			tools:  map[string]any{"web-fetch": nil},
		},
		{
			name:        "non-strict web-search is rejected",
			engine:      NewCopilotEngine(),
			tools:       map[string]any{"web-search": map[string]any{}},
			wantErr:     true,
			errContains: []string{"tools.web-search", "offline BYOK mode", "MCP server"},
		},
		{
			name:        "non-strict enabled tools produce errors",
			engine:      NewCopilotEngine(),
			tools:       map[string]any{"web-fetch": true, "web-search": true},
			wantErr:     true,
			errContains: []string{"tools.web-search"},
		},
		{
			name:       "strict web-fetch can use the MCP fallback",
			engine:     NewCopilotEngine(),
			tools:      map[string]any{"web-fetch": true},
			strictMode: true,
		},
		{
			name:       "strict enabled tools produce errors",
			engine:     NewCopilotEngine(),
			tools:      map[string]any{"web-fetch": nil, "web-search": true},
			strictMode: true,
			wantErr:    true,
			errContains: []string{
				"tools.web-search",
				"offline BYOK mode",
				"COPILOT_OFFLINE=true",
				"use a supported engine",
				"engine: codex",
			},
		},
		{
			name:         "old pinned version does not bypass rejection",
			engine:       NewCopilotEngine(),
			engineConfig: &EngineConfig{Version: "1.0.86"},
			tools:        map[string]any{"web-search": true},
			strictMode:   true,
			wantErr:      true,
			errContains:  []string{"tools.web-search", "offline BYOK mode"},
		},
		{
			name:       "disabled tools are allowed",
			engine:     NewCopilotEngine(),
			tools:      map[string]any{"web-fetch": false, "web-search": false},
			strictMode: true,
		},
		{
			name:       "unrelated tools are allowed",
			engine:     NewCopilotEngine(),
			tools:      map[string]any{"github": nil, "bash": []any{"git"}},
			strictMode: true,
		},
		{
			name:        "tools are rejected without network restrictions",
			engine:      NewCopilotEngine(),
			tools:       map[string]any{"web-fetch": nil, "web-search": nil},
			strictMode:  true,
			wantErr:     true,
			errContains: []string{"tools.web-search"},
		},
		{
			name:         "SDK MCP fetch is allowed",
			engine:       NewCopilotEngine(),
			engineConfig: &EngineConfig{CopilotSDK: true},
			tools:        map[string]any{"web-fetch": nil},
			strictMode:   true,
		},
		{
			name:         "SDK native search remains unavailable",
			engine:       NewCopilotEngine(),
			engineConfig: &EngineConfig{CopilotSDK: true},
			tools:        map[string]any{"web-fetch": nil, "web-search": nil},
			wantErr:      true,
			errContains:  []string{"tools.web-search", "offline BYOK mode"},
		},
	}

	for _, engine := range []CodingAgentEngine{NewCodexEngine(), NewPiEngine(), NewClaudeEngine()} {
		tests = append(tests, testCase{
			name:       "web tools with " + engine.GetID() + " are allowed",
			engine:     engine,
			tools:      map[string]any{"web-fetch": nil, "web-search": nil},
			strictMode: true,
		})
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler(WithFailFast(false))
			compiler.strictMode = tt.strictMode

			err := compiler.validateCopilotWebToolsSupport(tt.engine, &WorkflowData{Engine: tt.engineConfig, Tools: NewTools(tt.tools)})

			if tt.wantErr {
				require.Error(t, err)
				for _, expected := range tt.errContains {
					require.ErrorContains(t, err, expected)
				}
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantWarnings, compiler.BatchReport().WarningCount)
		})
	}
}

func TestToolsNetworkSupportCompilation(t *testing.T) {
	workflow := func(engine string, strict bool) string {
		return fmt.Sprintf(`---
on: workflow_dispatch
engine: %s
strict: %t
network:
  allowed:
    - example.com
tools:
  web-fetch:
  web-search:
---
Test firewall-bound tool validation.
`, engine, strict)
	}

	t.Run("non-strict mode rejects unavailable tools", func(t *testing.T) {
		compiler := NewCompiler(WithFailFast(false))
		_, err := compiler.ParseWorkflowString(workflow("copilot", false), "non-strict-tools.md")
		require.ErrorContains(t, err, "tools.web-search")
		assert.Equal(t, 0, compiler.BatchReport().WarningCount)
	})

	t.Run("strict mode rejects Copilot web tools", func(t *testing.T) {
		compiler := NewCompiler(WithFailFast(false))
		_, err := compiler.ParseWorkflowString(workflow("copilot", true), "strict-copilot-tools.md")
		require.Error(t, err)
		require.ErrorContains(t, err, "tools.web-search")
		require.ErrorContains(t, err, "offline BYOK mode")
		require.NotContains(t, err.Error(), "engine: claude")
	})

	t.Run("strict mode rejects unavailable Copilot web-search for old versions", func(t *testing.T) {
		compiler := NewCompiler()
		_, err := compiler.ParseWorkflowString(`---
on: workflow_dispatch
engine:
  id: copilot
  version: "1.0.86"
strict: true
network:
  allowed:
    - example.com
tools:
  web-search:
---
Test unavailable web-search firewall validation.
`, "strict-copilot-old-web-search.md")
		require.ErrorContains(t, err, "tools.web-search")
		require.ErrorContains(t, err, "offline BYOK mode")
	})

	t.Run("strict mode allows web tools for Claude", func(t *testing.T) {
		compiler := NewCompiler(WithFailFast(false))
		_, err := compiler.ParseWorkflowString(workflow("claude", true), "strict-claude-tools.md")
		require.NoError(t, err)
	})
}

func TestCopilotNetworkSupportCompilation(t *testing.T) {
	workflow := func(strict bool) string {
		return fmt.Sprintf(`---
on: workflow_dispatch
engine: copilot
strict: %t
network:
  allowed:
    - example.com
---
Test Copilot firewall-bound engine validation.
`, strict)
	}

	t.Run("non-strict mode compiles without warning when web tools are disabled", func(t *testing.T) {
		compiler := NewCompiler()
		_, err := compiler.ParseWorkflowString(workflow(false), "non-strict-copilot.md")
		require.NoError(t, err)
		assert.Equal(t, 0, compiler.BatchReport().WarningCount)
	})

	t.Run("strict mode accepts Copilot when web tools are disabled", func(t *testing.T) {
		compiler := NewCompiler()
		_, err := compiler.ParseWorkflowString(workflow(true), "strict-copilot.md")
		require.NoError(t, err)
	})
}

func TestCheckFirewallDisable(t *testing.T) {
	t.Run("firewall enabled - no validation", func(t *testing.T) {
		compiler := NewCompiler()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
			Firewall: &FirewallConfig{
				Enabled: true,
			},
		}

		err := compiler.checkFirewallDisable(compiler.effectiveStrictMode(), perms)
		if err != nil {
			t.Errorf("Expected no error when firewall is enabled, got: %v", err)
		}
	})

	t.Run("firewall disabled with no restrictions - no warning", func(t *testing.T) {
		compiler := NewCompiler()
		perms := &NetworkPermissions{
			Firewall: &FirewallConfig{
				Enabled: false,
			},
		}

		initialWarnings := compiler.BatchReport().WarningCount
		err := compiler.checkFirewallDisable(compiler.effectiveStrictMode(), perms)
		if err != nil {
			t.Errorf("Expected no error when firewall is disabled with no restrictions, got: %v", err)
		}
		if compiler.BatchReport().WarningCount != initialWarnings {
			t.Error("Should not emit warning when firewall is disabled with no restrictions")
		}
	})

	t.Run("firewall disabled with restrictions - warning emitted", func(t *testing.T) {
		compiler := NewCompiler()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
			Firewall: &FirewallConfig{
				Enabled: false,
			},
		}

		initialWarnings := compiler.BatchReport().WarningCount
		err := compiler.checkFirewallDisable(compiler.effectiveStrictMode(), perms)
		if err != nil {
			t.Errorf("Expected no error in non-strict mode, got: %v", err)
		}
		if compiler.BatchReport().WarningCount != initialWarnings+1 {
			t.Error("Should emit warning when firewall is disabled with restrictions")
		}
	})

	t.Run("strict mode: firewall disabled with restrictions - error", func(t *testing.T) {
		compiler := NewCompiler()
		compiler.strictMode = true
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
			Firewall: &FirewallConfig{
				Enabled: false,
			},
		}

		err := compiler.checkFirewallDisable(compiler.effectiveStrictMode(), perms)
		if err == nil {
			t.Error("Expected error in strict mode when firewall is disabled with restrictions")
		}
		if !strings.Contains(err.Error(), "strict mode") {
			t.Errorf("Error should mention strict mode, got: %v", err)
		}
	})

	t.Run("nil firewall config - no validation", func(t *testing.T) {
		compiler := NewCompiler()
		perms := &NetworkPermissions{
			Allowed: []string{"example.com"},
		}

		err := compiler.checkFirewallDisable(compiler.effectiveStrictMode(), perms)
		if err != nil {
			t.Errorf("Expected no error when firewall config is nil, got: %v", err)
		}
	})
}

func TestGenerateFirewallLogParsingStepFixesFirewallPermissions(t *testing.T) {
	step := generateFirewallLogParsingStep("test-workflow", nil)
	stepContent := strings.Join(step, "\n")
	expectedLogsDir := constants.AWFProxyLogsDir.String()

	if !strings.Contains(stepContent, "AWF_LOGS_DIR: "+expectedLogsDir) {
		t.Error("Expected firewall log parsing step to keep AWF_LOGS_DIR set to logs directory")
	}

	// Step should invoke the extracted script (not --rootless for non-network-isolation)
	if !strings.Contains(stepContent, `bash "${RUNNER_TEMP}/gh-aw/actions/print_firewall_logs.sh"`) {
		t.Error("Expected firewall log parsing step to invoke print_firewall_logs.sh")
	}

	// Default (non-network-isolation) mode must NOT pass --rootless
	if strings.Contains(stepContent, "--rootless") {
		t.Error("Expected firewall log parsing step to not pass --rootless when network isolation is disabled")
	}
}

func TestGenerateFirewallLogParsingStepNetworkIsolationOmitsSudo(t *testing.T) {
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				ID: "awf",
			},
		},
	}
	step := generateFirewallLogParsingStep("test-workflow", workflowData)
	stepContent := strings.Join(step, "\n")

	// Step should invoke the extracted script with --rootless for network-isolation mode
	if !strings.Contains(stepContent, `bash "${RUNNER_TEMP}/gh-aw/actions/print_firewall_logs.sh" --rootless`) {
		t.Error("Expected firewall log parsing step to invoke print_firewall_logs.sh --rootless in network-isolation mode")
	}
}

func TestGenerateFirewallLogParsingStepWithPrivilegedRuntime(t *testing.T) {
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				ID:      "awf",
				Runtime: AgentRuntimeCloudHypervisor,
			},
		},
	}
	step := generateFirewallLogParsingStep("test-workflow", workflowData)
	stepContent := strings.Join(step, "\n")

	// Runtime profiles that run AWF with sudo must invoke the script without --rootless
	if !strings.Contains(stepContent, `bash "${RUNNER_TEMP}/gh-aw/actions/print_firewall_logs.sh"`) {
		t.Error("Expected firewall log parsing step to invoke print_firewall_logs.sh for a privileged runtime")
	}
	if strings.Contains(stepContent, "--rootless") {
		t.Error("Expected no --rootless flag for a privileged runtime profile")
	}
}

func TestGenerateFirewallLogParsingStepLegacySecurityOmitsRootless(t *testing.T) {
	// When legacy-security: enable is set, AWF ran with full sudo access, so the
	// log parsing script must use plain sudo (no --rootless), even though
	// NetworkIsolation defaults to true.
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		Sandbox: SandboxConfig{
			Agent: &AgentSandboxConfig{
				ID:      "awf",
				Runtime: AgentRuntimeDockerSudoIptables,
			},
		},
	}
	step := generateFirewallLogParsingStep("test-workflow", workflowData)
	stepContent := strings.Join(step, "\n")

	// Legacy-security mode must NOT pass --rootless to the log parsing script.
	if strings.Contains(stepContent, "--rootless") {
		t.Error("Expected no --rootless flag when legacy-security: enable is set (AWF has full sudo access)")
	}

	if !strings.Contains(stepContent, `bash "${RUNNER_TEMP}/gh-aw/actions/print_firewall_logs.sh"`) {
		t.Error("Expected firewall log parsing step to invoke print_firewall_logs.sh")
	}
}
