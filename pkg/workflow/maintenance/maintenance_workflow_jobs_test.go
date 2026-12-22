//go:build !integration

package maintenance

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func TestBuildLabeledDisableCondition(t *testing.T) {
	condition := buildLabeledDisableCondition()
	rendered := conditions.RenderCondition(condition)

	// Should only include issues event (not pull_request — issues-only by design)
	if !strings.Contains(rendered, "github.event_name == 'issues'") {
		t.Errorf("Condition should include issues event, got: %s", rendered)
	}
	if strings.Contains(rendered, "github.event_name == 'pull_request'") {
		t.Errorf("Condition must not include pull_request event (issues-only), got: %s", rendered)
	}

	// Should check the label name
	if !strings.Contains(rendered, "github.event.label.name == 'agentic-workflows:disable'") {
		t.Errorf("Condition should check for agentic-workflows:disable label, got: %s", rendered)
	}

	// Should exclude forks
	if !strings.Contains(rendered, "github.event.repository.fork") {
		t.Errorf("Condition should exclude forks, got: %s", rendered)
	}

	// Should not include workflow_dispatch or schedule-related conditions
	if strings.Contains(rendered, "workflow_dispatch") || strings.Contains(rendered, "workflow_call") {
		t.Errorf("Condition should not reference workflow_dispatch or workflow_call, got: %s", rendered)
	}
}

func TestBuildLabeledApplySafeOutputsCondition(t *testing.T) {
	condition := buildLabeledApplySafeOutputsCondition()
	rendered := conditions.RenderCondition(condition)

	// Should only include issues event
	if !strings.Contains(rendered, "github.event_name == 'issues'") {
		t.Errorf("Condition should include issues event, got: %s", rendered)
	}

	if strings.Contains(rendered, "github.event_name == 'pull_request'") {
		t.Errorf("Condition must not include pull_request event (issues-only), got: %s", rendered)
	}

	// Should check the apply-safe-outputs label name
	if !strings.Contains(rendered, "github.event.label.name == 'agentic-workflows:apply-safe-outputs'") {
		t.Errorf("Condition should check for agentic-workflows:apply-safe-outputs label, got: %s", rendered)
	}

	// Should exclude forks
	if !strings.Contains(rendered, "github.event.repository.fork") {
		t.Errorf("Condition should exclude forks, got: %s", rendered)
	}
}
