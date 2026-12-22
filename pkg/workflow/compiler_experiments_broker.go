package workflow

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"
)

const brokerReportSystemPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

func usesExperimentsBroker(data *WorkflowData) bool {
	return data != nil && len(data.Experiments.Experiments) > 0 && data.Experiments.EffectiveStorage() == experiments.StorageBroker && !data.Experiments.DryRunSuppressed
}

func experimentBrokerEnv(data *WorkflowData, invocationID string) []string {
	spec := buildExperimentSpecJSON(data.Experiments.Experiments)
	if invocationID == "" {
		invocationID = "default"
	}
	brokerURL := "${{ secrets.GH_AW_EXPERIMENTS_BROKER_URL }}"
	if data.Experiments.BrokerURL != "" {
		brokerURL = "'" + strings.ReplaceAll(data.Experiments.BrokerURL, "'", "''") + "'"
	}
	return []string{
		fmt.Sprintf("          GH_AW_EXPERIMENT_SPEC: '%s'\n", strings.ReplaceAll(spec, "'", "''")),
		fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", data.WorkflowID),
		"          GH_AW_WORKFLOW_REF: ${{ job.workflow_ref || github.workflow_ref }}\n",
		fmt.Sprintf("          GH_AW_EXPERIMENT_INVOCATION_ID: %s\n", invocationID),
		fmt.Sprintf("          GH_AW_EXPERIMENT_STATE_DIR: %s\n", experimentsCacheDir),
		fmt.Sprintf("          GH_AW_EXPERIMENT_STATE_FILE: %s\n", experimentStateFile),
		"          GH_AW_BROKER_EXPERIMENTS_URL: " + brokerURL + "\n",
	}
}

func (c *compilation) generateBrokerExperimentSteps(data *WorkflowData) []string {
	steps := []string{
		initializeBrokerExperimentStateStep(nil),
		"      - name: Pick experiment variants\n",
		"        id: pick-experiment\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
	}
	steps = appendStepEnv(steps, experimentBrokerEnv(data, artifactPrefixExprForActivationJob(data)))
	steps = append(steps,
		"        with:\n",
		"          script: |\n",
		"            const { assign } = require('"+SetupActionDestination+"/experiments_broker.cjs');\n",
		"            await assign({core});\n",
	)
	return append(steps, c.generateExperimentArtifactUploadStep(data, SanitizeWorkflowIDForCacheKey(data.WorkflowID))...)
}

func initializeBrokerExperimentStateStep(env []string) string {
	return strings.Join(appendStepEnv([]string{"      - name: Initialize ephemeral experiment files\n"}, env), "") +
		"        run: |\n" +
		"          mkdir -p " + experimentsCacheDir + "\n" +
		"          rm -f " + experimentsCacheDir + "/assignments.json " + experimentsCacheDir + "/state.json " + experimentStateFile + "\n"
}

// Reporting runs after usage collection, including when the agent fails, but never
// grants the agent or custom grader code access to the broker's OIDC credentials.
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
	env, err := brokerReportJobEnv(data)
	if err != nil {
		return err
	}
	needs := []string{string(constants.ActivationJobName), string(constants.AgentJobName), string(constants.ConclusionJobName)}
	if _, exists := jobs.GetJob(string(constants.GradersJobName)); exists {
		needs = append(needs, string(constants.GradersJobName))
	}
	// runner.temp is available in step contexts, not the job environment.
	stepEnv := []string{
		"          HOME: ${{ runner.temp }}\n",
		"          TMPDIR: ${{ runner.temp }}\n",
		"          TMP: ${{ runner.temp }}\n",
		"          TEMP: ${{ runner.temp }}\n",
	}
	steps := c.checkoutActionsFolder(getActionTagFromFeatures(data), stepEnv)
	setup := setupRequirements{actionsCheckout: len(steps) > 0}
	// Keep authored authentication, setup steps, and OTLP configuration out of this job.
	steps = append(steps, c.renderSetupStep(setupStep{
		ref: c.resolveActionReference("./actions/setup", data), destination: SetupActionDestination,
		env:     c.engines.setupJobEnv(&WorkflowData{DisplayName: data.DisplayName}, c.settings.split),
		stepEnv: stepEnv,
	})...)

	prepared := buildReportExperimentsSteps(c.references().generated, data, steps, stepEnv)
	return jobs.AddJob(buildReportExperimentsJob(setupResult{steps: prepared, requirements: setup}, c.formatFrameworkJobRunsOn(data), needs, env))
}

func buildReportExperimentsJob(setup setupResult, runsOn string, needs []string, env map[string]string) *Job {
	perms := permissions.NewContentsRead()
	perms.Set(PermissionIdToken, PermissionWrite)
	return &Job{
		Name:                      string(constants.ReportExperimentsJobName),
		RunsOn:                    runsOn,
		Needs:                     needs,
		If:                        "always() && !cancelled() && needs.activation.outputs.experiments != '' && needs.activation.outputs.experiments != '{}'",
		Permissions:               perms,
		Env:                       env,
		TimeoutMinutes:            5,
		steps:                     jobsteps.LegacyText(setup.steps, nil),
		setup:                     setup.requirements,
		experimentsBrokerReporter: true,
	}
}

func buildReportExperimentsSteps(refs actionrefs.References, data *WorkflowData, steps, env []string) []string {
	steps = append(steps, initializeBrokerExperimentStateStep(env),
		"      - name: Initialize experiment usage files\n",
	)
	steps = appendStepEnv(steps, env)
	steps = append(steps,
		"        run: rm -f /tmp/gh-aw/usage/activity/experiment-results.json /tmp/gh-aw/usage/aw_info.json\n",
	)
	steps = append(steps, buildArtifactDownloadStepsWithEnv(ArtifactDownloadConfig{
		ArtifactName:    experimentArtifactDownloadName(data),
		DownloadPath:    experimentsCacheDir,
		StepName:        "Download experiment assignments",
		ContinueOnError: new(false),
	}, refs.StrictPin, env)...)
	steps = append(steps, buildArtifactDownloadStepsWithEnv(ArtifactDownloadConfig{
		ArtifactName:    artifactPrefixExprForDownstreamJob(data) + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download experiment usage results",
		ContinueOnError: new(false),
	}, refs.StrictPin, env)...)
	steps = append(steps, buildReportExperimentsScriptStep(refs, data, env)...)
	return steps
}

func buildReportExperimentsScriptStep(refs actionrefs.References, data *WorkflowData, env []string) []string {
	steps := []string{
		"      - name: Report experiment results\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/github-script")),
	}
	steps = appendStepEnv(steps, env)
	steps = append(steps, experimentBrokerEnv(data, artifactPrefixExprForDownstreamJob(data))...)
	return append(steps,
		"          GH_AW_EXPERIMENT_RESULTS_FILE: /tmp/gh-aw/usage/activity/experiment-results.json\n",
		"          GH_AW_EXPERIMENT_METADATA_FILE: /tmp/gh-aw/usage/aw_info.json\n",
		"          GH_AW_EXPERIMENT_AGENT_RESULT: ${{ needs.agent.result }}\n",
		"        with:\n",
		"          script: |\n",
		"            const { report } = require('"+SetupActionDestination+"/experiments_broker.cjs');\n",
		"            await report({core});\n",
	)
}

// Job-level overrides take effect before any action or interpreter starts. A
// minimal setup config alone cannot isolate BASH_ENV/NODE_OPTIONS inherited from
// authored or imported workflow-level env.
func brokerReportJobEnv(data *WorkflowData) (map[string]string, error) {
	var workflow struct {
		Env map[string]any `yaml:"env"`
	}
	if err := yaml.Unmarshal([]byte(data.Env.YAML), &workflow); err != nil {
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
