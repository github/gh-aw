//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyDevelopmentCompileMode(t *testing.T) {
	t.Parallel()
	original := CompileConfig{EnvironmentOverride: "debug"}
	assert.Equal(t, original, applyDevelopmentCompileMode(original))
	config := applyDevelopmentCompileMode(CompileConfig{DryRun: true, EnvironmentOverride: "debug"})
	assert.Equal(t, "debug", config.EnvironmentOverride)
	for _, enabled := range []bool{
		config.Strict, config.Staged, config.Validate, config.Shellcheck, config.Models,
	} {
		assert.True(t, enabled)
	}
	assert.False(t, config.RequireSelfHostedRunners)
	assert.False(t, config.Approve)
	assert.False(t, config.AllowActionRefs)
	assert.Empty(t, config.ActionMode, "--dry-run must not change action reference mode")
	require.NoError(t, validateCompileConfig(config), "a test environment is not mandatory")
	require.NoError(t, validateCompileConfig(applyDevelopmentCompileMode(CompileConfig{DryRun: true})))
}

func TestDevelopmentCompileModeKeepsDockerChecksOptional(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{false, true} {
		config := applyDevelopmentCompileMode(CompileConfig{
			DryRun: true, ValidateImages: enabled, Actionlint: enabled, Zizmor: enabled,
			Poutine: enabled, RunnerGuard: enabled, Syft: enabled, Grype: enabled,
			Grant: enabled, Yamllint: enabled,
		})
		for _, actual := range []bool{
			config.ValidateImages, config.Actionlint, config.Zizmor, config.Poutine,
			config.RunnerGuard, config.Syft, config.Grype, config.Grant, config.Yamllint,
		} {
			assert.Equal(t, enabled, actual, "dry-run must preserve opt-in Docker checks")
		}
		for _, name := range []string{
			"validate-images", "actionlint", "zizmor", "poutine", "runner-guard",
			"syft", "grype", "grant", "yamllint",
		} {
			config.ExplicitBoolFlags = map[string]bool{name: enabled}
			require.NoError(t, validateCompileConfig(config), "Docker checks may be explicitly enabled or disabled")
		}
		compiler := createAndConfigureCompiler(config, 1)
		assert.Equal(t, enabled, reflect.ValueOf(compiler).Elem().FieldByName("requireDocker").Bool())
	}
}

func TestDevelopmentCompileFailsWithoutShellcheckOrDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GH_HOST", "github.com")

	_, err := CompileWorkflows(context.Background(), CompileConfig{
		DryRun: true, activeModels: &activeModelInventory{},
	})
	require.ErrorContains(t, err, "shellcheck not available")
	assert.Contains(t, err.Error(), "install shellcheck")
}

func TestDevelopmentCompileModeRejectsBypasses(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		flag   string
		config CompileConfig
	}{
		{"--no-emit", CompileConfig{NoEmit: true}},
		{"--watch", CompileConfig{Watch: true}},
		{"--approve", CompileConfig{Approve: true}},
		{"--allow-action-refs", CompileConfig{AllowActionRefs: true}},
	} {
		t.Run(test.flag, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateDevelopmentCompileMode(test.config))
			test.config.DryRun = true
			require.ErrorContains(t, validateCompileConfig(test.config), test.flag)
			_, err := CompileWorkflows(context.Background(), test.config)
			require.ErrorContains(t, err, strings.TrimPrefix(test.flag, "--"))
		})
	}
	require.ErrorContains(t, validateCompileConfig(CompileConfig{EnvironmentOverride: "debug\nunsafe"}), "--environment")
}

func TestDevelopmentCompilerFlags(t *testing.T) {
	t.Parallel()
	compiler := createAndConfigureCompiler(applyDevelopmentCompileMode(CompileConfig{DryRun: true, EnvironmentOverride: "debug"}), 1)
	state := reflect.ValueOf(compiler).Elem()
	assert.True(t, state.FieldByName("strictMode").Bool())
	assert.True(t, state.FieldByName("forceStaged").Bool())
	assert.True(t, state.FieldByName("dryRun").Bool())
	assert.False(t, state.FieldByName("requireDocker").Bool())
	assert.False(t, state.FieldByName("skipValidation").Bool())
	assert.Equal(t, "debug", state.FieldByName("environmentOverride").String())
	regular := createAndConfigureCompiler(CompileConfig{}, 1)
	assert.False(t, reflect.ValueOf(regular).Elem().FieldByName("dryRun").Bool(), "regular compilation must not disable persistence jobs")
}

func TestDevelopmentModelChecksRequireInventoryWhenConfigured(t *testing.T) {
	t.Parallel()
	require.Empty(t, configuredModelValidationMessages(nil, nil, true))
	require.Empty(t, configuredModelValidationMessages(&workflow.WorkflowData{}, nil, true))
	for _, data := range []*workflow.WorkflowData{
		{Slices: workflow.FeatureSlices{ModelPolicy: modelpolicy.Resolved{Allowed: []string{"example-model"}}}},
		{Slices: workflow.FeatureSlices{ModelPolicy: modelpolicy.Resolved{Blocked: []string{"example-model"}}}},
		{EngineConfig: &workflow.EngineConfig{Models: workflow.ModelSelection{Default: "example-model"}}},
		{EngineConfig: &workflow.EngineConfig{Models: workflow.ModelSelection{Supported: []string{"example-model"}}}},
	} {
		require.Empty(t, configuredModelValidationMessages(data, nil, false), "ordinary compilation remains best-effort")
		messages := configuredModelValidationMessages(data, nil, true)
		require.Len(t, messages, 1)
		assert.Contains(t, messages[0], "inventory is unavailable")
		inventory := &activeModelInventory{models: []string{"example-model"}}
		assert.Empty(t, configuredModelValidationMessages(data, inventory, true))
	}
}

func TestEnforceDevelopmentDiagnostics(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		setup   func(*workflow.Compiler, *CompilationStats, *[]ValidationResult)
		scanErr error
		message string
	}{
		{"clean", nil, nil, ""},
		{"compiler warnings", func(c *workflow.Compiler, _ *CompilationStats, _ *[]ValidationResult) { c.IncrementWarningCount() }, nil, "compiler reported warnings"},
		{"aggregate warnings", func(_ *workflow.Compiler, s *CompilationStats, _ *[]ValidationResult) { s.Warnings++ }, nil, "compiler reported warnings"},
		{"safe update warnings", func(c *workflow.Compiler, _ *CompilationStats, _ *[]ValidationResult) {
			c.AddSafeUpdateWarning("new restricted secret")
		}, nil, "new restricted secret"},
		{"structured warnings", func(_ *workflow.Compiler, _ *CompilationStats, r *[]ValidationResult) {
			(*r)[0].Warnings = []ValidationIssue{{Message: "unknown model"}}
		}, nil, "unknown model"},
		{"scanner error", nil, errors.New("scanner unavailable"), "scanner unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			compiler := workflow.NewCompiler()
			stats := &CompilationStats{Total: 1, Succeeded: 1}
			results := []ValidationResult{{Workflow: "test.md", Valid: true}}
			if test.setup != nil {
				test.setup(compiler, stats, &results)
			}
			require.NoError(t, enforceDevelopmentDiagnostics(CompileConfig{}, compiler.BatchReport(), stats, &results, test.scanErr))
			assert.True(t, results[0].Valid)
			err := enforceDevelopmentDiagnostics(CompileConfig{DryRun: true}, compiler.BatchReport(), stats, &results, test.scanErr)
			if test.message == "" {
				require.NoError(t, err)
				assert.True(t, results[0].Valid)
				return
			}
			require.ErrorContains(t, err, test.message)
			if test.name == "structured warnings" {
				assert.False(t, results[0].Valid)
				require.Len(t, results[0].Errors, 1)
				assert.Equal(t, "development_validation", results[0].Errors[0].Type)
				assert.Zero(t, stats.Succeeded)
			} else {
				assert.True(t, results[0].Valid, "unscoped failures must not blame a workflow")
				require.Len(t, results, 2)
				assert.Equal(t, "batch", results[1].Scope)
				assert.False(t, results[1].Valid, "JSON must report the batch failure")
				require.Len(t, results[1].Errors, 1)
				assert.Contains(t, results[1].Errors[0].Message, test.message)
				assert.Equal(t, 1, stats.Succeeded)
			}
			assert.Equal(t, 1, stats.Errors)
		})
	}
}

func TestDevelopmentCompileRejectsAuthoredIDToken(t *testing.T) {
	source := filepath.Join(t.TempDir(), "oidc.md")
	content := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  id-token: write
safe-outputs:
  noop:
---
# OIDC workflow
Say Done.
`
	require.NoError(t, os.WriteFile(source, []byte(content), 0600))
	config := applyDevelopmentCompileMode(CompileConfig{
		DryRun: true, activeModels: &activeModelInventory{},
	})
	compiler := createAndConfigureCompiler(config, 1)
	require.ErrorContains(t, compiler.CompileWorkflow(source), "--dry-run cannot safely execute permissions.id-token")
	require.Zero(t, compiler.BatchReport().WarningCount)
	require.NoFileExists(t, strings.TrimSuffix(source, ".md")+".lock.yml")
	config.DryRun = false
	compiler = createAndConfigureCompiler(config, 1)
	require.NoError(t, compiler.CompileWorkflow(source), "ordinary authenticated workflows remain supported")
}

func TestDevelopmentCompileReportsUnverifiedEngineReleaseAge(t *testing.T) {
	source := filepath.Join(t.TempDir(), "cooldown.md")
	config := applyDevelopmentCompileMode(CompileConfig{
		DryRun: true, JSONOutput: true, activeModels: &activeModelInventory{},
	})
	config.dryRunReport = newDryRunCompileReport(config)
	compiler := createAndConfigureCompiler(config, 1)
	data, err := compiler.ParseWorkflowString(`---
on: workflow_dispatch
network: defaults
engine:
  id: copilot
  version: 1.2.3
---
Inspect the repository.
`, source)
	require.NoError(t, err)
	_, err = compiler.CompileToYAML(data, source)
	require.NoError(t, err)
	require.Equal(t, 1, compiler.BatchReport().WarningCount, "offline compilation must visibly warn about release metadata")
	stats := &CompilationStats{Total: 1, Succeeded: 1, Warnings: compiler.BatchReport().WarningCount}
	results := []ValidationResult{{Workflow: "cooldown.md", Valid: true}}
	require.NoError(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results))
	appendDryRunCompileReport(config, stats, &results)
	assert.Contains(t, config.dryRunReport.UnverifiedEffects, "engine release age (verify applicable engine.cooldown settings before dispatch)")
	assert.Equal(t, 1, config.dryRunReport.UnverifiedEngineReleaseWarnings)
	require.Len(t, config.dryRunReport.UnverifiedEngineReleases, 1)
	assert.True(t, strings.HasSuffix(config.dryRunReport.UnverifiedEngineReleases[0].Workflow, "cooldown.md"))
	assert.Equal(t, "copilot", config.dryRunReport.UnverifiedEngineReleases[0].Engine)
	assert.Equal(t, "1.2.3", config.dryRunReport.UnverifiedEngineReleases[0].Version)
	assert.NotEmpty(t, config.dryRunReport.UnverifiedEngineReleases[0].MetadataURL)
	assert.NotEmpty(t, config.dryRunReport.UnverifiedEngineReleases[0].Reason)
	assert.Equal(t, "passed", config.dryRunReport.Gate)
	assert.False(t, config.dryRunReport.ExecutionAuthorized)
	require.Len(t, results, 2)
	serialized, err := json.Marshal(results[1])
	require.NoError(t, err)
	var reportResult ValidationResult
	require.NoError(t, json.Unmarshal(serialized, &reportResult))
	require.NotNil(t, reportResult.DryRun)
	assert.Equal(t, config.dryRunReport.UnverifiedEngineReleases, reportResult.DryRun.UnverifiedEngineReleases)

	compiler.IncrementWarningCount()
	stats.Warnings++
	results = results[:1]
	config.dryRunReport = newDryRunCompileReport(config)
	require.ErrorContains(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results), "compiler reported warnings")
}

func TestDevelopmentCompileAllowsRestrictedBashShorthand(t *testing.T) {
	source := filepath.Join(t.TempDir(), "restricted-bash.md")
	content := `---
on: workflow_dispatch
engine:
  id: copilot
  cooldown: 0
tools:
  bash: ["echo"]
excluded-env:
  - OTEL_EXPORTER_OTLP_HEADERS
---
Say hello.
`
	require.NoError(t, os.WriteFile(source, []byte(content), 0600))
	config := applyDevelopmentCompileMode(CompileConfig{
		DryRun: true, activeModels: &activeModelInventory{},
	})
	compiler := createAndConfigureCompiler(config, 1)
	require.NoError(t, compiler.CompileWorkflow(source))
	require.Zero(t, compiler.BatchReport().WarningCount)
	stats := &CompilationStats{Total: 1, Succeeded: 1}
	results := []ValidationResult{{Workflow: "restricted-bash.md", Valid: true}}
	require.NoError(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results))
	assert.True(t, results[0].Valid)
	assert.Zero(t, stats.Errors)
}

func TestDevelopmentCompileLintSupportedConfigurations(t *testing.T) {
	for _, configYAML := range []string{
		"sandbox: awf\n",
		"sandbox: default\n",
		"graders:\n  quality:\n    script: 'return 1;'\n",
		"imports:\n  aw: []\ntools:\n  bash: ['echo']\n",
		"imports: {}\ntools:\n  bash: ['echo']\n",
		"imports:\n  aw: [shared.md]\ntools:\n  bash: ['echo']\n",
	} {
		t.Run(configYAML, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "supported.md")
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(source), "shared.md"), []byte("---\ntools:\n  bash: ['echo']\n---\nShared instructions.\n"), 0o600))
			content := "---\non: workflow_dispatch\nengine: copilot\nexcluded-env:\n  - OTEL_EXPORTER_OTLP_HEADERS\n" + configYAML + "---\nSay hello.\n"
			require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
			for _, mode := range []CompileConfig{{}, {NoEmit: true}, {DryRun: true}} {
				mode.activeModels = &activeModelInventory{}
				config := applyDevelopmentCompileMode(mode)
				compiler := createAndConfigureCompiler(config, 1)
				require.NoError(t, compiler.CompileWorkflow(source))
				require.Equal(t, compiler.BatchReport().ExperimentalWarnings, compiler.BatchReport().WarningCount)
				stats := &CompilationStats{Total: 1, Succeeded: 1}
				results := []ValidationResult{{Workflow: source, Valid: true}}
				require.NoError(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results))
				require.True(t, results[0].Valid)
			}
		})
	}
}

func TestDevelopmentExplicitlyDisabledChecks(t *testing.T) {
	t.Parallel()
	for _, name := range DryRunRequiredBoolFlags() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := CompileConfig{DryRun: true, ExplicitBoolFlags: map[string]bool{name: false}}
			require.ErrorContains(t, validateCompileConfig(config), "--"+name+"=false")
			require.ErrorContains(t, validateCompileConfig(applyDevelopmentCompileMode(config)), "--"+name+"=false")
			_, err := CompileWorkflows(context.Background(), config)
			require.ErrorContains(t, err, "--"+name+"=false")
			config.DryRun = false
			require.NoError(t, validateCompileConfig(config))
			config.DryRun = true
			config.ExplicitBoolFlags[name] = true
			require.NoError(t, validateCompileConfig(config))
		})
	}
}

func TestDevelopmentDetectionFlagDeprecationIsAdvisory(t *testing.T) {
	for _, flag := range []string{"true", "false"} {
		for _, imported := range []bool{false, true} {
			dir := t.TempDir()
			feature := "features:\n  gh-aw-detection: " + flag + "\n"
			if imported {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\n"+feature+"---\nShared instructions.\n"), 0600))
				feature = "imports: [shared.md]\n"
			}
			source := filepath.Join(dir, "advisory.md")
			content := "---\non: workflow_dispatch\nengine:\n  id: copilot\n  cooldown: 0\nexcluded-env:\n  - OTEL_EXPORTER_OTLP_HEADERS\n" + feature + "---\nSay hello.\n"
			require.NoError(t, os.WriteFile(source, []byte(content), 0600))
			config := applyDevelopmentCompileMode(CompileConfig{DryRun: true, activeModels: &activeModelInventory{}, dryRunReport: &DryRunCompileReport{}})
			compiler := createAndConfigureCompiler(config, 1)
			require.NoError(t, compiler.CompileWorkflow(source), "flag=%s imported=%t", flag, imported)
			require.Equal(t, 1, compiler.BatchReport().LowSeverityWarnings)
			require.Equal(t, 1, compiler.BatchReport().WarningCount, "the deprecation must be reported only once")
			stats := &CompilationStats{Total: 1, Succeeded: 1, Warnings: compiler.BatchReport().WarningCount}
			results := []ValidationResult{{Workflow: source, Valid: true}}
			require.NoError(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results))
			require.Equal(t, 1, config.dryRunReport.IgnoredLowSeverityWarnings)
			require.True(t, results[0].Valid)
			compiler.IncrementWarningCount()
			stats.Warnings++
			require.ErrorContains(t, enforceDevelopmentDiagnostics(config, compiler.BatchReport(), stats, &results), "compiler reported warnings", "unrelated warnings must still block dry-run")
		}
	}
}

func TestDevelopmentDiagnosticsKeepWorkflowWarningsLocal(t *testing.T) {
	t.Parallel()
	compiler := workflow.NewCompiler()
	compiler.IncrementWarningCount()
	compiler.AddSafeUpdateWarning("batch safe-update warning")
	stats := &CompilationStats{Total: 2, Succeeded: 2, Warnings: 1}
	results := []ValidationResult{
		{Workflow: "a.md", Valid: true, Warnings: []ValidationIssue{{Type: "model", Message: "A has an unknown model", File: "a.md", Line: 3}}},
		{Workflow: "b.md", Valid: true, Errors: []ValidationIssue{}, Warnings: []ValidationIssue{}},
	}
	err := enforceDevelopmentDiagnostics(CompileConfig{DryRun: true}, compiler.BatchReport(), stats, &results)
	require.ErrorContains(t, err, "A has an unknown model")
	require.ErrorContains(t, err, "batch safe-update warning")
	require.Len(t, results, 3)
	assert.False(t, results[0].Valid)
	require.Len(t, results[0].Errors, 1)
	assert.Equal(t, "a.md", results[0].Errors[0].File)
	assert.Equal(t, 3, results[0].Errors[0].Line)
	assert.True(t, results[1].Valid)
	assert.Empty(t, results[1].Errors)
	assert.Empty(t, results[1].Warnings)
	assert.Equal(t, "batch", results[2].Scope)
	assert.Equal(t, "compiler", results[2].Workflow)
	assert.False(t, results[2].Valid)
	require.Len(t, results[2].Errors, 2)
	assert.Equal(t, 1, stats.Succeeded)
	assert.Equal(t, 3, stats.Errors)

	output, err := formatValidationOutput(results)
	require.NoError(t, err)
	var decoded []ValidationResult
	require.NoError(t, json.Unmarshal([]byte(output), &decoded))
	assert.Equal(t, results, decoded)
}
