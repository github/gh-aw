//go:build !integration

package workflow

import (
	"strings"
	"testing"
)

func TestCopilotEngineArgsInjection(t *testing.T) {
	engine := NewCopilotEngine()

	t.Run("Copilot engine injects args before prompt", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID:   "copilot",
				Args: []string{"--add-dir", "/"},
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute GitHub Copilot CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		// Convert step to string for easier inspection
		stepStr := strings.Join(executionStep, "\n")

		// Check that args appear in the command
		if !strings.Contains(stepStr, "--add-dir /") {
			t.Errorf("Expected to find '--add-dir /' in step, got:\n%s", stepStr)
		}

		// Check that args come before --prompt
		addDirIdx := strings.Index(stepStr, "--add-dir /")
		promptIdx := strings.Index(stepStr, "--prompt")
		if addDirIdx == -1 || promptIdx == -1 {
			t.Fatal("Could not find both --add-dir and --prompt in step")
		}
		if addDirIdx > promptIdx {
			t.Error("Expected --add-dir to come before --prompt")
		}
	})

	t.Run("Copilot engine without args", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID: "copilot",
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute GitHub Copilot CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		// Should still have the --prompt flag
		stepStr := strings.Join(executionStep, "\n")
		if !strings.Contains(stepStr, "--prompt") {
			t.Errorf("Expected to find '--prompt' in step")
		}
	})

	t.Run("Copilot engine with multiple args", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID:   "copilot",
				Args: []string{"--add-dir", "/workspace", "--verbose"},
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute GitHub Copilot CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		stepStr := strings.Join(executionStep, "\n")

		// Check that all args appear in the command
		if !strings.Contains(stepStr, "--add-dir /workspace") {
			t.Errorf("Expected to find '--add-dir /workspace' in step")
		}
		if !strings.Contains(stepStr, "--verbose") {
			t.Errorf("Expected to find '--verbose' in step")
		}
	})
}

func TestClaudeEngineArgsInjection(t *testing.T) {
	engine := NewClaudeEngine()

	t.Run("Claude engine injects args before prompt", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID:   "claude",
				Args: []string{"--custom-flag", "value"},
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute Claude Code CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		stepStr := strings.Join(executionStep, "\n")

		// Check that args appear in the command
		if !strings.Contains(stepStr, "--custom-flag value") {
			t.Errorf("Expected to find '--custom-flag value' in step, got:\n%s", stepStr)
		}
	})

	t.Run("Claude engine without args", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID: "claude",
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute Claude Code CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		// Verify the workflow compiles successfully
		stepStr := strings.Join(executionStep, "\n")
		if stepStr == "" {
			t.Error("Expected non-empty step")
		}
	})
}

func TestCodexEngineArgsInjection(t *testing.T) {
	engine := NewCodexEngine()

	t.Run("Codex engine injects args before instruction", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID:   "codex",
				Args: []string{"--custom-flag", "value"},
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute Codex CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		stepStr := strings.Join(executionStep, "\n")

		// Check that args appear in the command before --prompt-file
		if !strings.Contains(stepStr, "--custom-flag value") {
			t.Errorf("Expected to find '--custom-flag value' in step, got:\n%s", stepStr)
		}

		// Check that args come before --prompt-file (the last positional arg supplied by the harness)
		customFlagIdx := strings.Index(stepStr, "--custom-flag value")
		promptFileIdx := strings.Index(stepStr, "--prompt-file")
		if customFlagIdx == -1 || promptFileIdx == -1 {
			t.Fatal("Could not find both --custom-flag and --prompt-file in step")
		}
		if customFlagIdx > promptFileIdx {
			t.Error("Expected --custom-flag to come before --prompt-file")
		}
	})

	t.Run("Codex engine without args", func(t *testing.T) {
		workflowData := &WorkflowData{
			Engine: &EngineConfig{
				ID: "codex",
			},
			Tools:       NewTools(make(map[string]any)),
			SafeOutputs: nil,
		}

		steps := engine.GetExecutionSteps(NewMainEngineRun(workflowData), "/tmp/test.log")
		if len(steps) == 0 {
			t.Fatal("Expected at least one step")
		}

		// Find the execution step
		var executionStep GitHubActionStep
		for _, step := range steps {
			stepStr := strings.Join(step, "\n")
			if strings.Contains(stepStr, "Execute Codex CLI") {
				executionStep = step
				break
			}
		}

		if executionStep == nil {
			t.Fatal("Expected to find execution step")
		}

		// Verify the workflow compiles successfully
		stepStr := strings.Join(executionStep, "\n")
		if stepStr == "" {
			t.Error("Expected non-empty step")
		}
	})
}
