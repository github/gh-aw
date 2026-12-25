package workflow

import (
	"errors"
	"fmt"
	"path"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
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
	payload, err := graderManifestJSON(&data.Graders, true)
	if err != nil {
		return nil, fmt.Errorf("cannot serialize custom graders: %w", err)
	}
	source := c.setupSource(data)
	return agentrun.NewGraderJob(data.DisplayName, source.tag, source.ref, artifactPrefixExprForDownstreamJob(data.Triggers.YAML), payload), nil
}

func (c *compilation) prepareGraderSetup(input *GraderJobInput) setupResult {
	source := setupSource{tag: input.ActionTag(), ref: input.SetupRef()}
	return c.identitySetup(source, input.WorkflowName(), "", nil)
}

func buildCustomGradersJob(refs actionrefs.References, setup setupResult, input *GraderJobInput) *Job {
	steps := append(setup.generatedSteps(), buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    input.ArtifactPrefix() + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download unified session",
		ContinueOnError: new(false),
	}, refs.StrictPin)...)
	run := actions.GitHubScript(refs.StrictPin("actions/github-script"), scriptMain("custom_graders.cjs"))
	run.Name = "Run isolated custom graders"
	for _, entry := range graderManifestChunks(input.ManifestJSON(), "GH_AW_CUSTOM_GRADER_MANIFEST") {
		run.SetEnv(entry.key, actions.Literal(entry.value))
	}
	upload := actions.ActionStep{Uses: refs.StrictPin("actions/upload-artifact")}
	upload.Name = "Upload custom grader results"
	upload.If = actions.Context("always()")
	upload.SetWith("name", actions.Literal(input.ArtifactPrefix()+constants.GradersArtifactName.String()))
	upload.SetWith("path", actions.Literal("/tmp/gh-aw/custom-graders/*.json"))
	upload.SetWith("if-no-files-found", actions.Literal("error"))
	return &Job{
		Name:           string(constants.GradersJobName),
		RunsOn:         "ubuntu-latest",
		Needs:          []string{string(constants.ActivationJobName), string(constants.ConclusionJobName)},
		If:             "always() && needs.conclusion.result == 'success'",
		Permissions:    permissions.NewContentsRead(),
		TimeoutMinutes: 10,
		steps:          generatedSteps(append(steps, run, upload)),
	}
}
