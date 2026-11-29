package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

const (
	parallelExperimentStateJobName       = "push_parallel_experiments_state"
	parallelExperimentArtifactsDirectory = "${{ runner.temp }}/gh-aw/parallel-experiment-artifacts"
	parallelExperimentStateDirectory     = "${{ runner.temp }}/gh-aw/parallel-experiment-state"
)

func (c *Compiler) buildParallelExperimentStateJob(data *WorkflowData) *Job {
	continueOnError := true
	return &Job{
		Name:            parallelExperimentStateJobName,
		RunsOn:          c.formatFrameworkJobRunsOn(data),
		If:              "always() && needs.activation.result == 'success'",
		Permissions:     "permissions:\n      contents: write",
		TimeoutMinutes:  5,
		ContinueOnError: &continueOnError,
		Needs:           []string{string(constants.ActivationJobName), parallelExperimentsJobName},
		Steps:           c.buildParallelExperimentStateSteps(data),
	}
}

func (c *Compiler) buildParallelExperimentStateSteps(data *WorkflowData) []string {
	steps := c.generateCheckoutActionsFolder(data)
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef != "" || c.actionMode.IsScript() {
		traceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		parentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
		steps = append(steps, c.generateSetupStepForJob(parallelExperimentStateJobName, data, setupActionRef, SetupActionDestination, false, traceID, parentSpanID, "")...)
	}
	steps = append(steps, buildPushExperimentsStateCheckoutStep())
	steps = append(steps, c.generateGitConfigurationStepsWithToken("${{ github.token }}", "${{ github.repository }}")...)
	steps = append(steps, c.buildParallelExperimentStateDownloadStep(data))
	steps = append(steps, c.buildParallelExperimentStateCollectorStep(data))
	return steps
}

func (c *Compiler) buildParallelExperimentStateDownloadStep(data *WorkflowData) string {
	var step strings.Builder
	step.WriteString("      - name: Download parallel experiment artifacts\n")
	step.WriteString("        uses: " + c.getActionPin("actions/download-artifact") + "\n")
	step.WriteString("        continue-on-error: true\n")
	step.WriteString("        with:\n")
	step.WriteString("          pattern: parallel-experiment-${{ github.run_attempt }}-*-agent\n")
	step.WriteString("          path: " + parallelExperimentArtifactsDirectory + "\n")
	step.WriteString("          merge-multiple: false\n")
	return step.String()
}

func (c *Compiler) buildParallelExperimentStateCollectorStep(data *WorkflowData) string {
	var step strings.Builder
	step.WriteString("      - name: Collect and push parallel experiment state\n")
	step.WriteString("        uses: " + getCachedActionPin("actions/github-script", data) + "\n")
	step.WriteString("        env:\n")
	step.WriteString("          GH_TOKEN: ${{ github.token }}\n")
	step.WriteString("          GITHUB_RUN_ID: ${{ github.run_id }}\n")
	step.WriteString("          GITHUB_SERVER_URL: ${{ github.server_url }}\n")
	step.WriteString("          GH_AW_PARALLEL_ARTIFACTS_DIR: " + parallelExperimentArtifactsDirectory + "\n")
	step.WriteString("          GH_AW_EXPERIMENT_STATE_DIR: " + parallelExperimentStateDirectory + "\n")
	step.WriteString("          GH_AW_STATE_DIR: " + parallelExperimentStateDirectory + "\n")
	step.WriteString("          GH_AW_STATE_BRANCH: " + experimentsBranchName(data.WorkflowID) + "\n")
	step.WriteString("          GH_AW_STATE_FILES: parallel.json\n")
	step.WriteString("          GH_AW_STATE_LABEL: parallel experiment summary\n")
	step.WriteString("        with:\n")
	step.WriteString("          script: |\n")
	step.WriteString("            const fs = require('fs');\n")
	step.WriteString("            const path = require('path');\n")
	step.WriteString("            fs.mkdirSync(process.env.GH_AW_PARALLEL_ARTIFACTS_DIR, { recursive: true });\n")
	step.WriteString("            const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');\n")
	step.WriteString("            const { setupGlobals } = require(path.join(actionsDir, 'setup_globals.cjs'));\n")
	step.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	step.WriteString("            const { main: collect } = require(path.join(actionsDir, 'parallel_experiment_state.cjs'));\n")
	step.WriteString("            const state = collect();\n")
	step.WriteString("            if (state) {\n")
	step.WriteString("              const { main: push } = require(path.join(actionsDir, 'push_experiment_state.cjs'));\n")
	step.WriteString("              await push();\n")
	step.WriteString("            }\n")
	return step.String()
}
