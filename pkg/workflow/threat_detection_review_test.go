//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/stretchr/testify/require"
)

func TestBundledDetectionPartialEngineOverrides(t *testing.T) {
	for _, id := range []string{"", "      id: claude\n"} {
		for _, catalog := range []string{"", "      model-catalog: true\n"} {
			source := "---\non: push\nengine:\n  id: claude\n  version: '2.1.333'\n  model-provider: github\n  model-catalog: false\n  env:\n    SHARED: main\nsafe-outputs:\n  noop:\n  threat-detection:\n    engine:\n" + id + catalog + "      env:\n        SHARED: detection\n---\nInspect.\n"
			data, err := NewCompiler().ParseWorkflowString(source, "partial.md")
			require.NoError(t, err)
			detector := bundledDetectorSetup(data, "claude")
			require.Equal(t, LLMProviderGitHub, detector.EngineConfig().LLMProvider)
			require.Equal(t, "2.1.333", detector.EngineConfig().Version)
			require.Equal(t, catalog == "", detector.EngineConfig().ModelCatalogDisabled)
			require.Equal(t, "detection", detector.EngineConfig().Env["SHARED"])
			require.Equal(t, "main", data.Engine.Env["SHARED"])
			lock := compileWorkflowAndReadLock(t, source)
			require.Contains(t, extractJobSection(lock, "detection"), `GH_AW_LLM_PROVIDER: "github"`)
		}
	}
}

func TestBundledDetectionGoogleReplacementModelIsolation(t *testing.T) {
	for _, main := range []string{"gemini", "agy"} {
		data := &WorkflowData{Engine: &EngineConfig{ID: main}, Model: "gemini-native-model"}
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
		data := &WorkflowData{Engine: &EngineConfig{ID: "gemini", Auth: &EngineAuthConfig{Type: "github-oidc", Provider: "gcp"}},
			SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, Steps: []any{map[string]any{"run": "echo custom-scan"}}}}}
		if telemetry {
			data.Observability = observability.Resolved{State: observability.StateConfigured, GitHubApp: &observability.GitHubAppAuth{}}
		}
		compiler := newJobBuilderCompiler()
		job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
		require.NoError(t, err)
		require.Equal(t, telemetry, job.setup.telemetryOIDC)
		require.NotContains(t, job.Permissions.RenderToYAML(), "id-token: write")
		require.NoError(t, compiler.jobManager.AddJob(job))
		compiler.jobManager.ensureOTLPOIDCJobPermissions()
		require.Equal(t, telemetry, strings.Contains(job.Permissions.RenderToYAML(), "id-token: write"))
		require.Contains(t, strings.Join(job.stepFragments(), ""), "custom-scan")
		require.NotContains(t, strings.Join(job.stepFragments(), ""), "Install Gemini CLI")
	}
}

func TestBundledDetectionDisabledImportedSetup(t *testing.T) {
	compiler := newJobBuilderCompiler()
	def := &EngineDefinition{ID: "setup-test", Behaviors: &EngineBehaviorDefinition{Execution: &EngineExecutionDefinition{CommandName: "python3"}}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	compiler.engines.engineCatalog.Register(def)
	require.NoError(t, compiler.engines.engineRegistry.Register(engine))
	data := &WorkflowData{Engine: &EngineConfig{ID: def.ID}, Jobs: map[string]any{"prepare": nil},
		SafeOutputs:         &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{EngineDisabled: true, Steps: []any{map[string]any{"run": "echo custom-scan"}}}},
		EnginePrerequisites: map[string]enginePrerequisites{def.ID: {PreAgentSteps: "pre-agent-steps:\n  - name: Engine prerequisite\n    run: echo ${{ needs.prepare.outputs.value }}\n    env:\n      KEY: ${{ secrets.SETUP_SECRET }}\n"}}}
	job, err := compiler.buildDetectionJob(data, activationResult{hasActivation: true})
	require.NoError(t, err)
	require.NotContains(t, job.Needs, "prepare")
	content := strings.Join(job.stepFragments(), "")
	require.Contains(t, content, "custom-scan")
	for _, forbidden := range []string{"Engine prerequisite", "SETUP_SECRET", "Install AWF binary", "Prepare Codex config", "stage_threat_detection_runtime.cjs"} {
		require.NotContains(t, content, forbidden)
	}
}

func TestBundledDetectionGeminiPreservesUpstreamTarget(t *testing.T) {
	source := "---\non: push\nengine:\n  id: gemini\n  env:\n    GEMINI_API_BASE_URL: https://gemini-upstream.example.com\nsafe-outputs:\n  noop:\n---\nInspect.\n"
	detection := extractJobSection(compileWorkflowAndReadLock(t, source), "detection")
	require.Contains(t, detection, `GH_AW_GEMINI_PROXY_URL: "http://api-proxy:10003"`)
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

func TestMainEngineSchemaPreservesIdlessVariants(t *testing.T) {
	for name, engine := range map[string]string{
		"model-only": "model: small\n",
		"mcp-only":   "mcp: {}\n",
		"pi":         "pi:\n    model: auto\n",
	} {
		t.Run(name, func(t *testing.T) {
			source := "---\non: push\nengine:\n  " + engine + "safe-outputs:\n  noop:\n---\nInspect.\n"
			_, err := NewCompiler().ParseWorkflowString(source, "idless-engine.md")
			require.NoError(t, err)
		})
	}
}

func TestBundledDetectionInheritsIndependentRuntimeSettings(t *testing.T) {
	main := &EngineConfig{
		ID:                       "copilot",
		Version:                  "1.2.3",
		ChecksumsSHA256:          strings.Repeat("a", 64),
		HarnessMaxRetries:        "4",
		HarnessInitialDelayMs:    "125",
		HarnessWatchdogTimeoutMs: "300",
		FallbackModels:           []string{"recovery-model"},
	}
	tests := []struct {
		name        string
		config      *EngineConfig
		fields      map[string]any
		wantVersion string
		wantDigest  string
		wantRetries string
		wantDelay   string
		wantWatch   string
		wantModels  []string
	}{
		{
			name:        "same release inherits checksum and omitted harness keys",
			config:      &EngineConfig{ID: "copilot", HarnessWatchdogTimeoutMs: "600"},
			fields:      map[string]any{"harness": map[string]any{"watchdog-timeout": 600}},
			wantVersion: "1.2.3",
			wantDigest:  main.ChecksumsSHA256,
			wantRetries: "4",
			wantDelay:   "125",
			wantWatch:   "600",
			wantModels:  []string{"recovery-model"},
		},
		{
			name: "new release does not inherit checksum",
			config: &EngineConfig{
				ID:                       "copilot",
				Version:                  "2.0.0",
				HarnessWatchdogTimeoutMs: "600",
			},
			fields: map[string]any{
				"version": "2.0.0",
				"harness": map[string]any{"watchdog-timeout": 600},
			},
			wantVersion: "2.0.0",
			wantRetries: "4",
			wantDelay:   "125",
			wantWatch:   "600",
			wantModels:  []string{"recovery-model"},
		},
		{
			name:        "explicit fallback models win",
			config:      &EngineConfig{ID: "copilot", FallbackModels: []string{"detector-model"}},
			fields:      map[string]any{"fallback-models": []any{"detector-model"}},
			wantVersion: "1.2.3",
			wantDigest:  main.ChecksumsSHA256,
			wantRetries: "4",
			wantDelay:   "125",
			wantWatch:   "300",
			wantModels:  []string{"detector-model"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inheritDetectionEngineRuntime(test.config, main, test.fields)
			require.Equal(t, test.wantVersion, test.config.Version)
			require.Equal(t, test.wantDigest, test.config.ChecksumsSHA256)
			require.Equal(t, test.wantRetries, test.config.HarnessMaxRetries)
			require.Equal(t, test.wantDelay, test.config.HarnessInitialDelayMs)
			require.Equal(t, test.wantWatch, test.config.HarnessWatchdogTimeoutMs)
			require.Equal(t, test.wantModels, test.config.FallbackModels)
		})
	}
}

func TestBundledDetectionPreservesExplicitlyClearedAPITarget(t *testing.T) {
	data := &WorkflowData{
		Engine: &EngineConfig{
			ID:        "copilot",
			APITarget: "api.example.com",
		},
		WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": true}},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{
			EngineConfig: &EngineConfig{ID: "copilot"},
			EngineFields: map[string]any{"api-target": ""},
		}},
	}
	detector := bundledDetectorSetup(data, "copilot")
	require.Empty(t, detector.EngineConfig().APITarget)
	require.Equal(t, "api.example.com", data.Engine.APITarget)
}

func TestBundledGeminiDetectionRejectsCustomCommand(t *testing.T) {
	for _, location := range []string{"main", "detector"} {
		t.Run(location, func(t *testing.T) {
			data := &WorkflowData{
				Engine:         &EngineConfig{ID: "gemini"},
				WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": true}},
				SafeOutputs:    &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
			}
			if location == "main" {
				data.Engine.Command = "/opt/gemini"
			} else {
				data.SafeOutputs.ThreatDetection.EngineConfig = &EngineConfig{ID: "gemini", Command: "/opt/gemini"}
			}
			require.ErrorContains(t, NewCompiler().validateBundledDetectionEngine(data), "bundled gemini detection does not yet support engine.command")
		})
	}
}
