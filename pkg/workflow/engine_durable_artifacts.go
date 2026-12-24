package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

// DurableRestoreStepName identifies durable configuration in compiled jobs and run evidence.
const DurableRestoreStepName = "Restore durable workflow state"

const durableBundle = durableStateDirectory + "/bundle/"

const durableScriptHeader = `const path = require('path');
const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');
`

func durableFilesJSON(files []string) string {
	encoded, err := json.Marshal(files)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode durable files: %v", err))
	}
	return string(encoded)
}

func (plan *DurableExecutionPlan) restoreStep(pin, workflow, engine string) actions.ActionStep {
	step := actions.GitHubScript(pin, durableScriptHeader+`const { restoreCheckpoint } = require(path.join(actionsDir, 'durable_artifact.cjs'));
await restoreCheckpoint({ github, context, core, token: process.env.GH_AW_DURABLE_TOKEN });
`)
	step.Name = DurableRestoreStepName
	step.ID = "durable_checkpoint"
	step.SetEnv("GH_AW_DURABLE_WORKFLOW", actions.Literal(workflow))
	step.SetEnv("GH_AW_DURABLE_FILES", actions.Literal(durableFilesJSON(plan.Files)))
	step.SetEnv("GH_AW_DURABLE_ENGINE", actions.Literal(engine))
	step.SetEnv("GH_AW_DURABLE_TOKEN", actions.Context("github.token"))
	return step
}

func (plan *DurableExecutionPlan) stageStep(pin, engine string) actions.ActionStep {
	condition := "always() && steps.durable_checkpoint.outcome == 'success' && steps.agentic_execution.outcome != 'skipped'"
	if engine == "copilot" {
		condition += " && steps.capture_durable_sessions.outcome == 'success'"
	}
	step := actions.GitHubScript(pin, durableScriptHeader+`const { stageFiles } = require(path.join(actionsDir, 'durable_files.cjs'));
stageFiles({ core });
`)
	step.Name = "Stage durable session files"
	step.ID = "stage_durable_files"
	step.If = actions.Context(condition)
	step.SetEnv("GH_AW_DURABLE_FILES", actions.Literal(durableFilesJSON(plan.Files)))
	step.SetEnv("GH_AW_DURABLE_ENGINE", actions.Literal(engine))
	return step
}

func (plan *DurableExecutionPlan) validateStep(pin, engine, redactionSuccess string) actions.ActionStep {
	condition := "always() && steps.stage_durable_files.outcome == 'success' && steps.stage_durable_files.outputs.present == 'true' && " + redactionSuccess
	if engine == "copilot" {
		condition += " && steps.redact_secrets.outputs.durable_checkpoint_safe != 'false'"
	}
	step := actions.GitHubScript(pin, durableScriptHeader+`const { validateFiles } = require(path.join(actionsDir, 'durable_files.cjs'));
validateFiles({ core });
`)
	step.Name = "Validate durable checkpoint artifact"
	step.ID = "validate_durable_checkpoint"
	step.If = actions.Context(condition)
	step.SetEnv("GH_AW_DURABLE_ENGINE", actions.Literal(engine))
	step.SetEnv("GH_AW_DURABLE_FILES", actions.Literal(durableFilesJSON(plan.Files)))
	return step
}

func durableUploadStep(pin string, retentionDays int) actions.ActionStep {
	step := actions.ActionStep{Uses: pin}
	step.Name = "Upload durable checkpoint artifact"
	step.ID = "upload_durable_checkpoint"
	step.If = actions.Context("always() && steps.validate_durable_checkpoint.outputs.present == 'true' && steps.validate_durable_checkpoint.outcome == 'success'")
	step.SetWith("name", actions.Context("steps.durable_checkpoint.outputs.artifact-name"))
	step.SetWith("path", actions.Literal(durableBundle))
	step.SetWith("retention-days", actions.Number(retentionDays))
	step.SetWith("if-no-files-found", actions.Literal("error"))
	return step
}
