//go:build !integration

package cli

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestStaticAnalysisDuplicateSearchIntegrity(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile("../../.github/workflows/static-analysis-report.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(content), "---", 3)
	require.Len(t, parts, 3)

	var config struct {
		Tools struct {
			GitHub struct {
				MinIntegrity string   `yaml:"min-integrity"`
				TrustedUsers []string `yaml:"trusted-users"`
			} `yaml:"github"`
		} `yaml:"tools"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &config))
	require.Equal(t, "approved", config.Tools.GitHub.MinIntegrity)
	require.Equal(t, []string{"github-actions[bot]"}, config.Tools.GitHub.TrustedUsers)
	require.Contains(t, parts[2], "If the search cannot establish whether a duplicate exists, do not create an issue.")
}

func TestZizmorWorkflowRiskDecisions(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile("../../.github/zizmor.yml")
	require.NoError(t, err)
	var config struct {
		Rules map[string]struct {
			Ignore []string `yaml:"ignore"`
		} `yaml:"rules"`
	}
	require.NoError(t, yaml.Unmarshal(content, &config))

	for _, tc := range []struct {
		rule, workflow, lineText string
		line                     int
	}{
		{"dangerous-triggers", "ai-moderator", "  issue_comment:", 65},
		{"dangerous-triggers", "q", "  issue_comment:", 73},
		{"dangerous-triggers", "squad", "  issue_comment:", 67},
		{"cache-poisoning", "ai-moderator", "    cache-mode: write-only", 2945},
	} {
		t.Run(tc.rule+"/"+tc.workflow, func(t *testing.T) {
			require.Contains(t, config.Rules[tc.rule].Ignore, fmt.Sprintf("%s.lock.yml:%d", tc.workflow, tc.line))
			lock, err := os.ReadFile("../../.github/workflows/" + tc.workflow + ".lock.yml")
			require.NoError(t, err)
			lines := strings.Split(string(lock), "\n")
			require.GreaterOrEqual(t, len(lines), tc.line)
			require.Equal(t, tc.lineText, lines[tc.line-1])
		})
	}

	type step struct {
		ID  string            `yaml:"id"`
		If  string            `yaml:"if"`
		Env map[string]string `yaml:"env"`
	}
	type job struct {
		If        string            `yaml:"if"`
		CacheMode string            `yaml:"cache-mode"`
		Outputs   map[string]string `yaml:"outputs"`
		Steps     []step            `yaml:"steps"`
	}
	readJobs := func(name string) map[string]job {
		t.Helper()
		lock, err := os.ReadFile("../../.github/workflows/" + name + ".lock.yml")
		require.NoError(t, err)
		var workflow struct {
			Jobs map[string]job `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal(lock, &workflow))
		return workflow.Jobs
	}
	for _, name := range []string{"q", "squad"} {
		t.Run(name+" authorization", func(t *testing.T) {
			jobs := readJobs(name)
			require.Contains(t, jobs["activation"].If, "needs.pre_activation.outputs.activated == 'true'")
			require.Contains(t, jobs["pre_activation"].If, "github.event.comment.author_association")
			require.Contains(t, jobs["pre_activation"].If, "startsWith(github.event.comment.body, '/"+name+" ")
			require.Contains(t, jobs["pre_activation"].Outputs["activated"], "steps.check_membership.outputs.is_team_member == 'true'")
			require.Contains(t, jobs["pre_activation"].Outputs["activated"], "steps.check_command_position.outputs.command_position_ok == 'true'")
			for _, s := range jobs["pre_activation"].Steps {
				if s.ID == "check_membership" {
					require.Equal(t, "steps.check_command_position.outputs.command_position_ok == 'true'", s.If)
					require.Equal(t, "admin,maintainer,write", s.Env["GH_AW_REQUIRED_ROLES"])
					if name == "squad" {
						require.Equal(t, "github-actions[bot]", s.Env["GH_AW_ALLOWED_BOTS"])
					}
					return
				}
			}
			t.Fatal("missing membership check")
		})
	}

	jobs := readJobs("ai-moderator")
	require.Contains(t, jobs["activation"].If, "needs.pre_activation.outputs.activated == 'true'")
	require.Contains(t, jobs["pre_activation"].Outputs["activated"], "steps.check_rate_limit.outputs.rate_limit_ok == 'true'")
	require.Equal(t, "read", jobs["agent"].CacheMode)
	publisher := jobs["update_cache_memory"]
	require.Equal(t, "write-only", publisher.CacheMode)
	require.Equal(t, "always() && needs.detection.result == 'success' && needs.detection.outputs.detection_success == 'true' && needs.agent.result == 'success' && (github.event_name == 'push' || github.event_name == 'workflow_dispatch' || github.event_name == 'repository_dispatch' || github.event_name == 'delete' || github.event_name == 'registry_package' || github.event_name == 'page_build' || github.event_name == 'schedule' || github.event_name == 'pull_request')", strings.Join(strings.Fields(publisher.If), " "))
	require.Contains(t, jobs["safe_outputs"].If, "needs.detection.result == 'success'")
}
