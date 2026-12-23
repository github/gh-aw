package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func compileSplitFixture(t *testing.T, version, events, permissions, prompt string) []byte {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "doctor.md")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("Central shared instruction."), 0600))
	require.NoError(t, os.WriteFile(path, []byte("---\non:\n"+events+"\nengine: copilot\npermissions:\n  contents: read\n"+permissions+"imports:\n  - shared.md\n---\n# Doctor\n"+prompt+"\n"), 0600))
	compiler := NewFileCompiler(CompilerOptions{Split: true, Lint: true, WorkflowIdentifier: ".github/workflows/doctor.md", Version: version, ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
	compiler.gitRoot = root
	require.NoError(t, compiler.CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "doctor.lock.yml"))
	require.NoError(t, err)
	return lock
}

func fixtureCaller(t *testing.T, callee []byte, version string, events ...string) []byte {
	t.Helper()
	plan, err := NewSplitCallerPlan(callee, "central/ops", ".github/workflows/doctor.lock.yml", "channels/stable", version, events)
	require.NoError(t, err)
	caller, err := plan.Render("apps/consumer", ".github/workflows/doctor.md")
	require.NoError(t, err)
	return caller
}

func TestSplitDecisionSurvivesLockChange(t *testing.T) {
	t.Chdir(t.TempDir())
	lock := compileSplitFixture(t, "v1.0.0", "  workflow_dispatch:", "", "Run.")
	require.NoError(t, os.WriteFile("doctor.lock.yml", lock, 0o600))
	require.NoError(t, os.WriteFile("doctor.md", []byte("---\non: workflow_dispatch\nengine: copilot\n---\nRun.\n"), 0o600))
	c := NewFileCompiler(CompilerOptions{Version: "v1.0.0", ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
	data, err := c.ParseWorkflowFile("doctor.md")
	require.NoError(t, err)
	require.True(t, data.Prompt.InlinedImportsForced)
	require.NoError(t, os.Remove("doctor.lock.yml"))
	rendered, err := c.CompileToYAML(data, "doctor.md")
	require.NoError(t, err)
	require.NoFileExists(t, "doctor.lock.yml")
	header, err := ReadLockMetadataHeader(strings.NewReader(rendered))
	require.NoError(t, err)
	require.NotNil(t, header)
	require.NotNil(t, header.SplitMetadata)
	require.Equal(t, "callee", header.SplitRole)
	require.NoError(t, c.CompileWorkflowData(data, "doctor.md"))
	metadata, err := ReadLockMetadataFromHeader("doctor.lock.yml")
	require.NoError(t, err)
	require.NotNil(t, metadata)
	require.Equal(t, header.SplitMetadata, metadata.SplitMetadata)
}

func TestSplitFrontmatterOverridesLock(t *testing.T) {
	t.Chdir(t.TempDir())
	lock := compileSplitFixture(t, "v1.0.0", "  workflow_dispatch:", "", "Run.")
	for _, tc := range []struct {
		name, value string
		wantSplit   bool
	}{
		{name: "enabled", value: "true", wantSplit: true},
		{name: "disabled", value: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile("doctor.lock.yml", lock, 0o600))
			require.NoError(t, os.WriteFile("doctor.md", []byte("---\nsplit: "+tc.value+"\non: workflow_dispatch\nengine: copilot\n---\nRun.\n"), 0o600))
			c := NewFileCompiler(CompilerOptions{Version: "v1.0.0", ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
			data, err := c.ParseWorkflowFile("doctor.md")
			require.NoError(t, err)
			require.Equal(t, tc.wantSplit, data.Prompt.InlinedImportsForced)
			rendered, err := c.CompileToYAML(data, "doctor.md")
			require.NoError(t, err)
			header, err := ReadLockMetadataHeader(strings.NewReader(rendered))
			require.NoError(t, err)
			if tc.wantSplit {
				require.NotNil(t, header)
				require.NotNil(t, header.SplitMetadata)
			} else if header != nil {
				require.Nil(t, header.SplitMetadata)
			}
		})
	}
}

func TestSplitFleet(t *testing.T) {
	const events = "  push:\n    branches: [main]\n  workflow_dispatch:"
	callee := compileSplitFixture(t, "v1.0.0", events, "", "Private instructions.")
	require.Contains(t, string(callee), "Central shared instruction.")
	require.NotContains(t, string(callee), "GH_AW_SPLIT_CALLEE_VERSION:")
	base := fixtureCaller(t, callee, "v1.0.0")
	require.NotContains(t, string(base), "instruction")
	require.Contains(t, string(base), "central/ops/.github/workflows/doctor.lock.yml@channels/stable")
	require.Contains(t, string(base), "secrets.COPILOT_GITHUB_TOKEN")
	prompt := compileSplitFixture(t, "v1.0.0", events, "", "Changed prompt. Never print secrets.EXAMPLE.")
	upgrade := compileSplitFixture(t, "v2.0.0", events, "", "Changed prompt.")
	breaking := compileSplitFixture(t, "v2.0.0", events, "  packages: read\n", "Changed prompt.")
	fleet := make([][]byte, 100)
	deploy := func(candidate, first []byte, want int) {
		t.Helper()
		prs := 0
		for i, old := range fleet {
			next := candidate
			if i == 0 && first != nil {
				next = first
			}
			if CompareSplitCaller(old, next) != "compatible" {
				fleet[i] = next
				prs++
			}
		}
		require.Equal(t, want, prs)
	}
	deploy(base, nil, 100)
	deploy(fixtureCaller(t, prompt, "v1.0.0"), nil, 0)
	next := fixtureCaller(t, upgrade, "v2.0.0")
	deploy(next, nil, 0)
	deploy(fixtureCaller(t, []byte(strings.ReplaceAll(string(upgrade), "Changed prompt.", "Different implementation.")), "v2.0.0"), nil, 0)
	deploy(append([]byte("# docs\n"), next...), nil, 0)
	require.Equal(t, base, fleet[0])
	deploy(next, fixtureCaller(t, upgrade, "v2.0.0", "push"), 1)
	next = fixtureCaller(t, breaking, "v2.0.0")
	deploy(next, nil, 100)
	deploy([]byte(strings.ReplaceAll(string(next), `"split_format_version":1`, `"split_format_version":2`)), nil, 100)
}

func TestSplitRejectsWorkflowCall(t *testing.T) {
	for _, triggers := range []string{"workflow_call", "{push: {branches: [main]}, workflow_call: null}", "\n  push: {branches: [main]}\n  workflow_call:\n    secrets:\n      BOT_TOKEN:\n        required: true"} {
		path := filepath.Join(t.TempDir(), "shared.md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: "+triggers+"\n---\n# Shared\nReview."), 0600))
		opts := CompilerOptions{Split: true, Version: "v1.0.0", ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"}
		require.ErrorContains(t, NewFileCompiler(opts).CompileWorkflow(path), "split: true generates its own on.workflow_call")
		require.NoFileExists(t, filepath.Join(filepath.Dir(path), "shared.lock.yml"))
		opts.Split = false
		require.NoError(t, NewFileCompiler(opts).CompileWorkflow(path))
	}
}

func TestSplitRejectsUnsupportedFeatures(t *testing.T) {
	for _, tc := range []struct {
		feature, frontmatter, repoConfig string
	}{
		{"model-routing.adaptive", "model-routing:\n  adaptive: true", ""},
		{"model-routing.adaptive", "", `{"model_routing":{"adaptive":true}}`},
		{"safe-outputs.request-continuation.route: dispatch", "safe-outputs:\n  request-continuation:\n    route: dispatch\n    workflow: follow-up", ""},
		{"tools.work-queue", "tools:\n  work-queue:\n    worker: true", ""},
		{"GitHub Enterprise Server compatibility mode", "", `{"ghes":true}`},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".github", "workflows")
			require.NoError(t, os.MkdirAll(dir, 0755))
			if tc.repoConfig != "" {
				require.NoError(t, os.WriteFile(filepath.Join(root, RepoConfigFileName), []byte(tc.repoConfig), 0600))
			}
			target := "---\non:\n  workflow_dispatch:\n    inputs:\n      gh_aw_continuation:\n        type: string\n---\nFollow up.\n"
			require.NoError(t, os.WriteFile(filepath.Join(dir, "follow-up.md"), []byte(target), 0600))
			path := filepath.Join(dir, "triage.md")
			source := "---\non: workflow_dispatch\nengine: copilot\npermissions:\n  contents: read\n" + tc.frontmatter + "\n---\nTriage.\n"
			require.NoError(t, os.WriteFile(path, []byte(source), 0600))
			compiler := NewFileCompiler(CompilerOptions{Split: true, Version: "v1.0.0", ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
			compiler.gitRoot = root
			err := compiler.CompileWorkflow(path)
			require.ErrorContains(t, err, "split compilation")
			require.ErrorContains(t, err, tc.feature)
			require.NoFileExists(t, filepath.Join(dir, "triage.lock.yml"))
		})
	}
}

func TestSplitSkillsStayCentral(t *testing.T) {
	const pinned = "example/skills/review@0123456789012345678901234567890123456789"
	var callee []byte
	stderr := testutil.CaptureStderr(t, func() {
		callee = compileSplitFixture(t, "v1.0.0", "  workflow_dispatch:", "skills:\n  - "+pinned+"\n  - skills/local\n", "Review.")
	})
	require.Contains(t, stderr, "local skills in the caller's checkout")
	caller := fixtureCaller(t, callee, "v1")
	for _, ref := range []string{pinned, "skills/local"} {
		require.Contains(t, string(callee), ref)
		require.NotContains(t, string(caller), ref)
	}
}

func TestSplitStepsWarnAndStayCentral(t *testing.T) {
	var callee []byte
	stderr := testutil.CaptureStderr(t, func() {
		callee = compileSplitFixture(t, "v1.0.0", `  push:
    branches: [main]`, `pre-steps:
  - run: echo split-before
steps:
  - run: echo split-setup
pre-agent-steps:
  - run: echo split-prepare
post-steps:
  - run: echo split-post
jobs:
  custom:
    runs-on: ubuntu-latest
    permissions:
      contents: read
    steps:
      - run: echo split-custom
  agent:
    pre-steps:
      - run: echo split-hook
`, "Review.")
	})
	require.Contains(t, stderr, "Split workflow steps (jobs.agent.pre-steps, jobs.custom.steps, post-steps, pre-agent-steps, pre-steps, steps)")
	caller := fixtureCaller(t, callee, "v1")
	for _, marker := range []string{"before", "setup", "prepare", "post", "hook", "custom"} {
		require.Contains(t, string(callee), "echo split-"+marker)
		require.NotContains(t, string(caller), "echo split-"+marker)
	}
}

func TestSplitSlashCommand(t *testing.T) {
	callee := compileSplitFixture(t, "v1.0.0", "  slash_command:\n    name: inspect", "", "Review.")
	caller := fixtureCaller(t, callee, "v1", "issue_comment")
	require.Contains(t, string(caller), "issue_comment:")
	require.NotContains(t, string(caller), "check_membership")
	require.Contains(t, string(callee), "check_membership")
	require.Contains(t, string(callee), "check_command_position")
}

func TestSplitCentralizedSlashCommand(t *testing.T) {
	callee := compileSplitFixture(t, "v1.0.0", `  pull_request:
    types: [ready_for_review]
  slash_command:
    strategy: centralized
    name: review
    events: [pull_request_comment, pull_request_review_comment]`, "", "Review.")
	var doc struct {
		On map[string]any `yaml:"on"`
	}
	require.NoError(t, yaml.Unmarshal(callee, &doc))
	require.Len(t, doc.On, 1)
	require.Contains(t, doc.On, "workflow_call")
	require.Contains(t, string(callee), "check_membership")
	require.Contains(t, string(callee), "check_command_position")

	caller := fixtureCaller(t, callee, "v1")
	doc.On = nil
	require.NoError(t, yaml.Unmarshal(caller, &doc))
	require.Len(t, doc.On, 3)
	require.Contains(t, doc.On, "pull_request")
	require.Contains(t, doc.On, "issue_comment")
	require.Contains(t, doc.On, "pull_request_review_comment")
	require.NotContains(t, doc.On, "workflow_dispatch")
}

func TestSplitTypedContract(t *testing.T) {
	sign := func(declaration string) string {
		t.Helper()
		var events map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(declaration), &events))
		call, err := splitInterface(events, nil)
		require.NoError(t, err)
		hash, err := newSplitContract(call, events, map[string]string{}).signature()
		require.NoError(t, err)
		return hash
	}
	base := "workflow_dispatch:\n  inputs:\n    flag: {type: boolean, default: false, required: true}\n    body: {type: string}"
	hash := sign(base)
	require.Equal(t, hash, sign("workflow_dispatch:\n  inputs:\n    body: {type: string}\n    flag: {required: true, default: false, type: boolean}"))
	for _, change := range []string{"flag", "false", "true", "string"} {
		replacement := map[string]string{"flag": "option", "false": "true", "true": "false", "string": "number"}[change]
		require.NotEqual(t, hash, sign(strings.Replace(base, change, replacement, 1)))
	}
	_, err := splitInterface(map[string]any{"workflow_dispatch": map[string]any{"inputs": map[string]any{"split_signature": map[string]any{"type": "string"}}}}, nil)
	require.ErrorContains(t, err, "reserved")
}

func TestSplitGate(t *testing.T) {
	callee := compileSplitFixture(t, "v1.0.0", "  workflow_dispatch:\n    inputs:\n      enabled:\n        type: boolean\n        default: false", "", "Check.")
	require.Contains(t, string(fixtureCaller(t, callee, "v1.0.0")), "inputs['enabled']")
	var doc struct {
		Jobs map[string]struct {
			If    string `yaml:"if"`
			Needs any    `yaml:"needs"`
			Steps []struct {
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(callee, &doc))
	for name, job := range doc.Jobs {
		if name == "split_contract" {
			continue
		}
		require.Contains(t, job.Needs, "split_contract", name)
		require.Contains(t, job.If, "needs.split_contract.result == 'success'", name)
	}
	step := doc.Jobs["split_contract"].Steps[0]
	signature := step.Env["EXPECTED_SIGNATURE"]
	for _, tc := range []struct {
		signature, format string
		pass              bool
	}{{signature, "1", true}, {"", "", false}, {strings.ToUpper(signature), "1", false}, {signature, "01", false}, {signature, "2", false}, {"bad\n::warning::bad", "1", false}} {
		cmd := exec.Command("bash", "-c", step.Run)
		cmd.Env = []string{"GITHUB_OUTPUT=" + filepath.Join(t.TempDir(), "output"), "CALLER=target/repo", "CALLEE=shared/repo", "CALLEE_SHA=abc", "EXPECTED_SIGNATURE=" + signature, "EXPECTED_FORMAT=1", "RECEIVED_SIGNATURE=" + tc.signature, "RECEIVED_FORMAT=" + tc.format, "GITHUB_EVENT_NAME=workflow_dispatch", "ALLOWED_EVENTS=workflow_dispatch"}
		out, err := cmd.CombinedOutput()
		if tc.pass {
			require.NoError(t, err, string(out))
		} else {
			require.Error(t, err)
			require.Contains(t, string(out), "SPLIT_CONTRACT_INCOMPATIBLE")
		}
	}
}

// Split compilation forces inlined imports; the lock hash must still match the
// hash computed from the Markdown as written, or the callee looks stale.
func TestSplitFrontmatterHashMatchesSource(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "doctor.md")
	require.NoError(t, os.WriteFile(path, []byte("---\non:\n  schedule: daily\nengine: copilot\npermissions:\n  contents: read\n---\n# Doctor\n"), 0600))
	compiler := NewFileCompiler(CompilerOptions{Split: true, WorkflowIdentifier: ".github/workflows/doctor.md", Version: "v1.0.0", ActionMode: ActionModeRelease, ActionTag: "0123456789012345678901234567890123456789"})
	compiler.gitRoot = root
	require.NoError(t, compiler.CompileWorkflow(path))
	lock, err := os.ReadFile(filepath.Join(dir, "doctor.lock.yml"))
	require.NoError(t, err)

	want, err := parser.ComputeFrontmatterHashFromFile(path, parser.NewImportCache(root))
	require.NoError(t, err)
	require.Contains(t, string(lock), `"frontmatter_hash":"`+want+`"`)
}
