package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var inlineSkillStepLog = logger.New("workflow:inline_skill_step")

func (c engineBinding) generateRestoreInlineSkillsStep(engineID string) actions.RunStep {
	skillDir := c.engineConfigBaseDir(engineID) + "/skills"
	inlineSkillStepLog.Printf("Generating restore inline skills step: engine=%s, dir=%s", engineID, skillDir)

	var step actions.RunStep
	step.Name = "Restore inline skills from activation artifact"
	step.SetEnv("GH_AW_SKILL_DIR", actions.Literal(skillDir))
	step.Run = `bash "${RUNNER_TEMP}/gh-aw/actions/restore_inline_skills.sh"`
	return step
}
