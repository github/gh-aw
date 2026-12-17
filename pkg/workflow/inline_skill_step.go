package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var inlineSkillStepLog = logger.New("workflow:inline_skill_step")

func (c engineBinding) generateRestoreInlineSkillsStep(yaml *strings.Builder, data *WorkflowData) {
	engineID := ResolveEngineID(data)
	skillDir := c.engineConfigBaseDir(engineID) + "/skills"
	inlineSkillStepLog.Printf("Generating restore inline skills step: engine=%s, dir=%s", engineID, skillDir)

	yaml.WriteString("      - name: Restore inline skills from activation artifact\n")
	yaml.WriteString("        env:\n")
	fmt.Fprintf(yaml, "          GH_AW_SKILL_DIR: \"%s\"\n", skillDir)
	yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/restore_inline_skills.sh\"\n")
}
