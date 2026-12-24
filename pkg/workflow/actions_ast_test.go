package workflow

import (
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActionsASTMixedAgentReaders(t *testing.T) {
	const first = "      - name: Setup\n        run: echo setup\n"
	const last = "      - name: Deploy\n        run: echo done\n"
	const middle = "      - name: Deploy\n        id: deploy\n        uses: actions/checkout@v4\n        env:\n          KEY: ${{ secrets.DEPLOY_KEY }}\n        with:\n          token: ${{ secrets[inputs.key] }}\n"
	input := actions.ActionStep{StepOptions: actions.StepOptions{ID: "deploy", Name: "Deploy"}, Uses: "actions/checkout@v4"}
	input.SetEnv("KEY", actions.Secret("DEPLOY_KEY"))
	input.SetWith("token", actions.Context("secrets[inputs.key]"))
	result := agentResult{insertions: []agentInsertion{{name: "checkout", offset: len(first), steps: jobsteps.Generated(input, &jobsteps.GeneratedOptions{Checkout: true})}}}
	legacy := jobsteps.LegacyText([]string{first, middle, last}, &jobsteps.Legacy{Checkouts: []jobsteps.CheckoutStart{{Fragment: 1}}})
	require.Equal(t, legacy.Secrets(), result.secrets(first+last))
	var capture strings.Builder
	generateProtectedSessionCaptureEnv(&capture, &WorkflowData{}, &result)
	require.Contains(t, capture.String(), "SECRET_DEPLOY_KEY: ${{ secrets.DEPLOY_KEY }}")
	mixed := jobsteps.LegacyText([]string{first, last}, &jobsteps.Legacy{Slots: result.stepSlots(0)})
	require.NoError(t, result.fillSteps(&mixed))
	for _, list := range []jobsteps.List{legacy, mixed} {
		require.Equal(t, legacy.Secrets(), list.Secrets())
		require.ElementsMatch(t, legacy.InterpolationReferences(), list.InterpolationReferences())
		name, a, b := list.DuplicateName()
		require.Equal(t, "Deploy", name)
		require.Equal(t, 1, a)
		require.Equal(t, 2, b)
		jm := NewJobManager()
		require.NoError(t, jm.AddJob(&Job{Name: "agent", RunsOn: "runs-on: ubuntu-latest", steps: list}))
		require.NoError(t, jm.resolveActions())
		job, _ := jm.GetJob("agent")
		var out strings.Builder
		origins := make([]int, job.steps.Len())
		require.NoError(t, job.steps.WriteWithOrigins(&out, origins))
		require.Equal(t, []int{0, 3, 0}, origins)
		require.Contains(t, out.String(), "id: deploy")
	}
}

func TestActionsASTAgentInsertionPreservesFragmentDiagnostics(t *testing.T) {
	const first = "      - name: Setup\n        run: echo setup\n"
	const last = "      - name: Deploy\n        run: echo done\n"
	input := actions.RunStep{StepOptions: actions.StepOptions{Name: "Deploy"}, Run: "echo middle"}
	result := agentResult{insertions: []agentInsertion{{name: "middle", offset: len(first), steps: jobsteps.Generated(input, nil)}}}
	list := jobsteps.LegacyText([]string{first + last}, &jobsteps.Legacy{Slots: result.stepSlots(0)})
	require.NoError(t, result.fillSteps(&list))
	name, _, _ := list.DuplicateName()
	require.Empty(t, name)
}

func TestActionsASTPendingTokenValidation(t *testing.T) {
	const token = "${{ steps.mint.outputs.token }}"
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{GitHubToken: token}}
	mint := actions.ActionStep{StepOptions: actions.StepOptions{ID: "mint"}, Uses: "octo-sts/action@v1"}
	consumer := actions.RunStep{Run: "echo ok"}
	consumer.SetEnv("TOKEN", actions.OutputRef{Job: "build", Step: "mint", Name: "token"})
	jm := NewJobManager()
	job := &Job{Name: "build", Actions: &actions.Job{Steps: []actions.Step{consumer}}}
	require.NoError(t, jm.AddJob(job))
	require.ErrorContains(t, jm.validateSafeOutputStepTokenReferences(data.SafeOutputs), "has no step")
	job.Actions.Steps = []actions.Step{consumer, mint}
	require.ErrorContains(t, jm.validateSafeOutputStepTokenReferences(data.SafeOutputs), "after the first step")
	job.Actions.Steps = []actions.Step{mint, consumer}
	require.NoError(t, jm.validateSafeOutputStepTokenReferences(data.SafeOutputs))
	consumer.SetEnv("TOKEN", actions.OutputRef{Job: "other", Step: "mint", Name: "token"})
	job.Actions.Steps = []actions.Step{consumer}
	require.NoError(t, jm.validateSafeOutputStepTokenReferences(data.SafeOutputs))
}

func TestActionsASTCoincidentSlotsAndEarlyEnv(t *testing.T) {
	input := actions.RunStep{StepOptions: actions.StepOptions{ID: "prepare"}, Run: "echo second"}
	input.SetEnv("EXISTING", actions.Literal("existing"))
	var list jobsteps.List
	list.Reserve(jobsteps.Slot{Name: "first"}, jobsteps.Slot{Steps: []actions.Step{input}})
	require.NoError(t, list.Fill("build", "first", jobsteps.Generated(actions.RunStep{Run: "echo first"}, nil)))
	require.NoError(t, list.FillEnv("prepare", jobsteps.EnvEntry{StepID: "prepare", Key: "TIME", Value: "12"}, assert.AnError, assert.AnError))
	require.NoError(t, list.Lower("build", nil, &actions.Workflow{}, renderGeneratedStep))
	parts := (&Job{steps: list}).stepFragments()
	require.Contains(t, parts[0], "echo first")
	require.Contains(t, parts[1], `TIME: "12"`)
	require.NotContains(t, input.Env, "TIME")
}

func TestActionsASTMixedTokenReaders(t *testing.T) {
	const fallback = "${{ secrets.GITHUB_TOKEN }}"
	const mint = "      - id: create-token\n        uses: actions/create-github-app-token@v3\n"
	const consumer = "      - id: prepare\n        run: echo ok\n        env:\n          TOKEN: " + fallback + "\n          OTHER: " + fallback + "\n"
	token := jobsteps.TokenField{Fallback: fallback, Minted: combineTokenExpressions(mintedToken, fallback)}
	token.Offset = strings.Index(consumer, fallback)
	legacy := jobsteps.LegacyText([]string{consumer}, &jobsteps.Legacy{Tokens: []jobsteps.TokenField{token}, Slots: []jobsteps.Slot{{Name: "prepare"}}})
	input := actions.RunStep{StepOptions: actions.StepOptions{ID: "prepare"}, Run: "echo ok"}
	input.SetEnv("TOKEN", actions.Literal(fallback))
	input.SetEnv("OTHER", actions.Literal(fallback))
	typed := jobsteps.Generated(input, &jobsteps.GeneratedOptions{Tokens: map[string]jobsteps.TokenField{"TOKEN": token}})
	for _, structured := range []bool{false, true} {
		var list jobsteps.List
		if structured {
			list.Reserve(jobsteps.Slot{Name: "mint", Steps: []actions.Step{actions.ActionStep{StepOptions: actions.StepOptions{ID: "create-token"}, Uses: "actions/create-github-app-token@v3"}}})
			list.Append(typed)
		} else {
			list.Append(jobsteps.LegacyText([]string{mint}, nil))
			list.Append(legacy)
		}
		jm := NewJobManager()
		require.NoError(t, jm.AddJob(&Job{Name: "build", RunsOn: "runs-on: ubuntu-latest", steps: list}))
		require.NoError(t, jm.resolveActions())
		require.NoError(t, jm.wireCreateTokenJobs(nil))
		job, _ := jm.GetJob("build")
		require.Contains(t, job.Permissions.RenderToYAML(), "id-token: write")
		require.Equal(t, []jobsteps.TokenUse{{ID: "create-token", Declared: true, DeclaredBeforeUse: true}}, slices.Collect(job.steps.TokenUses([]string{"create-token"})))
		entry := jobsteps.EnvEntry{StepID: "prepare", Key: "TIME", Value: "12", LegacyValue: `"12"`, Before: "OTHER"}
		require.NoError(t, job.steps.FillEnv("prepare", entry, assert.AnError, assert.AnError))
		require.Contains(t, strings.Join(job.stepFragments(), ""), "TOKEN: "+token.Minted+"\n          TIME: \"12\"\n          OTHER: "+fallback)
	}
}

func TestActionsASTGeneratedStepFormat(t *testing.T) {
	// Fragments from ab-testing-advisor, api-consumption-report and purelock.
	cache := actions.RunStep{
		StepOptions: actions.StepOptions{Name: "Create cache-memory directory", Comment: "Cache memory file share configuration from frontmatter processed below"},
		Run:         `bash "${RUNNER_TEMP}/gh-aw/actions/create_cache_memory_dir.sh"`,
	}
	uv := actions.ActionStep{
		StepOptions: actions.StepOptions{Name: "Setup uv", Before: map[string]string{"uses": "zizmor: ignore[github_action_from_unverified_creator_used]"}},
		Uses:        "astral-sh/setup-uv@2a39bcff78b189a5800d31cfcf0205c7a3e8381e # v10.4.1",
	}
	uv.SetWith("enable-cache", actions.Boolean(false))
	coverage := actions.ActionStep{
		StepOptions: actions.StepOptions{Name: "Upload code coverage report", ID: "upload_code_coverage",
			Before: map[string]string{"with.wait-for-processing-timeout": "Timeout is in seconds; 160 matches actions/upload-code-coverage's documented default."}},
		Uses: "actions/upload-code-coverage@2b21a77928be8d5168c2b9581a67f2adbebacc52 # v1.4.4",
	}
	coverage.SetWith("file", actions.Literal("/tmp/gh-aw/upload-code-coverage/${{ needs.safe_outputs.outputs.upload_code_coverage_file }}"))
	coverage.SetWith("language", actions.Context("needs.safe_outputs.outputs.upload_code_coverage_language"))
	coverage.SetWith("label", actions.Context("needs.safe_outputs.outputs.upload_code_coverage_label"))
	coverage.SetWith("fail-on-error", actions.Boolean(true))
	coverage.SetWith("wait-for-processing-timeout", actions.Number(160))
	coverage.SetWith("token", actions.Context("secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN"))
	host := actions.RunStep{
		StepOptions: actions.StepOptions{Name: "Configure GH_HOST for enterprise compatibility", ID: "ghes-host-config"},
		Shell:       "bash", RunComment: "zizmor: ignore[github-env] - GITHUB_SERVER_URL is set by GitHub Actions, not user input.",
		Run: `# Derive GH_HOST from GITHUB_SERVER_URL so the gh CLI targets the correct
# GitHub instance (GHES/GHEC). On github.com this is a harmless no-op.
GH_HOST="${GITHUB_SERVER_URL#https://}"
GH_HOST="${GH_HOST#http://}"
echo "GH_HOST=${GH_HOST}" >> "$GITHUB_ENV"
`,
	}
	var list jobsteps.List
	require.NoError(t, list.Lower("build", []actions.Step{cache, uv, coverage, host}, &actions.Workflow{}, renderGeneratedStep))
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	require.Equal(t, `      # Cache memory file share configuration from frontmatter processed below
      - name: Create cache-memory directory
        run: bash "${RUNNER_TEMP}/gh-aw/actions/create_cache_memory_dir.sh"
      - name: Setup uv
        # zizmor: ignore[github_action_from_unverified_creator_used]
        uses: astral-sh/setup-uv@2a39bcff78b189a5800d31cfcf0205c7a3e8381e # v10.4.1
        with:
          enable-cache: false
      - name: Upload code coverage report
        id: upload_code_coverage
        uses: actions/upload-code-coverage@2b21a77928be8d5168c2b9581a67f2adbebacc52 # v1.4.4
        with:
          file: /tmp/gh-aw/upload-code-coverage/${{ needs.safe_outputs.outputs.upload_code_coverage_file }}
          language: ${{ needs.safe_outputs.outputs.upload_code_coverage_language }}
          label: ${{ needs.safe_outputs.outputs.upload_code_coverage_label }}
          fail-on-error: true
          # Timeout is in seconds; 160 matches actions/upload-code-coverage's documented default.
          wait-for-processing-timeout: 160
          token: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
      - name: Configure GH_HOST for enterprise compatibility
        id: ghes-host-config
        shell: bash
        run: | # zizmor: ignore[github-env] - GITHUB_SERVER_URL is set by GitHub Actions, not user input.
          # Derive GH_HOST from GITHUB_SERVER_URL so the gh CLI targets the correct
          # GitHub instance (GHES/GHEC). On github.com this is a harmless no-op.
          GH_HOST="${GITHUB_SERVER_URL#https://}"
          GH_HOST="${GH_HOST#http://}"
          echo "GH_HOST=${GH_HOST}" >> "$GITHUB_ENV"
`, out.String())
}

func TestActionsASTGitHubScript(t *testing.T) {
	step := actions.GitHubScript("actions/github-script@v9", "const url = process.env.GH_AW_DEFAULT_ADMISSION_URL\n\ncore.info(url)\n")
	step.If = actions.Context("vars.GH_AW_DEFAULT_ADMISSION_URL != ''")
	step.SetEnv("GH_AW_DEFAULT_ADMISSION_URL", actions.Variable("GH_AW_DEFAULT_ADMISSION_URL"))
	step.SetEnv("GH_AW_DEFAULT_ADMISSION_AUDIENCE", actions.Variable("GH_AW_DEFAULT_ADMISSION_AUDIENCE"))
	step.SetEnv("ENGINE", actions.Literal("codex"))
	step.Before = map[string]string{"env.ENGINE": "Engine\nrun: not a field"}
	var list jobsteps.List
	require.NoError(t, list.Lower("build", []actions.Step{step}, &actions.Workflow{}, renderGeneratedStep))
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	require.Equal(t, `      - if: vars.GH_AW_DEFAULT_ADMISSION_URL != ''
        uses: actions/github-script@v9
        env:
          GH_AW_DEFAULT_ADMISSION_URL: ${{ vars.GH_AW_DEFAULT_ADMISSION_URL }}
          GH_AW_DEFAULT_ADMISSION_AUDIENCE: ${{ vars.GH_AW_DEFAULT_ADMISSION_AUDIENCE }}
          # Engine
          # run: not a field
          ENGINE: "codex"
        with:
          script: |
            const url = process.env.GH_AW_DEFAULT_ADMISSION_URL

            core.info(url)
`, out.String())
	step.SetWith("script", actions.Literal("core.info('${{ github.actor }}')"))
	require.ErrorContains(t, list.Lower("build", []actions.Step{step}, &actions.Workflow{}, renderGeneratedStep), "through env")
}

func TestActionsASTDerivesAndLowers(t *testing.T) {
	jm := NewJobManager()
	require.NoError(t, jm.AddJob(&Job{
		Name: "setup", RunsOn: "runs-on: ubuntu-latest",
		steps: jobsteps.LegacyText([]string{"      - name: Existing step\n        run: echo unchanged # keep comment\n"}, nil),
		Actions: &actions.Job{Steps: []actions.Step{actions.RunStep{
			StepOptions: actions.StepOptions{ID: "produce", Outputs: []actions.OutputDecl{{Name: "value"}}},
			Run:         "echo 'value=ready' >> \"$GITHUB_OUTPUT\"",
		}}},
	}))
	require.NoError(t, jm.AddJob(&Job{
		Name: "agent", RunsOn: "runs-on: ubuntu-latest",
		Actions: &actions.Job{Steps: []actions.Step{actions.ActionStep{
			StepOptions: actions.StepOptions{
				Name: "Consume",
				Env: map[string]actions.Expression{
					"VALUE": actions.OutputRef{Job: "setup", Step: "produce", Name: "value"},
				},
			},
			Uses: "owner/action@sha # v1",
		}}},
	}))
	require.NoError(t, jm.resolveActions())
	agent, _ := jm.GetJob("agent")
	assert.Equal(t, []string{"setup"}, agent.Needs)
	setup, _ := jm.GetJob("setup")
	assert.Equal(t, `"${{ steps.produce.outputs.value }}"`, setup.Outputs["aw_7_produce_value"])
	content := renderActionsASTJobs(jm)
	assert.Contains(t, content, "echo unchanged # keep comment")
	assert.Contains(t, content, "${{ needs.setup.outputs.aw_7_produce_value }}")
	assert.Contains(t, content, "uses: owner/action@sha # v1")
	require.NoError(t, jm.resolveActions())
	assert.Equal(t, content, renderActionsASTJobs(jm), "lowering is idempotent")
}

func TestActionsASTOrderedStepSlots(t *testing.T) {
	jm := NewJobManager()
	job := &Job{
		Name: "build", RunsOn: "runs-on: ubuntu-latest",
		steps: jobsteps.LegacyText([]string{"      - name: Legacy\n", "        run: echo one # keep\n", "      - run: echo two\n"}, &jobsteps.Legacy{Slots: []jobsteps.Slot{
			{Name: "start", Steps: []actions.Step{actions.RunStep{Run: "echo first"}}},
			{Name: "middle", Before: 2, Steps: []actions.Step{actions.RunStep{Run: "echo a"}, actions.RunStep{Run: "echo b"}}},
		}}),

		Actions: &actions.Job{Steps: []actions.Step{actions.RunStep{Run: "echo last"}}},
	}
	require.NoError(t, jm.AddJob(job))
	require.NoError(t, jm.resolveActions())
	got, _ := jm.GetJob("build")
	require.Equal(t, "      - run: echo first\n      - name: Legacy\n        run: echo one # keep\n"+
		"      - run: echo a\n      - run: echo b\n      - run: echo two\n      - run: echo last\n", strings.Join(got.stepFragments(), ""))
	require.NoError(t, jm.resolveActions())
	again, _ := jm.GetJob("build")
	require.Equal(t, got.stepFragments(), again.stepFragments())
}

func TestActionsASTSlotsPreserveLegacyAliases(t *testing.T) {
	for _, tc := range []struct {
		name   string
		steps  []actions.Step
		middle string
	}{
		{name: "empty"},
		{name: "populated", steps: []actions.Step{actions.RunStep{Run: "echo middle"}}, middle: "      - run: echo middle\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jm := NewJobManager()
			require.NoError(t, jm.AddJob(&Job{
				Name: "build", RunsOn: "runs-on: ubuntu-latest",
				steps:   jobsteps.LegacyText([]string{"      - run: &script echo ready\n", "      - run: *script\n"}, &jobsteps.Legacy{Slots: []jobsteps.Slot{{Name: "middle", Before: 1, Steps: tc.steps}}}),
				Actions: &actions.Job{Steps: []actions.Step{actions.RunStep{Run: "echo last"}}},
			}))
			require.NoError(t, jm.resolveActions())
			job, _ := jm.GetJob("build")
			require.Equal(t, "      - run: &script echo ready\n"+tc.middle+"      - run: *script\n      - run: echo last\n", strings.Join(job.stepFragments(), ""))
		})
	}
}

func TestActionsASTRejectsSlotInsideLegacyStep(t *testing.T) {
	jm := NewJobManager()
	require.NoError(t, jm.AddJob(&Job{
		Name: "build", RunsOn: "runs-on: ubuntu-latest",
		steps: jobsteps.LegacyText([]string{"      - name: Legacy\n", "        run: echo one\n      - run: echo two\n"}, &jobsteps.Legacy{Slots: []jobsteps.Slot{{Name: "middle", Before: 1, Steps: []actions.Step{actions.RunStep{Run: "echo middle"}}}}}),
	}))
	require.ErrorContains(t, jm.resolveActions(), `invalid legacy steps after the last slot`)
}

func TestActionsASTStepSlotRejectsForwardReference(t *testing.T) {
	jm := NewJobManager()
	consumer := actions.RunStep{Run: "echo ok", StepOptions: actions.StepOptions{
		Env: map[string]actions.Expression{"VALUE": actions.OutputRef{Job: "build", Step: "producer", Name: "value"}},
	}}
	producer := actions.RunStep{Run: "echo ready", StepOptions: actions.StepOptions{
		ID: "producer", Outputs: []actions.OutputDecl{{Name: "value"}},
	}}
	require.NoError(t, jm.AddJob(&Job{
		Name: "build", RunsOn: "runs-on: ubuntu-latest", steps: jobsteps.LegacyText([]string{"      - run: echo legacy\n"}, &jobsteps.Legacy{Slots: []jobsteps.Slot{
			{Name: "before", Steps: []actions.Step{consumer}},
			{Name: "after", Before: 1, Steps: []actions.Step{producer}},
		}}),
	}))
	require.ErrorContains(t, jm.resolveActions(), "before it runs")
}

func TestActionsASTLegacyOutputAndCondition(t *testing.T) {
	jm := NewJobManager()
	require.NoError(t, jm.AddJob(&Job{Name: "safe_outputs", Outputs: map[string]string{
		"worker": "${{ steps.process.outputs.worker }}",
	}}))
	require.NoError(t, jm.AddJob(&Job{
		Name: "call_worker", Uses: "./.github/workflows/worker.yml",
		Actions: &actions.Job{If: actions.Binary{
			Left:     actions.OutputRef{Job: "safe_outputs", Name: "worker"},
			Operator: "==", Right: actions.Literal("worker"),
		}},
	}))
	require.NoError(t, jm.resolveActions())
	job, _ := jm.GetJob("call_worker")
	assert.Equal(t, []string{"safe_outputs"}, job.Needs)
	assert.Equal(t, "${{ (needs.safe_outputs.outputs.worker == 'worker') }}", job.If)
}

func TestActionsASTSerializesConditionsAsSafeYAMLScalars(t *testing.T) {
	tests := []struct {
		name      string
		condition actions.Expression
	}{
		{
			name: "colon literal",
			condition: actions.Binary{
				Left: actions.Literal("build: release"), Operator: "==",
				Right: actions.Literal("build: release"),
			},
		},
		{
			name: "hash literal",
			condition: actions.Binary{
				Left: actions.Literal("value # comment"), Operator: "==",
				Right: actions.Literal("value # comment"),
			},
		},
		{
			name: "long false condition",
			condition: actions.Binary{
				Left: actions.Binary{
					Left: actions.Literal(strings.Repeat("worker", 22)), Operator: "==",
					Right: actions.Literal("selected"),
				},
				Operator: "&&", Right: actions.Boolean(false),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jm := NewJobManager()
			require.NoError(t, jm.AddJob(&Job{
				Name: "call", Uses: "./worker.yml", SecretsInherit: true,
				Actions: &actions.Job{If: tt.condition},
			}))
			require.NoError(t, jm.resolveActions())
			job, _ := jm.GetJob("call")

			content := renderActionsASTJobs(jm)
			var parsed struct {
				Jobs map[string]struct {
					If string `yaml:"if"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(content), &parsed))
			assert.Equal(t, job.If, parsed.Jobs["call"].If)
			assert.NotContains(t, parsed.Jobs["call"].If, "\n")
		})
	}
}

func TestActionsASTFailureIsAtomic(t *testing.T) {
	jm := NewJobManager()
	original := &Job{Name: "build", Actions: &actions.Job{
		Steps: []actions.Step{actions.RunStep{Run: "echo first"}, actions.ActionStep{}},
	}}
	require.NoError(t, jm.AddJob(original))
	require.ErrorContains(t, jm.resolveActions(), "nonempty uses")
	current, _ := jm.GetJob("build")
	assert.Same(t, original, current)
	assert.Empty(t, current.stepFragments())
	assert.NotNil(t, current.Actions)
}

func TestActionsASTPreservesLegacyYAML(t *testing.T) {
	jm := NewJobManager()
	require.NoError(t, jm.AddJob(&Job{
		Name: "build", RunsOn: "runs-on: ubuntu-latest",
		steps:   jobsteps.LegacyText([]string{"      - run: echo test # comment\n"}, nil),
		Outputs: map[string]string{"value": "${{ steps.build.outputs.value }}"},
	}))
	before := renderActionsASTJobs(jm)
	require.NoError(t, jm.resolveActions())
	assert.Equal(t, before, renderActionsASTJobs(jm))
}

func TestActionsASTQuotesValuesAndCollectsSecrets(t *testing.T) {
	jm := NewJobManager()
	require.NoError(t, jm.AddJob(&Job{Name: "build", RunsOn: "runs-on: ubuntu-latest", Actions: &actions.Job{
		Env: map[string]actions.Expression{
			"MULTILINE": actions.Literal("one\ntwo\n"),
			"BOOLEAN":   actions.Literal("true"),
			"TOKEN":     actions.Secret("API_TOKEN"),
			"MESSAGE":   actions.Concat(actions.Literal("key: value # not a comment"), actions.Variable("NAME")),
		},
		Outputs: map[actions.OutputName]actions.Expression{
			"message": actions.Literal("key: value\nand more"),
		},
		Steps: []actions.Step{actions.RunStep{Run: "echo test"}},
	}}))
	require.NoError(t, jm.resolveActions())
	content := renderActionsASTJobs(jm)
	var parsed struct {
		Jobs map[string]struct {
			Env     map[string]string `yaml:"env"`
			Outputs map[string]string `yaml:"outputs"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(content), &parsed))
	require.Contains(t, parsed.Jobs, "build")
	assert.Equal(t, "one\ntwo\n", parsed.Jobs["build"].Env["MULTILINE"])
	assert.Equal(t, "true", parsed.Jobs["build"].Env["BOOLEAN"])
	assert.Equal(t, "${{ secrets.API_TOKEN }}", parsed.Jobs["build"].Env["TOKEN"])
	assert.Equal(t, "key: value\nand more", parsed.Jobs["build"].Outputs["message"])
	assert.Contains(t, CollectSecretReferences(content), "API_TOKEN")
}

func TestActionsASTRejectsConflictingContributions(t *testing.T) {
	tests := []struct {
		name string
		job  *Job
		want string
	}{
		{"id", &Job{Name: "build", Actions: &actions.Job{ID: "other"}}, "does not match"},
		{"native field", &Job{Name: "build", Actions: &actions.Job{RunsOn: "ubuntu-latest"}}, "enclosing job"},
		{"condition", &Job{Name: "build", If: "always()", Actions: &actions.Job{If: actions.Boolean(true)}}, "both a legacy and typed job condition"},
		{"env", &Job{Name: "build", Env: map[string]string{"VALUE": "existing"}, Actions: &actions.Job{
			Env: map[string]actions.Expression{"VALUE": actions.Literal("typed")},
		}}, "both a legacy and typed environment"},
		{"output", &Job{Name: "build", Outputs: map[string]string{"value": "existing"}, Actions: &actions.Job{
			Outputs: map[actions.OutputName]actions.Expression{"value": actions.Literal("typed")},
		}}, "both legacy and typed output"},
		{"reusable env", &Job{Name: "build", Uses: "./worker.yml", Actions: &actions.Job{
			Env: map[string]actions.Expression{"VALUE": actions.Literal("typed")},
		}}, "cannot declare typed steps, env, or outputs"},
		{"reusable step", &Job{Name: "build", Uses: "./worker.yml", Actions: &actions.Job{
			Steps: []actions.Step{actions.RunStep{Run: "echo test"}},
		}}, "cannot declare typed steps, env, or outputs"},
		{"reusable output", &Job{Name: "build", Uses: "./worker.yml", Actions: &actions.Job{
			Outputs: map[actions.OutputName]actions.Expression{"result": actions.Literal("ready")},
		}}, "cannot declare typed steps, env, or outputs"},
		{"runner missing runs-on", &Job{Name: "build", Actions: &actions.Job{
			Steps: []actions.Step{actions.RunStep{Run: "echo test"}},
		}}, "runner job requires runs-on"},
		{"reusable with runs-on", &Job{Name: "build", Uses: "./worker.yml", RunsOn: "runs-on: ubuntu-latest",
			Actions: &actions.Job{If: actions.Boolean(true)}}, "reusable workflow job cannot declare runner properties"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jm := NewJobManager()
			require.NoError(t, jm.AddJob(tt.job))
			require.ErrorContains(t, jm.resolveActions(), tt.want)
		})
	}
}

func renderActionsASTJobs(jm *JobManager) string {
	var b strings.Builder
	jm.WriteJobsYAML(&b)
	return b.String()
}
