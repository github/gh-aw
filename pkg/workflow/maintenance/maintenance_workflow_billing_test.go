//go:build !integration

package maintenance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
)

func TestMaintenanceFromSummary(t *testing.T) {
	dir := t.TempDir()
	skipped, err := Generate(t.Context(), Options{
		WorkflowDir: dir,
		ActionMode:  actionrefs.ActionModeDev,
		Workflows: []Input{
			{DisplayName: "triage", IssueHours: 48, Billing: CopilotOrg},
			{DisplayName: "report", Billing: NotCopilot},
		},
	})
	if err != nil || skipped {
		t.Fatalf("expected maintenance, skipped=%t err=%v", skipped, err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "agentics-maintenance.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "close-expired-issues:") || !strings.Contains(string(content), `GH_AW_COPILOT_ORG_BILLING: "true"`) {
		t.Error("expected expiration cleanup without a personal Copilot token check")
	}
}
