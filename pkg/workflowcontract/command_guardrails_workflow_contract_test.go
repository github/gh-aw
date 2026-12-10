package workflowcontract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedCommandGuardrails(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", ".github", "workflows")
	read := func(t *testing.T, name string) string {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}

	core := []string{
		"Do **NOT** repeatedly retry variations of the same blocked command.",
		"If a command fails due to permission/policy, stop that approach immediately and use `report_incomplete` with the blocked command and error.",
		"If you hit repeated permission-denied errors for the same action, short-circuit instead of continuing retries.",
	}
	shared := read(t, "shared/command-guardrails.md")
	for _, rule := range core {
		if !strings.Contains(shared, rule) {
			t.Errorf("shared guardrails missing %q", rule)
		}
	}

	for _, tc := range []struct {
		name   string
		extras []string
	}{
		{"code-simplifier", []string{"Do **NOT** use `python3` for JSON parsing", "3 or more consecutive `Permission denied` errors"}},
		{"daily-firewall-report", nil},
		{"daily-cli-tools-tester", []string{"if a denied command only blocks an optional check, record the check as not tested instead", "Do not call `add`, `update`, or `fix`", "Do not read secrets, environment files, credentials, or private caches"}},
		{"ubuntu-image-analyzer", []string{"Do **NOT** decode `.content` payloads"}},
		{"workflow-skill-extractor", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := read(t, tc.name+".md")
			lock := read(t, tc.name+".lock.yml")
			if !strings.Contains(source, "- shared/command-guardrails.md") {
				t.Error("workflow does not import shared guardrails")
			}
			if !strings.Contains(lock, "{{#runtime-import .github/workflows/shared/command-guardrails.md}}") {
				t.Error("compiled prompt does not import shared guardrails")
			}
			for _, rule := range core {
				if strings.Contains(source, rule) {
					t.Errorf("workflow duplicates shared rule %q", rule)
				}
			}
			for _, extra := range tc.extras {
				if !strings.Contains(source, extra) {
					t.Errorf("workflow missing local guardrail %q", extra)
				}
			}
		})
	}
}
