//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func TestExperimentsBrokerCompiledWorkflow(t *testing.T) {
	for _, tc := range []struct {
		name     string
		storage  string
		reusable bool
		dryRun   bool
		graders  bool
		strict   bool
		noOIDC   bool
		mode     ActionMode
	}{
		{name: "broker", storage: "broker"},
		{name: "broker-reusable", storage: "broker", reusable: true},
		{name: "broker-oidc-none", storage: "broker", noOIDC: true},
		{name: "broker-reusable-oidc-none", storage: "broker", reusable: true, noOIDC: true},
		{name: "broker-custom-graders", storage: "broker", graders: true},
		{name: "broker-strict", storage: "broker", strict: true},
		{name: "broker-script-reusable", storage: "broker", reusable: true, mode: ActionModeScript},
		{name: "broker-release", storage: "broker", mode: ActionModeRelease},
		{name: "broker-dry-run", storage: "broker", dryRun: true},
		{name: "broker-reusable-dry-run", storage: "broker", reusable: true, dryRun: true},
		{name: "repo", storage: "repo"},
		{name: "cache", storage: "cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trigger := "workflow_dispatch"
			if tc.reusable {
				trigger = "workflow_call"
			}
			extra := ""
			if tc.graders {
				extra = "graders:\n  custom-count:\n    script: return 1\n"
			}
			permissions := "contents: read"
			if tc.noOIDC {
				permissions += ", id-token: none"
			}
			source := fmt.Sprintf("---\non: %s\nengine: copilot\nstrict: %t\npermissions: {%s}\nexperiments:\n  storage: %s\n  prompt:\n    variants: [control, candidate]\n    weight: [70, 30]\n%s---\nTest.\n", trigger, tc.strict, permissions, tc.storage, extra)
			compiler := NewCompiler(WithVersion("v1.0.0"), WithNoEmit(true))
			if tc.mode != "" {
				compiler.actionMode = tc.mode
			}
			compiler.dryRun = tc.dryRun
			file := filepath.Join(t.TempDir(), "broker-test.md")
			compiler.gitRoot = filepath.Dir(file)
			data, err := compiler.ParseWorkflowString(source, file)
			require.NoError(t, err)
			assert.Equal(t, experiments.StorageMode(tc.storage), data.Experiments.Storage)
			assert.NotContains(t, data.Experiments.Experiments, "storage")
			generated, err := compiler.CompileToYAML(data, file)
			require.NoError(t, err)
			var workflow struct {
				Jobs map[string]struct {
					Needs       any               `yaml:"needs"`
					If          string            `yaml:"if"`
					Permissions map[string]string `yaml:"permissions"`
					Steps       []struct {
						ID   string            `yaml:"id"`
						Name string            `yaml:"name"`
						Env  map[string]string `yaml:"env"`
						With map[string]any    `yaml:"with"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(generated), &workflow))
			activation := workflow.Jobs["activation"]
			report, hasReport := workflow.Jobs[string(constants.ReportExperimentsJobName)]
			liveBroker := tc.storage == "broker" && !tc.dryRun
			require.Equal(t, liveBroker, hasReport)
			_, hasPush := workflow.Jobs[pushExperimentsStateJobName]
			assert.Equal(t, tc.storage == "repo", hasPush)
			var pickScript string
			var pickEnv map[string]string
			for _, step := range activation.Steps {
				if step.ID == "pick-experiment" {
					pickScript, _ = step.With["script"].(string)
					pickEnv = step.Env
				}
			}
			require.NotEmpty(t, pickScript)
			assert.JSONEq(t, `{"prompt":{"variants":["control","candidate"],"weight":[70,30]}}`, pickEnv["GH_AW_EXPERIMENT_SPEC"])
			if liveBroker {
				assert.Contains(t, pickScript, "experiments_broker.cjs")
				assert.Contains(t, pickScript, "await assign({core})")
				assert.NotContains(t, pickScript, "pick_experiment.cjs")
				assert.Equal(t, "${{ secrets.GH_AW_EXPERIMENTS_BROKER_URL }}", pickEnv["GH_AW_BROKER_EXPERIMENTS_URL"])
				assert.Equal(t, "broker-test", pickEnv["GH_AW_WORKFLOW_ID"])
				assert.Equal(t, "${{ job.workflow_ref || github.workflow_ref }}", pickEnv["GH_AW_WORKFLOW_REF"])
				assert.Equal(t, experimentsCacheDir, pickEnv["GH_AW_EXPERIMENT_STATE_DIR"])
				assert.Equal(t, experimentStateFile, pickEnv["GH_AW_EXPERIMENT_STATE_FILE"])
				assert.Equal(t, "write", activation.Permissions["id-token"])
				assert.Equal(t, map[string]string{"contents": "read", "id-token": "write"}, report.Permissions)
				if tc.noOIDC {
					assert.NotEqual(t, "write", workflow.Jobs["agent"].Permissions["id-token"])
				}
				reportNeeds := parseNeedsField(report.Needs)
				assert.Contains(t, reportNeeds, "activation")
				assert.Contains(t, reportNeeds, "agent")
				assert.Contains(t, reportNeeds, "conclusion")
				assert.Equal(t, tc.graders, slices.Contains(reportNeeds, "graders"))
				assert.NotContains(t, workflow.Jobs["conclusion"].Needs, "report_experiments", "reporting must not create a dependency cycle")
				assert.Contains(t, report.If, "always()")
				assert.Contains(t, report.If, "needs.activation.outputs.experiments != ''")
				assert.Contains(t, report.If, "needs.activation.outputs.experiments != '{}'")
				assert.NotContains(t, report.If, "needs.agent.result", "an agent failure must not suppress reporting")
				reportSection := extractJobSection(generated, "report_experiments")
				for _, forbidden := range []string{"contents: write", "actions/cache", "pick_experiment.cjs", "load_experiment_state_from_repo", "push_experiment_state", "custom_graders.cjs", "COPILOT_GITHUB_TOKEN", "persist-credentials: true"} {
					assert.NotContains(t, reportSection, forbidden)
				}
				assert.Contains(t, reportSection, "await report({core})")
				assert.Contains(t, reportSection, "GH_AW_EXPERIMENT_SPEC:")
				assert.Contains(t, reportSection, "GH_AW_EXPERIMENT_RESULTS_FILE: \"/tmp/gh-aw/usage/activity/experiment-results.json\"")
				assert.Contains(t, reportSection, "GH_AW_EXPERIMENT_METADATA_FILE: \"/tmp/gh-aw/usage/aw_info.json\"")
				assert.Contains(t, reportSection, "GH_AW_EXPERIMENT_AGENT_RESULT: ${{ needs.agent.result }}")
				assert.Contains(t, reportSection, "secrets.GH_AW_EXPERIMENTS_BROKER_URL")
				artifact := "brokertest-experiment"
				activationInvocation, reportInvocation := "default", "default"
				if tc.reusable {
					artifact = experimentArtifactDownloadName(data)
					assert.Contains(t, artifact, "needs.activation.outputs")
					activationInvocation = artifactPrefixExprForActivationJob(data.Triggers.YAML)
					reportInvocation = artifactPrefixExprForDownstreamJob(data.Triggers.YAML)
					assert.Less(t, strings.Index(generated, "id: artifact-prefix"), strings.Index(generated, "id: pick-experiment"))
				}
				assert.Equal(t, activationInvocation, pickEnv["GH_AW_EXPERIMENT_INVOCATION_ID"])
				assert.True(t, containsEnvValue(reportSection, "GH_AW_EXPERIMENT_INVOCATION_ID", reportInvocation))
				assert.Contains(t, reportSection, "name: "+artifact)
				assert.Contains(t, reportSection, "name: "+artifactPrefixExprForDownstreamJob(data.Triggers.YAML)+"usage")
				assert.Equal(t, 2, strings.Count(extractJobSection(generated, "conclusion"), "/tmp/gh-aw/usage/activity/experiment-results.json"))
			} else {
				assert.Contains(t, pickScript, "pick_experiment.cjs")
				assert.NotContains(t, generated, "/experiments_broker.cjs")
				assert.NotContains(t, generated, "GH_AW_EXPERIMENTS_BROKER_URL")
				assert.NotContains(t, extractJobSection(generated, "conclusion"), "/tmp/gh-aw/usage/activity/experiment-results.json")
				if tc.storage == "broker" {
					assert.NotContains(t, activation.Permissions, "id-token", "admission=%v dryRun=%v safeOutputBroker=%v", data.Triggers.RunGating.Admission, tc.dryRun, usesTokenBrokerSafeOutputs(data.SafeOutputs))
				}
			}
			if tc.storage == "broker" {
				activationSection := extractJobSection(generated, "activation")
				for _, forbidden := range []string{"actions/cache/restore", "actions/cache/save", "load_experiment_state_from_repo.cjs", "GH_AW_EXPERIMENT_BRANCH"} {
					assert.NotContains(t, activationSection, forbidden)
				}
			}
		})
	}
}

func TestExperimentsBrokerURLAndImports(t *testing.T) {
	for _, tc := range []struct {
		name, shared, local, want string
		broker                    bool
	}{
		{name: "local", local: "storage: broker\n  broker-url: https://broker.example/assign?x=1", want: "https://broker.example/assign?x=1", broker: true},
		{name: "imported", shared: "storage: broker\n  broker-url: https://shared.example/assign", want: "https://shared.example/assign", broker: true},
		{name: "local override", shared: "storage: broker\n  broker-url: https://shared.example/assign", local: "broker-url: https://local.example/assign", want: "https://local.example/assign", broker: true},
		{name: "disabled locally", shared: "storage: broker\n  broker-url: https://shared.example/assign", local: "storage: cache"},
		{name: "non-broker import", shared: "storage: cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "workflow.md")
			if tc.shared != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nexperiments:\n  "+tc.shared+"\n---\n"), 0600))
			}
			source := "---\non: workflow_dispatch\nstrict: false\n"
			if tc.shared != "" {
				source += "imports: [shared.md]\n"
			}
			source += "experiments:\n"
			if tc.local != "" {
				source += "  " + tc.local + "\n"
			}
			source += "  prompt: [control, candidate]\n---\nTest.\n"
			compiler := NewCompiler(WithNoEmit(true))
			compiler.gitRoot = dir
			data, err := compiler.ParseWorkflowString(source, file)
			require.NoError(t, err)
			generated, err := compiler.CompileToYAML(data, file)
			require.NoError(t, err)
			require.Equal(t, tc.broker, usesExperimentsBroker(data.Experiments))
			if tc.broker {
				for _, job := range []string{"activation", "report_experiments"} {
					assert.Contains(t, extractJobSection(generated, job), `GH_AW_BROKER_EXPERIMENTS_URL: "`+tc.want+`"`)
				}
			} else {
				assert.NotContains(t, generated, "GH_AW_BROKER_EXPERIMENTS_URL")
			}
		})
	}
}

func TestExperimentsBrokerURLValidation(t *testing.T) {
	for _, value := range []string{"http://broker.example", "https://user@broker.example", "https://broker.example/#fragment", "https://broker.example/${{ github.event.issue.title }}", "https://broker.example/${{ secrets.BROKER_URL }}", "${{ secrets.BROKER_URL }}", "${{ inputs.url }}", "${{\n secrets.BROKER_URL }}", "https://broker.example/\nmalicious: value"} {
		t.Run(value, func(t *testing.T) {
			require.Error(t, experiments.ValidateBrokerURL(value))
		})
	}
	require.NoError(t, experiments.ValidateBrokerURL("https://broker.example/assign?x=1"))
}

func TestExperimentsBrokerURLRejectsSecretExpressions(t *testing.T) {
	for _, imported := range []bool{false, true} {
		t.Run(fmt.Sprintf("imported=%t", imported), func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "workflow.md")
			config := "storage: broker\n  broker-url: '${{ secrets.CUSTOM_BROKER }}'\n"
			source := "---\non: workflow_dispatch\nstrict: false\n"
			if imported {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nexperiments:\n  "+config+"---\n"), 0600))
				source += "imports: [shared.md]\nexperiments:\n"
			} else {
				source += "experiments:\n  " + config
			}
			source += "  prompt: [control, candidate]\n---\nTest.\n"
			compiler := NewCompiler(WithNoEmit(true))
			compiler.gitRoot = dir
			_, err := compiler.ParseWorkflowString(source, file)
			require.ErrorContains(t, err, "broker-url")
		})
	}
}

func TestExperimentsBrokerNestedImportPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		broker       bool
	}{
		{name: "parent endpoint wins", parent: "storage: broker\n  broker-url: https://parent.example/assign", broker: true},
		{name: "parent disables broker", parent: "storage: cache"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "nested.md"), []byte("---\nexperiments:\n  storage: broker\n  broker-url: https://nested.example/assign\n---\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "parent.md"), []byte("---\nimports: [nested.md]\nexperiments:\n  "+tc.parent+"\n---\n"), 0600))
			source := "---\non: workflow_dispatch\nstrict: false\nimports: [parent.md]\nexperiments:\n  prompt: [control, candidate]\n---\nTest.\n"
			file := filepath.Join(dir, "workflow.md")
			compiler := NewCompiler(WithNoEmit(true))
			compiler.gitRoot = dir
			data, err := compiler.ParseWorkflowString(source, file)
			require.NoError(t, err)
			generated, err := compiler.CompileToYAML(data, file)
			require.NoError(t, err)
			require.Equal(t, tc.broker, usesExperimentsBroker(data.Experiments))
			assert.NotContains(t, generated, "https://nested.example/assign")
			if tc.broker {
				assert.Contains(t, generated, "https://parent.example/assign")
			}
		})
	}
}

func TestExperimentsBrokerJobsWithoutAssignments(t *testing.T) {
	compiler := newJobBuilderCompiler()
	jobs := NewJobManager()
	data := &WorkflowData{Experiments: experiments.Config{Storage: experiments.StorageBroker}}
	assert.Empty(t, compiler.generateExperimentSteps(data))
	require.NoError(t, compiler.addReportExperimentsJob(jobs, data))
	_, exists := jobs.GetJob(string(constants.ReportExperimentsJobName))
	assert.False(t, exists)
	data.Experiments.Experiments = map[string]*ExperimentConfig{"prompt": {Variants: []string{"control", "candidate"}}}
	require.ErrorContains(t, compiler.addReportExperimentsJob(jobs, data), "requires a conclusion job")
	require.NoError(t, jobs.AddJob(&Job{Name: "conclusion", steps: jobsteps.LegacyText([]string{"      - run: echo conclusion\n"}, nil)}))
	require.ErrorContains(t, compiler.addReportExperimentsJob(jobs, data), "requires an agent job")
	name, err := compiler.buildPushExperimentsStateJobWrapper(jobs, data)
	require.NoError(t, err)
	assert.Empty(t, name, "broker storage must not produce a git persistence job")
	job, err := compiler.buildPushExperimentsStateJob(data)
	require.NoError(t, err)
	assert.Nil(t, job)
}

func TestExperimentsBrokerReportJobCannotBeCustomized(t *testing.T) {
	for _, customization := range []string{
		"steps:\n      - run: echo untrusted",
		"permissions: {contents: write}",
		"needs: activation",
		"env: {NODE_OPTIONS: --require=untrusted.cjs}",
		"runs-on: self-hosted",
	} {
		compiler := NewCompiler(WithNoEmit(true))
		source := "---\non: workflow_dispatch\nstrict: false\nexperiments:\n  storage: broker\n  prompt: [control, candidate]\njobs:\n  report_experiments:\n    " + customization + "\n---\nTest.\n"
		file := filepath.Join(t.TempDir(), "workflow.md")
		data, err := compiler.ParseWorkflowString(source, file)
		if err == nil {
			_, err = compiler.CompileToYAML(data, file)
		}
		require.Error(t, err)
		assert.Contains(t, err.Error(), "report_experiments")
	}
}

func TestExperimentsReportNameAvailableWithoutLiveBroker(t *testing.T) {
	for _, tc := range []struct {
		storage string
		dryRun  bool
	}{{"repo", false}, {"cache", false}, {"broker", true}} {
		t.Run(fmt.Sprintf("%s/dry-run=%t", tc.storage, tc.dryRun), func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true))
			compiler.dryRun = tc.dryRun
			source := fmt.Sprintf("---\non: workflow_dispatch\nstrict: false\nexperiments:\n  storage: %s\n  prompt: [control, candidate]\njobs:\n  report_experiments:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo custom-report\n---\nTest.\n", tc.storage)
			file := filepath.Join(t.TempDir(), "workflow.md")
			data, err := compiler.ParseWorkflowString(source, file)
			require.NoError(t, err)
			generated, err := compiler.CompileToYAML(data, file)
			require.NoError(t, err)
			if tc.dryRun {
				assert.Contains(t, extractJobSection(generated, "report_experiments"), "Custom job disabled in dry-run")
			} else {
				assert.Contains(t, extractJobSection(generated, "report_experiments"), "echo custom-report")
				assert.NotContains(t, extractJobSection(generated, "report_experiments"), "GH_AW_RUNTIME_FEATURES")
			}
			assert.Contains(t, extractJobSection(generated, "conclusion"), "report_experiments")
		})
	}
}

func TestExperimentsBrokerUsesFrameworkRunner(t *testing.T) {
	for _, policy := range []string{"cli", "repo"} {
		t.Run(policy, func(t *testing.T) {
			compiler := NewCompiler(WithNoEmit(true))
			if policy == "cli" {
				compiler.requireSelfHosted = true
			} else {
				compiler.repoConfig = &RepoConfig{RequireSelfHostedRunners: true}
			}
			source := "---\non: workflow_dispatch\nstrict: false\nruns-on: self-hosted\nruns-on-slim: [self-hosted, linux]\nexperiments:\n  storage: broker\n  prompt: [control, candidate]\n---\nTest.\n"
			file := filepath.Join(t.TempDir(), "workflow.md")
			data, err := compiler.ParseWorkflowString(source, file)
			require.NoError(t, err)
			generated, err := compiler.CompileToYAML(data, file)
			require.NoError(t, err)
			report := extractJobSection(generated, "report_experiments")
			assert.Contains(t, report, "self-hosted")
			assert.Contains(t, report, "linux")
		})
	}
}

func TestExperimentsBrokerReportEnvironmentIsolation(t *testing.T) {
	for _, mode := range []ActionMode{ActionModeRelease, ActionModeDev, ActionModeScript} {
		for _, imported := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/imported=%t", mode, imported), func(t *testing.T) {
				dir := t.TempDir()
				file := filepath.Join(dir, "workflow.md")
				var env strings.Builder
				env.WriteString("env:\n")
				hooks := []string{"BASH_ENV", "ENV", "NODE_OPTIONS", "NODE_PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "PYTHONPATH", "PYTHONSTARTUP", "ARBITRARY_FUTURE_HOOK"}
				for _, name := range append(hooks, "PATH", "HOME", "TMPDIR", "TMP", "TEMP") {
					env.WriteString("  " + name + ": /untrusted/startup\n")
				}
				source := "---\non: workflow_dispatch\nstrict: false\nexperiments:\n  storage: broker\n  prompt: [control, candidate]\n"
				if imported {
					require.NoError(t, os.WriteFile(filepath.Join(dir, "env.md"), []byte("---\n"+env.String()+"---\n"), 0o600))
					source += "imports: [env.md]\n"
				} else {
					source += env.String()
				}
				compiler := NewCompiler(WithNoEmit(true), WithVersion("v1.0.0"))
				compiler.actionMode = mode
				compiler.gitRoot = dir
				data, err := compiler.ParseWorkflowString(source+"---\nTest.\n", file)
				require.NoError(t, err)
				generated, err := compiler.CompileToYAML(data, file)
				require.NoError(t, err)
				var workflow struct {
					Jobs map[string]struct {
						Env   map[string]string `yaml:"env"`
						Steps []struct {
							Name string            `yaml:"name"`
							Env  map[string]string `yaml:"env"`
						} `yaml:"steps"`
					} `yaml:"jobs"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(generated), &workflow))
				reportEnv := workflow.Jobs["report_experiments"].Env
				for _, hook := range hooks {
					value, exists := reportEnv[hook]
					assert.True(t, exists, "job override must exist before any %s action starts", mode)
					assert.Empty(t, value)
					assert.Contains(t, extractJobSection(generated, "report_experiments"), hook+`: ""`)
				}
				assert.Equal(t, "/tmp", reportEnv["HOME"])
				assert.Equal(t, "/tmp", reportEnv["TMPDIR"])
				assert.Equal(t, "/tmp", reportEnv["TMP"])
				assert.Equal(t, "/tmp", reportEnv["TEMP"])
				for _, step := range workflow.Jobs["report_experiments"].Steps {
					for _, name := range []string{"HOME", "TMPDIR", "TMP", "TEMP"} {
						assert.Equal(t, "${{ runner.temp }}", step.Env[name], "step %s: %s", step.Name, name)
					}
				}
				assert.Equal(t, "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", reportEnv["PATH"])
			})
		}
	}
}

func TestExperimentsBrokerDryRunPickerIsEphemeral(t *testing.T) {
	compiler := newJobBuilderCompiler()
	steps := renderedSharedSteps(compiler.generateExperimentSteps(&WorkflowData{
		WorkflowID: "broker-test",
		Experiments: experiments.Config{
			Storage:     experiments.StorageBroker,
			Experiments: map[string]*ExperimentConfig{"prompt": {Variants: []string{"control", "candidate"}}},
		}.DryRun(),
	}))
	assert.Contains(t, steps, "pick_experiment.cjs")
	assert.Contains(t, steps, "Upload experiment artifact")
	assert.Less(t, strings.Index(steps, "rm -f "+experimentsCacheDir+"/assignments.json"), strings.Index(steps, "pick_experiment.cjs"), "self-hosted previews must discard prior state before picking")
	for _, forbidden := range []string{"experiments_broker.cjs", "actions/cache", "load_experiment_state_from_repo", "GH_AW_EXPERIMENTS_BROKER_URL"} {
		assert.NotContains(t, steps, forbidden)
	}
}
