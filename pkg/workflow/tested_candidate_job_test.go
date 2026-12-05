package workflow

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

const testedCandidateExample = `---
on: workflow_dispatch
strict: false
permissions:
  contents: read
safe-outputs:
  threat-detection: false
  create-pull-request:
    tested-candidate:
      image: ghcr.io/example/test@sha256:1111111111111111111111111111111111111111111111111111111111111111
      command: ["./test", "a'b c"]
---
Prepare a draft.
`

func TestTestedCandidateCompiledWorkflow(t *testing.T) {
	c := NewCompiler(WithVersion("dev"))
	c.SetActionMode(ActionModeAction)
	const sha = "1234567890123456789012345678901234567890"
	c.SetActionTag(sha)
	path := filepath.Join(t.TempDir(), "tested.md")
	data, err := c.ParseWorkflowString(testedCandidateExample, path)
	require.NoError(t, err)
	compiled, err := c.CompileToYAML(data, path)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(compiled, "secrets.GH_AW_TESTED_RULES_READER"), "the rules reader is exclusive to the pre-download guard")
	require.Equal(t, 1, strings.Count(compiled, "GH_AW_PROTECTED_TESTED_HEAD:"), "only the write step consumes the guarded name")
	var doc struct {
		Jobs map[string]struct {
			RunsOn      string            `yaml:"runs-on"`
			Permissions map[string]string `yaml:"permissions"`
			Env         map[string]string `yaml:"env"`
			Needs       any               `yaml:"needs"`
			If          string            `yaml:"if"`
			Outputs     map[string]string `yaml:"outputs"`
			Steps       []struct {
				ID   string            `yaml:"id"`
				Uses string            `yaml:"uses"`
				Run  string            `yaml:"run"`
				With map[string]any    `yaml:"with"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(compiled), &doc))
	job := doc.Jobs[testedCandidateJobName]
	require.Equal(t, "ubuntu-latest", job.RunsOn)
	require.Equal(t, map[string]string{"contents": "read"}, job.Permissions)
	require.Contains(t, job.Needs, "agent")
	require.Contains(t, job.If, "refs/heads/")
	require.Equal(t, "${{ steps.test.outputs.evidence }}", job.Outputs["evidence"])
	require.Len(t, job.Steps, 4, "no inherited setup or agent-controlled code")
	require.Equal(t, "${{ github.sha }}", job.Steps[0].With["ref"])
	require.Equal(t, false, job.Steps[0].With["persist-credentials"])
	require.EqualValues(t, 0, job.Steps[0].With["fetch-depth"])
	require.Regexp(t, `^actions/checkout@[a-f0-9]{40}$`, job.Steps[0].Uses)
	require.Equal(t, GitHubActionsOrgRepo+"/setup@"+sha, job.Steps[1].Uses)
	require.Regexp(t, `^actions/download-artifact@[a-f0-9]{40}$`, job.Steps[2].Uses)
	require.Equal(t, "agent", job.Steps[2].With["name"])
	transport := job.Steps[2].With["path"].(string)
	require.NotEqual(t, job.Steps[1].With["destination"], transport)
	test := job.Steps[3]
	require.Contains(t, test.Run, "tested_candidate_supervisor.cjs")
	require.NotContains(t, test.Run, "./test")
	require.Equal(t, transport, test.Env["GH_AW_TEST_ARTIFACT_DIR"])
	require.Equal(t, transport+"/agent_output.json", test.Env["GH_AW_AGENT_OUTPUT"])
	var policy TestedCandidateConfig
	require.NoError(t, json.Unmarshal([]byte(test.Env["GH_AW_TEST_POLICY"]), &policy))
	require.Equal(t, []string{"./test", "a'b c"}, policy.Command)
	require.NotContains(t, test.Env, "GITHUB_TOKEN")

	pub := doc.Jobs["safe_outputs"]
	require.NotEqual(t, "write", pub.Permissions["issues"])
	require.NotEqual(t, "write", doc.Jobs["conclusion"].Permissions["issues"])
	require.Contains(t, pub.Needs, testedCandidateJobName)
	require.Contains(t, pub.If, "needs.tested_candidate.result == 'success'")
	require.GreaterOrEqual(t, len(pub.Steps), 4)
	require.Equal(t, GitHubActionsOrgRepo+"/setup@"+sha, pub.Steps[0].Uses)
	guard := pub.Steps[1]
	require.Equal(t, "tested_head_protection", guard.ID)
	require.Regexp(t, `^actions/github-script@[a-f0-9]{40}$`, guard.Uses)
	require.Equal(t, "${{ secrets.GH_AW_TESTED_RULES_READER || github.token }}", guard.With["github-token"])
	require.Equal(t, "${{ needs.tested_candidate.outputs.evidence }}", guard.Env["GH_AW_TESTED_CANDIDATE_EVIDENCE"])
	guardScript := guard.With["script"].(string)
	require.Contains(t, guardScript, "`gh-aw-tested-${process.env.GITHUB_RUN_ID}`")
	require.NotContains(t, guardScript, "evidence.branch")
	require.Contains(t, guardScript, "path.join(actionsDir, 'push_signed_commits.cjs')).assertTestedHeadProtection(github, { owner: context.repo.owner, repo: context.repo.repo }, head)")
	require.Less(t, strings.Index(guardScript, "await require"), strings.Index(guardScript, "core.setOutput('head', head)"))
	require.Regexp(t, `^actions/download-artifact@`, pub.Steps[2].Uses)
	require.Regexp(t, `^actions/checkout@`, pub.Steps[3].Uses)
	var downloads, managers int
	for _, step := range pub.Steps {
		if strings.HasPrefix(step.Uses, "actions/download-artifact@") {
			downloads++
			require.Equal(t, map[string]any{"name": "agent", "path": transport}, step.With)
		}
		if step.ID == "process_safe_outputs" {
			managers++
			require.Equal(t, "${{ steps.tested_head_protection.outputs.head }}", step.Env["GH_AW_PROTECTED_TESTED_HEAD"])
			require.Equal(t, "${{ needs.tested_candidate.outputs.evidence }}", step.Env["GH_AW_TESTED_CANDIDATE_EVIDENCE"])
			require.Equal(t, test.Env["GH_AW_AGENT_OUTPUT"], step.Env["GH_AW_AGENT_OUTPUT"])
			require.Equal(t, transport, step.Env["GH_AW_TEST_ARTIFACT_DIR"])
			require.Contains(t, step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"], `"tested_candidate":`)
			script := step.With["script"].(string)
			require.Contains(t, script, "TESTED_CANDIDATE_VERSION !== 1")
			require.Less(t, strings.Index(script, "TESTED_CANDIDATE_VERSION"), strings.Index(script, "process_safe_outputs.cjs"))
		}
	}
	require.Equal(t, 1, downloads)
	require.Equal(t, 1, managers)

	// Compile the opt-in branch selection too: the guard passes the evidence
	// through the same trusted branch validator used by the supervisor.
	preserved := strings.Replace(testedCandidateExample, "    tested-candidate:", "    preserve-branch-name: true\n    tested-candidate:", 1)
	data, err = c.ParseWorkflowString(preserved, path)
	require.NoError(t, err)
	compiled, err = c.CompileToYAML(data, path)
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal([]byte(compiled), &doc))
	guardScript = doc.Jobs["safe_outputs"].Steps[1].With["script"].(string)
	require.Contains(t, guardScript, "validateTestProposal({ branch: evidence.branch }, process.env).branch")
	require.NotContains(t, guardScript, "gh-aw-tested-${process.env.GITHUB_RUN_ID}")
}

func TestTestedCandidateRejectsUnsafeConfiguration(t *testing.T) {
	for name, replacement := range map[string][2]string{
		"write":            {"contents: read", "contents: write"},
		"env":              {"strict: false", "strict: false\nenv:\n  NODE_OPTIONS: override"},
		"jobs":             {"strict: false", "strict: false\njobs:\n  tested_candidate:\n    runs-on: self-hosted"},
		"checkout":         {"strict: false", "strict: false\ncheckout: false"},
		"runs-on":          {"strict: false", "strict: false\nruns-on: self-hosted"},
		"safe-runner":      {"threat-detection: false", "runs-on: self-hosted"},
		"work-queue":       {"strict: false", "strict: false\ntools:\n  work-queue: {}"},
		"alternate-output": {"threat-detection: false", "create-issue: {}"},
		"safe-jobs":        {"threat-detection: false", "jobs:\n    other:\n      runs-on: ubuntu-latest\n      steps:\n        - run: ls"},
		"tag":              {"on: workflow_dispatch", "on:\n  push:\n    tags: [v1]"},
		"pr-trigger":       {"on: workflow_dispatch", "on: pull_request"},
		"mixed-trigger":    {"on: workflow_dispatch", "on:\n  workflow_dispatch:\n  schedule:\n    - cron: '0 0 * * *'"},
		"target-repo":      {"    tested-candidate:", "    target-repo: elsewhere/repo\n    tested-candidate:"},
		"unsigned":         {"    tested-candidate:", "    signed-commits: false\n    tested-candidate:"},
		"am":               {"    tested-candidate:", "    patch-format: am\n    tested-candidate:"},
		"not-draft":        {"    tested-candidate:", "    draft: false\n    tested-candidate:"},
		"max":              {"    tested-candidate:", "    max: 2\n    tested-candidate:"},
		"fallback":         {"    tested-candidate:", "    fallback-as-issue: true\n    tested-candidate:"},
		"coerced-preserve": {"    tested-candidate:", "    preserve-branch-name: 'true'\n    tested-candidate:"},
		"authored-guard":   {"    tested-candidate:", "    protected-tested-head: approved\n    tested-candidate:"},
		"expr":             {"./test", "${{ github.sha }}"},
		"downgrade":        {"    tested-candidate:", "    tested-candidate: null\n    ignored:"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := strings.Replace(testedCandidateExample, replacement[0], replacement[1], 1)
			c := NewCompiler(WithVersion("dev"), WithSkipValidation(true))
			data, err := c.ParseWorkflowString(cfg, filepath.Join(t.TempDir(), "test.md"))
			if err == nil {
				err = c.validateTestedCandidate(data)
			}
			require.Error(t, err)
		})
	}
}

func TestTestedCandidateImmutableSetupOnly(t *testing.T) {
	c := NewCompiler(WithVersion("dev"))
	for _, mode := range []ActionMode{ActionModeDev, ActionModeScript, ActionModeAction, ActionModeRelease} {
		c.SetActionMode(mode)
		c.SetActionTag("v1")
		_, err := c.testedCandidateSetupRef(&WorkflowData{})
		require.ErrorContains(t, err, "immutable SHA-pinned")
	}
}
