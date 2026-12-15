//go:build !integration

package cli

import (
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/stretchr/testify/require"
)

func TestDisplayCentralizedSlashCommandRecommendation(t *testing.T) {
	slashWorkflow := func(name string, centralized bool) *workflow.WorkflowData {
		return &workflow.WorkflowData{
			Slices: workflow.FeatureSlices{
				Commands: commands.Config{
					Slash: commands.SlashConfig{Names: []string{name}, Centralized: centralized},
				},
			},
		}
	}
	tests := []struct {
		name              string
		workflows         []*workflow.WorkflowData
		jsonOutput        bool
		expectWarning     bool
		expectedWarnCount int
	}{
		{
			name: "warns when three slash commands include non centralized workflows",
			workflows: []*workflow.WorkflowData{
				slashWorkflow("a", false),
				slashWorkflow("b", false),
				slashWorkflow("c", true),
			},
			expectWarning:     true,
			expectedWarnCount: 1,
		},
		{
			name: "uses singular grammar for one non centralized command",
			workflows: []*workflow.WorkflowData{
				slashWorkflow("a", false),
				slashWorkflow("b", true),
				slashWorkflow("c", true),
			},
			expectWarning:     true,
			expectedWarnCount: 1,
		},
		{
			name: "does not warn when fewer than three slash commands exist",
			workflows: []*workflow.WorkflowData{
				slashWorkflow("a", false),
				slashWorkflow("b", false),
			},
			expectWarning:     false,
			expectedWarnCount: 0,
		},
		{
			name: "does not warn when all slash commands are centralized",
			workflows: []*workflow.WorkflowData{
				slashWorkflow("a", true),
				slashWorkflow("b", true),
				slashWorkflow("c", true),
			},
			expectWarning:     false,
			expectedWarnCount: 0,
		},
		{
			name: "does not warn for json output mode",
			workflows: []*workflow.WorkflowData{
				slashWorkflow("a", false),
				slashWorkflow("b", false),
				slashWorkflow("c", false),
			},
			jsonOutput:        true,
			expectWarning:     false,
			expectedWarnCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := workflow.NewCompiler()

			stderrOutput := testutil.CaptureStderr(t, func() {
				displayCentralizedSlashCommandRecommendation(compiler, tt.workflows, tt.jsonOutput)
			})

			if tt.expectWarning {
				require.Contains(t, stderrOutput, "Consider setting `on.slash_command.strategy: centralized`")
				require.Contains(t, stderrOutput, "Detected 3 slash_command entries")
				if tt.name == "uses singular grammar for one non centralized command" {
					require.Contains(t, stderrOutput, "1 is not using centralized routing")
				}
			} else {
				require.NotContains(t, stderrOutput, "on.slash_command.strategy: centralized")
			}

			require.Equal(t, tt.expectedWarnCount, compiler.BatchReport().WarningCount)
		})
	}
}
