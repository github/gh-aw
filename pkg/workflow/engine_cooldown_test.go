//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEngineCooldownParsingAndValidation(t *testing.T) {
	for _, inline := range []bool{false, true} {
		for _, test := range []struct {
			name  string
			value any
			valid bool
			days  int
		}{
			{"zero", 0, true, 0}, {"positive", 7, true, 7},
			{"yaml-integer", uint64(5), true, 5}, {"json-integer", float64(3), true, 3},
			{"json-number", json.Number("3"), true, 3},
			{"negative", -1, false, 0}, {"boolean", false, false, 0},
			{"string", "3", false, 0}, {"fraction", 1.5, false, 0},
			{"null", nil, false, 0}, {"array", []any{3}, false, 0},
			{"object", map[string]any{}, false, 0}, {"overflow", uint64(math.MaxUint64), false, 0},
		} {
			t.Run(fmt.Sprintf("%t/%s", inline, test.name), func(t *testing.T) {
				obj := map[string]any{"id": "codex", "cooldown": test.value}
				if inline {
					delete(obj, "id")
					obj["runtime"] = map[string]any{"id": "codex"}
				}
				_, config, _ := NewCompiler().ExtractEngineConfig(map[string]any{"engine": obj})
				err := validateEngineCooldown(config)
				if !test.valid {
					var fieldErr *WorkflowValidationError
					require.ErrorAs(t, config.CooldownError, &fieldErr)
					assert.Same(t, fieldErr, err)
					assert.Equal(t, SeverityMedium, fieldErr.Severity)
					assert.Equal(t, "configuration", fieldErr.Category)
					return
				}
				require.NoError(t, err)
				require.NotNil(t, config.Cooldown)
				assert.Equal(t, test.days, *config.Cooldown)
			})
		}
	}
	for _, frontmatter := range []map[string]any{
		{}, {"engine": "codex"}, {"engine": map[string]any{"id": "codex"}},
		{"engine": map[string]any{"runtime": map[string]any{"id": "codex"}}},
	} {
		_, config, _ := NewCompiler().ExtractEngineConfig(frontmatter)
		if config != nil {
			assert.Nil(t, config.Cooldown)
		}
		assert.Equal(t, 3, resolveEngineCooldownDays(&WorkflowData{Engine: config}))
	}
}

func TestApplyEngineCooldownFieldRejectsNativeIntOverflow(t *testing.T) {
	if strconv.IntSize != 32 {
		t.Skip("native int overflow case only applies to 32-bit platforms")
	}

	_, config, _ := NewCompiler().ExtractEngineConfig(map[string]any{"engine": map[string]any{"cooldown": json.Number("2147483648")}})
	require.Error(t, validateEngineCooldown(config))
	assert.Nil(t, config.Cooldown)
}

func TestEngineCooldownInstalls(t *testing.T) {
	def := &EngineDefinition{
		ID: "testcooldown", Version: "1.2.3",
		Behaviors: &EngineBehaviorDefinition{
			Installation: &EngineInstallationDefinition{
				PackageManager: "npm", PackageName: "testcooldown", BinaryName: "testcooldown",
				StepName: "Install testcooldown",
			},
		},
	}
	behavior, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	engines := []CodingAgentEngine{NewClaudeEngine(), NewCodexEngine(), NewPiEngine(), NewGeminiEngine(), behavior}
	for _, name := range []string{"crush", "deepseek-harness", "factory", "opencode"} {
		content, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "shared", name+".md"))
		require.NoError(t, err)
		frontmatter, err := extractMarkdownFrontmatterYAML(content)
		require.NoError(t, err)
		var definition engineDefinitionFile
		require.NoError(t, yaml.Unmarshal(frontmatter, &definition))
		engine, err := NewBehaviorDefinedEngine(&definition.Engine)
		require.NoError(t, err)
		engines = append(engines, engine)
	}
	for _, engine := range engines {
		for _, days := range []int{0, 3, 7} {
			for _, version := range []string{"1.2.3", "${{ inputs.engine-version }}"} {
				t.Run(fmt.Sprintf("%s/%d/%s", engine.GetID(), days, version), func(t *testing.T) {
					data := &WorkflowData{
						DisplayName: "cooldown",
						Engine:      &EngineConfig{ID: engine.GetID(), Version: version, Cooldown: &days},
						Sandbox:     SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF, Runtime: AgentRuntimeNVX}},
						Runtimes:    runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Cooldown: new(false)}}},
					}
					if days == 3 {
						data.Engine.Cooldown = nil
					}
					steps := engine.GetInstallationSteps(NewMainEngineRun(data))
					var installs int
					for _, step := range steps {
						content := strings.Join(step, "\n")
						if strings.Contains(content, "npm install ") {
							installs++
							assert.Contains(t, content, fmt.Sprintf("NPM_CONFIG_MIN_RELEASE_AGE: '%d'", days))
							if strings.Contains(version, "${{") {
								assert.Contains(t, content, `@"${ENGINE_VERSION}"`)
								assert.Contains(t, content, "ENGINE_VERSION: "+version)
							}
						}
					}
					assert.Equal(t, 2, installs, "host and microVM installs must share the age policy")
				})
			}
		}
	}
	for _, days := range []int{0, 7} {
		data := &WorkflowData{
			Engine:   &EngineConfig{ID: "copilot", Version: "${{ inputs.engine-version }}", Cooldown: &days, CopilotSDK: true},
			Runtimes: runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Cooldown: new(false)}}},
		}
		content := stepsToString(NewCopilotEngine().GetInstallationSteps(NewMainEngineRun(data)))
		assert.Contains(t, content, fmt.Sprintf("--cooldown-days %d", days))
		assert.Contains(t, content, `"${ENGINE_VERSION}"`)
		assert.Contains(t, content, copilotSDKNodeProject.installCommand(), "the SDK uses the locked npm project")
		assert.NotContains(t, content, "NPM_CONFIG_MIN_RELEASE_AGE", "the locked SDK install is independent of the CLI cooldown")
	}
}

func TestCompileEngineCooldown(t *testing.T) {
	for _, inline := range []bool{false, true} {
		for _, strict := range []bool{false, true} {
			for _, value := range []string{"0", "7", "-1", "false", `"3"`, "1.5", "null"} {
				t.Run(fmt.Sprintf("%t/%t/%s", inline, strict, value), func(t *testing.T) {
					engine := "  id: codex\n"
					if inline {
						engine = "  runtime:\n    id: codex\n"
					}
					path := filepath.Join(t.TempDir(), "cooldown.md")
					content := fmt.Sprintf("---\non: workflow_dispatch\nstrict: %t\nnetwork: defaults\nengine:\n%s  cooldown: %s\n---\nInspect the repository.\n", strict, engine, value)
					require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
					err := newCooldownTestCompiler().CompileWorkflow(path)
					if value != "7" && value != "0" {
						require.Error(t, err)
						assert.Contains(t, err.Error(), "cooldown")
						return
					}
					require.NoError(t, err)
					result, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
					require.NoError(t, err)
					assert.Contains(t, string(result), "NPM_CONFIG_MIN_RELEASE_AGE: '"+value+"'")
				})
			}
		}
	}
}

func TestEngineCooldownSecondaryJobInheritance(t *testing.T) {
	data := releasePinnedWorkflowData()
	days := 7
	data.Engine.Cooldown = &days
	c := newJobBuilderCompiler()
	assert.Contains(t, strings.Join(c.buildInstallDetectionEngineForExternalDetectorStep(data), ""), "--cooldown-days 0")
	assert.NotContains(t, strings.Join(evalsDecisionSteps(c, data), ""), "--cooldown-days")
	cloned := cloneThreatDetectionEngineConfig(nil, "copilot", &EngineConfig{ID: "pi", Cooldown: &days})
	assert.Equal(t, &days, cloned.Cooldown, "age policy is not specific to an engine identity")
	zero := 0
	data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "copilot", Cooldown: &zero}
	assert.Contains(t, strings.Join(c.buildInstallDetectionEngineForExternalDetectorStep(data), ""), "--cooldown-days 0")
}

func TestEngineCooldownInheritedWithDeprecatedDetectionFlag(t *testing.T) {
	days := 7
	data := &WorkflowData{
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": false}},
		Engine: &EngineConfig{
			ID:          "pi",
			LLMProvider: LLMProviderGitHub,
			Cooldown:    &days,
		},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	compiler := newJobBuilderCompiler()
	detectionConfig := resolveExternalDetectorEngineConfig(data, "pi")
	require.NotNil(t, detectionConfig.Cooldown)
	assert.Equal(t, days, *detectionConfig.Cooldown)

	steps := strings.Join(compiler.buildInstallDetectionEngineForExternalDetectorStep(data), "")
	assert.Contains(t, steps, "install_pi_detection.sh")
	assert.Contains(t, steps, "NPM_CONFIG_MIN_RELEASE_AGE='7' bash")
	assert.NotContains(t, steps, "install_copilot_cli.sh")
}

//nolint:staticcheck // Exercise the warning for the deprecated installation setting.
func TestWarnLegacyBehaviorInstallationCooldown(t *testing.T) {
	disabled := false
	compiler := NewCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "legacy"},
		EngineDefinitions: EngineDefinitions{ByID: map[string]*EngineDefinition{"legacy": {
			ID: "legacy",
			Behaviors: &EngineBehaviorDefinition{
				Installation: &EngineInstallationDefinition{Cooldown: &disabled},
			},
		}}},
	}

	output := captureStderrOutput(t, func() {
		compiler.standaloneSteps().warnLegacyBehaviorInstallationCooldown(data.SelectedEngine(), "workflow.md")
	})
	assert.Contains(t, output, `engine definition "legacy" uses deprecated behaviors.installation.cooldown, which is ignored`)
	assert.Contains(t, output, "set workflow engine.cooldown instead")
	assert.Contains(t, output, "0 disables cooldown, including in strict mode")
	assert.Equal(t, 1, compiler.BatchReport().WarningCount)

	compiler.ResetWarningCount()
	data.SelectedEngine().Behaviors.Installation.Cooldown = nil
	output = captureStderrOutput(t, func() {
		compiler.standaloneSteps().warnLegacyBehaviorInstallationCooldown(data.SelectedEngine(), "workflow.md")
	})
	assert.Empty(t, output)
	assert.Zero(t, compiler.BatchReport().WarningCount)
}

func TestCompileEngineCooldownDetection(t *testing.T) {
	for _, strict := range []bool{false, true} {
		for _, value := range []string{"0", "7", "-1", "false", `"3"`} {
			t.Run(fmt.Sprintf("%t/%s", strict, value), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "detection.md")
				content := fmt.Sprintf(`---
on: workflow_dispatch
strict: %t
network: defaults
safe-outputs:
  create-issue:
  threat-detection:
    engine:
      id: copilot
      cooldown: %s
---
Inspect the repository.
`, strict, value)
				require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
				err := newCooldownTestCompiler().CompileWorkflow(path)
				if value != "7" && value != "0" {
					require.Error(t, err)
					assert.Contains(t, err.Error(), "cooldown")
					return
				}
				require.NoError(t, err)
				result, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
				require.NoError(t, err)
				assert.Contains(t, string(result), "--cooldown-days 0", "literal releases use compile-time age checks")
			})
		}
	}
}

func TestEngineCooldownImportOverrides(t *testing.T) {
	for _, strict := range []bool{false, true} {
		c := NewCompiler()
		c.strictMode = strict
		for _, value := range []string{"0", "7", "-1", "false", `"3"`} {
			config, _, err := c.extractEngineConfigFromJSON(`{"id":"codex","cooldown":` + value + `}`)
			if value != "7" && value != "0" {
				require.Error(t, err)
				continue
			}
			require.NoError(t, err)
			assert.NotNil(t, config.Cooldown)
		}
	}
	importedDays, overrideDays := 7, 0
	imported := &EngineConfig{Cooldown: &importedDays}
	applyMainWorkflowEngineOverrides(imported, &EngineConfig{Cooldown: &overrideDays})
	assert.Equal(t, &overrideDays, imported.Cooldown, "explicit zero must not be lost when overriding an import")
	for _, invalid := range []string{`{"id":"codex","cooldown":0} {}`, `{"id":"codex","cooldown":0} trailing`} {
		_, _, err := NewCompiler().extractEngineConfigFromJSON(invalid)
		require.Error(t, err, "imported engine configuration must remain a single JSON document")
	}
}

func TestCompileEngineCooldownImport(t *testing.T) {
	for _, strict := range []bool{false, true} {
		t.Run(strconv.FormatBool(strict), func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nengine:\n  id: codex\n  cooldown: 0\n---\n"), 0o644))
			path := filepath.Join(dir, "main.md")
			content := fmt.Sprintf("---\non: workflow_dispatch\nstrict: %t\nnetwork: defaults\nimports:\n  - shared.md\n---\nInspect the repository.\n", strict)
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			err := newCooldownTestCompiler().CompileWorkflow(path)
			require.NoError(t, err)
			result, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
			require.NoError(t, err)
			assert.Contains(t, string(result), "NPM_CONFIG_MIN_RELEASE_AGE: '0'")
		})
	}
}
