package workflow

import (
	"errors"
	"fmt"
	"path"

	"github.com/github/gh-aw/pkg/constants"
)

// GraderJobInput excludes the workflow's authentication, environment and telemetry.
type GraderJobInput struct {
	workflowName   string
	actionTag      string
	setupRef       string
	artifactPrefix string
	manifestEnv    string
}

func (c *Compiler) newGraderJobInput(data *WorkflowData) (*GraderJobInput, error) {
	if len(data.Slices.Graders.CustomGraderIDs()) == 0 {
		return nil, nil
	}
	if isWorkQueueParticipant(data) {
		return nil, errors.New("custom graders require a published conclusion session and are not supported for work-queue participant workflows")
	}
	env, err := graderEnvironmentForJob(&data.Slices.Graders, true)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize custom graders: %w", err)
	}
	return &GraderJobInput{
		workflowName:   data.Name,
		actionTag:      getActionTagFromFeatures(data),
		setupRef:       c.resolveActionReference("./actions/setup", data),
		artifactPrefix: artifactPrefixExprForDownstreamJob(data),
		manifestEnv:    env,
	}, nil
}

func (c *Compiler) buildCustomGradersJob(input *GraderJobInput) *Job {
	steps := c.checkoutActionsFolder(input.actionTag)
	steps = append(steps, c.renderSetupStep(setupStep{
		ref: input.setupRef, destination: SetupActionDestination,
		env: setupWorkflowEnv(input.workflowName, ""),
	})...)
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    input.artifactPrefix + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download unified session",
		ContinueOnError: new(false),
	}, c.getActionPin)...)
	steps = append(steps,
		"      - name: Run isolated custom graders\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/github-script")),
		"        env:\n", input.manifestEnv,
		"        with:\n",
		"          script: |\n",
		fmt.Sprintf("            const { setupGlobals } = require('%s/setup_globals.cjs');\n", SetupActionDestination),
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		fmt.Sprintf("            const { main } = require('%s/custom_graders.cjs');\n", SetupActionDestination),
		"            await main();\n",
		"      - name: Upload custom grader results\n",
		"        if: always()\n",
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/upload-artifact")),
		"        with:\n",
		fmt.Sprintf("          name: %s%s\n", input.artifactPrefix, constants.GradersArtifactName),
		"          path: /tmp/gh-aw/custom-graders/*.json\n",
		"          if-no-files-found: error\n",
	)
	return &Job{
		Name:           string(constants.GradersJobName),
		RunsOn:         "runs-on: ubuntu-latest",
		Needs:          []string{string(constants.ActivationJobName), string(constants.ConclusionJobName)},
		If:             "always() && needs.conclusion.result == 'success'",
		Permissions:    NewPermissionsContentsRead().RenderToYAML(),
		TimeoutMinutes: 10,
		Steps:          steps,
	}
}
