//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func TestStagedFlag(t *testing.T) {
	// Create a compiler instance
	c := NewCompiler()

	// Test frontmatter with staged: true
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": nil,
			"staged":       true,
		},
	}

	// Extract the safe outputs config
	config := c.extractSafeOutputsConfig(frontmatter)
	if config == nil {
		t.Fatal("Expected config to be parsed")
	}

	if !safeoutputs.TemplatableBoolIsTrue(config.Staged) {
		t.Fatal("Expected staged flag to be true")
	}

	// Test that CreateIssues config is also present
	if config.CreateIssues == nil {
		t.Fatal("Expected CreateIssues config to be present")
	}
}

func TestStagedFlagDefault(t *testing.T) {
	// Create a compiler instance
	c := NewCompiler()

	// Test frontmatter without staged flag
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": nil,
		},
	}

	// Extract the safe outputs config
	config := c.extractSafeOutputsConfig(frontmatter)
	if config == nil {
		t.Fatal("Expected config to be parsed")
	}

	// Verify staged flag is false
	if config.Staged != nil {
		t.Fatal("Expected staged flag to be false when not specified")
	}
}

func TestStagedFlagFalse(t *testing.T) {
	// Create a compiler instance
	c := NewCompiler()

	// Test frontmatter with staged: false
	frontmatter := map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": nil,
			"staged":       false,
		},
	}

	// Extract the safe outputs config
	config := c.extractSafeOutputsConfig(frontmatter)
	if config == nil {
		t.Fatal("Expected config to be parsed")
	}

	if safeoutputs.TemplatableBoolIsTrue(config.Staged) {
		t.Fatal("Expected staged flag to be false")
	}
}

func TestStagedFlagForcedByCompiler(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{ForceStaged: true})

	config := c.extractSafeOutputsConfig(map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": nil,
			"staged":       false,
		},
	})
	if config == nil {
		t.Fatal("Expected config to be parsed")
	}
	if !safeoutputs.TemplatableBoolIsTrue(config.Staged) {
		t.Fatal("Expected compiler force-staged flag to override frontmatter staged: false")
	}
}

func TestStagedFlagForcedByCompilerWhenUnset(t *testing.T) {
	c := NewFileCompiler(CompilerOptions{ForceStaged: true})

	config := c.extractSafeOutputsConfig(map[string]any{
		"safe-outputs": map[string]any{
			"create-issue": nil,
		},
	})
	if config == nil {
		t.Fatal("Expected config to be parsed")
	}
	if !safeoutputs.TemplatableBoolIsTrue(config.Staged) {
		t.Fatal("Expected compiler force-staged flag to set staged mode when frontmatter omits it")
	}
}

func TestClaudeEngineWithStagedFlag(t *testing.T) {
	engine := NewClaudeEngine()

	// Test with staged flag true
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")}},
			Staged:       templatableBoolPtr("true"),
		},
	}

	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	if len(steps) == 0 {
		t.Fatalf("Expected at least one step, got none")
	}

	// Convert first step to YAML string for testing
	stepContent := strings.Join([]string(steps[0]), "\n")

	// Check that GH_AW_SAFE_OUTPUTS_STAGED is included
	if !strings.Contains(stepContent, "GH_AW_SAFE_OUTPUTS_STAGED: true") && !strings.Contains(stepContent, "GH_AW_SAFE_OUTPUTS_STAGED: \"true\"") {
		t.Error("Expected GH_AW_SAFE_OUTPUTS_STAGED environment variable to be set to true")
	}

	// Test with staged flag false
	workflowData.SafeOutputs.Staged = templatableBoolPtr("false") // pointer to false

	steps = engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	stepContent = strings.Join([]string(steps[0]), "\n")

	// Check that GH_AW_SAFE_OUTPUTS_STAGED is not included when false
	if strings.Contains(stepContent, "GH_AW_SAFE_OUTPUTS_STAGED") {
		t.Error("Expected GH_AW_SAFE_OUTPUTS_STAGED environment variable not to be set when staged is false")
	}

}

func TestCodexEngineWithStagedFlag(t *testing.T) {
	engine := NewCodexEngine()

	// Test with staged flag true
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")}},
			Staged:       templatableBoolPtr("true"),
		},
	}

	steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "test-log")
	if len(steps) == 0 {
		t.Fatalf("Expected at least one step, got none")
	}

	// Convert first step to YAML string for testing
	stepContent := strings.Join([]string(steps[0]), "\n")

	// Check that GH_AW_SAFE_OUTPUTS_STAGED is included in the env section
	if !containsEnvValue(stepContent, "GH_AW_SAFE_OUTPUTS_STAGED", "true") {
		t.Error("Expected GH_AW_SAFE_OUTPUTS_STAGED environment variable to be set to true in Codex engine")
	}
}
