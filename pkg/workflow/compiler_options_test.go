//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/stretchr/testify/assert"
)

func TestCompilerOptionsAppliedByNewCompiler(t *testing.T) {
	c := NewCompiler(
		WithVerbose(true),
		WithEngineOverride("claude"),
		WithSkipValidation(false),
		WithNoEmit(true),
		WithFailFast(true),
		WithWorkflowIdentifier("my-workflow"),
		WithVersion("v1.2.3"),
	)

	assert.True(t, c.verbose)
	assert.Equal(t, "claude", c.engineOverride)
	assert.False(t, c.skipValidation)
	assert.True(t, c.noEmit)
	assert.True(t, c.failFast)
	assert.Equal(t, "my-workflow", c.workflowIdentifier)
	assert.Equal(t, "v1.2.3", c.GetVersion())
}

func TestCompilerSnapshotsOptionsAndBatchReport(t *testing.T) {
	prior := map[string]*lockmanifest.Manifest{"a.lock.yml": nil}
	c := NewFileCompiler(CompilerOptions{PriorManifests: prior, BatchMode: true})
	delete(prior, "a.lock.yml")
	assert.Contains(t, c.priorManifests, "a.lock.yml")
	c.AddSafeUpdateWarning("first")
	c.report.FeatureUsage["feature"]++
	c.report.RecordDiagnostic(CompilerDiagnostic{Message: "original"})
	report := c.BatchReport()
	report.SafeUpdateWarnings[0] = "changed"
	report.FeatureUsage["feature"]++
	report.Diagnostics[0].Message = "changed"
	c.AddSafeUpdateWarning("second")
	next := c.BatchReport()
	assert.Equal(t, []string{"first", "second"}, next.SafeUpdateWarnings)
	assert.Equal(t, 1, next.FeatureUsage["feature"])
	assert.Equal(t, "original", next.Diagnostics[0].Message)
}

func TestCompilerHostPolicyOnEngineRuns(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{Validate: true, StrictMode: true, AllowActionRefs: true, GHESCompat: true})
	c.gitRoot = t.TempDir()
	writeAWJSON(t, c.gitRoot, `{"action_pins":{"actions/checkout@v4":"internal/checkout@v4"}}`)
	c.configureGHESCompatibility()
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}
	pins := c.pinServices()
	main := newMainEngineRun(data, pins, nil)
	assert.True(t, main.ValidateAWFConfig())
	ctx := pins.runPinContext(main)
	assert.True(t, ctx.StrictMode)
	assert.True(t, ctx.AllowActionRefs)
	assert.True(t, ctx.GHES)
	assert.Equal(t, "internal/checkout@v4", ctx.Mappings["actions/checkout@v4"])

	standalone := actionPinServices{}.runPinContext(main)
	assert.True(t, standalone.StrictMode)
	assert.True(t, standalone.AllowActionRefs)
	assert.True(t, standalone.GHES)
	assert.Equal(t, "internal/checkout@v4", standalone.Mappings["actions/checkout@v4"])

	detector := newDetectionBase(data, "copilot", pins)
	assert.False(t, detector.ValidateAWFConfig())
	assert.False(t, pins.runPinContext(detector).AllowActionRefs)
	assert.Empty(t, pins.runPinContext(detector).Mappings)
}

func TestNewCompilerDefaults(t *testing.T) {
	c := NewCompiler()

	assert.False(t, c.verbose)
	assert.Empty(t, c.engineOverride)
	assert.True(t, c.skipValidation)
	assert.NotNil(t, c.ctx)
	assert.Equal(t, DetectActionMode(c.GetVersion()), c.GetActionMode())
}
