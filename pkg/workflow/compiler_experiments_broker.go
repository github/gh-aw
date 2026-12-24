package workflow

import (
	"errors"
	"fmt"
	"path"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
)

const brokerReportSystemPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

func usesExperimentsBroker(data *WorkflowData) bool {
	return data != nil && len(data.Experiments.Experiments) > 0 && data.Experiments.EffectiveStorage() == experiments.StorageBroker && !data.Experiments.DryRunSuppressed
}

func setExperimentBrokerEnv(step *actions.StepOptions, cfg experiments.Config, workflowID, invocationID string) {
	if invocationID == "" {
		invocationID = "default"
	}
	url := cfg.BrokerURL
	if url == "" {
		url = "${{ secrets.GH_AW_EXPERIMENTS_BROKER_URL }}"
	}
	step.SetEnv("GH_AW_EXPERIMENT_SPEC", actions.Literal(buildExperimentSpecJSON(cfg.Experiments)))
	step.SetEnv("GH_AW_WORKFLOW_ID", actions.Literal(workflowID))
	step.SetEnv("GH_AW_WORKFLOW_REF", actions.Literal("${{ job.workflow_ref || github.workflow_ref }}"))
	step.SetEnv("GH_AW_EXPERIMENT_INVOCATION_ID", actions.Literal(invocationID))
	step.SetEnv("GH_AW_EXPERIMENT_STATE_DIR", actions.Literal(experimentsCacheDir))
	step.SetEnv("GH_AW_EXPERIMENT_STATE_FILE", actions.Literal(experimentStateFile))
	step.SetEnv("GH_AW_BROKER_EXPERIMENTS_URL", actions.Literal(url))
}

func initializeBrokerExperimentStateStep(opts actions.StepOptions) actions.RunStep {
	opts.Name = "Initialize ephemeral experiment files"
	return actions.RunStep{StepOptions: opts, Run: "mkdir -p " + experimentsCacheDir + "\nrm -f " + experimentsCacheDir + "/assignments.json " + experimentsCacheDir + "/state.json " + experimentStateFile + "\n"}
}

func (c *compilation) addReportExperimentsJob(jobs *JobManager, data *WorkflowData) error {
	if !usesExperimentsBroker(data) {
		return nil
	}
	if _, exists := jobs.GetJob(string(constants.ConclusionJobName)); !exists {
		return errors.New("experiments.storage: broker requires a conclusion job publishing usage artifacts")
	}
	if _, exists := jobs.GetJob(string(constants.AgentJobName)); !exists {
		return errors.New("experiments.storage: broker requires an agent job whose result can be reported; status-only workflows are not supported")
	}
	jobEnv, err := brokerReportJobEnv(data.Env.YAML)
	if err != nil {
		return err
	}
	needs := []string{string(constants.ActivationJobName), string(constants.AgentJobName), string(constants.ConclusionJobName)}
	if _, exists := jobs.GetJob(string(constants.GradersJobName)); exists {
		needs = append(needs, string(constants.GradersJobName))
	}
	// runner.temp is available in step contexts, not the job environment.
	keys := []string{"HOME", "TMPDIR", "TMP", "TEMP"}
	setup := c.identitySetup(c.setupSource(data), data.DisplayName, "", keys)
	prefix := artifactPrefixExprForDownstreamJob(data)
	refs := c.references().generated
	report := runnerTempScriptStep(refs.StrictPin("actions/github-script"), "const { report } = require('"+SetupActionDestination+"/experiments_broker.cjs');\nawait report({core});\n")
	report.Name = "Report experiment results"
	var env actions.StepOptions
	for _, key := range keys {
		env.SetEnv(key, actions.Literal("${{ runner.temp }}"))
		report.SetEnv(key, actions.Literal("${{ runner.temp }}"))
	}
	setExperimentBrokerEnv(&report.StepOptions, data.Experiments, data.WorkflowID, prefix)
	steps := buildReportExperimentsSteps(refs, experimentArtifactDownloadName(data), prefix, env, report)
	setup.stepSlots = append(setup.stepSlots, generatedAt(len(setup.steps), steps...))
	return jobs.AddJob(buildReportExperimentsJob(setup, c.formatFrameworkJobRunsOn(data), needs, jobEnv))
}

func buildReportExperimentsJob(setup setupResult, runsOn string, needs []string, env map[string]string) *Job {
	perms := permissions.NewContentsRead()
	perms.Set(PermissionIdToken, PermissionWrite)
	job := &Job{
		Name:                      string(constants.ReportExperimentsJobName),
		RunsOn:                    runsOn,
		Needs:                     needs,
		If:                        "always() && !cancelled() && needs.activation.outputs.experiments != '' && needs.activation.outputs.experiments != '{}'",
		Permissions:               perms,
		Env:                       env,
		TimeoutMinutes:            5,
		experimentsBrokerReporter: true,
	}
	job.addSetup(setup)
	return job
}

func buildReportExperimentsSteps(refs actionrefs.References, artifact, prefix string, downloadEnv actions.StepOptions, report actions.ActionStep) []actions.Step {
	usage := actions.RunStep{StepOptions: downloadEnv, Run: "rm -f /tmp/gh-aw/usage/activity/experiment-results.json /tmp/gh-aw/usage/aw_info.json"}
	usage.Name = "Initialize experiment usage files"
	steps := []actions.Step{initializeBrokerExperimentStateStep(downloadEnv), usage}
	downloads := buildArtifactDownloadStepsWithEnv(ArtifactDownloadConfig{
		ArtifactName:    artifact,
		DownloadPath:    experimentsCacheDir,
		StepName:        "Download experiment assignments",
		ContinueOnError: new(false),
	}, refs.StrictPin, downloadEnv)
	downloads = append(downloads, buildArtifactDownloadStepsWithEnv(ArtifactDownloadConfig{
		ArtifactName:    prefix + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download experiment usage results",
		ContinueOnError: new(false),
	}, refs.StrictPin, downloadEnv)...)
	report.SetEnv("GH_AW_EXPERIMENT_RESULTS_FILE", actions.Literal("/tmp/gh-aw/usage/activity/experiment-results.json"))
	report.SetEnv("GH_AW_EXPERIMENT_METADATA_FILE", actions.Literal("/tmp/gh-aw/usage/aw_info.json"))
	report.SetEnv("GH_AW_EXPERIMENT_AGENT_RESULT", actions.Literal("${{ needs.agent.result }}"))
	steps = append(steps, downloads...)
	return append(steps, report)
}

func brokerReportJobEnv(source string) (map[string]string, error) {
	var workflow struct {
		Env map[string]any `yaml:"env"`
	}
	if err := yaml.Unmarshal([]byte(source), &workflow); err != nil {
		return nil, fmt.Errorf("cannot isolate experiment reporting environment: %w", err)
	}
	if len(workflow.Env) == 0 {
		return nil, nil
	}
	env := make(map[string]string, len(workflow.Env))
	for name := range workflow.Env {
		env[name] = `""`
	}
	for _, name := range []string{"HOME", "TMPDIR", "TMP", "TEMP"} {
		if _, exists := env[name]; exists {
			env[name] = "/tmp"
		}
	}
	if _, exists := env["PATH"]; exists {
		env["PATH"] = brokerReportSystemPath
	}
	return env, nil
}
