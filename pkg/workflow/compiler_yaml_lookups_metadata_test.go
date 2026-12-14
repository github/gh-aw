//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExternalDetectorSDKVersionMetadata(t *testing.T) {
	compiler := NewCompiler()
	for _, tc := range []struct {
		name        string
		driver      string
		cliPin      string
		wantCLI     string
		wantVersion string
		wantInstall string
	}{
		{
			name:        "custom command is ignored",
			wantCLI:     string(constants.DefaultCopilotSDKNPMCLIVersion),
			wantVersion: string(constants.DefaultCopilotSDKNPMVersion),
			wantInstall: copilotSDKNodeInstallCommand,
		},
		{
			name:        "explicit Python driver is retained",
			driver:      "driver.py",
			wantCLI:     string(constants.DefaultCopilotVersion),
			wantVersion: string(constants.DefaultCopilotSDKVersion),
			wantInstall: "github-copilot-sdk==" + string(constants.DefaultCopilotSDKVersion),
		},
		{
			name:        "explicit CLI pin wins",
			cliPin:      "1.0.101",
			wantCLI:     "1.0.101",
			wantVersion: string(constants.DefaultCopilotSDKNPMVersion),
			wantInstall: copilotSDKNodeInstallCommand,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := &WorkflowData{
				AI:     "claude",
				Slices: FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{string(constants.GHAWDetectionFeatureFlag): true}}},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{
							ID:         "copilot",
							CopilotSDK: true,
							Version:    tc.cliPin,
							Command:    "python3 driver.py",
							Driver:     tc.driver,
						},
					},
				},
			}
			install := strings.Join(compiler.buildInstallDetectionEngineForExternalDetectorStep(data), "\n")
			if !strings.Contains(install, tc.wantInstall) {
				t.Fatalf("Expected detector installation to contain %q, got:\n%s", tc.wantInstall, install)
			}
			if !strings.Contains(install, `install_copilot_cli.sh" `+tc.wantCLI+" ") {
				t.Fatalf("Expected detector to install CLI version %q, got:\n%s", tc.wantCLI, install)
			}
			versions := compiler.collectEngineVersionsForMetadata(data)
			if got := versions["copilot"]; got != tc.wantCLI {
				t.Fatalf("Expected detector CLI version %q in metadata, got %q", tc.wantCLI, got)
			}
			if got := versions["copilot-sdk"]; got != tc.wantVersion {
				t.Fatalf("Expected detector SDK version %q in metadata, got %q", tc.wantVersion, got)
			}
		})
	}
}

func TestCollectEngineVersionsForMetadata(t *testing.T) {
	compiler := NewCompiler()
	t.Run("only active main engine versions are included", func(t *testing.T) {
		data := &WorkflowData{
			AI: "copilot",
			EngineConfig: &EngineConfig{
				ID:         "copilot",
				Version:    "1.2.3-custom",
				CopilotSDK: true,
			},
		}

		versions := compiler.collectEngineVersionsForMetadata(data)
		if versions["copilot"] != "1.2.3-custom" {
			t.Fatalf("Expected copilot override version, got: %q", versions["copilot"])
		}
		if versions["copilot-sdk"] != string(constants.DefaultCopilotSDKNPMVersion) {
			t.Fatalf("Expected npm SDK version, got: %q", versions["copilot-sdk"])
		}
		if _, exists := versions["claude"]; exists {
			t.Fatal("Did not expect inactive claude engine version in metadata map")
		}
	})

	t.Run("non-npm drivers keep their own SDK version", func(t *testing.T) {
		data := &WorkflowData{
			AI:           "copilot",
			EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true, Driver: "driver.py"},
		}
		versions := compiler.collectEngineVersionsForMetadata(data)
		if versions["copilot-sdk"] != string(constants.DefaultCopilotSDKVersion) {
			t.Fatalf("Expected non-npm SDK version, got: %q", versions["copilot-sdk"])
		}
	})

	t.Run("includes active detection engine version", func(t *testing.T) {
		data := &WorkflowData{
			AI: "copilot",
			EngineConfig: &EngineConfig{
				ID: "copilot",
			},
			SafeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{
					EngineConfig: &EngineConfig{
						ID:      "claude",
						Version: "2.2.0-custom",
					},
				},
			},
		}

		versions := compiler.collectEngineVersionsForMetadata(data)
		if versions["copilot"] == "" {
			t.Fatal("Expected active main engine version for copilot")
		}
		if versions["claude"] != "2.2.0-custom" {
			t.Fatalf("Expected active detection engine override version, got: %q", versions["claude"])
		}
	})

	t.Run("deprecated flag records bundled SDK versions", func(t *testing.T) {
		for _, features := range []map[string]any{nil, {string(constants.GHAWDetectionFeatureFlag): true}, {string(constants.GHAWDetectionFeatureFlag): false}} {
			data := &WorkflowData{
				AI:     "claude",
				Slices: FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: features}},
				SafeOutputs: &SafeOutputsConfig{
					ThreatDetection: &ThreatDetectionConfig{
						EngineConfig: &EngineConfig{ID: "copilot", CopilotSDK: true},
					},
				},
			}
			versions := compiler.collectEngineVersionsForMetadata(data)
			if got := versions["copilot"]; got != string(constants.DefaultCopilotSDKNPMCLIVersion) {
				t.Fatalf("Expected the CLI version paired with the bundled detector SDK, got %q", got)
			}
			if got := versions["copilot-sdk"]; got != string(constants.DefaultCopilotSDKNPMVersion) {
				t.Fatalf("Expected bundled detector SDK version despite deprecated flag, got %q", got)
			}
		}
	})
}

func TestFormatAgentImageRunnerIdentifier(t *testing.T) {
	t.Run("string value", func(t *testing.T) {
		if got := formatAgentImageRunnerIdentifier("ubuntu-latest"); got != "ubuntu-latest" {
			t.Fatalf("Expected string runner identifier, got: %q", got)
		}
	})

	t.Run("array value", func(t *testing.T) {
		if got := formatAgentImageRunnerIdentifier([]any{"self-hosted", "linux"}); got != `["self-hosted","linux"]` {
			t.Fatalf("Expected serialized array runner identifier, got: %q", got)
		}
	})

	t.Run("object value", func(t *testing.T) {
		got := formatAgentImageRunnerIdentifier(map[string]any{"group": "linux-pool", "labels": []any{"linux"}})
		if got != `{"group":"linux-pool","labels":["linux"]}` {
			t.Fatalf("Expected serialized object runner identifier, got: %q", got)
		}
	})

	t.Run("CompileWorkflowData backfills AgentImageRunner from explicit RunsOn without emitting defaulted runner", func(t *testing.T) {
		dir := t.TempDir()
		explicitPath := filepath.Join(dir, "explicit.md")
		require.NoError(t, os.WriteFile(explicitPath, []byte("---\non: workflow_dispatch\n---\nTest.\n"), 0o644))
		explicitData := &WorkflowData{
			Name:              "explicit",
			Triggers:          TriggerSummary{YAML: "on:\n  workflow_dispatch:"},
			AI:                "copilot",
			EngineConfig:      &EngineConfig{ID: "copilot"},
			RunsOn:            "runs-on:\n  - self-hosted\n  - linux",
			ParsedFrontmatter: &FrontmatterConfig{},
			RawMarkdown:       "Test.\n",
			FrontmatterYAML:   "on: workflow_dispatch",
		}
		require.NoError(t, NewCompiler().CompileWorkflowData(explicitData, explicitPath))
		assert.Equal(t, `["self-hosted","linux"]`, explicitData.AgentImageRunner)
		explicitLock, err := os.ReadFile(filepath.Join(dir, "explicit.lock.yml"))
		require.NoError(t, err)
		assert.Contains(t, string(explicitLock), `"agent_image_runner":"[\"self-hosted\",\"linux\"]"`)

		explicitData.RunsOn = "runs-on: ubuntu-24.04"
		require.NoError(t, NewCompiler().CompileWorkflowData(explicitData, explicitPath))
		explicitLock, err = os.ReadFile(filepath.Join(dir, "explicit.lock.yml"))
		require.NoError(t, err)
		assert.Contains(t, string(explicitLock), `"agent_image_runner":"ubuntu-24.04"`)

		explicitData.RunsOn = ""
		require.NoError(t, NewCompiler().CompileWorkflowData(explicitData, explicitPath))
		explicitLock, err = os.ReadFile(filepath.Join(dir, "explicit.lock.yml"))
		require.NoError(t, err)
		assert.NotContains(t, string(explicitLock), `"agent_image_runner"`)

		defaultPath := filepath.Join(dir, "default.md")
		require.NoError(t, os.WriteFile(defaultPath, []byte("---\non: workflow_dispatch\n---\nTest.\n"), 0o644))
		defaultData := &WorkflowData{
			Name:              "default",
			Triggers:          TriggerSummary{YAML: "on:\n  workflow_dispatch:"},
			AI:                "copilot",
			EngineConfig:      &EngineConfig{ID: "copilot"},
			ParsedFrontmatter: &FrontmatterConfig{},
			RawMarkdown:       "Test.\n",
			FrontmatterYAML:   "on: workflow_dispatch",
		}
		require.NoError(t, NewCompiler().CompileWorkflowData(defaultData, defaultPath))
		assert.Empty(t, defaultData.AgentImageRunner)
		defaultLock, err := os.ReadFile(filepath.Join(dir, "default.lock.yml"))
		require.NoError(t, err)
		assert.NotContains(t, string(defaultLock), `"agent_image_runner"`)
	})
}
