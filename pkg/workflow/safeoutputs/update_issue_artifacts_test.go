//go:build !integration

package safeoutputs

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
)

func TestUpdateIssueArtifactSizeParseError(t *testing.T) {
	cfg := new(safeOutputDecoder).parseUpdateIssuesConfig(map[string]any{
		"update-issue": map[string]any{"max-issue-artifact-size": "0.1kb"},
	})
	if cfg == nil || cfg.ArtifactSizeParseError == nil {
		t.Fatal("Invalid human size must retain a parse error")
	}
	err := ValidateSafeOutputsMax(&model.SafeOutputsConfig{UpdateIssues: cfg})
	if err == nil || !strings.Contains(err.Error(), "safe-outputs.update-issue.max-issue-artifact-size") {
		t.Fatalf("Expected qualified artifact-size validation error, got %v", err)
	}
}
