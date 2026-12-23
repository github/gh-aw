//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExtractStopTimeFromLockFile tests the ExtractStopTimeFromLockFile function
func TestExtractStopTimeFromLockFile(t *testing.T) {
	tests := []struct {
		name         string
		lockContent  string
		expectedTime string
	}{
		{
			name: "valid stop-time in GH_AW_STOP_TIME format",
			lockContent: `name: Test Workflow
on:
  workflow_dispatch:
jobs:
  stop_time_check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/github-script@v8
        env:
          GH_AW_STOP_TIME: 2025-12-31 23:59:59
          GH_AW_WORKFLOW_NAME: "Test Workflow"`,
			expectedTime: "2025-12-31 23:59:59",
		},
		{
			name: "no stop-time in lock file",
			lockContent: `name: Test Workflow
on:
  workflow_dispatch:
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - name: Test step
        run: echo "No stop time here"`,
			expectedTime: "",
		},
		{
			name: "GH_AW_STOP_TIME with extra whitespace",
			lockContent: `name: Test Workflow
on:
  workflow_dispatch:
jobs:
  stop_time_check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/github-script@v8
        env:
          GH_AW_STOP_TIME:   2025-06-01 12:00:00  
          GH_AW_WORKFLOW_NAME: "Test Workflow"`,
			expectedTime: "2025-06-01 12:00:00",
		},
		{
			name: "GH_AW_STOP_TIME quoted (new format)",
			lockContent: `name: Test Workflow
on:
  workflow_dispatch:
jobs:
  stop_time_check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/github-script@v8
        env:
          GH_AW_STOP_TIME: "2025-12-31 23:59:59"
          GH_AW_WORKFLOW_NAME: "Test Workflow"`,
			expectedTime: "2025-12-31 23:59:59",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create temporary file
			tmpDir, err := os.MkdirTemp("", "lock-file-test")
			if err != nil {
				t.Fatalf("Failed to create temp dir: %v", err)
			}
			defer os.RemoveAll(tmpDir)

			lockFile := filepath.Join(tmpDir, "test.lock.yml")
			err = os.WriteFile(lockFile, []byte(tt.lockContent), 0644)
			if err != nil {
				t.Fatalf("Failed to create test file: %v", err)
			}

			// Test extraction
			result := ExtractStopTimeFromLockFile(lockFile)
			if result != tt.expectedTime {
				t.Errorf("ExtractStopTimeFromLockFile() = %q, want %q", result, tt.expectedTime)
			}
		})
	}

	// Test non-existent file
	t.Run("non-existent file", func(t *testing.T) {
		result := ExtractStopTimeFromLockFile("/non/existent/file.lock.yml")
		if result != "" {
			t.Errorf("ExtractStopTimeFromLockFile() for non-existent file = %q, want empty string", result)
		}
	})
}

// TestRefreshStopTimeBehavior tests that the refreshStopTime flag controls stop time preservation
func boundDeadline(t *testing.T, c *Compiler, data *WorkflowData, path string) string {
	t.Helper()
	gate, _, err := c.bindRunGating(data.Triggers.RunGating, path)
	if err != nil {
		t.Fatal(err)
	}
	return gate.StopTime
}

func TestRefreshStopTimeBehavior(t *testing.T) {
	// Create a temporary directory for test files
	tmpDir, err := os.MkdirTemp("", "refresh-stop-time-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a markdown workflow file with stop-after
	mdFile := filepath.Join(tmpDir, "test.md")
	lockFile := filepath.Join(tmpDir, "test.lock.yml")

	// Create a lock file with existing stop time
	existingStopTime := "2025-12-31 23:59:59"
	lockContent := fmt.Sprintf(`name: Test Workflow
on:
  workflow_dispatch:
jobs:
  stop_time_check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/github-script`+"@v8\n"+`        env:
          GH_AW_STOP_TIME: %s
          GH_AW_WORKFLOW_NAME: "Test Workflow"
`, existingStopTime)
	err = os.WriteFile(lockFile, []byte(lockContent), 0644)
	if err != nil {
		t.Fatalf("Failed to create lock file: %v", err)
	}

	// Test 1: Default behavior should preserve existing stop time
	t.Run("default behavior preserves stop time", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{RefreshStopTime: false})

		frontmatter := map[string]any{
			"on": map[string]any{
				"workflow_dispatch": nil,
				"stop-after":        "+48h",
			},
		}

		workflowData := &WorkflowData{}
		var err error
		workflowData.Triggers.RunGating, err = compiler.resolveRunGating(frontmatter, mdFile)
		if err != nil {
			t.Fatalf("resolveRunGating failed: %v", err)
		}

		if workflowData.Triggers.RunGating.StopAfter != "+48h" {
			t.Fatal("parse replaced authored stop-after")
		}
		if boundDeadline(t, compiler, workflowData, mdFile) != existingStopTime {
			t.Errorf("Expected stop time to be preserved as %q, got %q", existingStopTime, boundDeadline(t, compiler, workflowData, mdFile))
		}
		if !workflowData.Triggers.RunGating.AuthoredRelativeStopAfter {
			t.Error("Expected AuthoredRelativeStopAfter to remain true when lock stop time is preserved")
		}
	})

	// Test 2: With refresh flag, should generate new stop time
	t.Run("refresh flag generates new stop time", func(t *testing.T) {
		compiler := NewFileCompiler(CompilerOptions{RefreshStopTime: true})

		frontmatter := map[string]any{
			"on": map[string]any{
				"workflow_dispatch": nil,
				"stop-after":        "+48h",
			},
		}

		workflowData := &WorkflowData{}
		var err error
		workflowData.Triggers.RunGating, err = compiler.resolveRunGating(frontmatter, mdFile)
		if err != nil {
			t.Fatalf("resolveRunGating failed: %v", err)
		}

		if boundDeadline(t, compiler, workflowData, mdFile) == existingStopTime {
			t.Errorf("Expected stop time to be refreshed, but got the same value: %q", workflowData.Triggers.RunGating.StopAfter)
		}

		// Verify the new stop time is a valid timestamp
		if boundDeadline(t, compiler, workflowData, mdFile) == "" {
			t.Error("Expected stop time to be set, got empty string")
		}
	})

	// Test 3: First compilation without existing lock file should generate new stop time
	t.Run("first compilation generates new stop time", func(t *testing.T) {
		// Remove the lock file for this test
		os.Remove(lockFile)

		compiler := NewFileCompiler(CompilerOptions{RefreshStopTime: false})

		frontmatter := map[string]any{
			"on": map[string]any{
				"workflow_dispatch": nil,
				"stop-after":        "+48h",
			},
		}

		workflowData := &WorkflowData{}
		var err error
		workflowData.Triggers.RunGating, err = compiler.resolveRunGating(frontmatter, mdFile)
		if err != nil {
			t.Fatalf("resolveRunGating failed: %v", err)
		}

		// Verify a new stop time was generated
		if boundDeadline(t, compiler, workflowData, mdFile) == "" {
			t.Error("Expected stop time to be set, got empty string")
		}
	})
}

// TestResolveRunGatingStopAfterGitHubExpression verifies that a stop-after value
// expressed as a GitHub Actions expression is passed through verbatim without being
// parsed as a relative delta or absolute timestamp.
func TestResolveRunGatingStopAfterGitHubExpression(t *testing.T) {
	tmpDir := t.TempDir()
	mdFile := filepath.Join(tmpDir, "test-workflow.md")

	compiler := NewCompiler()
	frontmatter := map[string]any{
		"on": map[string]any{
			"workflow_dispatch": nil,
			"stop-after":        "${{ inputs.stop-after }}",
		},
	}

	workflowData := &WorkflowData{}
	var err error
	workflowData.Triggers.RunGating, err = compiler.resolveRunGating(frontmatter, mdFile)
	if err != nil {
		t.Fatalf("resolveRunGating failed: %v", err)
	}

	if workflowData.Triggers.RunGating.StopAfter != "${{ inputs.stop-after }}" {
		t.Errorf("Expected stop time expression to be passed through verbatim, got %q", workflowData.Triggers.RunGating.StopAfter)
	}
	if workflowData.Triggers.RunGating.AuthoredRelativeStopAfter {
		t.Error("Expected expression stop-after not to set AuthoredRelativeStopAfter")
	}
}

// TestEmptyStopAfterStrippedFromRenderedOn verifies that declaring an empty
// on.stop-after key keeps the exact rendered on: block (excluding stop-after)
// without emitting a stop-time check step.
func TestEmptyStopAfterStrippedFromRenderedOn(t *testing.T) {
	source := "---\non:\n  workflow_dispatch:\n  stop-after: \"\"\nengine: claude\n---\nTest\n"
	compiler := NewCompiler(WithNoEmit(true))
	data, err := compiler.ParseWorkflowString(source, filepath.Join(t.TempDir(), "empty-stop-after.md"))
	if err != nil {
		t.Fatalf("ParseWorkflowString failed: %v", err)
	}
	if !data.Triggers.RunGating.StopAfterDeclared {
		t.Fatal("Expected StopAfterDeclared to be true for empty stop-after key")
	}
	if data.Triggers.RunGating.HasStopTime() {
		t.Fatalf("Expected HasStopTime to be false, got %q", data.Triggers.RunGating.StopAfter)
	}
	if strings.Contains(data.Triggers.YAML, "stop-after") {
		t.Errorf("Expected empty stop-after key to be stripped from rendered on: section, got:\n%s", data.Triggers.YAML)
	}
}
