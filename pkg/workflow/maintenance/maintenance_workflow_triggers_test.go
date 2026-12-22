//go:build !integration

package maintenance

import (
	"context"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
)

func TestMaintenanceCustomDefaultBranch(t *testing.T) {
	// Call buildMaintenanceWorkflowYAML directly to test the branch substitution
	// without needing a live GitHub API call (FetchDefaultBranch falls back to "main" with no slug)
	yaml, err := buildMaintenanceWorkflowYAML(context.Background(), buildMaintenanceWorkflowYAMLOptions{
		cronSchedule:   "37 */2 * * *",
		scheduleDesc:   "Every 2 hours",
		minExpiresDays: 1,
		runsOnValue:    "ubuntu-slim",
		actionMode:     actionrefs.ActionModeDev,
		version:        "v1.0.0",
		defaultBranch:  "develop",
	})
	if err != nil {
		t.Fatalf("Expected maintenance workflow YAML: %v", err)
	}
	if !strings.Contains(yaml, "      - develop") {
		t.Errorf("Push trigger should use the provided default branch 'develop', got:\n%s", yaml[:min(500, len(yaml))])
	}
	if strings.Contains(yaml, "      - main") {
		t.Errorf("Push trigger should not contain hardcoded 'main' when 'develop' is specified")
	}
}
