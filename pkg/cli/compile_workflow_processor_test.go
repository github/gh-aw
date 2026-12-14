//go:build !integration

package cli

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
)

func TestExtractSafeOutputLabels_IncludesLabelCommand(t *testing.T) {
	t.Parallel()
	data := &workflow.WorkflowData{
		SafeOutputs: &workflow.SafeOutputsConfig{
			CreateIssues: &workflow.CreateIssuesConfig{
				Labels:                        []string{"bug"},
				SafeOutputAllowedLabelsConfig: workflow.SafeOutputAllowedLabelsConfig{AllowedLabels: []string{"triage"}},
			},
			AddLabels: &workflow.AddLabelsConfig{
				SafeOutputAllowBlockConfig: workflow.SafeOutputAllowBlockConfig{
					Allowed: []string{"automation"},
				},
			},
		},
		Slices: workflow.FeatureSlices{
			Commands: commands.Config{Label: commands.LabelConfig{Names: []string{"deploy"}}},
		},
	}

	got := extractSafeOutputLabels(data)
	want := []string{"bug", "triage", "automation", "deploy"}

	if len(got) != len(want) {
		t.Fatalf("expected %d labels, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected labels %v, got %v", want, got)
		}
	}
}

func TestExtractSafeOutputLabels_DeduplicatesAcrossSources(t *testing.T) {
	t.Parallel()
	data := &workflow.WorkflowData{
		SafeOutputs: &workflow.SafeOutputsConfig{
			CreatePullRequests: &workflow.CreatePullRequestsConfig{
				Labels: []string{"deploy"},
			},
		},
		Slices: workflow.FeatureSlices{
			Commands: commands.Config{Label: commands.LabelConfig{Names: []string{"deploy"}}},
		},
	}

	got := extractSafeOutputLabels(data)
	if len(got) != 1 || got[0] != "deploy" {
		t.Fatalf("expected deduplicated labels [deploy], got %v", got)
	}
}
