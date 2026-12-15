//go:build integration

package workflow

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
)

func TestSteerNoExperimentalWarning(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name: "steer enabled",
			content: `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
  issues: read
  pull-requests: read
safe-outputs:
  steer: true
  create-pull-request:
---

# Test Workflow
`,
		},
		{
			name: "safe-outputs without steer",
			content: `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  create-pull-request:
---

# Test Workflow
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "steer-stable-test")
			testFile := filepath.Join(tmpDir, "test-workflow.md")
			if err := os.WriteFile(testFile, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}

			oldStderr := os.Stderr
			r, w, _ := os.Pipe()
			os.Stderr = w

			compiler := NewFileCompiler(CompilerOptions{StrictMode: false})
			err := compiler.CompileWorkflow(testFile)

			w.Close()
			os.Stderr = oldStderr
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)
			stderrOutput := buf.String()

			if err != nil {
				t.Errorf("expected compilation to succeed but it failed: %v", err)
				return
			}

			const experimentalWarning = "Using experimental feature: safe-outputs steer"
			if strings.Contains(stderrOutput, experimentalWarning) {
				t.Errorf("did not expect warning %q, but got stderr:\n%s", experimentalWarning, stderrOutput)
			}
			if compiler.BatchReport().ExperimentalWarnings != 0 {
				t.Errorf("expected no experimental warnings but got %d", compiler.BatchReport().ExperimentalWarnings)
			}
		})
	}
}
