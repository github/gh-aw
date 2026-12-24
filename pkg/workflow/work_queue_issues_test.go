package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestWorkQueueIssuesProjectorAppTokensStayInConclusion(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{GitHubApp: &GitHubAppConfig{
		AppID: "${{ secrets.PROJECTOR_APP_ID }}", PrivateKey: "${{ secrets.PROJECTOR_APP_KEY }}",
	}}}
	steps := compiler.workQueueProjectorTokenSteps(new(appTokenOrigins), data, "conclusion")
	var document map[string]any
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+workflowyaml.SharedSteps(steps...)), &document))
	minted := document["steps"].([]any)[0].(map[string]any)
	require.Equal(t, "write", minted["with"].(map[string]any)["permission-issues"])
	require.Equal(t, "always()", minted["if"])
	require.Equal(t, true, minted["continue-on-error"])
	require.Equal(t, "${{ github.repository_owner }}", minted["with"].(map[string]any)["owner"])
	require.Equal(t, "${{ github.event.repository.name }}", minted["with"].(map[string]any)["repositories"])
	result := workflowyaml.SharedSteps(steps...)
	require.Contains(t, result, "id: work-queue-projector-token")
	require.Contains(t, result, "permission-contents: write")
	require.Contains(t, result, "permission-issues: write")
	require.Contains(t, result, "permission-actions: read")
	require.Equal(t, "${{ steps.work-queue-projector-token.outputs.token }}", compiler.workQueueProjectorToken(data, "conclusion"))
	require.NotContains(t, result, "steps.safe-outputs-app-token.outputs.token")
	require.Contains(t, result, "if: always()")

	data.SafeOutputs.GitHubApp.IgnoreIfMissing = true
	for _, job := range []string{"safe_outputs", "conclusion"} {
		var guarded struct {
			Steps []struct {
				If       string `yaml:"if"`
				Optional bool   `yaml:"continue-on-error"`
			} `yaml:"steps"`
		}
		lines := compiler.workQueueProjectorTokenSteps(new(appTokenOrigins), data, job)
		require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+workflowyaml.SharedSteps(lines...)), &guarded))
		require.Len(t, guarded.Steps, 2)
		require.True(t, guarded.Steps[0].Optional)
		require.Contains(t, guarded.Steps[0].If, "env.GH_AW_IGNORE_IF_MISSING_PRIVATE_KEY")
		require.Equal(t, job == "conclusion", strings.Contains(guarded.Steps[0].If, "always()"))
		require.Equal(t, "always() && steps.work-queue-projector-token.outcome == 'failure'", guarded.Steps[1].If)
	}
}

func TestWorkQueueIssuesBrokerProjectorUsesJobLocalCredential(t *testing.T) {
	compiler := newJobBuilderCompiler()
	wq, err := decodeWorkQueue(nil, map[string]any{"work-queue": map[string]any{"worker": true, "issues": true}})
	require.NoError(t, err)
	data := &WorkflowData{
		Tools:       &ToolsConfig{WorkQueue: wq},
		SafeOutputs: &SafeOutputsConfig{TokenBroker: true},
	}
	require.NoError(t, validateWorkQueueConfiguration(data))
	ctx := &activationJobBuildContext{data: data, outputs: map[string]string{}}
	slots := compiler.addWorkQueueSnapshotStep(ctx, nil)
	job := &Job{steps: jobsteps.LegacyText(ctx.steps, &jobsteps.Legacy{Slots: slots})}
	var activation []struct {
		ID   string            `yaml:"id"`
		If   string            `yaml:"if"`
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	}
	assembled := testPrepared(preparedJobSteps{steps: ctx.steps, stepSlots: ctx.stepSlots})
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(assembled, "")), &activation))
	require.Len(t, activation, 3)
	require.Equal(t, "work-queue-activation-broker-token", activation[0].ID)
	require.Contains(t, activation[0].With["script"], "getBrokerToken('github-app'")
	require.Equal(t, "work_queue_snapshot", activation[1].ID)
	require.Equal(t, "${{ steps.work-queue-activation-broker-token.outputs.token }}", activation[1].Env["GH_AW_WORK_QUEUE_TOKEN"])
	require.Equal(t, "always()", activation[2].If)
	require.Contains(t, activation[2].With["script"], "invalidateBrokerTokens")

	projector, termination := compiler.buildWorkQueueTerminationStep(new(appTokenOrigins), data)
	conclusion := strings.Join(projector, "") + renderedSharedStep(termination)
	require.Contains(t, conclusion, "GH_AW_WORK_QUEUE_TOKEN: ${{ steps.safe-outputs-app-token.outputs.token }}")
	require.NotContains(t, conclusion, "secrets.GITHUB_TOKEN")
	require.NotContains(t, conclusion, "work-queue-projector-token")
}

func TestWorkQueueIssuesConfiguration(t *testing.T) {
	for _, test := range []struct {
		name  string
		value any
		valid bool
		label string
	}{
		{"true", true, true, "work"},
		{"false", false, true, ""},
		{"object", map[string]any{"label": "cookie"}, true, "cookie"},
		{"custom-title", map[string]any{"title_prefix": "[cookie queue]"}, true, "work"},
		{"orphaned-age", map[string]any{"orphaned_after_days": float64(7)}, true, "work"},
		{"maximum-label-prefix", map[string]any{"label": strings.Repeat("x", 33)}, true, strings.Repeat("x", 33)},
		{"empty-object", map[string]any{}, true, "work"},
		{"blank-label", map[string]any{"label": " "}, false, ""},
		{"label-prefix-too-long", map[string]any{"label": strings.Repeat("x", 34)}, false, ""},
		{"status-field", map[string]any{"status-field": "CustomStatus"}, false, ""},
		{"unknown", map[string]any{"storage": "issues"}, false, ""},
		{"invalid-orphaned-age", map[string]any{"orphaned_after_days": float64(3651)}, false, ""},
		{"null", nil, false, ""},
		{"expression", map[string]any{"label": "${{ inputs.label }}"}, false, ""},
		{"blank-title", map[string]any{"title_prefix": " "}, false, ""},
		{"title-too-long", map[string]any{"title_prefix": strings.Repeat("x", 81)}, false, ""},
		{"title-expression", map[string]any{"title_prefix": "${{ inputs.title }}"}, false, ""},
		{"title-control", map[string]any{"title_prefix": "queue\n"}, false, ""},
		{"title-c1-control", map[string]any{"title_prefix": "queue\u0085"}, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			wq, err := decodeWorkQueue(nil, map[string]any{"work-queue": map[string]any{"worker": true, "issues": test.value}})
			if !test.valid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			config := workQueueIssuesConfig(&WorkflowData{Tools: &ToolsConfig{WorkQueue: wq}})
			if test.label == "" {
				require.Nil(t, config)
				return
			}
			require.Equal(t, test.label, config.Label)
			if test.name == "orphaned-age" {
				require.Equal(t, 7, config.OrphanedAfterDays)
			} else {
				require.Equal(t, 30, config.OrphanedAfterDays)
			}
			if test.name == "custom-title" {
				require.Equal(t, "[cookie queue]", config.TitlePrefix)
			} else {
				require.Equal(t, "[WQ]", config.TitlePrefix)
			}
		})
	}
}

func TestWorkQueueIssuesImportedOrphanedAge(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "worker.md")
	require.NoError(t, os.WriteFile(main, []byte("---\non: workflow_dispatch\nengine: claude\ntracker-id: queue-worker\nimports: [queue.md]\nsafe-outputs:\n  noop:\n---\nProcess claims.\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "queue.md"), []byte("---\ntools:\n  work-queue:\n    worker: true\n    issues:\n      orphaned_after_days: 7\n---\n"), 0o600))

	data, err := NewCompiler().ParseWorkflowFile(main)
	require.NoError(t, err)
	require.NoError(t, data.EffectiveTools().WorkQueue.DecodeError())
	config := workQueueIssuesConfig(data)
	require.NotNil(t, config)
	require.Equal(t, 7, config.OrphanedAfterDays)
}

func TestWorkQueueIssuesCompilationUsesExistingJobs(t *testing.T) {
	dir := t.TempDir()
	workflowsDir := filepath.Join(dir, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflowsDir, 0o755))
	file := filepath.Join(workflowsDir, "worker.md")
	compile := func(t *testing.T, issues string, trial bool, dispatcher bool, extra string) map[string]any {
		t.Helper()
		// Disable implicit issue-writing outputs so only the queue can grant Issues write.
		queue := "  work-queue:\n    worker: true\n"
		if dispatcher {
			queue = "  work-queue: true\n"
			extra += "  dispatch-workflow:\n    workflows: [queue-target]\n"
			require.NoError(t, os.WriteFile(filepath.Join(workflowsDir, "queue-target.md"), []byte("---\non: workflow_dispatch\ntools:\n  work-queue:\n    worker: true\n---\nWork.\n"), 0o600))
		}
		source := "---\non: workflow_dispatch\nengine: claude\ntracker-id: queue-worker\ntools:\n" + queue + "safe-outputs:\n  noop:\n  create-issue: false\n  report-incomplete: false\n" + extra + "---\nProcess Claims.\n"
		require.NoError(t, os.WriteFile(file, []byte(source), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755))
		config := "{}"
		if issues != "" {
			config = `{"work_queue":{"issues":` + issues + `}}`
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, RepoConfigFileName), []byte(config), 0o600))
		compiler := NewCompiler(WithVersion("integration"))
		compiler.gitRoot = dir
		compiler.approve = true
		compiler.trialMode = trial
		require.NoError(t, compiler.CompileWorkflow(file))
		data, err := os.ReadFile(filepath.Join(workflowsDir, "worker.lock.yml"))
		require.NoError(t, err)
		var compiled map[string]any
		require.NoError(t, yaml.Unmarshal(data, &compiled))
		return compiled
	}
	baseline := compile(t, "", false, false, "")
	enabled := compile(t, `{"label":"cookie","title_prefix":"[cookie queue]"}`, false, false, "")
	baseJobs := baseline["jobs"].(map[string]any)
	jobs := enabled["jobs"].(map[string]any)
	require.Len(t, jobs, len(baseJobs))
	for name := range baseJobs {
		require.Contains(t, jobs, name)
	}
	require.Equal(t, baseline["on"], enabled["on"])
	for _, test := range []struct {
		name       string
		jobs       map[string]any
		wantIssues bool
	}{
		{"tracking-off", baseJobs, false},
		{"tracking-on", jobs, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			safeOutputs := test.jobs["safe_outputs"].(map[string]any)
			permissions := safeOutputs["permissions"].(map[string]any)
			if test.wantIssues {
				require.Equal(t, "write", permissions["issues"])
			} else {
				require.NotContains(t, permissions, "issues")
			}
			for _, value := range safeOutputs["steps"].([]any) {
				step := value.(map[string]any)
				if step["id"] == "work_queue_finish" {
					require.Equal(t, "${{ github.token }}", step["env"].(map[string]any)["GH_AW_WORK_QUEUE_TOKEN"])
					return
				}
			}
			t.Fatal("missing work queue finish step in safe_outputs")
		})
	}
	activation := jobs["activation"].(map[string]any)
	conclusion := jobs["conclusion"].(map[string]any)
	require.Equal(t, "always()", conclusion["if"])
	activationPerms := activation["permissions"].(map[string]any)
	require.Equal(t, "write", activationPerms["contents"])
	require.NotContains(t, activationPerms, "issues")
	conclusionPerms := conclusion["permissions"].(map[string]any)
	require.Equal(t, "write", conclusionPerms["contents"])
	require.Equal(t, "write", conclusionPerms["issues"])
	require.Equal(t, "read", conclusionPerms["actions"])
	agent := jobs["agent"].(map[string]any)
	perms := agent["permissions"].(map[string]any)
	require.NotEqual(t, "write", perms["issues"])
	require.NotEqual(t, "write", perms["contents"])
	conclusionYAML, err := yaml.Marshal(conclusion["steps"])
	require.NoError(t, err)
	require.NotContains(t, string(conclusionYAML), "work_queue_issues.cjs")
	require.NotContains(t, string(conclusionYAML), "GH_AW_WORK_QUEUE_CHECKED_TRANSPORT")
	var termination map[string]any
	for _, value := range conclusion["steps"].([]any) {
		if step := value.(map[string]any); step["id"] == "worker_termination" {
			termination = step
		}
	}
	require.NotNil(t, termination)
	require.Equal(t, "always()", termination["if"])
	require.Equal(t, "queue-worker", termination["env"].(map[string]any)["GH_AW_TRACKER_ID"])
	require.Equal(t, "${{ job.check_run_id }}", termination["env"].(map[string]any)["GH_AW_JOB_CHECK_RUN_ID"])
	require.Equal(t, "worker", termination["env"].(map[string]any)["GH_AW_WORKFLOW_ID"])
	var policy struct {
		Issues map[string]any `json:"issues"`
	}
	require.NoError(t, json.Unmarshal([]byte(termination["env"].(map[string]any)["GH_AW_WORK_QUEUE_POLICY"].(string)), &policy))
	require.Equal(t, map[string]any{"label": "cookie", "title_prefix": "[cookie queue]", "orphaned_after_days": float64(30)}, policy.Issues)
	trial := compile(t, "true", true, false, "")
	for _, name := range []string{"activation", "conclusion"} {
		for _, value := range trial["jobs"].(map[string]any)[name].(map[string]any)["steps"].([]any) {
			step := value.(map[string]any)
			if step["id"] == "work_queue_snapshot" || step["id"] == "worker_termination" {
				require.Equal(t, "true", step["env"].(map[string]any)["GH_AW_SAFE_OUTPUTS_STAGED"])
			}
		}
	}
	testCases := []struct {
		name        string
		trial       bool
		dispatcher  bool
		extra       string
		wantIssues  bool
		projector   string
		wantAppStep bool
	}{
		{name: "dispatcher", dispatcher: true, projector: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
		{name: "trial", trial: true},
		{name: "staged", extra: "  staged: true\n"},
		{name: "dynamic-staged", extra: "  staged: ${{ inputs.preview }}\n", wantIssues: true, projector: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
		{name: "custom-token", extra: "  github-token: ${{ secrets.QUEUE_PAT }}\n", wantIssues: true, projector: "${{ secrets.QUEUE_PAT }}"},
		{name: "app", extra: "  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n", projector: workQueueProjectorAppToken, wantAppStep: true},
		{name: "staged-app", extra: "  staged: true\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n"},
		{name: "app-other-output", extra: "  add-comment:\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n", wantIssues: true, projector: workQueueProjectorAppToken, wantAppStep: true},
		{name: "optional-app", extra: "  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    ignore-if-missing: true\n", wantIssues: true, projector: "${{ steps.work-queue-projector-token.outcome == 'skipped' && (secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN) || steps.work-queue-projector-token.outputs.token }}", wantAppStep: true},
		{name: "cross-repository-app", extra: "  add-comment:\n  github-app:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_KEY }}\n    owner: elsewhere\n    repositories: [other]\n", wantIssues: true, projector: workQueueProjectorAppToken, wantAppStep: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compile(t, "true", tc.trial, tc.dispatcher, tc.extra)
			safe := compiled["jobs"].(map[string]any)["safe_outputs"].(map[string]any)
			permissions := safe["permissions"].(map[string]any)
			if tc.wantIssues {
				require.Equal(t, "write", permissions["issues"])
			} else {
				require.NotContains(t, permissions, "issues")
			}
			controls, finish, app := -1, -1, -1
			sharedApp := false
			for i, value := range safe["steps"].([]any) {
				step := value.(map[string]any)
				switch step["id"] {
				case "work-queue-projector-token":
					app = i
					require.Equal(t, "write", step["with"].(map[string]any)["permission-issues"])
					require.Equal(t, true, step["continue-on-error"])
					require.Equal(t, "${{ github.repository_owner }}", step["with"].(map[string]any)["owner"])
					require.Equal(t, "${{ github.event.repository.name }}", step["with"].(map[string]any)["repositories"])
				case "safe-outputs-app-token":
					if tc.name == "cross-repository-app" {
						sharedApp = true
						require.Equal(t, "elsewhere", step["with"].(map[string]any)["owner"])
						require.Equal(t, "other", step["with"].(map[string]any)["repositories"])
						require.NotContains(t, step, "continue-on-error")
					}
				case "work_queue_controls", "work_queue_finish":
					if step["id"] == "work_queue_controls" {
						controls = i
					} else {
						finish = i
						require.Equal(t, "${{ github.token }}", step["env"].(map[string]any)["GH_AW_WORK_QUEUE_TOKEN"])
					}
					env := step["env"].(map[string]any)
					if tc.projector == "" {
						require.NotContains(t, env, "GH_AW_WORK_QUEUE_PROJECTOR_TOKEN")
					} else {
						require.Equal(t, tc.projector, env["GH_AW_WORK_QUEUE_PROJECTOR_TOKEN"])
					}
					if tc.wantAppStep {
						require.Equal(t, "true", env["GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED"])
					}
				}
			}
			if tc.name == "cross-repository-app" {
				require.True(t, sharedApp)
			}
			require.GreaterOrEqual(t, controls, 0)
			if tc.dispatcher {
				require.Equal(t, -1, finish)
			} else {
				require.Greater(t, finish, controls)
			}
			if tc.wantAppStep {
				require.GreaterOrEqual(t, app, 0)
				require.Less(t, app, controls)
			} else {
				require.Equal(t, -1, app)
			}
		})
	}
}
