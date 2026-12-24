//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	checkoutslice "github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOutputAssemblyUsesSuppliedGraph(t *testing.T) {
	c := newJobBuilderCompiler()
	data := &WorkflowData{
		Engine: &EngineConfig{ID: "copilot"},
		Jobs:   map[string]any{"prepare": map[string]any{}, "publish": map[string]any{}},
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection:    &ThreatDetectionConfig{},
			CreatePullRequests: &CreatePullRequestsConfig{},
			Messages:           &SafeOutputMessagesConfig{Footer: "${{ needs.pre_activation.outputs.footer }}"},
			ReportFailedJobs:   templatableBoolPtr("true"),
			Jobs: map[string]*SafeJobConfig{
				"notify": {Needs: []string{"publish"}, Steps: []any{map[string]any{"run": "echo done"}}},
			},
		},
	}
	in := outputJobInputs{jobs: NewJobManager(), engines: c.engines, markdownPath: "example.md"}
	require.NoError(t, in.jobs.AddJob(&Job{Name: "pre_activation"}))
	require.NoError(t, in.jobs.AddJob(&Job{Name: "activation"}))
	require.NoError(t, in.jobs.AddJob(&Job{Name: "agent", Needs: []string{"activation", "prepare"}}))
	require.NoError(t, c.assembleOutputJobs(in, data, "agent", activationResult{hasActivation: true}))
	first := in.jobs.GetAllJobs()
	require.Contains(t, strings.Join(first["detection"].stepFragments(), ""), "Download activation artifact")
	require.Contains(t, first["safe_outputs"].Needs, "pre_activation")
	require.Contains(t, first["conclusion"].Needs, "pre_activation")
	require.Contains(t, first["conclusion"].If, "needs.prepare.result")
	require.NotContains(t, first["conclusion"].If, "needs.publish.result")
	require.Equal(t, []string{"agent", "detection", "publish"}, first["notify"].Needs)
	require.True(t, first["safe_outputs"].steps.HasCheckouts())

	require.ErrorContains(t, c.assembleOutputJobs(in, data, "agent", activationResult{}), "job 'detection' already exists")
	in.jobs = NewJobManager()
	require.NoError(t, in.jobs.AddJob(&Job{Name: "agent"}))
	data.SafeOutputs.CreatePullRequests = nil
	data.SafeOutputs.CreateIssues = &CreateIssuesConfig{}
	require.NoError(t, c.assembleOutputJobs(in, data, "agent", activationResult{}))
	second := in.jobs.GetAllJobs()
	require.NotContains(t, second["detection"].Needs, "activation")
	require.NotContains(t, strings.Join(second["detection"].stepFragments(), ""), "Download activation artifact")
	require.NotContains(t, second["safe_outputs"].Needs, "pre_activation")
	require.NotContains(t, second["conclusion"].If, "needs.prepare.result")
	require.False(t, second["safe_outputs"].steps.HasCheckouts())
	require.Contains(t, first["detection"].Needs, "activation")

}

func TestOutputAssemblyUsesBuildEngineAndSource(t *testing.T) {
	c := newJobBuilderCompiler()
	c.settings.markdownPath = ".github/workflows/other.md"
	in := outputJobInputs{jobs: NewJobManager(), engines: c.engines, markdownPath: ".github/workflows/example.md"}
	def := &EngineDefinition{ID: "project-engine", Behaviors: &EngineBehaviorDefinition{
		Manifest:     &EngineManifestDefinition{Files: []string{"PROJECT_RULES.md"}, PathPrefixes: []string{"instructions/"}},
		Installation: &EngineInstallationDefinition{Version: "3.2.1"},
	}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	require.NoError(t, in.engines.engineRegistry.Register(engine))
	data := &WorkflowData{
		Engine: &EngineConfig{ID: def.ID},
		SafeOutputs: &SafeOutputsConfig{
			CreatePullRequests: &CreatePullRequestsConfig{},
			ReportFailedJobs:   templatableBoolPtr("true"),
			Jobs:               map[string]*SafeJobConfig{"notify": {Steps: []any{map[string]any{"run": "echo done"}}}},
		},
	}
	require.NoError(t, c.assembleOutputJobs(in, data, "agent", activationResult{hasActivation: true}))
	jobs := in.jobs.GetAllJobs()
	for _, name := range []string{"safe_outputs", "notify"} {
		require.Equal(t, `"example"`, jobs[name].Env["GH_AW_WORKFLOW_ID"])
		require.Contains(t, jobs[name].Env["GH_AW_WORKFLOW_SOURCE_URL"], in.markdownPath)
	}
	steps := strings.Join(jobs["safe_outputs"].stepFragments(), "")
	require.Contains(t, steps, "PROJECT_RULES.md")
	require.Contains(t, steps, "instructions/")
	require.Contains(t, steps, `GH_AW_INFO_VERSION: "3.2.1"`)
	conclusion := strings.Join(jobs["conclusion"].stepFragments(), "")
	require.Contains(t, conclusion, in.markdownPath)
	require.NotContains(t, conclusion, c.settings.markdownPath)
}

func TestOutputAssemblyCountsOnlyBoundSetupSteps(t *testing.T) {
	c := newJobBuilderCompiler()
	in := outputJobInputs{jobs: NewJobManager(), engines: c.engines}
	def := &EngineDefinition{ID: "project-engine", Behaviors: &EngineBehaviorDefinition{
		Installation: &EngineInstallationDefinition{Version: "3.2.1"},
	}}
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	require.NoError(t, c.engines.engineRegistry.Register(engine))
	data := &WorkflowData{
		Engine: &EngineConfig{ID: def.ID},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}"},
			CreatePullRequests: &CreatePullRequestsConfig{},
		},
	}
	job, _, err := c.assembleConsolidatedSafeOutputsJob(in, data, "agent")
	require.NoError(t, err)
	steps := strings.Join(job.stepFragments(), "")
	mint := strings.Index(steps, "id: safe-outputs-app-token")
	checkout := strings.Index(steps, "name: Checkout repository")
	require.NotEqual(t, -1, mint)
	require.NotEqual(t, -1, checkout)
	require.Less(t, mint, checkout)
}

func TestUploadArtifactStagingDownloadCondition(t *testing.T) {
	stagedFileScript := &SafeScriptConfig{ConnectorInputSchema: map[string]any{
		"properties": map[string]any{
			"file": map[string]any{"x-gh-aw-staged-file": map[string]any{"max-bytes": 1024}},
		},
	}}
	configurations := []struct {
		name   string
		config *SafeOutputsConfig
		types  []string
	}{
		{"public artifacts", &SafeOutputsConfig{UploadArtifact: &UploadArtifactConfig{}}, []string{"upload_artifact"}},
		{"connector files without public artifacts", &SafeOutputsConfig{
			Scripts: map[string]*SafeScriptConfig{"provider.upload-attachment": stagedFileScript},
		}, []string{"provider_upload_attachment"}},
		{"shared staging", &SafeOutputsConfig{
			UploadArtifact: &UploadArtifactConfig{},
			Scripts: map[string]*SafeScriptConfig{
				"provider.upload-attachment": stagedFileScript,
				"unrelated-script":           {ConnectorInputSchema: map[string]any{}},
			},
		}, []string{"provider_upload_attachment", "upload_artifact"}},
	}
	for _, configuration := range configurations {
		t.Run(configuration.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			state := &safeOutputsHandlerOutputsAndActionState{}
			compiler.appendUploadArtifactStagingDownloadStep(configuration.config, "fixture-", state)
			var parsed struct {
				Steps []struct {
					Name string         `yaml:"name"`
					If   string         `yaml:"if"`
					With map[string]any `yaml:"with"`
				} `yaml:"steps"`
			}
			require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+renderedSharedSteps(state.steps)), &parsed))
			require.Len(t, parsed.Steps, 1)
			step := parsed.Steps[0]
			require.Equal(t, "fixture-"+SafeOutputsUploadArtifactStagingArtifactName, step.With["name"])
			require.Equal(t, artifactStagingDirExpr, step.With["path"])
			require.NotEmpty(t, step.If)
			scenarios := []struct {
				outputs string
				result  string
				allowed bool
			}{
				{"", "success", false},
				{"noop", "success", false},
				{"report_incomplete", "success", false},
				{"create_issue,unrelated_script", "success", false},
				{strings.Join(configuration.types, ","), "success", true},
				{strings.Join(configuration.types, ","), "skipped", false},
			}
			for _, outputType := range configuration.types {
				scenarios = append(scenarios, struct {
					outputs string
					result  string
					allowed bool
				}{outputType, "success", true})
			}
			for _, scenario := range scenarios {
				condition := strings.ReplaceAll(step.If, "!cancelled()", "('true' == 'true')")
				for _, outputType := range configuration.types {
					condition = strings.ReplaceAll(condition,
						"contains(needs.agent.outputs.output_types, '"+outputType+"')",
						fmt.Sprintf("('%t' == 'true')", strings.Contains(scenario.outputs, outputType)))
				}
				assert.Equal(t, scenario.allowed, evaluateTestCondition(t, condition, map[string]string{
					"needs.agent.result": scenario.result,
				}), "%s/%s: %s", scenario.outputs, scenario.result, step.If)
			}
		})
	}
	t.Run("no staged-file consumer emits no download", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		state := &safeOutputsHandlerOutputsAndActionState{}
		compiler.appendUploadArtifactStagingDownloadStep(&SafeOutputsConfig{
			Scripts: map[string]*SafeScriptConfig{"unrelated": {}},
		}, "", state)
		assert.Empty(t, state.steps)
	})
}

func TestSafeOutputsActionResolutionError(t *testing.T) {
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{Actions: map[string]*SafeOutputActionConfig{
			"source": {Uses: "actions/source@v1"},
		}},
	}
	compiler := newJobBuilderCompiler()
	compiler.settings.repositoryPins.actions = map[string]string{"actions/source@v1": "./invalid-mapped-action"}
	actions, err := compiler.resolveAllActions(data, "workflow.md")
	require.ErrorContains(t, err, "invalid action pin mapping")
	require.Nil(t, actions)
	require.Empty(t, data.SafeOutputs.Actions["source"].ResolvedRef)
}

func TestSafeOutputsRequireAgentSuccess(t *testing.T) {
	for _, setting := range []string{"", "false", "true"} {
		for _, detection := range []string{"false", "true", `"${{ vars.DETECT == 'true' }}"`} {
			t.Run(fmt.Sprintf("setting=%s/detection=%s", setting, detection), func(t *testing.T) {
				config := ""
				if setting != "" {
					config = "  require-agent-success: " + setting + "\n"
				}
				source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
tools:
  repo-memory:
    branch-name: memory/test
post-steps:
  - name: Deterministic gate
    run: exit 1
safe-outputs:
` + config + `  threat-detection: ` + detection + `
  add-comment:
  upload-asset:
  jobs:
    publish:
      if: always() || failure()
      runs-on: ubuntu-latest
      steps:
        - run: echo publish
---
Test publication gate.
`
				compiler := NewCompiler()
				path := filepath.Join(t.TempDir(), "workflow.md")
				data, err := compiler.ParseWorkflowString(source, path)
				require.NoError(t, err)
				require.Equal(t, setting == "true", data.SafeOutputs.RequireAgentSuccess)
				output, err := compiler.CompileToYAML(data, path)
				require.NoError(t, err)
				var compiled map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
				jobs := compiled["jobs"].(map[string]any)
				repoMemory := jobs["push_repo_memory"].(map[string]any)
				repoMemorySteps, err := yaml.Marshal(repoMemory["steps"])
				require.NoError(t, err)
				assert.Contains(t, string(repoMemorySteps), "Download repo-memory artifact")
				assert.Contains(t, string(repoMemorySteps), "Push repo-memory changes")
				names := []string{"safe_outputs", "publish", "upload_assets", "push_repo_memory"}
				if detection != "false" {
					names = append(names, "detection")
				}
				for _, name := range names {
					job := jobs[name].(map[string]any)
					condition := strings.Join(strings.Fields(job["if"].(string)), " ")
					if setting == "true" {
						assert.Contains(t, condition, "needs.agent.result == 'success'", name)
					} else {
						assert.NotContains(t, condition, "needs.agent.result == 'success'", name)
					}
					// Substitute non-result predicates to exercise the agent-result gate
					// with output present and all other publication checks passing.
					condition = strings.NewReplacer(
						"!cancelled()", "('true' == 'true')",
						"always()", "('true' == 'true')",
						"failure()", "('true' == 'false')",
						"contains(needs.agent.outputs.output_types, 'publish')", "('true' == 'true')",
						"contains(needs.agent.outputs.output_types, 'upload_asset')", "('true' == 'true')",
					).Replace(condition)
					for _, result := range []string{"success", "failure", "cancelled", "skipped"} {
						for _, detectionResult := range []string{"success", "failure", "skipped"} {
							allowed := (result != "skipped" || (name == "push_repo_memory" && detection == "false")) &&
								(setting != "true" || result == "success")
							if name != "detection" && detection != "false" {
								allowed = allowed && (detectionResult == "success" || (detectionResult == "skipped" &&
									(name == "push_repo_memory" || (name != "upload_assets" && detection != "true"))))
							}
							assert.Equal(t, allowed, evaluateTestCondition(t, condition, map[string]string{
								"needs.agent.result":                        result,
								"needs.detection.result":                    detectionResult,
								"needs.detection.outputs.detection_success": "true",
								"vars.DETECT":                               "true",
							}), "%s agent=%s detection=%s", name, result, detectionResult)
						}
					}
				}
				assert.NotContains(t, jobs["conclusion"].(map[string]any)["if"], "needs.agent.result == 'success'")
			})
		}
	}
}

func TestUploadAssetsDetectionGate(t *testing.T) {
	for _, detection := range []struct {
		name                string
		config              string
		enabled             bool
		conditional         bool
		requireAgentSuccess bool
	}{
		{"default", "", true, false, false},
		{"enabled", "  threat-detection: true\n", true, false, false},
		{"disabled", "  threat-detection: false\n", false, false, false},
		{"conditional", "  threat-detection: \"${{ vars.DETECT == 'true' }}\"\n", true, true, false},
		{"conditional-require-agent-success", "  threat-detection: \"${{ vars.DETECT == 'true' }}\"\n  require-agent-success: true\n", true, true, true},
	} {
		t.Run(detection.name, func(t *testing.T) {
			source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
safe-outputs:
` + detection.config + `  upload-asset:
---
Test asset publication.
`
			compiler := NewCompiler()
			path := filepath.Join(t.TempDir(), "workflow.md")
			data, err := compiler.ParseWorkflowString(source, path)
			require.NoError(t, err)
			output, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			var compiled map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
			jobs := compiled["jobs"].(map[string]any)
			job := jobs["upload_assets"].(map[string]any)
			needs := job["needs"].([]any)
			assert.Contains(t, needs, "agent")
			assert.Contains(t, needs, "activation")
			if detection.enabled {
				assert.Contains(t, jobs, "detection")
				assert.Contains(t, needs, "detection")
			} else {
				assert.NotContains(t, jobs, "detection")
				assert.NotContains(t, needs, "detection")
			}

			condition := strings.Join(strings.Fields(job["if"].(string)), " ")
			condition = strings.NewReplacer(
				"!cancelled()", "('true' == 'true')",
				"contains(needs.agent.outputs.output_types, 'upload_asset')", "('true' == 'true')",
			).Replace(condition)
			for _, agent := range []string{"success", "failure"} {
				for _, detect := range []string{"true", "false"} {
					for _, result := range []string{"success", "failure", "cancelled", "skipped"} {
						for _, accepted := range []string{"true", "false", ""} {
							allowed := (!detection.requireAgentSuccess || agent == "success") &&
								(!detection.enabled || (result == "success" && accepted == "true") ||
									(detection.conditional && detect == "false" && result == "skipped"))
							assert.Equal(t, allowed, evaluateTestCondition(t, condition, map[string]string{
								"needs.agent.result":                        agent,
								"needs.detection.result":                    result,
								"needs.detection.outputs.detection_success": accepted,
								"vars.DETECT":                               detect,
							}), "agent=%s DETECT=%s detection=%s accepted=%q", agent, detect, result, accepted)
						}
					}
				}
			}
		})
	}
}

func TestSafeOutputsPRLifecyclePermissions(t *testing.T) {
	t.Parallel()
	for _, trigger := range []string{"pull_request", "pull_request_review", "pull_request_review_comment", "issue_comment", "workflow_call", "issues", "schedule"} {
		t.Run(trigger, func(t *testing.T) {
			data := &WorkflowData{
				Triggers:    TriggerSummary{YAML: "on:\n  " + trigger + ":"},
				SafeOutputs: &SafeOutputsConfig{CreateIssues: &CreateIssuesConfig{}},
			}
			permissions, _ := safeOutputsJobPermissions(data)
			level, exists := permissions.Get(PermissionPullRequests)
			if trigger == "issues" || trigger == "schedule" {
				assert.False(t, exists)
			} else {
				assert.True(t, exists)
				assert.Equal(t, PermissionRead, level)
			}
			permissions.Set(PermissionPullRequests, PermissionWrite)
			addPRLifecycleReadPermission(data, permissions)
			level, _ = permissions.Get(PermissionPullRequests)
			assert.Equal(t, PermissionWrite, level)
		})
	}
}

func TestCompileIssueOnlyAddCommentAppPermissions(t *testing.T) {
	for _, tt := range []struct {
		name        string
		comment     string
		extra       string
		wantPR      bool
		wantPRWrite bool
		reusable    bool
	}{
		{"issue only", "    pull-requests: false\n", "", false, false, false},
		{"issue only without reporting", "    pull-requests: false\n", "  report-issues: false\n", false, false, false},
		{"per-handler issue app", "    pull-requests: false\n    github-app:\n      client-id: ${{ secrets.ISSUE_APP_ID }}\n      private-key: ${{ secrets.ISSUE_APP_KEY }}\n", "", false, false, false},
		{"reusable explicit issue", "    pull-requests: false\n", "", true, false, true},
		{"default PR comments", "", "", true, true, false},
		{"explicit PR comments", "    pull-requests: true\n", "", true, true, false},
		{"independent PR output", "    pull-requests: false\n", "  close-pull-request:\n", true, true, false},
		{"independent staged PR output", "    pull-requests: false\n", "  close-pull-request:\n    staged: true\n", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			trigger := "workflow_dispatch"
			if tt.reusable {
				trigger = "workflow_call"
			}
			lock := compileWorkflowAndReadLock(t, `---
on:
  `+trigger+`:
    inputs:
      issue_number:
        type: string
        required: true
      issue_repository:
        type: string
        required: true
permissions:
  contents: read
engine: copilot
safe-outputs:
  github-app:
    client-id: ${{ secrets.REP_GITHUB_APP_ID }}
    private-key: ${{ secrets.REP_GITHUB_APP_KEY }}
    owner: example-org
    repositories: [example-repo]
  add-comment:
    target: ${{ inputs.issue_number }}
    target-repo: ${{ inputs.issue_repository }}
`+tt.comment+tt.extra+`---

Comment on the supplied issue.
`)
			var compiled struct {
				Jobs map[string]struct {
					Permissions map[string]string `yaml:"permissions"`
					Env         map[string]string `yaml:"env"`
					Steps       []struct {
						ID   string            `yaml:"id"`
						With map[string]any    `yaml:"with"`
						Env  map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(lock), &compiled))
			for _, name := range []string{"safe_outputs", "conclusion"} {
				job, ok := compiled.Jobs[name]
				require.True(t, ok)
				_, hasPR := job.Permissions["pull-requests"]
				require.Equal(t, tt.wantPR, hasPR, name)
				prLevel := "read"
				if tt.wantPRWrite {
					prLevel = "write"
				}
				if tt.wantPR {
					require.Equal(t, prLevel, job.Permissions["pull-requests"], name)
				}
				minted := false
				for _, step := range job.Steps {
					if step.ID == "safe-outputs-app-token" || step.ID == "add-comment-app-token" {
						minted = true
						_, hasPR := step.With["permission-pull-requests"]
						require.Equal(t, tt.wantPR, hasPR, name)
						if tt.wantPR {
							require.Equal(t, prLevel, step.With["permission-pull-requests"], name)
						}
						require.NotEmpty(t, step.With["permission-issues"], name)
					}
					if step.ID == "handle_agent_failure" {
						require.Equal(t, !tt.wantPR, step.Env["GH_AW_ISSUE_ONLY"] == "true")
					}
				}
				require.True(t, minted, name)
			}
			if tt.wantPR {
				require.NotContains(t, compiled.Jobs["safe_outputs"].Env, "GH_AW_ISSUE_ONLY")
			}
			if !tt.wantPR {
				for name, job := range compiled.Jobs {
					require.NotContains(t, job.Permissions, "pull-requests", name)
				}
				require.Equal(t, "true", compiled.Jobs["safe_outputs"].Env["GH_AW_ISSUE_ONLY"])
				require.Equal(t, "read", compiled.Jobs["conclusion"].Permissions["actions"])
				require.Equal(t, "read", compiled.Jobs["conclusion"].Permissions["checks"])
				require.NotContains(t, lock, "permission-pull-requests:")
			}
		})
	}

}

// TestBuildConsolidatedSafeOutputsJob tests the main job builder function
func TestBuildConsolidatedSafeOutputsJob(t *testing.T) {
	tests := []struct {
		name             string
		safeOutputs      *SafeOutputsConfig
		threatDetection  bool
		expectedJobName  string
		expectedSteps    int
		expectNil        bool
		checkPermissions bool
		expectedPerms    []string
	}{
		{
			name:          "no safe outputs configured",
			safeOutputs:   nil,
			expectNil:     true,
			expectedSteps: 0,
		},
		{
			name: "create issues only",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					TitlePrefix: "[Test] ",
					Labels:      []string{"test"},
				},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: true,
			expectedPerms:    []string{"issues: write"},
		},
		{
			name: "add comments only",
			safeOutputs: &SafeOutputsConfig{
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						Max: strPtr("5"),
					},
				},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: true,
			expectedPerms:    []string{"issues: write", "pull-requests: write"},
		},
		{
			name: "set issue field only",
			safeOutputs: &SafeOutputsConfig{
				SetIssueField: &SetIssueFieldConfig{},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: true,
			expectedPerms:    []string{"issues: write"},
		},
		{
			name: "create pull requests with patch",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					TitlePrefix: "[Test] ",
					Labels:      []string{"test"},
				},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: true,
			expectedPerms:    []string{"contents: write", "issues: write", "pull-requests: write"},
		},
		{
			name: "multiple safe output types",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{
					TitlePrefix: "[Issue] ",
				},
				AddComments: &AddCommentsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						Max: strPtr("3"),
					},
				},
				AddLabels: &AddLabelsConfig{
					SafeOutputAllowBlockConfig: SafeOutputAllowBlockConfig{
						Allowed: []string{"bug", "enhancement"},
					},
				},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: true,
			expectedPerms:    []string{"issues: write", "pull-requests: write"},
		},
		{
			name: "with threat detection enabled",
			safeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
				CreateIssues: &CreateIssuesConfig{
					TitlePrefix: "[Test] ",
				},
			},
			threatDetection:  true,
			expectedJobName:  "safe_outputs",
			checkPermissions: false,
		},
		{
			name: "with GitHub App token",
			safeOutputs: &SafeOutputsConfig{
				GitHubApp: &GitHubAppConfig{
					AppID:      "12345",
					PrivateKey: "test-key",
				},
				CreateIssues: &CreateIssuesConfig{
					TitlePrefix: "[Test] ",
				},
			},
			expectedJobName:  "safe_outputs",
			checkPermissions: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: tt.safeOutputs,
			}

			job, stepNames, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")

			if tt.expectNil {
				assert.Nil(t, job)
				assert.Nil(t, stepNames)
				assert.NoError(t, err)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, job)
			assert.Equal(t, tt.expectedJobName, job.Name)
			assert.NotEmpty(t, job.stepFragments())
			assert.NotEmpty(t, job.Env)

			// Check job dependencies — safe_outputs depends on agent; when detection enabled, also depends on detection
			assert.Contains(t, job.Needs, string(constants.AgentJobName))
			if tt.threatDetection {
				assert.Contains(t, job.Needs, string(constants.DetectionJobName), "safe_outputs should depend on detection job when threat detection is enabled")
			}

			// Check permissions if specified
			if tt.checkPermissions {
				jobYAML := job.Permissions.RenderToYAML()
				for _, perm := range tt.expectedPerms {
					assert.Contains(t, jobYAML, perm, "Expected permission: "+perm)
				}
			}

			// Verify timeout is set
			assert.Equal(t, 45, job.TimeoutMinutes)

			// Verify job condition is set
			assert.NotEmpty(t, job.If)
		})
	}
}

// TestBuildConsolidatedSafeOutputsJobConcurrencyGroup tests that the concurrency-group field
// is correctly applied to the safe_outputs job
func TestBuildConsolidatedSafeOutputsJobConcurrencyGroup(t *testing.T) {
	tests := []struct {
		name              string
		concurrencyGroup  string
		expectConcurrency bool
		commentMemory     *CommentMemoryConfig
		features          map[string]any
		expectQueue       bool
		expectError       bool
	}{
		{
			name:              "no concurrency group",
			concurrencyGroup:  "",
			expectConcurrency: false,
		},
		{
			name:              "simple concurrency group",
			concurrencyGroup:  "my-safe-outputs",
			expectConcurrency: true,
		},
		{
			name:              "concurrency group with expression",
			concurrencyGroup:  "safe-outputs-${{ github.repository }}",
			expectConcurrency: true,
		},
		{
			name:              "comment memory uses shared writer group",
			commentMemory:     &CommentMemoryConfig{MemoryID: "default"},
			expectConcurrency: true,
			expectQueue:       true,
		},
		{
			name: "dynamic comment memory targets use the same writer group",
			commentMemory: &CommentMemoryConfig{
				MemoryID:       "other",
				Target:         "*",
				TargetRepoSlug: "other/repo",
			},
			expectConcurrency: true,
			expectQueue:       true,
		},
		{
			name:              "comment memory respects queue feature opt out",
			commentMemory:     &CommentMemoryConfig{},
			features:          map[string]any{"group-concurrency-queue": false},
			expectConcurrency: true,
		},
		{
			name:             "comment memory rejects a conflicting user group",
			commentMemory:    &CommentMemoryConfig{},
			concurrencyGroup: "workflow-specific-group",
			expectError:      true,
		},
		{
			name:              "comment memory accepts an explicit shared writer group",
			commentMemory:     &CommentMemoryConfig{},
			concurrencyGroup:  "gh-aw-comment-memory",
			expectConcurrency: true,
			expectQueue:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: tt.name,
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues:     &CreateIssuesConfig{TitlePrefix: "[Test] "},
					ConcurrencyGroup: tt.concurrencyGroup,
				},
				WorkflowPolicy: workflowpolicy.Resolved{Features: tt.features},
				Tools:          &ToolsConfig{Memory: memory.Config{Comment: tt.commentMemory}},
			}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")
			if tt.expectError {
				require.ErrorContains(t, err, "remove concurrency-group")
				assert.Nil(t, job)
				return
			}
			require.NoError(t, err, "Should build job without error")
			require.NotNil(t, job, "Job should not be nil")

			if tt.expectConcurrency {
				assert.NotEmpty(t, job.Concurrency, "Job should have concurrency set")
				assert.Contains(t, renderedSetting(t, "concurrency", job.Concurrency), tt.concurrencyGroup, "Concurrency should contain the group value")
				assert.Contains(t, renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: false", "Concurrency should have cancel-in-progress: false")
				if tt.commentMemory != nil {
					assert.Contains(t, renderedSetting(t, "concurrency", job.Concurrency), `group: "gh-aw-comment-memory"`)
				}
			} else {
				assert.Empty(t, job.Concurrency, "Job should have no concurrency set")
			}
			assert.Equal(t, tt.expectQueue, strings.Contains(renderedSetting(t, "concurrency", job.Concurrency), "queue: max"))
		})
	}
}

func TestAddHandlerManagerOutputs(t *testing.T) {
	data := &WorkflowData{
		SafeOutputs: &SafeOutputsConfig{
			AssignToAgent:       &AssignToAgentConfig{},
			CreateAgentSessions: &CreateAgentSessionConfig{},
			UploadArtifact:      &UploadArtifactConfig{MaxUploads: 2},
			CreateIssues:        &CreateIssuesConfig{},
			CreatePullRequests:  &CreatePullRequestsConfig{},
			AddComments:         &AddCommentsConfig{},
		},
	}
	outputs := make(map[string]string)

	addHandlerManagerOutputs(data, outputs)
	addNamedSafeOutputHandlerOutputs(data.SafeOutputs, outputs)

	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.processed_count }}", outputs["process_safe_outputs_processed_count"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_applied }}", outputs["process_safe_outputs_items_applied"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_skipped }}", outputs["process_safe_outputs_items_skipped"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_warnings }}", outputs["process_safe_outputs_items_warnings"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_cancelled }}", outputs["process_safe_outputs_items_cancelled"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_deferred }}", outputs["process_safe_outputs_items_deferred"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.assign_to_agent_assigned }}", outputs["assign_to_agent_assigned"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.assign_to_agent_assignment_errors }}", outputs["assign_to_agent_assignment_errors"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.assign_to_agent_assignment_error_count }}", outputs["assign_to_agent_assignment_error_count"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.session_number }}", outputs["create_agent_session_session_number"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.session_url }}", outputs["create_agent_session_session_url"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.upload_artifact_count }}", outputs["upload_artifact_count"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.slot_0_tmp_id }}", outputs["upload_artifact_slot_0_tmp_id"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.slot_1_tmp_id }}", outputs["upload_artifact_slot_1_tmp_id"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.created_issue_number }}", outputs["created_issue_number"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.created_pr_url }}", outputs["created_pr_url"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.comment_id }}", outputs["comment_id"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.activation_comment_links }}", outputs["activation_comment_links"])
}

func TestActivationCommentCallersExportLinks(t *testing.T) {
	// Keep each caller's configuration isolated so another handler cannot mask a missing export.
	callerConfigs := map[string]*SafeOutputsConfig{
		"create_pull_request.cjs":         {CreatePullRequests: &CreatePullRequestsConfig{}},
		"push_to_pull_request_branch.cjs": {PushToPullRequestBranch: &PushToPullRequestBranchConfig{}},
	}
	scripts, err := filepath.Glob("../../actions/setup/js/*.cjs")
	require.NoError(t, err)
	require.NotEmpty(t, scripts)
	callPattern := regexp.MustCompile(`\bupdateActivationComment\w*\s*\(`)
	callers := 0
	for _, script := range scripts {
		name := filepath.Base(script)
		if strings.HasSuffix(name, ".test.cjs") || name == "update_activation_comment.cjs" {
			continue
		}
		source, err := os.ReadFile(script)
		require.NoError(t, err)
		if !callPattern.Match(source) {
			continue
		}
		callers++
		t.Run(name, func(t *testing.T) {
			config, ok := callerConfigs[name]
			require.True(t, ok, "new activation-comment caller: add its standalone safe-output configuration here and update exportsActivationCommentLinks")
			outputs := make(map[string]string)
			addNamedSafeOutputHandlerOutputs(config, outputs)
			assert.Equal(t, "${{ steps.process_safe_outputs.outputs.activation_comment_links }}", outputs["activation_comment_links"],
				"activation-comment callers must export links for the conclusion job")
		})
	}
	require.Positive(t, callers, "expected runtime activation-comment callers")
}

func TestBuildConsolidatedSafeOutputsJobNeedsIncludesConfiguredDependencies(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers:    TriggerSummary{ActivationFeedback: activationfeedback.Config{LockForAgent: true}},
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test] ",
			},
			ThreatDetection: &ThreatDetectionConfig{},
			Needs:           []string{"secrets_fetcher", "vault_bootstrap"},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")
	require.NoError(t, err, "Should build job without error")
	require.NotNil(t, job, "Job should not be nil")

	assert.Contains(t, job.Needs, string(constants.AgentJobName), "safe_outputs should depend on agent job")
	assert.Contains(t, job.Needs, string(constants.ActivationJobName), "safe_outputs should depend on activation job")
	assert.Contains(t, job.Needs, string(constants.DetectionJobName), "safe_outputs should depend on detection job when enabled")
	assert.Contains(t, job.Needs, "unlock", "safe_outputs should depend on unlock when lock-for-agent is enabled")
	assert.Contains(t, job.Needs, "secrets_fetcher", "safe_outputs should include explicit custom dependency")
	assert.Contains(t, job.Needs, "vault_bootstrap", "safe_outputs should include extra custom dependency")

	secretsFetcherCount := 0
	for _, need := range job.Needs {
		if need == "secrets_fetcher" {
			secretsFetcherCount++
		}
	}
	assert.Equal(t, 1, secretsFetcherCount, "duplicate configured dependencies should be deduplicated")
}

// TestBuildConsolidatedSafeOutputsJobNeedsPreActivationFromMessages tests that
// pre_activation is automatically added to the safe_outputs job's needs when any
// message template references needs.pre_activation.outputs.*.
func TestBuildConsolidatedSafeOutputsJobNeedsPreActivationFromMessages(t *testing.T) {
	tests := []struct {
		name              string
		messages          *SafeOutputMessagesConfig
		registerPreAct    bool
		expectPreActNeeds bool
	}{
		{
			name: "adds pre_activation when Footer references its outputs",
			messages: &SafeOutputMessagesConfig{
				Footer: "Skill: ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    true,
			expectPreActNeeds: true,
		},
		{
			name: "adds pre_activation when RunSuccess references its outputs",
			messages: &SafeOutputMessagesConfig{
				RunSuccess: "Done — skill: ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    true,
			expectPreActNeeds: true,
		},
		{
			name: "does not add pre_activation when messages have no reference",
			messages: &SafeOutputMessagesConfig{
				Footer: "No expression here",
			},
			registerPreAct:    true,
			expectPreActNeeds: false,
		},
		{
			name: "does not add pre_activation when job is not registered",
			messages: &SafeOutputMessagesConfig{
				Footer: "Skill: ${{ needs.pre_activation.outputs.skill_name }}",
			},
			registerPreAct:    false,
			expectPreActNeeds: false,
		},
		{
			name:              "does not add pre_activation when messages is nil",
			messages:          nil,
			registerPreAct:    true,
			expectPreActNeeds: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			if tt.registerPreAct {
				preActJob := &Job{Name: string(constants.PreActivationJobName)}
				require.NoError(t, compiler.jobManager.AddJob(preActJob))
			}

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues: &CreateIssuesConfig{TitlePrefix: "[Test] "},
					Messages:     tt.messages,
				},
			}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")
			require.NoError(t, err)
			require.NotNil(t, job)

			preActName := string(constants.PreActivationJobName)
			if tt.expectPreActNeeds {
				assert.Contains(t, job.Needs, preActName, "safe_outputs job should depend on pre_activation when messages reference its outputs")
				// Ensure no duplicate
				count := 0
				for _, n := range job.Needs {
					if n == preActName {
						count++
					}
				}
				assert.Equal(t, 1, count, "pre_activation should appear exactly once in needs")
			} else {
				assert.NotContains(t, job.Needs, preActName, "safe_outputs job should not depend on pre_activation when messages don't reference its outputs")
			}
		})
	}
}

// TestBuildConsolidatedSafeOutputsJobTimeoutMinutes tests that the timeout-minutes field
// is correctly applied to the safe_outputs job, with 45 minutes as the default.
func TestBuildConsolidatedSafeOutputsJobTimeoutMinutes(t *testing.T) {
	tests := []struct {
		name            string
		timeoutMinutes  int
		expectedTimeout int
	}{
		{
			name:            "default timeout (0 = unset) falls back to 45 minutes",
			timeoutMinutes:  0,
			expectedTimeout: 45,
		},
		{
			name:            "custom timeout of 30 minutes",
			timeoutMinutes:  30,
			expectedTimeout: 30,
		},
		{
			name:            "custom timeout of 120 minutes",
			timeoutMinutes:  120,
			expectedTimeout: 120,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					CreateIssues:   &CreateIssuesConfig{TitlePrefix: "[Test] "},
					TimeoutMinutes: tt.timeoutMinutes,
				},
			}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")
			require.NoError(t, err, "Should build job without error")
			require.NotNil(t, job, "Job should not be nil")

			assert.Equal(t, tt.expectedTimeout, job.TimeoutMinutes, "Job timeout should match expected value")
		})
	}
}

func TestCompileSafeOutputsNeedsForCustomCredentialJob(t *testing.T) {
	tempDir := t.TempDir()
	workflowPath := filepath.Join(tempDir, "safe-needs.md")
	workflowContent := `---
on:
  workflow_dispatch: {}
permissions:
  contents: read
safe-outputs:
  needs: [secrets_fetcher]
  github-app:
    app-id: ${{ needs.secrets_fetcher.outputs.app_id }}
    private-key: ${{ needs.secrets_fetcher.outputs.app_private_key }}
  noop:
    report-as-issue: false
  create-code-scanning-alert:
jobs:
  secrets_fetcher:
    runs-on: ubuntu-latest
    outputs:
      app_id: ${{ steps.fetch.outputs.app_id }}
      app_private_key: ${{ steps.fetch.outputs.app_private_key }}
    steps:
      - id: fetch
        run: |
          echo "app_id=placeholder" >> "$GITHUB_OUTPUT"
          echo "app_private_key=placeholder" >> "$GITHUB_OUTPUT"
---

# Safe outputs needs test
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(workflowContent), 0644), "workflow should be written")

	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath), "workflow should compile")

	lockPath := stringutil.MarkdownToLockFile(workflowPath)
	lockContent, err := os.ReadFile(lockPath)
	require.NoError(t, err, "compiled lock file should exist")

	var workflow map[string]any
	require.NoError(t, yaml.Unmarshal(lockContent, &workflow), "lock YAML should parse")

	jobs, ok := workflow["jobs"].(map[string]any)
	require.True(t, ok, "jobs should be present")
	safeOutputsJob, ok := jobs["safe_outputs"].(map[string]any)
	require.True(t, ok, "safe_outputs job should be present")

	needs, ok := safeOutputsJob["needs"].([]any)
	require.True(t, ok, "safe_outputs job should include needs list")

	needsValues := make([]string, 0, len(needs))
	for _, need := range needs {
		if needStr, ok := need.(string); ok {
			needsValues = append(needsValues, needStr)
		}
	}

	assert.Contains(t, needsValues, string(constants.AgentJobName), "safe_outputs should keep built-in dependency on agent")
	assert.Contains(t, needsValues, string(constants.ActivationJobName), "safe_outputs should keep built-in dependency on activation")
	assert.Contains(t, needsValues, "secrets_fetcher", "safe_outputs should include custom credential supplier job")
	assert.Contains(t, string(lockContent), "needs.secrets_fetcher.outputs.app_id", "compiled workflow should retain custom needs output references")

	uploadJob, ok := jobs[string(constants.UploadCodeScanningJobName)].(map[string]any)
	require.True(t, ok, "SARIF upload job should be present")
	uploadNeeds, ok := uploadJob["needs"].([]any)
	require.True(t, ok, "SARIF upload job should include needs list")
	uploadNeedValues := make([]string, 0, len(uploadNeeds))
	for _, need := range uploadNeeds {
		if needStr, ok := need.(string); ok {
			uploadNeedValues = append(uploadNeedValues, needStr)
		}
	}
	assert.Contains(t, uploadNeedValues, "secrets_fetcher", "SARIF upload should directly depend on custom credential supplier jobs")
	assert.Contains(t, string(lockContent), "id: upload-sarif-app-token", "SARIF upload should mint the inherited shared App")
	assert.Contains(t, string(lockContent), "needs.secrets_fetcher.outputs.app_id", "SARIF upload mint should retain custom needs output references")
	condition, ok := uploadJob["if"].(string)
	require.True(t, ok)
	require.Contains(t, condition, "!cancelled()")
	condition = strings.ReplaceAll(condition, "!cancelled()", "needs.test.cancelled != 'true'")
	for _, tt := range []struct {
		name, supplier, cancelled, activation, safeOutputs, sarif string
		want                                                      bool
	}{
		{"skipped supplier", "skipped", "false", "success", "success", "results.sarif", true},
		{"failed supplier", "failure", "false", "success", "success", "results.sarif", true},
		{"cancelled", "skipped", "true", "success", "success", "results.sarif", false},
		{"activation failed", "skipped", "false", "failure", "success", "results.sarif", false},
		{"activation skipped", "skipped", "false", "skipped", "success", "results.sarif", false},
		{"safe outputs failed", "skipped", "false", "success", "failure", "results.sarif", false},
		{"safe outputs skipped", "skipped", "false", "success", "skipped", "results.sarif", false},
		{"empty SARIF", "skipped", "false", "success", "success", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, evaluateTestCondition(t, condition, map[string]string{
				"needs.test.cancelled":                  tt.cancelled,
				"needs.activation.result":               tt.activation,
				"needs.safe_outputs.result":             tt.safeOutputs,
				"needs.safe_outputs.outputs.sarif_file": tt.sarif,
				"needs.secrets_fetcher.result":          tt.supplier,
			}))
		})
	}

	requiredSteps := uploadJob["steps"].([]any)
	foundRequiredMint, foundRequiredUpload := false, false
	for _, value := range requiredSteps {
		step := value.(map[string]any)
		if step["id"] == "upload-sarif-app-token" {
			foundRequiredMint = true
			assert.NotContains(t, step, "if")
		}
		if uses, ok := step["uses"].(string); ok && strings.HasPrefix(uses, "github/codeql-action/upload-sarif@") {
			foundRequiredUpload = true
			assert.Equal(t, "${{ steps.upload-sarif-app-token.outputs.token }}", step["with"].(map[string]any)["token"])
		}
	}
	assert.True(t, foundRequiredMint)
	assert.True(t, foundRequiredUpload)

	optionalContent := strings.Replace(workflowContent,
		"  github-app:\n", "  github-token: ${{ secrets.UPLOAD_TOKEN }}\n  github-app:\n    ignore-if-missing: true\n", 1)
	optionalContent = strings.Replace(optionalContent, "  secrets_fetcher:\n    runs-on:", "  secrets_fetcher:\n    if: 'false'\n    runs-on:", 1)
	require.NoError(t, os.WriteFile(workflowPath, []byte(optionalContent), 0644))
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	optionalLock, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	var optionalWorkflow map[string]any
	require.NoError(t, yaml.Unmarshal(optionalLock, &optionalWorkflow))
	optionalJobs := optionalWorkflow["jobs"].(map[string]any)
	optionalUpload := optionalJobs[string(constants.UploadCodeScanningJobName)].(map[string]any)
	optionalSteps := optionalUpload["steps"].([]any)
	foundMint, foundUpload := false, false
	for _, value := range optionalSteps {
		step := value.(map[string]any)
		if step["id"] == "upload-sarif-app-token" {
			foundMint = true
			assert.Contains(t, step["if"], "needs.secrets_fetcher.outputs.app_id")
			assert.Contains(t, step["if"], "needs.secrets_fetcher.outputs.app_private_key")
		}
		if uses, ok := step["uses"].(string); ok && strings.HasPrefix(uses, "github/codeql-action/upload-sarif@") {
			foundUpload = true
			token := step["with"].(map[string]any)["token"].(string)
			assert.Equal(t, "${{ steps.upload-sarif-app-token.outputs.token || secrets.UPLOAD_TOKEN }}", token)
			assert.Equal(t, "fallback-token", evaluateTestTemplate(t, token, map[string]string{
				"secrets.UPLOAD_TOKEN": "fallback-token",
			}))
		}
	}
	assert.True(t, foundMint)
	assert.True(t, foundUpload)
}

func TestCompileSafeOutputScriptPreservesAuthorExpression(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inline.md")
	const source = `---
on: workflow_dispatch
permissions:
  contents: read
safe-outputs:
  scripts:
    note:
      description: Record repository
      script: |
        core.info("${{ github.repository }}");
        return { success: true };
---
Record the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(path))
	require.NoError(t, err)
	_, scripts, found := strings.Cut(string(lock), "      - name: Configure Safe Output Scripts\n")
	require.True(t, found)
	scripts, _, _ = strings.Cut(scripts, "\n      - ")
	require.Contains(t, scripts, `core.info("${{ github.repository }}");`)
}

func TestCompileSafeOutputsTimeoutMinutesFromFrontmatter(t *testing.T) {
	tests := []struct {
		name            string
		frontmatter     string
		expectedTimeout string
	}{
		{
			name: "API-only default timeout is capped at 15 minutes",
			frontmatter: `---
on:
  workflow_dispatch: {}
permissions:
  contents: read
safe-outputs:
  noop:
    report-as-issue: false
---
# Test
`,
			expectedTimeout: "timeout-minutes: 15",
		},
		{
			name: "custom timeout of 30 minutes from frontmatter",
			frontmatter: `---
on:
  workflow_dispatch: {}
permissions:
  contents: read
safe-outputs:
  timeout-minutes: 30
  noop:
    report-as-issue: false
---
# Test
`,
			expectedTimeout: "timeout-minutes: 30",
		},
		{
			name: "custom timeout of 120 minutes from frontmatter",
			frontmatter: `---
on:
  workflow_dispatch: {}
permissions:
  contents: read
safe-outputs:
  timeout-minutes: 120
  noop:
    report-as-issue: false
---
# Test
`,
			expectedTimeout: "timeout-minutes: 120",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tempDir := t.TempDir()
			workflowPath := filepath.Join(tempDir, "safe-timeout.md")
			require.NoError(t, os.WriteFile(workflowPath, []byte(tt.frontmatter), 0644))

			compiler := NewCompiler()
			require.NoError(t, compiler.CompileWorkflow(workflowPath))

			lockPath := stringutil.MarkdownToLockFile(workflowPath)
			lockContent, err := os.ReadFile(lockPath)
			require.NoError(t, err)

			assert.Contains(t, string(lockContent), tt.expectedTimeout,
				"safe_outputs job should have the expected timeout-minutes value")
		})
	}
}

func TestBuildJobLevelSafeOutputEnvVars(t *testing.T) {
	tests := []struct {
		name          string
		workflowData  *WorkflowData
		workflowID    string
		trialMode     bool
		trialRepo     string
		expectedVars  map[string]string
		checkContains bool
	}{
		{
			name: "basic env vars",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_WORKFLOW_ID":        `"test-workflow"`,
				"GH_AW_WORKFLOW_NAME":      `"Test Workflow"`,
				"GH_AW_CALLER_WORKFLOW_ID": `"${{ github.repository }}/test-workflow"`,
			},
			checkContains: true,
		},
		{
			name: "with source metadata",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				Source:      "user/repo",
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_WORKFLOW_SOURCE": `"user/repo"`,
			},
			checkContains: true,
		},
		{
			name: "with tracker ID",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				TrackerID:   "tracker-123",
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_TRACKER_ID": `"tracker-123"`,
			},
			checkContains: true,
		},
		{
			name: "with engine config",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				Model:       "gpt-4",
				Engine: &EngineConfig{
					ID:      "copilot",
					Version: "0.0.375",
				},
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_ENGINE_ID":      `"copilot"`,
				"GH_AW_ENGINE_VERSION": `"0.0.375"`,
				"GH_AW_ENGINE_MODEL":   `"gpt-4"`,
			},
			checkContains: true,
		},
		{
			name: "staged mode",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					Staged: templatableBoolPtr("true"),
				},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_SAFE_OUTPUTS_STAGED": `"true"`,
			},
			checkContains: true,
		},
		{
			name: "trial mode with target repo",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			trialMode:  true,
			trialRepo:  "org/test-repo",
			expectedVars: map[string]string{
				"GH_AW_TARGET_REPO_SLUG": `"org/test-repo"`,
			},
			checkContains: true,
		},
		{
			name: "with messages config",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					Messages: &SafeOutputMessagesConfig{
						Footer: "Custom footer",
					},
				},
			},
			workflowID:    "test-workflow",
			checkContains: true,
		},
		{
			name: "with slash command and placeholder",
			workflowData: &WorkflowData{
				DisplayName: "Test Workflow",
				Triggers: TriggerSummary{
					Commands: commands.Config{
						Slash: commands.SlashConfig{
							Names:       []string{"review-bot"},
							Placeholder: "to review this PR",
						},
						Label: commands.LabelConfig{
							Names: []string{"deploy"},
						},
					},
				},
				SafeOutputs: &SafeOutputsConfig{},
			},
			workflowID: "test-workflow",
			expectedVars: map[string]string{
				"GH_AW_COMMANDS":            `"[\"review-bot\"]"`,
				"GH_AW_COMMAND_PLACEHOLDER": `"to review this PR"`,
				"GH_AW_LABEL_COMMANDS":      `"[\"deploy\"]"`,
			},
			checkContains: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()
			if tt.trialMode {
				compiler.trialMode = true
			}
			if tt.trialRepo != "" {
				compiler.trialLogicalRepoSlug = tt.trialRepo
			}

			envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(tt.workflowData, tt.workflowID)

			require.NotNil(t, envVars)

			if tt.checkContains {
				for key, expectedValue := range tt.expectedVars {
					actualValue, exists := envVars[key]
					assert.True(t, exists, "Expected env var %s to exist", key)
					if exists {
						assert.Equal(t, expectedValue, actualValue, "Env var %s has incorrect value", key)
					}
				}
			}
		})
	}
}

func TestBuildJobLevelSafeOutputEnvVarsIncludesCompiledProjectUTC(t *testing.T) {
	compiler := NewCompiler()
	compiler.repoConfigLoaded = true
	compiler.repoConfig = &RepoConfig{UTC: "-07:00"}

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{},
	}
	envVars := compiler.standaloneSteps().buildJobLevelSafeOutputEnvVars(workflowData, "test-workflow")

	require.NotNil(t, envVars)
	assert.Equal(t, `"-07:00"`, envVars["GH_AW_PROJECT_UTC"])
}

func TestCompiledIssueLabelEnvironments(t *testing.T) {
	for _, label := range []string{"", "area:agentic-workflows", `area: team's "workflows"`} {
		t.Run(label, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			compiler.settings.repoConfigLoaded = true
			compiler.settings.repoConfig = &RepoConfig{IssueLabel: label}
			data := &WorkflowData{DisplayName: "Test", SafeOutputs: &SafeOutputsConfig{}}
			safeOutputsEnv := compiler.buildJobLevelSafeOutputEnvVars(data, "test")
			conclusion, err := compiler.buildConclusionJob(data, "agent", nil)
			require.NoError(t, err)
			require.NotNil(t, conclusion)
			for _, env := range []map[string]string{safeOutputsEnv, conclusion.Env} {
				if label == "" {
					assert.NotContains(t, env, "GH_AW_ISSUE_LABEL")
					continue
				}
				var parsed map[string]string
				require.NoError(t, yaml.Unmarshal([]byte("GH_AW_ISSUE_LABEL: "+env["GH_AW_ISSUE_LABEL"]), &parsed))
				assert.Equal(t, label, parsed["GH_AW_ISSUE_LABEL"])
			}
		})
	}
}

// TestBuildDetectionSuccessCondition tests the detection condition builder
func TestBuildDetectionSuccessCondition(t *testing.T) {
	condition := buildDetectionSuccessCondition()

	require.NotNil(t, condition)

	rendered := condition.Render()

	// Should check detection job's result (not output variable)
	// The detection job fails (exit 1) when threats are found, so downstream jobs
	// check needs.detection.result == 'success' rather than output variables.
	assert.Contains(t, rendered, "needs."+string(constants.DetectionJobName))
	assert.Contains(t, rendered, ".result")
	assert.Contains(t, rendered, "'success'")
}

// TestJobConditionWithThreatDetection tests job condition building with threat detection
func TestJobConditionWithThreatDetection(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			ThreatDetection: &ThreatDetectionConfig{},
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test] ",
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err)
	require.NotNil(t, job)

	// Job condition should include detection check referencing detection job result
	assert.Contains(t, job.If, "needs."+string(constants.DetectionJobName))
	assert.Contains(t, job.If, ".result")
	assert.Contains(t, job.If, "'success'")

	// Job should depend on detection job (detection is in a separate job)
	assert.Contains(t, job.Needs, string(constants.DetectionJobName), "safe_outputs job should depend on detection job when threat detection enabled")
}

// TestJobWithGitHubApp tests job building with GitHub App configuration
func TestJobWithGitHubApp(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "12345",
				PrivateKey: "test-key",
			},
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test] ",
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err)
	require.NotNil(t, job)

	stepsContent := strings.Join(job.stepFragments(), "")

	// Should include app token minting step
	assert.Contains(t, stepsContent, "Generate GitHub App token")

	// Explicit app token invalidation step should not be generated.
	// actions/create-github-app-token handles revocation in its post step.
	assert.NotContains(t, stepsContent, "Invalidate GitHub App token")
}

// TestAssignToAgentWithGitHubAppUsesAgentToken tests that when github-app: is configured,
// assign-to-agent uses the agent token (GH_AW_ASSIGN_TO_AGENT_TOKEN in the handler manager step)
// rather than the App installation token. The Copilot assignment API only accepts PATs.
func TestAssignToAgentWithGitHubAppUsesAgentToken(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "12345",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
			AssignToAgent: &AssignToAgentConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("1")},
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err)
	require.NotNil(t, job)

	stepsContent := strings.Join(job.stepFragments(), "")

	// App token minting step should be present (github-app: is configured)
	assert.Contains(t, stepsContent, "Generate GitHub App token", "App token minting step should be present")

	// assign_to_agent is now handled in the process_safe_outputs step
	assert.NotContains(t, stepsContent, "id: assign_to_agent",
		"assign_to_agent should not have a dedicated step — it is handled in the handler manager")

	// Find the process_safe_outputs step section
	processSafeOutputsStart := strings.Index(stepsContent, "id: process_safe_outputs")
	require.Greater(t, processSafeOutputsStart, -1, "process_safe_outputs step should exist")

	nextStepOffset := strings.Index(stepsContent[processSafeOutputsStart:], "\n      - ")
	var processSafeOutputsSection string
	if nextStepOffset == -1 {
		processSafeOutputsSection = stepsContent[processSafeOutputsStart:]
	} else {
		processSafeOutputsSection = stepsContent[processSafeOutputsStart : processSafeOutputsStart+nextStepOffset]
	}

	// The process_safe_outputs step should have GH_AW_ASSIGN_TO_AGENT_TOKEN using the agent token chain
	assert.Contains(t, processSafeOutputsSection, "GH_AW_ASSIGN_TO_AGENT_TOKEN",
		"process_safe_outputs step should set GH_AW_ASSIGN_TO_AGENT_TOKEN for the assign-to-agent handler")
	assert.Contains(t, processSafeOutputsSection, "GH_AW_AGENT_TOKEN",
		"GH_AW_ASSIGN_TO_AGENT_TOKEN should use the agent token chain (GH_AW_AGENT_TOKEN)")
	// Verify GH_AW_ASSIGN_TO_AGENT_TOKEN value specifically does not use the App token
	// (only the step-level github-token uses the App token, which is expected)
	tokenLineStart := strings.Index(processSafeOutputsSection, "GH_AW_ASSIGN_TO_AGENT_TOKEN:")
	require.Greater(t, tokenLineStart, -1, "GH_AW_ASSIGN_TO_AGENT_TOKEN line should exist")
	tokenLineEnd := strings.Index(processSafeOutputsSection[tokenLineStart:], "\n")
	if tokenLineEnd == -1 {
		tokenLineEnd = len(processSafeOutputsSection) - tokenLineStart
	}
	tokenLine := processSafeOutputsSection[tokenLineStart : tokenLineStart+tokenLineEnd]
	assert.NotContains(t, tokenLine, "safe-outputs-app-token.outputs.token",
		"GH_AW_ASSIGN_TO_AGENT_TOKEN value should not use the GitHub App token")
}

// TestAssignToAgentWithGitHubAppAndExplicitToken tests that an explicit github-token
// on assign-to-agent takes precedence over both the App token and GH_AW_AGENT_TOKEN.
func TestAssignToAgentWithGitHubAppAndExplicitToken(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "12345",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
			AssignToAgent: &AssignToAgentConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max:         strPtr("1"),
					GitHubToken: "${{ secrets.MY_CUSTOM_TOKEN }}",
				},
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err)
	require.NotNil(t, job)

	stepsContent := strings.Join(job.stepFragments(), "")

	// assign_to_agent is now handled in the process_safe_outputs step
	assert.NotContains(t, stepsContent, "id: assign_to_agent",
		"assign_to_agent should not have a dedicated step — it is handled in the handler manager")

	// Find the process_safe_outputs step section
	processSafeOutputsStart := strings.Index(stepsContent, "id: process_safe_outputs")
	require.Greater(t, processSafeOutputsStart, -1, "process_safe_outputs step should exist")

	nextStepOffset := strings.Index(stepsContent[processSafeOutputsStart:], "\n      - ")
	var processSafeOutputsSection string
	if nextStepOffset == -1 {
		processSafeOutputsSection = stepsContent[processSafeOutputsStart:]
	} else {
		processSafeOutputsSection = stepsContent[processSafeOutputsStart : processSafeOutputsStart+nextStepOffset]
	}

	// GH_AW_ASSIGN_TO_AGENT_TOKEN should use the explicit token, not the agent chain or App token
	assert.Contains(t, processSafeOutputsSection, "GH_AW_ASSIGN_TO_AGENT_TOKEN",
		"process_safe_outputs step should set GH_AW_ASSIGN_TO_AGENT_TOKEN for the assign-to-agent handler")
	assert.Contains(t, processSafeOutputsSection, "secrets.MY_CUSTOM_TOKEN",
		"GH_AW_ASSIGN_TO_AGENT_TOKEN should use the explicitly configured github-token")
	assert.NotContains(t, processSafeOutputsSection, "GH_AW_AGENT_TOKEN",
		"GH_AW_ASSIGN_TO_AGENT_TOKEN should not use the default agent chain when an explicit token is set")
}

// TestJobOutputs tests that job outputs are correctly configured
func TestJobOutputs(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test] ",
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err)
	require.NotNil(t, job)

	// Handler manager outputs
	assert.NotContains(t, job.Outputs, "process_safe_outputs_temporary_id_map")
	assert.Contains(t, job.Outputs, "process_safe_outputs_processed_count")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_succeeded")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_applied")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_skipped")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_warnings")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_cancelled")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_deferred")
	assert.Contains(t, job.Outputs, "process_safe_outputs_items_failed")
	assert.Contains(t, job.Outputs, "process_safe_outputs_status")

	// Check output format
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_succeeded }}", job.Outputs["process_safe_outputs_items_succeeded"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_applied }}", job.Outputs["process_safe_outputs_items_applied"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_skipped }}", job.Outputs["process_safe_outputs_items_skipped"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_warnings }}", job.Outputs["process_safe_outputs_items_warnings"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_cancelled }}", job.Outputs["process_safe_outputs_items_cancelled"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_deferred }}", job.Outputs["process_safe_outputs_items_deferred"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.items_failed }}", job.Outputs["process_safe_outputs_items_failed"])
	assert.Equal(t, "${{ steps.process_safe_outputs.outputs.status }}", job.Outputs["process_safe_outputs_status"])
}

func TestWorkQueueOutcomeOutputIsWorkerOnly(t *testing.T) {
	for _, worker := range []bool{false, true} {
		outputs := map[string]string{}
		wq := workQueueObserverSlice()
		if worker {
			wq = workQueueWorkerSlice()
		}
		addConditionalHandlerManagerOutputs(&WorkflowData{
			SafeOutputs: &SafeOutputsConfig{},
			Tools:       &ToolsConfig{WorkQueue: wq},
		}, outputs)
		if worker {
			assert.Equal(t, "${{ steps.work_queue_finish.outputs.work_queue_outcome }}", outputs["work_queue_outcome"])
		} else {
			assert.NotContains(t, outputs, "work_queue_outcome")
		}
		assert.NotContains(t, outputs, "claim_results", "raw handler results must not become job outputs")
	}
}

func TestWorkQueueRequestsOutputRequiresTrustedControls(t *testing.T) {
	for _, role := range []string{"observer", "dispatcher", "worker"} {
		for _, policy := range []bool{false, true} {
			data := &WorkflowData{
				SafeOutputs: &SafeOutputsConfig{},
				Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
			}
			switch role {
			case "worker":
				data.Tools.WorkQueue = workQueueWorkerSlice()
			case "dispatcher":
				data.SafeOutputs.DispatchWorkflow = &DispatchWorkflowConfig{Workflows: []string{"worker"}}
			}
			if policy {
				data.Tools.WorkQueue.PolicyResolved = true
			}
			assert.Equal(t, role, workQueueRuntimeRole(data))
			outputs := map[string]string{}
			addConditionalHandlerManagerOutputs(data, outputs)
			if role != "observer" && policy {
				assert.Equal(t, "${{ steps.work_queue_controls.outputs.work_queue_requests }}", outputs["work_queue_requests"])
			} else {
				assert.NotContains(t, outputs, "work_queue_requests")
			}
		}
	}
}

// TestJobDependencies tests that job dependencies are correctly set
func TestJobDependencies(t *testing.T) {
	tests := []struct {
		name             string
		safeOutputs      *SafeOutputsConfig
		expectedNeeds    []string
		notExpectedNeeds []string
	}{
		{
			name: "basic safe outputs",
			safeOutputs: &SafeOutputsConfig{
				CreateIssues: &CreateIssuesConfig{},
			},
			expectedNeeds:    []string{string(constants.AgentJobName), string(constants.ActivationJobName)},
			notExpectedNeeds: []string{string(constants.DetectionJobName)},
		},
		{
			name: "with threat detection",
			safeOutputs: &SafeOutputsConfig{
				ThreatDetection: &ThreatDetectionConfig{},
				CreateIssues:    &CreateIssuesConfig{},
			},
			expectedNeeds:    []string{string(constants.AgentJobName), string(constants.DetectionJobName)}, // detection is a separate job
			notExpectedNeeds: []string{},
		},
		{
			name: "with create pull request",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{},
			},
			expectedNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName)},
		},
		{
			name: "with push to PR branch",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{},
			},
			expectedNeeds: []string{string(constants.AgentJobName), string(constants.ActivationJobName)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: tt.safeOutputs,
			}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

			require.NoError(t, err)
			require.NotNil(t, job)

			for _, need := range tt.expectedNeeds {
				assert.Contains(t, job.Needs, need)
			}

			for _, notNeed := range tt.notExpectedNeeds {
				assert.NotContains(t, job.Needs, notNeed)
			}
		})
	}
}

// TestGitHubAppWithPushToPRBranch tests that GitHub App token step is not duplicated
// when both app and push-to-pull-request-branch are configured
// Regression test for duplicate step bug reported in issue
func TestGitHubAppWithPushToPRBranch(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.ACTIONS_APP_ID }}",
				PrivateKey: "${{ secrets.ACTIONS_PRIVATE_KEY }}",
			},
			PushToPullRequestBranch: &PushToPullRequestBranchConfig{},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err, "Should successfully build job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")

	// Should include app token minting step exactly once
	tokenMintCount := strings.Count(stepsContent, "Generate GitHub App token")
	assert.Equal(t, 1, tokenMintCount, "App token minting step should appear exactly once, found %d times", tokenMintCount)

	// Explicit app token invalidation step should not be generated
	tokenInvalidateCount := strings.Count(stepsContent, "Invalidate GitHub App token")
	assert.Equal(t, 0, tokenInvalidateCount, "App token invalidation step should not be generated, found %d times", tokenInvalidateCount)

	// Token step should come before checkout step (checkout references the token)
	tokenIndex := strings.Index(stepsContent, "Generate GitHub App token")
	checkoutIndex := strings.Index(stepsContent, "Checkout repository")
	assert.Less(t, tokenIndex, checkoutIndex, "Token minting step should come before checkout step")

	// Verify step ID is set correctly
	assert.Contains(t, stepsContent, "id: safe-outputs-app-token")
}

func TestSafeOutputsPRCheckoutPersistsGlobalGitHubAppToken(t *testing.T) {
	signedCommits := false
	app := &GitHubAppConfig{
		AppID:      "${{ vars.APP_ID }}",
		PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
	}
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
	}{
		{
			name: "push-to-pull-request-branch",
			safeOutputs: &SafeOutputsConfig{
				GitHubApp: app,
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					SignedCommits: &signedCommits,
				},
			},
		},
		{
			name: "create-pull-request",
			safeOutputs: &SafeOutputsConfig{
				GitHubApp: app,
				CreatePullRequests: &CreatePullRequestsConfig{
					SignedCommits: &signedCommits,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			data := &WorkflowData{DisplayName: "Test Workflow", SafeOutputs: tt.safeOutputs}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, string(constants.AgentJobName), "test.md")
			require.NoError(t, err)
			require.NotNil(t, job)
			stepsContent := strings.Join(job.stepFragments(), "")

			tokenMintIndex := strings.Index(stepsContent, "id: safe-outputs-app-token")
			checkoutIndex := strings.Index(stepsContent, "name: Checkout repository")
			require.NotEqual(t, -1, tokenMintIndex, "safe-outputs app token must be minted")
			require.NotEqual(t, -1, checkoutIndex, "safe_outputs must include the default checkout")
			assert.Less(t, tokenMintIndex, checkoutIndex, "App token minting must precede checkout")
			assert.Contains(t, stepsContent, "token: ${{ steps.safe-outputs-app-token.outputs.token }}")
			assert.Contains(t, stepsContent, "persist-credentials: true")

			var agentSteps strings.Builder
			result := new(agentResult)
			_, _, err = compiler.generateInitialAndCheckoutSteps(result, new(appTokenOrigins), &agentSteps, data, nil)
			require.NoError(t, err)
			assembled := renderAgentSteps(t, result, agentSteps.String())
			assert.Contains(t, assembled, "persist-credentials: false")
			assert.NotContains(t, assembled, "steps.safe-outputs-app-token.outputs.token")
		})
	}
}

func TestBuildSafeOutputJobPreStepsRunBeforeGitHubAppToken(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.ACTIONS_APP_ID }}",
				PrivateKey: "${{ secrets.ACTIONS_PRIVATE_KEY }}",
			},
		},
	}

	workflowData.SafeOutputs.UploadAssets = &UploadAssetsConfig{}
	job, err := compiler.assembleUploadAssetsJob(compiler.outputInputs(compiler.settings.markdownPath), workflowData, string(constants.AgentJobName), false)
	require.NoError(t, err, "Should successfully build safe output job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")
	preIdx := strings.Index(stepsContent, "List downloaded asset files")
	tokenIdx := strings.Index(stepsContent, "Generate GitHub App token")
	scriptIdx := strings.Index(stepsContent, "Push assets")

	require.NotEqual(t, -1, preIdx, "Pre-step should be present")
	require.NotEqual(t, -1, tokenIdx, "GitHub App token step should be present")
	require.NotEqual(t, -1, scriptIdx, "Main safe-output step should be present")

	assert.Less(t, preIdx, tokenIdx, "Pre-steps should run before GitHub App token minting")
	gitIdx := strings.Index(stepsContent, "Configure Git credentials")
	assert.Less(t, tokenIdx, gitIdx)
	assert.Less(t, gitIdx, scriptIdx)
}

// TestGitHubAppTokenStepWithOTLPHeaders ensures the app token step insertion point
// stays aligned when OTLP header masking steps are present.
func TestGitHubAppTokenStepWithOTLPHeaders(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Env: WorkflowEnv{
			YAML: `"env":
  OTEL_EXPORTER_OTLP_HEADERS: "Authorization=******"`,
		},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.ACTIONS_APP_ID }}",
				PrivateKey: "${{ secrets.ACTIONS_PRIVATE_KEY }}",
			},
			AddComments: &AddCommentsConfig{},
			AddLabels: &AddLabelsConfig{
				SafeOutputAllowBlockConfig: SafeOutputAllowBlockConfig{
					Allowed: []string{"bug"},
				},
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")
	require.NoError(t, err, "Should successfully build job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")
	maskIndex := strings.Index(stepsContent, "Mask OTLP telemetry headers")
	downloadIndex := strings.Index(stepsContent, "Download agent output artifact")
	setupEnvEchoIndex := strings.Index(stepsContent, "GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json")
	tokenIndex := strings.Index(stepsContent, "Generate GitHub App token")

	require.NotEqual(t, -1, maskIndex, "OTLP headers mask step should be present")
	require.NotEqual(t, -1, downloadIndex, "agent output download step should be present")
	require.NotEqual(t, -1, setupEnvEchoIndex, "setup-agent-output-env run command should be present")
	require.NotEqual(t, -1, tokenIndex, "GitHub App token step should be present")

	assert.Less(t, maskIndex, downloadIndex, "masking should happen before artifact download")
	assert.Less(t, setupEnvEchoIndex, tokenIndex, "app token step must be inserted after setup-agent-output-env run block")
	// Regression guard: app token insertion must not split setup-agent-output-env and leave
	// an `echo ...` run line nested under a previous `with:` block.
	assert.NotContains(t, stepsContent, "with:\n          echo \"GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json\" >> \"$GITHUB_OUTPUT\"",
		"app token step must not split setup-agent-output-env into a nested echo under with:")
}

// TestGitHubAppTokenStepWithOTLPAttributes ensures the app token step insertion point
// stays aligned when the OTLP attributes masking step is present (GH_AW_OTLP_ATTRIBUTES path).
func TestGitHubAppTokenStepWithOTLPAttributes(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Env: WorkflowEnv{
			YAML: `"env":
  GH_AW_OTLP_ATTRIBUTES: "{\"service.name\":\"test\"}"`,
		},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.ACTIONS_APP_ID }}",
				PrivateKey: "${{ secrets.ACTIONS_PRIVATE_KEY }}",
			},
			AddComments: &AddCommentsConfig{},
			AddLabels: &AddLabelsConfig{
				SafeOutputAllowBlockConfig: SafeOutputAllowBlockConfig{
					Allowed: []string{"bug"},
				},
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")
	require.NoError(t, err, "Should successfully build job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")
	attrMaskIndex := strings.Index(stepsContent, "Mask OTLP custom attribute values")
	downloadIndex := strings.Index(stepsContent, "Download agent output artifact")
	setupEnvEchoIndex := strings.Index(stepsContent, "GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json")
	tokenIndex := strings.Index(stepsContent, "Generate GitHub App token")

	require.NotEqual(t, -1, attrMaskIndex, "OTLP attributes mask step should be present")
	require.NotEqual(t, -1, downloadIndex, "agent output download step should be present")
	require.NotEqual(t, -1, setupEnvEchoIndex, "setup-agent-output-env run command should be present")
	require.NotEqual(t, -1, tokenIndex, "GitHub App token step should be present")

	assert.Less(t, attrMaskIndex, downloadIndex, "attributes masking should happen before artifact download")
	assert.Less(t, setupEnvEchoIndex, tokenIndex, "app token step must be inserted after setup-agent-output-env run block")
	assert.NotContains(t, stepsContent, "with:\n          echo \"GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json\" >> \"$GITHUB_OUTPUT\"",
		"app token step must not split setup-agent-output-env into a nested echo under with:")
}

// TestGitHubAppTokenStepWithOTLPHeadersAndAttributes ensures the app token step insertion
// point stays aligned when both OTLP header masking and attribute masking steps are present
// (insertIndex is incremented twice — highest-risk composition).
func TestGitHubAppTokenStepWithOTLPHeadersAndAttributes(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Env: WorkflowEnv{
			YAML: `"env":
  OTEL_EXPORTER_OTLP_HEADERS: "Authorization=******"
  GH_AW_OTLP_ATTRIBUTES: "{\"service.name\":\"test\"}"`,
		},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.ACTIONS_APP_ID }}",
				PrivateKey: "${{ secrets.ACTIONS_PRIVATE_KEY }}",
			},
			AddComments: &AddCommentsConfig{},
			AddLabels: &AddLabelsConfig{
				SafeOutputAllowBlockConfig: SafeOutputAllowBlockConfig{
					Allowed: []string{"bug"},
				},
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")
	require.NoError(t, err, "Should successfully build job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")
	headerMaskIndex := strings.Index(stepsContent, "Mask OTLP telemetry headers")
	attrMaskIndex := strings.Index(stepsContent, "Mask OTLP custom attribute values")
	downloadIndex := strings.Index(stepsContent, "Download agent output artifact")
	setupEnvEchoIndex := strings.Index(stepsContent, "GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json")
	tokenIndex := strings.Index(stepsContent, "Generate GitHub App token")

	require.NotEqual(t, -1, headerMaskIndex, "OTLP headers mask step should be present")
	require.NotEqual(t, -1, attrMaskIndex, "OTLP attributes mask step should be present")
	require.NotEqual(t, -1, downloadIndex, "agent output download step should be present")
	require.NotEqual(t, -1, setupEnvEchoIndex, "setup-agent-output-env run command should be present")
	require.NotEqual(t, -1, tokenIndex, "GitHub App token step should be present")

	assert.Less(t, headerMaskIndex, downloadIndex, "header masking should happen before artifact download")
	assert.Less(t, attrMaskIndex, downloadIndex, "attributes masking should happen before artifact download")
	assert.Less(t, setupEnvEchoIndex, tokenIndex, "app token step must be inserted after setup-agent-output-env run block")
	assert.NotContains(t, stepsContent, "with:\n          echo \"GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json\" >> \"$GITHUB_OUTPUT\"",
		"app token step must not split setup-agent-output-env into a nested echo under with:")
}

// TestHeadGitHubAppTokenStepGenerated verifies that when head-github-app is configured on
// create-pull-request or push-to-pull-request-branch, the compiler generates a separate
// safe-outputs-head-app-token step that comes before the main safe-outputs handler step.
func TestHeadGitHubAppTokenStepGenerated(t *testing.T) {
	tests := []struct {
		name        string
		safeOutputs *SafeOutputsConfig
	}{
		{
			name: "create-pull-request with head-github-app",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
					HeadRepoSlug:         "fork-owner/test-repo",
					HeadGitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.HEAD_APP_ID }}",
						PrivateKey: "${{ secrets.HEAD_APP_PRIVATE_KEY }}",
					},
				},
			},
		},
		{
			name: "push-to-pull-request-branch with head-github-app",
			safeOutputs: &SafeOutputsConfig{
				PushToPullRequestBranch: &PushToPullRequestBranchConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
					HeadRepoSlug:         "fork-owner/test-repo",
					HeadGitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.HEAD_APP_ID }}",
						PrivateKey: "${{ secrets.HEAD_APP_PRIVATE_KEY }}",
					},
				},
			},
		},
		{
			name: "create-pull-request with both main and head github-app",
			safeOutputs: &SafeOutputsConfig{
				GitHubApp: &GitHubAppConfig{
					AppID:      "${{ vars.MAIN_APP_ID }}",
					PrivateKey: "${{ secrets.MAIN_APP_PRIVATE_KEY }}",
				},
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{Max: strPtr("5")},
					HeadRepoSlug:         "fork-owner/test-repo",
					HeadGitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.HEAD_APP_ID }}",
						PrivateKey: "${{ secrets.HEAD_APP_PRIVATE_KEY }}",
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: tt.safeOutputs,
			}

			job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")
			require.NoError(t, err, "Should build job without error")
			require.NotNil(t, job, "Job should not be nil")

			stepsContent := strings.Join(job.stepFragments(), "")

			// The head app token step must be present with the correct ID.
			require.Contains(t, stepsContent, "id: safe-outputs-head-app-token",
				"head app token step should be emitted with correct step ID")

			// The head app token step should reference the configured app credentials.
			require.Contains(t, stepsContent, "${{ vars.HEAD_APP_ID }}",
				"head app token step should contain head app-id expression")
			require.Contains(t, stepsContent, "${{ secrets.HEAD_APP_PRIVATE_KEY }}",
				"head app token step should contain head private-key expression")

			// The head app token step must come before the safe-outputs handler step.
			headTokenIdx := strings.Index(stepsContent, "id: safe-outputs-head-app-token")
			handlerStepIdx := strings.LastIndex(stepsContent, "Process Safe Outputs")
			require.Greater(t, handlerStepIdx, -1, "handler step must be present")
			assert.Less(t, headTokenIdx, handlerStepIdx,
				"head app token step must be inserted before the safe outputs handler step")
		})
	}
}

// a safe-output job compiled for a workflow_call trigger uses
// needs.activation.outputs.target_repo_name (repo name only, no owner prefix) as the repositories
// fallback for the GitHub App token mint step, instead of the full target_repo slug.
// This prevents actions/create-github-app-token from receiving an invalid owner/repo slug
// in the repositories field when owner is also set.
func TestJobWithGitHubAppWorkflowCallUsesTargetRepoNameFallback(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.APP_ID }}",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
			CreateIssues: &CreateIssuesConfig{
				TitlePrefix: "[Test] ",
			},
		},
	}

	job, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test.md")

	require.NoError(t, err, "Should successfully build job")
	require.NotNil(t, job, "Job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")

	// Must use the repo-name-only output, NOT the full slug
	assert.Contains(t, stepsContent, "repositories: ${{ needs.activation.outputs.target_repo_name || github.event.repository.name }}",
		"GitHub App token step must use target_repo_name (repo name only) for workflow_call workflows")
	assert.NotContains(t, stepsContent, "repositories: ${{ needs.activation.outputs.target_repo }}",
		"GitHub App token step must not use target_repo (full slug) for workflow_call workflows")
}

// TestConclusionJobWithGitHubAppWorkflowCallUsesTargetRepoNameFallback is a regression test
// verifying that the conclusion job compiled for a workflow_call trigger uses
// needs.activation.outputs.target_repo_name (repo name only) as the repositories fallback
// for the GitHub App token mint step.
func TestConclusionJobWithGitHubAppWorkflowCallUsesTargetRepoNameFallback(t *testing.T) {
	compiler := newJobBuilderCompiler()

	compiler.settings.actionMode = ActionModeDev

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`},
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp: &GitHubAppConfig{
				AppID:      "${{ vars.APP_ID }}",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
			AddComments: &AddCommentsConfig{},
		},
	}

	job, err := compiler.buildConclusionJob(workflowData, string(constants.AgentJobName), nil)

	require.NoError(t, err, "Should successfully build conclusion job")
	require.NotNil(t, job, "Conclusion job should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")

	// Must use the repo-name-only output, NOT the full slug
	assert.Contains(t, stepsContent, "repositories: ${{ needs.activation.outputs.target_repo_name || github.event.repository.name }}",
		"Conclusion job GitHub App token step must use target_repo_name (repo name only) for workflow_call workflows")
	assert.NotContains(t, stepsContent, "repositories: ${{ needs.activation.outputs.target_repo }}",
		"Conclusion job GitHub App token step must not use target_repo (full slug) for workflow_call workflows")
}

// TestCallWorkflowOnly_UsesHandlerManagerStep asserts that a workflow configured with only
// call-workflow (no other handler-manager types) still compiles a "Process Safe Outputs" step.
func TestCallWorkflowOnly_UsesHandlerManagerStep(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			CallWorkflow: &CallWorkflowConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Max: strPtr("1"),
				},
				Workflows: []string{"worker-a"},
			},
		},
	}

	job, stepNames, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")
	require.NoError(t, err, "Should compile without error")
	require.NotNil(t, job, "safe_outputs job should be generated when only call-workflow is configured")
	require.NotNil(t, stepNames, "Step names should not be nil")

	stepsContent := strings.Join(job.stepFragments(), "")
	assert.Contains(t, stepsContent, "Process Safe Outputs", "Compiled job should include 'Process Safe Outputs' step")
	assert.Contains(t, stepsContent, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG", "Compiled job should include handler config env var")
	assert.Contains(t, stepsContent, "call_workflow", "Handler config should reference call_workflow")
}

// TestCreateCodeScanningAlertUploadJob verifies that when create-code-scanning-alert is configured,
// a dedicated upload_code_scanning_sarif job is created (separate from safe_outputs) and that
// the safe_outputs job:
//   - exports sarif_file output for the upload job
//   - uploads the SARIF file as a GitHub Actions artifact so the upload job
//     (which runs in a fresh workspace) can download it
//
// Token handling: the upload job computes tokens directly (static PAT or minted GitHub App token)
// rather than reading from safe_outputs job outputs, because GitHub Actions masks secret references
// in job outputs — "Skip output 'x' since it may contain secret".
func TestCreateCodeScanningAlertUploadJob(t *testing.T) {
	tests := []struct {
		name                   string
		config                 *CreateCodeScanningAlertsConfig
		checkoutConfigs        []*CheckoutConfig
		expectUploadJob        bool
		expectTokenInSteps     string // expected token expression in upload job steps
		expectAppTokenMintStep bool   // expect a GitHub App token minting step in upload job
		safeOutputsGitHubToken string
	}{
		{
			name: "default config creates separate upload job with static token computed directly",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{},
			},
			expectUploadJob:    true,
			expectTokenInSteps: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
		},
		{
			name: "custom per-config github-token is used in upload step token",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					GitHubToken: "${{ secrets.GHAS_TOKEN }}",
				},
			},
			expectUploadJob:    true,
			expectTokenInSteps: "${{ secrets.GHAS_TOKEN }}",
		},
		{
			name: "safe-outputs-level github-token is used in upload step token",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{},
			},
			expectUploadJob:        true,
			expectTokenInSteps:     "${{ secrets.SO_TOKEN }}",
			safeOutputsGitHubToken: "${{ secrets.SO_TOKEN }}",
		},
		{
			name: "checkout with github-app mints a fresh app token in the upload job",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{},
			},
			checkoutConfigs: []*CheckoutConfig{
				{
					GitHubApp: &GitHubAppConfig{
						AppID:      "${{ vars.APP_ID }}",
						PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
					},
				},
			},
			expectUploadJob:        true,
			expectTokenInSteps:     "${{ steps.checkout-restore-app-token.outputs.token }}",
			expectAppTokenMintStep: true,
		},
		{
			name: "checkout with github-token PAT uses that PAT directly in upload job",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{},
			},
			checkoutConfigs: []*CheckoutConfig{
				{
					GitHubToken: "${{ secrets.MY_CHECKOUT_PAT }}",
				},
			},
			expectUploadJob:    true,
			expectTokenInSteps: "${{ secrets.MY_CHECKOUT_PAT }}",
		},
		{
			name: "staged mode does not create upload job",
			config: &CreateCodeScanningAlertsConfig{
				BaseSafeOutputConfig: BaseSafeOutputConfig{
					Staged: templatableBoolPtr("true"),
				},
			},
			expectUploadJob: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			workflowData := &WorkflowData{
				DisplayName: "Test Workflow",
				SafeOutputs: &SafeOutputsConfig{
					CreateCodeScanningAlerts: tt.config,
					GitHubToken:              tt.safeOutputsGitHubToken,
				},
				Checkout: checkoutslice.Resolved{Entries: tt.checkoutConfigs},
			}

			// 1. Verify safe_outputs job exports sarif_file and uploads the artifact
			safeOutputsJob, _, err := compiler.buildConsolidatedSafeOutputsJob(workflowData, string(constants.AgentJobName), "test-workflow.md")
			require.NoError(t, err, "safe_outputs job should build without error")
			require.NotNil(t, safeOutputsJob, "safe_outputs job should be generated")

			safeOutputsSteps := strings.Join(safeOutputsJob.stepFragments(), "")

			if tt.expectUploadJob {
				// safe_outputs must export sarif_file so the upload job can check if there is work to do
				assert.Contains(t, safeOutputsJob.Outputs, "sarif_file",
					"safe_outputs job must export sarif_file output")
				assert.Contains(t, safeOutputsJob.Outputs["sarif_file"], "steps.process_safe_outputs.outputs.sarif_file",
					"sarif_file output must reference process_safe_outputs step")

				// safe_outputs must NOT export checkout_token — GitHub Actions masks secret
				// references in job outputs, making them arrive empty in downstream jobs.
				assert.NotContains(t, safeOutputsJob.Outputs, "checkout_token",
					"safe_outputs job must NOT export checkout_token (secret refs are masked in job outputs)")

				// safe_outputs must upload the SARIF file as an artifact so the upload job
				// (running in a fresh workspace) can download it
				assert.Contains(t, safeOutputsSteps, constants.SarifArtifactName,
					"safe_outputs job must upload the SARIF file as a GitHub Actions artifact")
				assert.Contains(t, safeOutputsSteps, "Upload SARIF artifact",
					"safe_outputs job must have a SARIF artifact upload step")
				assert.Contains(t, safeOutputsSteps, "steps.process_safe_outputs.outputs.sarif_file != ''",
					"SARIF artifact upload must be conditional on sarif_file being non-empty")

				// The SARIF upload-sarif steps must NOT be in safe_outputs itself
				assert.NotContains(t, safeOutputsSteps, "upload-sarif",
					"SARIF codeql upload must NOT be a step in safe_outputs job")
				assert.NotContains(t, safeOutputsSteps, "Upload SARIF to GitHub Code Scanning",
					"SARIF upload step must NOT appear in safe_outputs job")

				// 2. Verify the dedicated upload job is built correctly
				uploadJob := compiler.assembleCodeScanningUploadJob(workflowData)
				require.NotNil(t, uploadJob, "upload_code_scanning_sarif job should be created")

				assert.Equal(t, string(constants.UploadCodeScanningJobName), uploadJob.Name,
					"Upload job must be named upload_code_scanning_sarif")
				assert.Contains(t, uploadJob.Needs, string(constants.SafeOutputsJobName),
					"Upload job must depend on safe_outputs")
				assert.Contains(t, uploadJob.If, "sarif_file != ''",
					"Upload job must only run when sarif_file is non-empty")
				assert.Contains(t, uploadJob.If, string(constants.SafeOutputsJobName),
					"Upload job if-condition must reference safe_outputs outputs")
				assert.Contains(t, uploadJob.Permissions.RenderToYAML(), "actions: read",
					"Upload job permissions must include actions: read for private-repo SARIF uploads")

				uploadSteps := strings.Join(uploadJob.stepFragments(), "")

				// The upload job must NOT use needs.safe_outputs.outputs.checkout_token — it
				// would arrive empty because GitHub Actions masks secret refs in job outputs.
				assert.NotContains(t, uploadSteps, "needs.safe_outputs.outputs.checkout_token",
					"Upload job must NOT read checkout_token from safe_outputs outputs (would be masked)")

				// Restore checkout step must be present in the upload job
				assert.Contains(t, uploadSteps, "Restore checkout to triggering commit",
					"Upload job must restore workspace to triggering commit")
				assert.Contains(t, uploadSteps, "ref: ${{ github.sha }}",
					"Restore checkout must check out github.sha")
				assert.Contains(t, uploadSteps, "persist-credentials: false",
					"Restore checkout must disable credential persistence")
				assert.NotContains(t, uploadSteps, "git checkout ${{ github.sha }}",
					"Must use actions/checkout, not a raw git command")

				if tt.expectAppTokenMintStep {
					// GitHub App checkout: a token minting step must appear before the restore checkout
					assert.Contains(t, uploadSteps, "checkout-restore-app-token",
						"Upload job must mint a GitHub App token before restoring checkout")
					mintPos := strings.Index(uploadSteps, "checkout-restore-app-token")
					restoreCheckoutPos := strings.Index(uploadSteps, "Restore checkout to triggering commit")
					require.NotEqual(t, -1, mintPos, "App token minting step must be present in upload job steps")
					require.NotEqual(t, -1, restoreCheckoutPos, "Restore checkout step must be present in upload job steps")
					assert.Less(t, mintPos, restoreCheckoutPos,
						"App token minting step must appear before the restore checkout step")
				}

				// Download SARIF artifact step must be present in the upload job
				assert.Contains(t, uploadSteps, "Download SARIF artifact",
					"Upload job must download the SARIF artifact before uploading to Code Scanning")
				assert.Contains(t, uploadSteps, constants.SarifArtifactName,
					"Upload job must download the code-scanning-sarif artifact")
				assert.Contains(t, uploadSteps, constants.SarifArtifactDownloadPath,
					"Upload job must download artifact to the expected path")

				// Upload SARIF step must be present
				assert.Contains(t, uploadSteps, "Upload SARIF to GitHub Code Scanning",
					"Upload job must have SARIF upload step")
				assert.Contains(t, uploadSteps, "upload-sarif",
					"Upload job must use github/codeql-action/upload-sarif")
				assert.Contains(t, uploadSteps, "wait-for-processing: true",
					"Upload step must wait for processing")
				// ref and sha pin the upload to the triggering commit
				assert.Contains(t, uploadSteps, "ref: ${{ github.ref }}",
					"Upload step must include ref input")
				assert.Contains(t, uploadSteps, "sha: ${{ github.sha }}",
					"Upload step must include sha input")
				// sarif_file must be the local path from the downloaded artifact (not a job output reference)
				localSarifPath := path.Join(constants.SarifArtifactDownloadPath.String(), constants.SarifFileName.String())
				assert.Contains(t, uploadSteps, localSarifPath,
					"Upload step must use the locally downloaded SARIF file path")
				assert.NotContains(t, uploadSteps, "needs.safe_outputs.outputs.sarif_file",
					"Upload step must NOT reference sarif_file from job outputs (use local artifact path instead)")
				// Upload-sarif uses 'token' not 'github-token'
				assert.Contains(t, uploadSteps, "token:",
					"Upload step must use 'token' input (not 'github-token')")
				assert.NotContains(t, uploadSteps, "github-token:",
					"Upload step must not use 'github-token' - upload-sarif only accepts 'token'")

				// Step ordering: restore → download → upload
				restorePos := strings.Index(uploadSteps, "Restore checkout to triggering commit")
				downloadPos := strings.Index(uploadSteps, "Download SARIF artifact")
				uploadPos := strings.Index(uploadSteps, "Upload SARIF to GitHub Code Scanning")
				require.Greater(t, restorePos, -1, "Restore checkout step must exist")
				require.Greater(t, downloadPos, -1, "Download SARIF artifact step must exist")
				require.Greater(t, uploadPos, -1, "Upload SARIF step must exist")
				assert.Less(t, restorePos, downloadPos,
					"Restore checkout must appear before SARIF download in the job steps")
				assert.Less(t, downloadPos, uploadPos,
					"SARIF download must appear before SARIF upload in the job steps")

				// Verify the expected token expression appears in the upload job steps
				if tt.expectTokenInSteps != "" {
					assert.Contains(t, uploadSteps, tt.expectTokenInSteps,
						"Upload job must use the expected token in its steps")
				}
			} else {
				// staged: safe_outputs should NOT export sarif_file
				assert.NotContains(t, safeOutputsJob.Outputs, "sarif_file",
					"staged mode: safe_outputs must not export sarif_file")
				assert.NotContains(t, safeOutputsJob.Outputs, "checkout_token",
					"staged mode: safe_outputs must not export checkout_token")
			}
		})
	}
}

func TestCreateCodeScanningAlertUploadJobCompiledCredentials(t *testing.T) {
	const checkoutToken = "${{ secrets.READ_ONLY_CHECKOUT_TOKEN }}"
	const checkoutApp = `checkout:
  github-app:
    client-id: ${{ vars.CHECKOUT_APP_ID }}
    private-key: ${{ secrets.CHECKOUT_APP_KEY }}
`
	const appToken = "${{ steps.upload-sarif-app-token.outputs.token }}"
	const restoreAppToken = "${{ steps.checkout-restore-app-token.outputs.token }}"
	const sharedApp = `  github-app:
    client-id: ${{ vars.SHARED_APP_ID }}
    private-key: ${{ secrets.SHARED_APP_KEY }}
`
	const scanningApp = `    github-app:
      client-id: ${{ vars.SCANNING_APP_ID }}
      private-key: ${{ secrets.SCANNING_APP_KEY }}
`
	const optionalScanningApp = scanningApp + "      ignore-if-missing: true\n"
	const sharedToken = `  github-token: ${{ secrets.SHARED_UPLOAD_TOKEN }}
`
	const scanningToken = `    github-token: ${{ secrets.SCANNING_UPLOAD_TOKEN }}
`
	for _, tt := range []struct {
		name, checkoutConfig, sharedConfig, scanningConfig, wantCheckoutToken, wantToken, wantCheckoutApp, wantApp string
		wantRestoreSecurityEventsPermission                                                                        bool
	}{
		{"handler App overrides shared App", "", sharedApp, scanningApp, checkoutToken, appToken, "", "SCANNING", false},
		{"inherits shared App", "", sharedApp, "", checkoutToken, appToken, "", "SHARED", false},
		{"shared App takes precedence over shared token", "", sharedToken + sharedApp, "", checkoutToken, appToken, "", "SHARED", false},
		{"optional App falls back to non-App credentials", "", sharedApp + "    ignore-if-missing: true\n", "", checkoutToken, "${{ steps.upload-sarif-app-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", "", "SHARED", false},
		{"handler token overrides shared token and App", "", sharedToken + sharedApp, scanningToken, checkoutToken, "${{ secrets.SCANNING_UPLOAD_TOKEN }}", "", "", false},
		{"handler App overrides shared token", "", sharedToken, scanningApp, checkoutToken, appToken, "", "SCANNING", false},
		{"uses checkout token without output credentials", "", "", "", checkoutToken, checkoutToken, "", "", false},
		{"separate checkout and scanning Apps use distinct tokens and permissions", checkoutApp, "", scanningApp, restoreAppToken, appToken, "CHECKOUT", "SCANNING", false},
		{"scanning App overrides shared token with checkout App", checkoutApp, sharedToken, scanningApp, restoreAppToken, appToken, "CHECKOUT", "SCANNING", false},
		{"optional scanning App prefers handler token over shared token as fallback", "", sharedToken, scanningToken + optionalScanningApp, checkoutToken, "${{ steps.upload-sarif-app-token.outputs.token || secrets.SCANNING_UPLOAD_TOKEN }}", "", "SCANNING", false},
		{"optional scanning App falls back to shared token", checkoutApp, sharedToken, optionalScanningApp, restoreAppToken, "${{ steps.upload-sarif-app-token.outputs.token || secrets.SHARED_UPLOAD_TOKEN }}", "CHECKOUT", "SCANNING", false},
		{"optional scanning App falls back to non-App credentials", checkoutApp, "", optionalScanningApp, restoreAppToken, "${{ steps.upload-sarif-app-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}", "CHECKOUT", "SCANNING", false},
		{"checkout App remains upload fallback", checkoutApp, "", "", restoreAppToken, restoreAppToken, "CHECKOUT", "", true},
		{"handler wildcard App can mint upload token", "", sharedApp, scanningApp + "      repositories: [\"*\"]\n", checkoutToken, appToken, "", "SCANNING", false},
		{"shared wildcard App can mint upload token", "", sharedApp + "    repositories: [\"*\"]\n", "", checkoutToken, appToken, "", "SHARED", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkoutConfig := tt.checkoutConfig
			if checkoutConfig == "" {
				checkoutConfig = "checkout:\n  github-token: " + checkoutToken + "\n"
			}
			workflowPath := filepath.Join(t.TempDir(), "scan.md")
			source := `---
on: workflow_dispatch
permissions:
  contents: read
` + checkoutConfig + `safe-outputs:
` + tt.sharedConfig + `  create-code-scanning-alert:
` + tt.scanningConfig + `---

Report code scanning findings.
`
			require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o600))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			compiled, err := os.ReadFile(filepath.Join(filepath.Dir(workflowPath), "scan.lock.yml"))
			require.NoError(t, err)
			var workflow struct {
				Jobs map[string]struct {
					If    string `yaml:"if"`
					Steps []struct {
						ID   string            `yaml:"id"`
						Uses string            `yaml:"uses"`
						With map[string]string `yaml:"with"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(compiled, &workflow))
			job, ok := workflow.Jobs[string(constants.UploadCodeScanningJobName)]
			require.True(t, ok, "expected dedicated SARIF upload job")
			assert.Equal(t, "needs.safe_outputs.outputs.sarif_file != ''", job.If)
			var checkout, upload map[string]string
			mints := make(map[string]map[string]string)
			for _, step := range job.Steps {
				switch {
				case strings.HasPrefix(step.Uses, "actions/checkout@"):
					checkout = step.With
				case strings.HasPrefix(step.Uses, "github/codeql-action/upload-sarif@"):
					upload = step.With
				case strings.HasPrefix(step.Uses, "actions/create-github-app-token@"):
					mints[step.ID] = step.With
				}
			}
			assert.Equal(t, tt.wantCheckoutToken, checkout["token"])
			assert.Equal(t, tt.wantToken, upload["token"])
			if tt.wantCheckoutApp == "" {
				assert.NotContains(t, mints, "checkout-restore-app-token")
			} else {
				restoreMint := mints["checkout-restore-app-token"]
				require.NotNil(t, restoreMint, "checkout App must have a distinct restore-token mint")
				assert.Equal(t, "${{ vars."+tt.wantCheckoutApp+"_APP_ID }}", restoreMint["client-id"])
				assert.Equal(t, "${{ secrets."+tt.wantCheckoutApp+"_APP_KEY }}", restoreMint["private-key"])
				assert.Equal(t, "read", restoreMint["permission-contents"])
				if tt.wantRestoreSecurityEventsPermission {
					assert.Equal(t, "write", restoreMint["permission-security-events"])
				} else {
					assert.NotContains(t, restoreMint, "permission-security-events")
				}
				assert.NotContains(t, restoreMint, "permission-actions")
			}
			if tt.wantApp == "" {
				assert.NotContains(t, mints, "upload-sarif-app-token", "explicit tokens and checkout fallback must not require an upload App mint")
			} else {
				uploadMint := mints["upload-sarif-app-token"]
				require.NotNil(t, uploadMint, "scanning App must have a distinct upload-token mint")
				assert.Equal(t, "${{ vars."+tt.wantApp+"_APP_ID }}", uploadMint["client-id"])
				assert.Equal(t, "${{ secrets."+tt.wantApp+"_APP_KEY }}", uploadMint["private-key"])
				assert.Equal(t, "write", uploadMint["permission-security-events"])
				assert.Equal(t, "read", uploadMint["permission-actions"])
				assert.NotContains(t, uploadMint, "permission-contents")
			}
		})
	}
}

func TestCreateCodeScanningAlertUploadJobWorkflowCallDependsOnActivation(t *testing.T) {
	compiler := newJobBuilderCompiler()

	workflowData := &WorkflowData{
		DisplayName: "Test Workflow",
		Triggers: TriggerSummary{YAML: `"on":
  workflow_call:`},
		SafeOutputs: &SafeOutputsConfig{
			CreateCodeScanningAlerts: &CreateCodeScanningAlertsConfig{},
		},
	}

	uploadJob := compiler.assembleCodeScanningUploadJob(workflowData)
	require.NotNil(t, uploadJob)
	assert.Equal(t, []string{
		string(constants.ActivationJobName),
		string(constants.SafeOutputsJobName),
	}, uploadJob.Needs)
	assert.Contains(t, strings.Join(uploadJob.stepFragments(), ""), "${{ needs.activation.outputs.artifact_prefix }}")
}

// TestBuildSafeOutputItemsManifestUploadStep verifies that the upload step includes
// the manifest and temporary ID map but excludes process stdout/stderr logs.
func TestBuildSafeOutputItemsManifestUploadStep(t *testing.T) {
	steps := buildSafeOutputManifestUploadStep("", func(action string) string {
		return action + "@test-pin"
	}, false, &WorkflowData{}, true)

	content := renderedSharedSteps(steps)

	assert.Contains(t, content, "Upload Safe Outputs Items")
	assert.Contains(t, content, "if: always()")
	assert.Contains(t, content, "/tmp/gh-aw/safe-output-items.jsonl")
	assert.Contains(t, content, "/tmp/gh-aw/safe-output-executions.jsonl")
	assert.NotContains(t, content, "process-safe-outputs.stdout.log")
	assert.NotContains(t, content, "process-safe-outputs.stderr.log")
	assert.NotContains(t, content, "merge-pull-request-decisions.jsonl")
}

func TestBuildMergePullRequestDecisionUploadStep(t *testing.T) {
	for _, claims := range []bool{false, true} {
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{MergePullRequest: &MergePullRequestConfig{}}}
		steps := buildSafeOutputManifestUploadStep("", func(action string) string { return action + "@test-pin" }, claims, data, true)
		content := renderedSharedSteps(steps)
		assert.Contains(t, content, "if: always()")
		assert.Contains(t, content, "/tmp/gh-aw/merge-pull-request-decisions.jsonl")
		assert.Equal(t, claims, strings.Contains(content, "/tmp/gh-aw/claims/*/merge-pull-request-decisions.jsonl"))
	}
}

func TestMergePullRequestDecisionUploadsRequireRedactionInAllModes(t *testing.T) {
	for _, worker := range []bool{false, true} {
		for _, mode := range []string{"applied", "handler-staged", "global-staged", "trial"} {
			t.Run(mode+map[bool]string{false: "-ordinary", true: "-worker"}[worker], func(t *testing.T) {
				compiler := newJobBuilderCompiler()
				compiler.settings.trialMode = mode == "trial"
				data := &WorkflowData{
					DisplayName: "Merge audit",
					SafeOutputs: &SafeOutputsConfig{
						MergePullRequest: &MergePullRequestConfig{RequiredTitlePrefix: "${{ secrets.MERGE_PREFIX }}"},
						GitHubToken:      "${{ secrets.MERGE_TOKEN }}",
					},
					Tools: NewTools(map[string]any{}),
					SecretMasking: secretmasking.Config{Steps: []map[string]any{
						{"id": "mask_custom", "run": "echo masking"},
					}},
				}
				staged := TemplatableBool("true")
				if mode == "handler-staged" {
					data.SafeOutputs.MergePullRequest.Staged = &staged
				}
				if mode == "global-staged" {
					data.SafeOutputs.Staged = &staged
				}
				if worker {
					data.Tools.WorkQueue = workQueueWorkerSlice()
				}
				job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, string(constants.AgentJobName), "merge-audit.md")
				require.NoError(t, err)
				require.NotNil(t, job)
				content := strings.Join(job.stepFragments(), "")
				var document []map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(content), &document))
				var upload, redaction map[string]any
				for _, step := range document {
					if step["name"] == "Upload Safe Outputs Items" {
						require.Nil(t, upload, "audit and item manifests must share one artifact")
						upload = step
					}
					if step["id"] == "redact_secrets" {
						require.Nil(t, redaction)
						redaction = step
					}
				}
				require.NotNil(t, upload)
				require.NotNil(t, redaction)
				assert.Equal(t, "always() && steps.redact_secrets.outcome == 'success' && steps.mask_custom.outcome == 'success' && steps.validate_recovery_envelopes.outcome == 'success'", upload["if"])
				assert.Equal(t, "${{ secrets.MERGE_TOKEN }}", redaction["env"].(map[string]any)["SECRET_MERGE_TOKEN"])
				assert.Contains(t, redaction["env"].(map[string]any)["GH_AW_SECRET_NAMES"], "MERGE_TOKEN")
				assert.Equal(t, "${{ secrets.MERGE_PREFIX }}", redaction["env"].(map[string]any)["SECRET_MERGE_PREFIX"])
				assert.Contains(t, redaction["env"].(map[string]any)["GH_AW_SECRET_NAMES"], "MERGE_PREFIX")
				with := upload["with"].(map[string]any)
				assert.Contains(t, with["name"], constants.SafeOutputItemsArtifactName)
				paths := with["path"].(string)
				assert.Contains(t, paths, "/tmp/gh-aw/merge-pull-request-decisions.jsonl")
				assert.Equal(t, worker, strings.Contains(paths, "/tmp/gh-aw/claims/*/merge-pull-request-decisions.jsonl"))
				suppressItems := mode == "global-staged" || mode == "trial"
				assert.Equal(t, !suppressItems, strings.Contains(paths, "/tmp/gh-aw/safe-output-items.jsonl"))
				if suppressItems {
					assert.NotContains(t, paths, "safe-output-executions.jsonl")
					assert.NotContains(t, paths, "temporary-id-map.json")
					assert.NotContains(t, paths, "safe-output-errors.json")
					assert.NotContains(t, paths, "claim-delivery-errors.json")
				}
				assert.Less(t, strings.Index(content, "id: redact_secrets"), strings.Index(content, "name: Upload Safe Outputs Items"))
			})
		}
	}
}

func TestSafeOutputClaimArtifactsRequireWorkerAndSuccessfulRedaction(t *testing.T) {
	for _, test := range []struct {
		name   string
		queue  any
		dryRun bool
		staged bool
		worker bool
	}{
		{name: "ordinary"},
		{name: "dry-run-worker", queue: map[string]any{"worker": true}, dryRun: true},
		{name: "queue-reader", queue: true},
		{name: "worker", queue: map[string]any{"worker": true}, worker: true},
		{name: "staged-worker", queue: map[string]any{"worker": true}, staged: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			compiler.settings.trialMode = test.staged
			data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{}, Tools: NewTools(map[string]any{})}
			if test.queue != nil {
				wq, err := decodeWorkQueue(nil, map[string]any{"work-queue": test.queue})
				require.NoError(t, err)
				data.Tools.WorkQueue = wq
			}
			if test.dryRun {
				data.Tools.WorkQueue = data.Tools.WorkQueue.DryRun()
			}
			before := []string{
				"      - name: Process Safe Outputs\n",
				"        env:\n",
				"          PRIVATE_TOKEN: ${{ secrets.PRIVATE_TOKEN }}\n",
			}
			order := NewStepOrderTracker()
			order.MarkAgentExecutionComplete()
			job := &Job{steps: jobsteps.LegacyText(before, nil)}
			compiler.appendFinalSafeOutputSteps(order, data, job, "")
			steps := job.stepFragments()
			content := strings.Join(steps, "")
			require.Equal(t, test.worker, order.secretRedactionAdded)
			require.Empty(t, compiler.stepOrderTracker.steps)
			require.NotContains(t, content, "/tmp/gh-aw/claims/*/delivery-receipt.json")
			if test.worker {
				require.Contains(t, content, "/tmp/gh-aw/claims/*/safe-output-items.jsonl")
				require.Contains(t, content, "/tmp/gh-aw/claims/*/safe-output-executions.jsonl")
				require.Contains(t, content, "/tmp/gh-aw/claims/*/temporary-id-map.json")
				require.Contains(t, content, "/tmp/gh-aw/claims/*/safe-output-errors.json")
				require.Contains(t, content, "/tmp/gh-aw/claims/*/claim-delivery-errors.json")
				require.Contains(t, content, "id: redact_secrets")
				require.Contains(t, content, "steps.redact_secrets.outcome == 'success'")
				require.Contains(t, content, "SECRET_PRIVATE_TOKEN: ${{ secrets.PRIVATE_TOKEN }}")
				require.Contains(t, content, "retention-days: ${{ job.status == 'failure' && 7 || 1 }}")
				require.Less(t, strings.Index(content, "id: redact_secrets"), strings.Index(content, "Upload Safe Outputs Items"))
			} else {
				require.NotContains(t, content, "/claims/")
				require.NotContains(t, content, "redact_secrets")
				require.NotContains(t, content, "retention-days:")
			}
		})
	}
}

func TestClaimDiagnosticRetentionPreservesRepositoryOverrides(t *testing.T) {
	for _, test := range []struct {
		name   string
		config *RepoConfig
		want   any
	}{
		{name: "default", want: "${{ vars.GH_AW_DEFAULT_ARTIFACT_RETENTION_DAYS || (job.status == 'failure' && 7 || 1) }}"},
		{name: "repository", config: &RepoConfig{ArtifactRetentionDays: new(TemplatableInt32("14"))}, want: 14},
	} {
		t.Run(test.name, func(t *testing.T) {
			steps := buildSafeOutputManifestUploadStep("", func(action string) string {
				return action + "@v4"
			}, true, &WorkflowData{}, true)
			output, err := applyArtifactRetention("jobs:\n  test:\n    steps:\n"+renderedSharedSteps(steps), test.config)
			require.NoError(t, err)
			uploads := retentionTestSteps(t, output)
			require.Len(t, uploads, 1)
			assert.EqualValues(t, test.want, uploads[0]["with"].(map[string]any)["retention-days"])
			assert.Contains(t, output, "steps.redact_secrets.outcome == 'success'")
			assert.Contains(t, output, "/tmp/gh-aw/claims/*/claim-delivery-errors.json")
		})
	}
}

func TestSafeOutputsPRCheckoutGlobalAppTokenScoping(t *testing.T) {
	app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}"}
	const appToken = "token: ${{ steps.safe-outputs-app-token.outputs.token }}"

	t.Run("ignore-if-missing keeps fallback expression", func(t *testing.T) {
		ignoring := *app
		ignoring.IgnoreIfMissing = true
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{GitHubApp: &ignoring, CreatePullRequests: &CreatePullRequestsConfig{}}}
		steps := strings.Join(newJobBuilderCompiler().buildSharedPRCheckoutSteps(data), "")
		assert.Contains(t, steps, "token: ${{ steps.safe-outputs-app-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}")
	})

	t.Run("per-handler app keeps static default checkout token", func(t *testing.T) {
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          app,
			CreateIssues:       &CreateIssuesConfig{},
			CreatePullRequests: &CreatePullRequestsConfig{BaseSafeOutputConfig: BaseSafeOutputConfig{GitHubApp: app}},
		}}
		steps := strings.Join(newJobBuilderCompiler().buildSharedPRCheckoutSteps(data), "")
		assert.NotContains(t, steps, appToken)
	})

	t.Run("additional checkouts keep static credentials", func(t *testing.T) {
		data := &WorkflowData{
			SafeOutputs: &SafeOutputsConfig{GitHubApp: app, CreatePullRequests: &CreatePullRequestsConfig{}},
			Checkout: checkoutslice.Resolved{Entries: []*CheckoutConfig{
				{Repository: "org/static", Path: "./static"},
			}},
		}
		steps := strings.Join(newJobBuilderCompiler().buildSharedPRCheckoutSteps(data), "")
		assert.Equal(t, 1, strings.Count(steps, appToken), "only the default checkout persists the App token")
	})

	t.Run("target repo in another org keeps static default checkout token", func(t *testing.T) {
		data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          app,
			CreatePullRequests: &CreatePullRequestsConfig{TargetRepoSlug: "OrgB/target"},
		}}
		steps := strings.Join(newJobBuilderCompiler().buildSharedPRCheckoutSteps(data), "")
		assert.NotContains(t, steps, appToken)
	})
}

func TestSafeOutputsTokenOrder(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		mode                                ActionMode
		push, broker, staging, masks, queue bool
	}{
		{name: "create PR", mode: ActionModeRelease},
		{name: "create PR with staging", mode: ActionModeDev, staging: true, masks: true},
		{name: "brokered push with staging", mode: ActionModeRelease, push: true, broker: true, staging: true},
		{name: "push without controls", mode: ActionModeScript, push: true, queue: true, masks: true},
		{name: "brokered PR without controls", mode: ActionModeAction, broker: true, queue: true, staging: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			compiler.settings.actionMode = tc.mode
			outputs := &SafeOutputsConfig{TokenBroker: tc.broker}
			data := &WorkflowData{DisplayName: "Test Workflow", SafeOutputs: outputs}
			if !tc.broker {
				outputs.GitHubApp = &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}"}
			}
			if tc.push {
				outputs.PushToPullRequestBranch = &PushToPullRequestBranchConfig{}
			} else {
				outputs.CreatePullRequests = &CreatePullRequestsConfig{}
			}
			if tc.queue {
				data.Tools = &ToolsConfig{WorkQueue: workQueueWorkerSlice()}
			}
			if tc.staging {
				outputs.UploadArtifact = &UploadArtifactConfig{}
			}
			if tc.masks {
				data.Env.YAML = `"env":
  OTEL_EXPORTER_OTLP_HEADERS: "Authorization=******"
  GH_AW_OTLP_ATTRIBUTES: "{\"service.name\":\"test\"}"`
			}
			job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, string(constants.AgentJobName), "test.md")
			require.NoError(t, err)
			require.NotNil(t, job)
			steps := parseGeneratedSteps(t, strings.Join(job.stepFragments(), ""))
			index := func(field, value string) int {
				return authorizationExecutorStepIndex(t, steps, field, value)
			}
			download := index("id", "setup-agent-output-env")
			patch := index("name", "Download patch artifact")
			mint := index("id", "safe-outputs-app-token")
			checkout := index("name", "Checkout repository (gh-aw default)")
			assert.Less(t, download, patch)
			assert.Less(t, patch, mint)
			assert.Less(t, mint, checkout)
			if tc.masks {
				assert.Less(t, index("name", "Mask OTLP telemetry headers"), download)
				assert.Less(t, index("name", "Mask OTLP custom attribute values"), download)
			}
			if tc.staging {
				assert.Less(t, checkout, index("name", "Download upload-artifact staging"))
			}
			for _, step := range steps {
				assert.NotEqual(t, "work_queue_controls", step["id"])
			}
		})
	}
}

func TestWorkQueueSafeOutputsPRCheckoutFollowsAppToken(t *testing.T) {
	compiler := newJobBuilderCompiler()
	data := &WorkflowData{
		DisplayName: "Test Workflow",
		SafeOutputs: &SafeOutputsConfig{
			GitHubApp:          &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}"},
			CreatePullRequests: &CreatePullRequestsConfig{},
		},
		Tools: &ToolsConfig{WorkQueue: workQueueWorkerPolicySlice()},
	}
	data.Tools.WorkQueue.Config.Issues = &workqueue.IssuesSettings{Label: "work"}
	data.SafeOutputs.UploadArtifact = &UploadArtifactConfig{}
	job, _, err := compiler.buildConsolidatedSafeOutputsJob(data, string(constants.AgentJobName), "test.md")
	require.NoError(t, err)
	require.NotNil(t, job)
	steps := parseGeneratedSteps(t, strings.Join(job.stepFragments(), ""))
	projector := authorizationExecutorStepIndex(t, steps, "id", "work-queue-projector-token")
	mint := authorizationExecutorStepIndex(t, steps, "id", "safe-outputs-app-token")
	controls := authorizationExecutorStepIndex(t, steps, "id", "work_queue_controls")
	checkout := authorizationExecutorStepIndex(t, steps, "name", "Checkout repository (gh-aw default)")
	finish := authorizationExecutorStepIndex(t, steps, "id", "work_queue_finish")
	assert.Less(t, projector, mint)
	assert.Less(t, mint, controls)
	assert.Less(t, controls, checkout)
	assert.Less(t, checkout, finish)
}
