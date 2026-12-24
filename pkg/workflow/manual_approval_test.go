//go:build !integration

package workflow

import (
	"path/filepath"
	"testing"
)

func TestResolveRunGatingManualApproval(t *testing.T) {
	tests := []struct {
		name         string
		frontmatter  map[string]any
		wantApproval string
		wantErr      bool
	}{
		{
			name:         "simple string on - no manual approval",
			frontmatter:  map[string]any{"on": "push"},
			wantApproval: "",
			wantErr:      false,
		},
		{
			name:         "no on section",
			frontmatter:  map[string]any{},
			wantApproval: "",
			wantErr:      false,
		},
		{
			name: "valid manual-approval",
			frontmatter: map[string]any{
				"on": map[string]any{
					"workflow_dispatch": nil,
					"manual-approval":   "production",
				},
			},
			wantApproval: "production",
			wantErr:      false,
		},
		{
			name: "manual-approval with different environment",
			frontmatter: map[string]any{
				"on": map[string]any{
					"issues": map[string]any{
						"types": []string{"opened"},
					},
					"manual-approval": "staging",
				},
			},
			wantApproval: "staging",
			wantErr:      false,
		},
		{
			name: "no manual-approval",
			frontmatter: map[string]any{
				"on": map[string]any{
					"workflow_dispatch": nil,
				},
			},
			wantApproval: "",
			wantErr:      false,
		},
		{
			name: "invalid manual-approval",
			frontmatter: map[string]any{
				"on": map[string]any{
					"manual-approval": 123,
				},
			},
			wantApproval: "",
			wantErr:      true,
		},
		{
			name:         "invalid on section type",
			frontmatter:  map[string]any{"on": 123},
			wantApproval: "",
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCompiler()
			workflowData := &WorkflowData{}
			var err error
			workflowData.Triggers.RunGating, err = c.resolveRunGating(tt.frontmatter, filepath.Join(t.TempDir(), "test.md"))

			if (err != nil) != tt.wantErr {
				t.Errorf("resolveRunGating() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if workflowData.Triggers.RunGating.ManualApproval != tt.wantApproval {
				t.Errorf("workflowData.Slices.RunGating.ManualApproval = %v, want %v", workflowData.Triggers.RunGating.ManualApproval, tt.wantApproval)
			}
		})
	}
}
