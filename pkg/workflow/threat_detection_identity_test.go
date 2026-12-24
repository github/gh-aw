//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBundledDetectionAliasRetainsRuntimeConfiguration(t *testing.T) {
	for _, override := range []bool{false, true} {
		source := "---\non: push\nengine:\n  id: codex-experimental\n  version: '0.105.0'\n  cooldown: 0\n  args: ['--main-argument']\nsafe-outputs:\n  noop:\n"
		version, argument := "0.105.0", "--main-argument"
		if override {
			source += "  threat-detection:\n    engine:\n      id: codex-experimental\n      version: '0.106.0'\n      args: ['--detector-argument']\n"
			version, argument = "0.106.0", "--detector-argument"
		}
		c := NewCompiler()
		data, err := c.ParseWorkflowString(source+"---\nInspect.\n", "alias.md")
		require.NoError(t, err)
		config := resolveExternalDetectorEngineConfig(data, c.getThreatDetectionEngineID(data), "")
		require.Equal(t, "codex", config.ID)
		require.Equal(t, version, config.Version)
		require.Equal(t, []string{argument}, config.Args)
		require.Equal(t, "codex-experimental", data.Engine.ID)
		require.Equal(t, "0.105.0", data.Engine.Version)
	}
}

func TestBundledDetectionPreservesImportedBuiltinPrefixes(t *testing.T) {
	for _, id := range []string{"codex-private", "claude_private"} {
		for _, replacement := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/replacement=%t", id, replacement), func(t *testing.T) {
				dir := t.TempDir()
				definition := fmt.Sprintf("---\nengine:\n  id: %s\n  display-name: Private engine\n  version: '1.2.3'\n  behaviors:\n    secret-strategy: universal-llm-consumer\n    execution:\n      command-name: private-cli\n      model-env-var: PRIVATE_MODEL\n      model-env-provider-prefix: copilot/\n    harness-script: console.log('private harness');\npre-agent-steps:\n  - name: Prepare private engine\n    run: echo private-setup\n---\n", id)
				require.NoError(t, os.WriteFile(filepath.Join(dir, "engine.md"), []byte(definition), 0600))
				engine, detection := id, ""
				if replacement {
					engine, detection = "copilot", "  threat-detection:\n    engine: "+id+"\n"
				}
				source := fmt.Sprintf("---\non: push\nimports: [engine.md]\nengine: %s\nmodel: copilot/gpt-5.2\nsafe-outputs:\n  noop:\n%s---\nInspect.\n", engine, detection)
				file := filepath.Join(dir, "workflow.md")
				require.NoError(t, os.WriteFile(file, []byte(source), 0600))
				require.NoError(t, NewCompiler().CompileWorkflow(file))
				lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
				require.NoError(t, err)
				job := extractJobSection(string(lock), "detection")
				require.Contains(t, job, `stage_threat_detection_runtime.cjs" `+id)
				require.Contains(t, job, id+"_harness.cjs")
				require.Contains(t, job, "Prepare private engine")
				require.Contains(t, job, `GH_AW_ENGINE_VERSION: "1.2.3"`)
				require.Contains(t, job, "Validate and publish detector candidate")
			})
		}
	}
}

func TestBundledDetectionKeepsBuiltinPolicyForSameIDImport(t *testing.T) {
	for _, id := range []string{"codex", "agy"} {
		t.Run(id, func(t *testing.T) {
			c := newJobBuilderCompiler()
			definition := fmt.Sprintf(`{"id":%q,"display-name":"Imported","behaviors":{"execution":{"command-name":"fixture"},"secret-strategy":"universal-llm-consumer","harness-script":"fixture"}}`, id)
			require.NoError(t, c.engines.registerNamedEngineDefinitionFromJSON(definition))
			detector := &EngineConfig{ID: id}
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: id},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineConfig: detector}},
			}
			if id == "agy" {
				detector.Version = "0.0.0"
				require.ErrorContains(t, c.engines.validateBundledDetectionEngine(data), `requested engine.version "0.0.0"`)
				return
			}
			detector.LLMProvider = LLMProviderGitHub
			run := bundledDetectorSetupWithPins(data, c.engines.getThreatDetectionEngineID(data), c.detectorSetupPins())
			require.Contains(t, NewCodexEngine().detectorConfigurationStep(run, useCodexDetectorAWFSandbox(data, id)).Run, "models.json")
			require.Contains(t, strings.Join(c.buildExternalDetectorExecutionStep(data), ""), "--direct-tools")
		})
	}
}

func TestBundledDetectionRejectsUnsupportedClaudeCodexCommands(t *testing.T) {
	for _, engine := range []string{"claude", "codex"} {
		for _, location := range []string{"main", "detector"} {
			source := "---\non: push\nengine:\n  id: " + engine + "\n"
			if location == "main" {
				source += "  command: /opt/private/agent\n"
			}
			source += "safe-outputs:\n  noop:\n"
			if location == "detector" {
				source += "  threat-detection:\n    engine:\n      command: /opt/private/agent\n"
			}
			file := filepath.Join(t.TempDir(), "command.md")
			require.NoError(t, os.WriteFile(file, []byte(source+"---\nInspect.\n"), 0600))
			require.ErrorContains(t, NewCompiler().CompileWorkflow(file), "bundled "+engine+" detection does not yet support engine.command")
			if location == "main" {
				compileWorkflowAndReadLock(t, source+"  threat-detection:\n    engine: copilot\n---\nInspect.\n")
				compileWorkflowAndReadLock(t, source+"  threat-detection:\n    engine:\n      command: ''\n---\nInspect.\n")
			}
		}
	}
}
