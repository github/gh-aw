package workflow

import (
	"errors"
	"fmt"
	"path"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

type GraderJobInput = agentrun.GraderJobInput

func (c *compilation) newGraderJobInput(data *WorkflowData) (*GraderJobInput, error) {
	if len(data.Graders.CustomGraderIDs()) == 0 {
		return nil, nil
	}
	if isWorkQueueParticipant(data) {
		return nil, errors.New("custom graders require a published conclusion session and are not supported for work-queue participant workflows")
	}
	env, err := graderEnvironmentForJob(&data.Graders, true)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize custom graders: %w", err)
	}
	return agentrun.NewGraderJob(data.DisplayName, getActionTagFromFeatures(data),
		c.resolveActionReference("./actions/setup", data), artifactPrefixExprForDownstreamJob(data), env), nil
}

func (c *compilation) prepareGraderSetup(input *GraderJobInput) []string {
	steps := c.checkoutActionsFolder(input.ActionTag(), nil)
	steps = append(steps, c.renderSetupStep(setupStep{
		ref: input.SetupRef(), destination: SetupActionDestination,
		env: setupWorkflowEnv(input.WorkflowName(), "", c.settings.split),
	})...)
	return steps
}

func buildCustomGradersJob(refs actionrefs.References, steps []string, input *GraderJobInput) *Job {
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    input.ArtifactPrefix() + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download unified session",
		ContinueOnError: new(false),
	}, refs.StrictPin)...)
	steps = append(steps,
		"      - name: Run isolated custom graders\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/github-script")),
		"        env:\n", input.ManifestEnv(),
		"        with:\n",
		"          script: |\n",
		fmt.Sprintf("            const { setupGlobals } = require('%s/setup_globals.cjs');\n", SetupActionDestination),
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		fmt.Sprintf("            const { main } = require('%s/custom_graders.cjs');\n", SetupActionDestination),
		"            await main();\n",
		"      - name: Upload custom grader results\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", refs.StrictPin("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %s%s\n", input.ArtifactPrefix(), constants.GradersArtifactName),
		"          path: /tmp/gh-aw/custom-graders/*.json\n",
		"          if-no-files-found: error\n",
	)
	return &Job{
		Name:           string(constants.GradersJobName),
		RunsOn:         "runs-on: ubuntu-latest",
		Needs:          []string{string(constants.ActivationJobName), string(constants.ConclusionJobName)},
		If:             "always() && needs.conclusion.result == 'success'",
		Permissions:    permissions.NewContentsRead(),
		TimeoutMinutes: 10,
		steps:          jobsteps.LegacyText(steps, nil),
	}
}
