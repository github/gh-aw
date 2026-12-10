//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
)

func TestBundledDetectionPartialEngineOverrides(t *testing.T) {
	for _, id := range []string{"", "      id: claude\n"} {
		for _, catalog := range []string{"", "      model-catalog: true\n"} {
			source := "---\non: push\nengine:\n  id: claude\n  version: '2.1.333'\n  model-provider: github\n  model-catalog: false\n  env:\n    SHARED: main\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine:\n" + id + catalog + "      env:\n        SHARED: detection\n---\nInspect.\n"
			data, err := NewCompiler().ParseWorkflowString(source, "partial.md")
			require.NoError(t, err)
			detector := buildExternalDetectorWorkflowData(data, "claude")
			require.Equal(t, LLMProviderGitHub, detector.EngineConfig.LLMProvider)
			require.Equal(t, "2.1.333", detector.EngineConfig.Version)
			require.Equal(t, catalog == "", detector.EngineConfig.ModelCatalogDisabled)
			require.Equal(t, "detection", detector.EngineConfig.Env["SHARED"])
			require.Equal(t, "main", data.EngineConfig.Env["SHARED"])
			lock := compileWorkflowAndReadLock(t, source)
			require.Contains(t, extractJobSection(lock, "detection"), "GH_AW_LLM_PROVIDER: github")
		}
	}
}

func TestBundledDetectionGoogleReplacementModelIsolation(t *testing.T) {
	for _, main := range []string{"gemini", "agy"} {
		data := &WorkflowData{AI: main, Model: "gemini-native-model"}
		require.Equal(t, data.Model, inheritedDetectionModel(data, main))
		for _, replacement := range []string{"copilot", "claude", "codex"} {
			require.Empty(t, inheritedDetectionModel(data, replacement))
			for _, bundled := range []bool{false, true} {
				source := fmt.Sprintf("---\non: push\nengine: %s\nmodel: gemini-native-model\nfeatures:\n  gh-aw-detection: %t\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine: %s\n---\nInspect.\n", main, bundled, replacement)
				require.NotContains(t, extractJobSection(compileWorkflowAndReadLock(t, source), "detection"), data.Model)
			}
		}
	}
}

func TestBundledDetectionDisabledGoogleOIDCPermissions(t *testing.T) {
	for _, telemetry := range []bool{false, true} {
		data := &WorkflowData{AI: "gemini", EngineConfig: &EngineConfig{ID: "gemini", Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "gcp"}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, Steps: []any{map[string]any{"run": "echo custom-scan"}}}}}
		if telemetry {
			data.RawFrontmatter = map[string]any{"observability": map[string]any{"otlp": map[string]any{"github-app": map[string]any{}}}}
		}
		job, err := NewCompiler().buildDetectionJob(data)
		require.NoError(t, err)
		require.Equal(t, telemetry, strings.Contains(job.Permissions, "id-token: write"))
		require.Contains(t, strings.Join(job.Steps, ""), "custom-scan")
		require.NotContains(t, strings.Join(job.Steps, ""), "Install Gemini CLI")
	}
}

func TestBundledDetectionDisabledImportedSetup(t *testing.T) {
	compiler := NewCompiler()
	def := &EngineDefinition{ID: "setup-test", Behaviors: &EngineBehaviorDefinition{Execution: &EngineExecutionDefinition{CommandName: "python3"}}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	compiler.engineCatalog.Register(def)
	require.NoError(t, compiler.engineRegistry.Register(engine))
	data := &WorkflowData{AI: def.ID, EngineConfig: &EngineConfig{ID: def.ID}, Jobs: map[string]any{"prepare": nil},
		SafeOutputs:         &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, Steps: []any{map[string]any{"run": "echo custom-scan"}}}},
		enginePrerequisites: map[string]parser.EnginePrerequisites{def.ID: {PreAgentSteps: "pre-agent-steps:\n  - name: Engine prerequisite\n    run: echo ${{ needs.prepare.outputs.value }}\n    env:\n      KEY: ${{ secrets.SETUP_SECRET }}\n"}}}
	job, err := compiler.buildDetectionJob(data)
	require.NoError(t, err)
	require.NotContains(t, job.Needs, "prepare")
	content := strings.Join(job.Steps, "")
	require.Contains(t, content, "custom-scan")
	for _, forbidden := range []string{"Engine prerequisite", "SETUP_SECRET", "Install AWF binary", "Prepare Codex config", "stage_threat_detection_runtime.cjs"} {
		require.NotContains(t, content, forbidden)
	}
}

func TestBundledDetectionGeminiPreservesUpstreamTarget(t *testing.T) {
	source := "---\non: push\nengine:\n  id: gemini\n  env:\n    GEMINI_API_BASE_URL: https://gemini-upstream.example.com\nsafe-outputs:\n  noop:\n---\nInspect.\n"
	detection := extractJobSection(compileWorkflowAndReadLock(t, source), "detection")
	require.Contains(t, detection, "GH_AW_GEMINI_PROXY_URL: http://api-proxy:10003")
	require.Contains(t, detection, "gemini-upstream.example.com")
	require.Contains(t, detection, "--exclude-env GEMINI_API_KEY")
}

func TestBundledDetectionRejectsAgyCustomCommand(t *testing.T) {
	for _, location := range []string{"main", "detector"} {
		source := "---\non: push\nengine:\n  id: agy\n"
		if location == "main" {
			source += "  command: /opt/trusted/agy\n"
		}
		source += "safe-outputs:\n  noop:\n"
		if location == "detector" {
			source += "  threat-detection:\n    engine:\n      command: /opt/trusted/agy\n"
		}
		file := filepath.Join(t.TempDir(), "custom-agy.md")
		require.NoError(t, os.WriteFile(file, []byte(source+"---\nInspect.\n"), 0600))
		require.ErrorContains(t, NewCompiler().CompileWorkflow(file), "bundled agy detection does not yet support engine.command")
		if location == "main" {
			compileWorkflowAndReadLock(t, source+"  threat-detection:\n    engine: copilot\n---\nInspect.\n")
		}
	}
}

func TestBundledDetectionPartialOverrideKeepsMainSchemaStrict(t *testing.T) {
	source := "---\non: push\nengine:\n  env:\n    EXAMPLE: value\nsafe-outputs:\n  noop:\n---\nInspect.\n"
	_, err := NewCompiler().ParseWorkflowString(source, "missing-main-id.md")
	require.Error(t, err, "only detection overrides may omit the engine ID")
}
