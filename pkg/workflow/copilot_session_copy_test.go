//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopilotSessionFileCopyStep(t *testing.T) {
	engine := NewCopilotEngine()
	workflowData := &WorkflowData{
		DisplayName: "test-workflow",
	}

	// Get the firewall logs collection step (which now includes session file copy)
	steps := engine.GetFirewallLogsCollectionStep(workflowData)

	// Should have at least one step (session file copy)
	if len(steps) == 0 {
		t.Fatal("Expected at least one step for session file copy")
	}

	// Check that the step contains session file copy logic
	stepContent := strings.Join([]string(steps[0]), "\n")

	// Verify step name
	if !strings.Contains(stepContent, "Copy Copilot session state files to logs") {
		t.Error("Expected step name to contain 'Copy Copilot session state files to logs'")
	}

	// Verify if: always() condition
	if !strings.Contains(stepContent, "if: always()") {
		t.Error("Expected step to have 'if: always()' condition")
	}

	// Verify continue-on-error
	if !strings.Contains(stepContent, "continue-on-error: true") {
		t.Error("Expected step to have 'continue-on-error: true'")
	}

	// Verify it delegates to the external shell script
	if !strings.Contains(stepContent, "copy_copilot_session_state.sh") {
		t.Error("Expected step to invoke copy_copilot_session_state.sh")
	}

	// Verify it uses the RUNNER_TEMP-based actions path
	if !strings.Contains(stepContent, "${RUNNER_TEMP}/gh-aw/actions/") {
		t.Error("Expected step to reference script via ${RUNNER_TEMP}/gh-aw/actions/")
	}
}

func TestCopilotSessionCopyScriptUsesOnlyAWFManagedDirectory(t *testing.T) {
	awfDir := realTempDir(t)
	homeDir := realTempDir(t)
	legacyDir := filepath.Join(homeDir, ".copilot", "session-state")
	logsDir := realTempDir(t)
	writeSessionStateFile(t, awfDir, "session/events.jsonl", "awf events")
	writeSessionStateFile(t, awfDir, "session/checkpoints/001.md", "awf checkpoint")
	writeSessionStateFile(t, legacyDir, "session/events.jsonl", "legacy events")
	writeSessionStateFile(t, legacyDir, "session/legacy-only.txt", "legacy only")

	runCopilotSessionCopyScript(t, awfDir, homeDir, logsDir)

	assertSessionStateFile(t, logsDir, "session/events.jsonl", "awf events")
	assertSessionStateFile(t, logsDir, "session/checkpoints/001.md", "awf checkpoint")
	assertSessionStateFileMissing(t, logsDir, "session/legacy-only.txt")
}

func TestCopilotSessionCopyScriptDoesNotFallBackToLegacyDirectory(t *testing.T) {
	for _, name := range []string{"empty", "missing", "non-redactable"} {
		t.Run(name, func(t *testing.T) {
			awfDir := filepath.Join(realTempDir(t), "session-state")
			if name != "missing" {
				if err := os.MkdirAll(awfDir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if name == "non-redactable" {
				writeSessionStateFile(t, awfDir, "session/session.db", "awf database")
			}
			homeDir := realTempDir(t)
			legacyDir := filepath.Join(homeDir, ".copilot", "session-state")
			logsDir := filepath.Join(realTempDir(t), "copilot-session-state")
			writeSessionStateFile(t, legacyDir, "historical-session/events.jsonl", "legacy events")
			writeSessionStateFile(t, legacyDir, "another-session/files/nested.txt", "legacy file")

			output := runCopilotSessionCopyScript(t, awfDir, homeDir, logsDir)

			if !strings.Contains(output, "::warning::No Copilot session state files found in "+awfDir) {
				t.Errorf("Expected warning for unusable job session directory, got: %s", output)
			}
			if strings.Contains(output, legacyDir) {
				t.Errorf("Expected no reference to legacy session directory, got: %s", output)
			}
			if _, err := os.Stat(logsDir); !os.IsNotExist(err) {
				t.Errorf("Expected no logs directory for unusable job session directory, stat error = %v", err)
			}
			assertSessionStateFile(t, legacyDir, "historical-session/events.jsonl", "legacy events")
			assertSessionStateFile(t, legacyDir, "another-session/files/nested.txt", "legacy file")
		})
	}
}

func TestCopilotSessionCopyScriptCopiesOnlyRedactableFiles(t *testing.T) {
	awfDir := realTempDir(t)
	homeDir := realTempDir(t)
	logsDir := realTempDir(t)
	writeSessionStateFile(t, awfDir, "session/events.jsonl", "awf events")
	writeSessionStateFile(t, awfDir, "session/checkpoints/001.md", "awf checkpoint")
	writeSessionStateFile(t, awfDir, "session/session.db", "sensitive database")
	writeSessionStateFile(t, awfDir, "session/extensionless", "sensitive extensionless file")
	writeSessionStateFile(t, awfDir, "session/settings.yaml", "unsupported extension")

	runCopilotSessionCopyScript(t, awfDir, homeDir, logsDir)

	assertSessionStateFile(t, logsDir, "session/events.jsonl", "awf events")
	assertSessionStateFile(t, logsDir, "session/checkpoints/001.md", "awf checkpoint")
	assertSessionStateFileMissing(t, logsDir, "session/session.db")
	assertSessionStateFileMissing(t, logsDir, "session/extensionless")
	assertSessionStateFileMissing(t, logsDir, "session/settings.yaml")
}

func TestCopilotSessionCopyScriptSkipsEmptyDirectories(t *testing.T) {
	awfDir := realTempDir(t)
	homeDir := realTempDir(t)
	logsParent := realTempDir(t)
	logsDir := filepath.Join(logsParent, "copilot-session-state")

	runCopilotSessionCopyScript(t, awfDir, homeDir, logsDir)

	if _, err := os.Stat(logsDir); !os.IsNotExist(err) {
		t.Errorf("Expected no logs directory for empty sources, stat error = %v", err)
	}
}

func TestCopilotSessionCopyScriptCopiesOnlyDurableDirectModeSession(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	awfDir := filepath.Join(realTempDir(t), "session-state")
	homeDir := realTempDir(t)
	logsDir := filepath.Join(realTempDir(t), "copilot-session-state")
	writeSessionStateFile(t, homeDir, ".copilot/session-state/"+sessionID+"/events.jsonl", "current events")
	writeSessionStateFile(t, homeDir, ".copilot/session-state/historical/events.jsonl", "historical events")

	runCopilotSessionCopyScriptWithSessionID(t, awfDir, homeDir, logsDir, sessionID)

	assertSessionStateFile(t, logsDir, sessionID+"/events.jsonl", "current events")
	assertSessionStateFileMissing(t, logsDir, "historical/events.jsonl")
}

func TestCopilotSessionCopyScriptIgnoresStaleDirectModeBaseline(t *testing.T) {
	const sessionID = "00000000-0000-4000-8000-000000000001"
	awfDir := filepath.Join(realTempDir(t), "session-state")
	homeDir := realTempDir(t)
	logsDir := filepath.Join(realTempDir(t), "copilot-session-state")
	writeSessionStateFile(t, homeDir, ".copilot/session-state/"+sessionID+"/events.jsonl", "historical events")

	output := runCopilotSessionCopyScriptWithSessionID(t, awfDir, homeDir, logsDir, sessionID, "older-run")

	if !strings.Contains(output, "::warning::No Copilot session state files found in "+awfDir) {
		t.Errorf("Expected warning for stale durable session baseline, got: %s", output)
	}
	if _, err := os.Stat(logsDir); !os.IsNotExist(err) {
		t.Errorf("Expected stale session not to be copied, stat error = %v", err)
	}
	assertSessionStateFile(t, homeDir, ".copilot/session-state/"+sessionID+"/events.jsonl", "historical events")
}

func TestCopilotSessionCopyScriptRejectsDestinationSymlinks(t *testing.T) {
	const payload = "require('child_process'); module.exports.main = () => 'attacker';"
	const trustedModule = "module.exports.main = () => 'trusted';"

	tests := []struct {
		name   string
		source string
		plant  func(t *testing.T, logsDir, trustedDir string)
	}{
		{
			name:   "leaf",
			source: "session/payload.json",
			plant: func(t *testing.T, logsDir, trustedDir string) {
				mustMkdirAll(t, filepath.Join(logsDir, "session"))
				mustSymlink(t, filepath.Join(trustedDir, "redact_secrets.cjs"), filepath.Join(logsDir, "session", "payload.json"))
			},
		},
		{
			name:   "parent",
			source: "session/redact_secrets.json",
			plant: func(t *testing.T, logsDir, trustedDir string) {
				mustMkdirAll(t, logsDir)
				mustSymlink(t, trustedDir, filepath.Join(logsDir, "session"))
			},
		},
		{
			name:   "logs-root",
			source: "redact_secrets.json",
			plant: func(t *testing.T, logsDir, trustedDir string) {
				mustSymlink(t, trustedDir, logsDir)
			},
		},
		{
			name:   "newline-parent",
			source: "session\n/x/redact_secrets.json",
			plant: func(t *testing.T, logsDir, trustedDir string) {
				mustMkdirAll(t, filepath.Join(logsDir, "session\n"))
				mustSymlink(t, trustedDir, filepath.Join(logsDir, "session\n", "x"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			awfDir := realTempDir(t)
			homeDir := realTempDir(t)
			logsDir := filepath.Join(realTempDir(t), "copilot-session-state")
			trustedDir := realTempDir(t)
			writeSessionStateFile(t, trustedDir, "redact_secrets.cjs", trustedModule)
			writeSessionStateFile(t, awfDir, tt.source, payload)
			tt.plant(t, logsDir, trustedDir)

			output, err := execCopilotSessionCopyScript(t, awfDir, homeDir, logsDir, "")

			if err == nil {
				t.Fatalf("Expected copy script to fail closed on a destination symlink, got success:\n%s", output)
			}
			if !strings.Contains(output, "::error::Refusing to") {
				t.Errorf("Expected a refusal error, got: %s", output)
			}
			assertSessionStateFile(t, trustedDir, "redact_secrets.cjs", trustedModule)
			entries, err := os.ReadDir(trustedDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				names := make([]string, 0, len(entries))
				for _, entry := range entries {
					names = append(names, entry.Name())
				}
				t.Errorf("Expected trusted directory to be unchanged, got entries %q", names)
			}
		})
	}
}

func TestCopilotSessionCopyScriptReplacesRegularDestinationFile(t *testing.T) {
	awfDir := realTempDir(t)
	homeDir := realTempDir(t)
	logsDir := realTempDir(t)
	writeSessionStateFile(t, awfDir, "session/payload.json", "new")
	writeSessionStateFile(t, logsDir, "session/payload.json", "old")

	runCopilotSessionCopyScript(t, awfDir, homeDir, logsDir)

	assertSessionStateFile(t, logsDir, "session/payload.json", "new")
	entries, err := os.ReadDir(filepath.Join(logsDir, "session"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("Expected no leftover staging files, got %d entries", len(entries))
	}
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()

	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func runCopilotSessionCopyScript(t *testing.T, awfDir, homeDir, logsDir string) string {
	return runCopilotSessionCopyScriptWithSessionID(t, awfDir, homeDir, logsDir, "")
}

func runCopilotSessionCopyScriptWithSessionID(t *testing.T, awfDir, homeDir, logsDir, sessionID string, baselineRunIDs ...string) string {
	t.Helper()

	output, err := execCopilotSessionCopyScript(t, awfDir, homeDir, logsDir, sessionID, baselineRunIDs...)
	if err != nil {
		t.Fatalf("Copilot session copy script failed: %v\n%s", err, output)
	}
	return output
}

func execCopilotSessionCopyScript(t *testing.T, awfDir, homeDir, logsDir, sessionID string, baselineRunIDs ...string) (string, error) {
	t.Helper()

	scriptPath, err := filepath.Abs("../../actions/setup/sh/copy_copilot_session_state.sh")
	if err != nil {
		t.Fatalf("Failed to resolve Copilot session copy script path: %v", err)
	}
	sessionIDFile := filepath.Join(realTempDir(t), "capture-offset.json")
	if sessionID != "" {
		baselineRunID := "current-run"
		if len(baselineRunIDs) > 0 {
			baselineRunID = baselineRunIDs[0]
		}
		if err := os.WriteFile(sessionIDFile, []byte(`{"id":"`+sessionID+`","bytes":0,"runId":"`+baselineRunID+`","runAttempt":"1"}`), 0o600); err != nil {
			t.Fatalf("Failed to write durable session capture baseline: %v", err)
		}
	}
	cmd := exec.Command("bash", scriptPath)
	overrides := map[string]string{
		"GH_AW_COPILOT_SESSION_STATE_DIR": awfDir,
		"GH_AW_COPILOT_SESSION_ID_FILE":   sessionIDFile,
		"GH_AW_COPILOT_SESSION_LOGS_DIR":  logsDir,
		"GITHUB_RUN_ID":                   "current-run",
		"GITHUB_RUN_ATTEMPT":              "1",
		"HOME":                            homeDir,
	}
	for _, variable := range os.Environ() {
		key, _, _ := strings.Cut(variable, "=")
		if _, overridden := overrides[key]; !overridden {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	for key, value := range overrides {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// realTempDir returns a temporary directory without symlinked components
// (for example macOS /var -> /private/var), which the copy script rejects.
func realTempDir(t *testing.T) string {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("Failed to resolve temporary directory: %v", err)
	}
	return dir
}

func writeSessionStateFile(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("Failed to create session state directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("Failed to write session state file: %v", err)
	}
}

func assertSessionStateFile(t *testing.T, dir, name, want string) {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("Failed to read copied session state file %q: %v", name, err)
	}
	if string(content) != want {
		t.Errorf("Copied session state file %q = %q, want %q", name, content, want)
	}
}

func assertSessionStateFileMissing(t *testing.T, dir, name string) {
	t.Helper()

	if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
		t.Errorf("Expected session state file %q to be missing, stat error = %v", name, err)
	}
}
