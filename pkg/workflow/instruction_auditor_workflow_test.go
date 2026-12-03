//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestInstructionAuditorToolBoundary(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/instruction-auditor.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(source), "---", 3)
	require.Len(t, parts, 3)
	var config struct {
		Checkout       bool     `yaml:"checkout"`
		InlinedImports bool     `yaml:"inlined-imports"`
		Imports        []string `yaml:"imports"`
		Engine         struct {
			ID            string `yaml:"id"`
			ModelProvider string `yaml:"model-provider"`
			CopilotSDK    bool   `yaml:"copilot-sdk"`
		} `yaml:"engine"`
		Permissions map[string]string `yaml:"permissions"`
		Network     struct {
			Allowed []string `yaml:"allowed"`
		} `yaml:"network"`
		Tools map[string]any `yaml:"tools"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &config))
	require.False(t, config.Checkout)
	require.False(t, config.InlinedImports)
	require.Empty(t, config.Imports)
	require.Equal(t, "pi", config.Engine.ID)
	require.Equal(t, "github", config.Engine.ModelProvider)
	require.False(t, config.Engine.CopilotSDK)
	require.Contains(t, parts[2], "## skill: `instruction-auditor`")
	require.Contains(t, parts[2], "## end skill: `instruction-auditor`")
	require.Contains(t, parts[2], "UNEXECUTED / NOT VALIDATED / NOT ENFORCING")
	require.Empty(t, config.Network.Allowed)
	for _, scope := range []string{"contents", "issues", "pull-requests"} {
		require.Equal(t, "read", config.Permissions[scope])
	}
	githubTools, ok := config.Tools["github"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "gh-proxy", githubTools["mode"])
	require.Equal(t, "${{ secrets.GITHUB_TOKEN }}", githubTools["github-token"])

	data := &WorkflowData{AI: "copilot", Tools: config.Tools}
	engine, err := NewCompiler().getAgenticEngine("pi")
	require.NoError(t, err)
	for _, tc := range []struct {
		command string
		allowed bool
	}{
		{"gh api repos/github/gh-aw/pulls/42/files --method GET", true},
		{"gh issue view 42 --json body,author", true},
		{"jq -e . output/instruction-audit/audit.json", true},
		{"sha256sum output/instruction-audit/audit.json", true},
		{"python3 -m src.cli AGENTS.md", false},
		{"python3 -m src.scan --mapping candidate.mapping.json", false},
		{"node candidate.js", false},
		{"bash candidate.sh", false},
		{"sh -c 'python3 candidate.py'", false},
		{"pip install contextcov", false},
		{"git clone https://github.com/reSHARMA/InstructGuard", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			require.Equal(t, tc.allowed, promptToolAvailable(
				data, promptToolRequirement{command: tc.command}, engine.GetCapabilities()))
		})
	}
}

func TestInstructionAuditorPublicationBoundary(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/instruction-auditor.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(source), "---", 3)
	require.Len(t, parts, 3)
	var config struct {
		SafeOutputs map[string]any `yaml:"safe-outputs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &config))
	require.NotContains(t, config.SafeOutputs, "create-pull-request")
	require.NotContains(t, config.SafeOutputs, "create-check-run")
	require.NotContains(t, config.SafeOutputs, "dispatch-workflow")
	require.Equal(t, false, config.SafeOutputs["report-failed-jobs"])
	require.Equal(t, false, config.SafeOutputs["report-issues"])
	require.Equal(t, "${{ secrets.GITHUB_TOKEN }}", config.SafeOutputs["github-token"])
	update, ok := config.SafeOutputs["update-issue"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "[instruction-audit] ", update["required-title-prefix"])
	require.Equal(t, "replace-island", update["operation"])
	require.Contains(t, update, "body")
	require.Equal(t, 1, update["max"])
	upload, ok := config.SafeOutputs["upload-artifact"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, []any{"instruction-audit/**"}, upload["allowed-paths"])
	require.Equal(t, 1, upload["max-uploads"])
	require.Equal(t, 1048576, upload["max-size-bytes"])
}

func TestInstructionAuditorCompiledBoundary(t *testing.T) {
	lock, err := os.ReadFile("../../.github/workflows/instruction-auditor.lock.yml")
	require.NoError(t, err)
	var workflow struct {
		Concurrency struct {
			Group            string `yaml:"group"`
			CancelInProgress bool   `yaml:"cancel-in-progress"`
			Queue            string `yaml:"queue"`
		} `yaml:"concurrency"`
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lock, &workflow))
	require.False(t, workflow.Concurrency.CancelInProgress)
	require.Equal(t, "max", workflow.Concurrency.Queue)
	require.Contains(t, workflow.Concurrency.Group, "github.event.pull_request.number || inputs.pr_number")
	agent, ok := workflow.Jobs["agent"]
	require.True(t, ok)
	for _, scope := range []string{"contents", "issues", "pull-requests"} {
		require.NotEqual(t, "write", agent.Permissions[scope])
	}
	require.Contains(t, string(lock), `author_file\":\".github/workflows/instruction-auditor.md`)
	require.NotContains(t, string(lock), "{{#runtime-import .github/aw/instruction-auditor.md}}")
	var policy struct {
		Bash []string `json:"bash"`
	}
	foundPolicy := false
	for _, step := range agent.Steps {
		if value, ok := step.Env["GH_AW_PI_TOOL_POLICY"]; ok {
			require.NoError(t, json.Unmarshal([]byte(value), &policy))
			foundPolicy = true
		}
	}
	require.True(t, foundPolicy)
	require.Contains(t, policy.Bash, "sha256sum:*")
	for _, grant := range policy.Bash {
		require.NotEqual(t, "*", grant)
		require.NotEqual(t, ":*", grant)
		command := strings.Fields(strings.TrimSuffix(grant, ":*"))
		require.NotEmpty(t, command)
		require.NotContains(t, []string{"python", "python3", "node", "bash", "sh", "pip", "pip3", "git"}, command[0])
	}
}
