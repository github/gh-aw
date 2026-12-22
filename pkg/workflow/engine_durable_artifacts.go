package workflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// DurableRestoreStepName identifies durable configuration in compiled jobs and run evidence.
const DurableRestoreStepName = "Restore durable workflow state"

func (plan *DurableExecutionPlan) writeFilesEnv(yaml *strings.Builder) {
	files, err := json.Marshal(plan.Files)
	if err != nil {
		panic(fmt.Sprintf("BUG: cannot encode durable files: %v", err))
	}
	yaml.WriteString("          GH_AW_DURABLE_FILES: " + strconv.Quote(string(files)) + "\n")
}

func generateCopilotCheckpointRedactionEnv(yaml *strings.Builder, plan *DurableExecutionPlan) {
	plan.writeFilesEnv(yaml)
	yaml.WriteString("          GH_AW_DURABLE_ENGINE: copilot\n")
	yaml.WriteString("          GH_AW_DURABLE_STAGED: ${{ steps.stage_durable_files.outputs.present }}\n")
}

func (c *compilerInputs) generateDurableArtifactRestore(yaml *strings.Builder, data *WorkflowData, plan *DurableExecutionPlan) bool {
	if plan == nil {
		return false
	}
	yaml.WriteString("      - name: " + DurableRestoreStepName + "\n")
	yaml.WriteString("        id: durable_checkpoint\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_DURABLE_WORKFLOW: " + strconv.Quote(durableWorkflowID(data)) + "\n")
	plan.writeFilesEnv(yaml)
	yaml.WriteString("          GH_AW_DURABLE_ENGINE: " + strconv.Quote(data.Engine.ID) + "\n")
	yaml.WriteString("          GH_AW_DURABLE_TOKEN: ${{ github.token }}\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { restoreCheckpoint } = require('${{ runner.temp }}/gh-aw/actions/durable_artifact.cjs');\n")
	yaml.WriteString("            await restoreCheckpoint({ github, context, core, token: process.env.GH_AW_DURABLE_TOKEN });\n")
	return true
}

func (c *compilerInputs) generateDurableFileStage(yaml *strings.Builder, data *WorkflowData, plan *DurableExecutionPlan) {
	if plan == nil {
		return
	}
	condition := "always() && steps.durable_checkpoint.outcome == 'success' && steps.agentic_execution.outcome != 'skipped'"
	if data.Engine.ID == "copilot" {
		condition += " && steps.capture_durable_sessions.outcome == 'success'"
	}
	yaml.WriteString("      - name: Stage durable session files\n")
	yaml.WriteString("        id: stage_durable_files\n")
	yaml.WriteString("        if: " + condition + "\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	plan.writeFilesEnv(yaml)
	yaml.WriteString("          GH_AW_DURABLE_ENGINE: " + strconv.Quote(data.Engine.ID) + "\n")
	yaml.WriteString("        with:\n          script: |\n")
	yaml.WriteString("            const { stageFiles } = require('${{ runner.temp }}/gh-aw/actions/durable_files.cjs');\n")
	yaml.WriteString("            stageFiles({ core });\n")
}

func (c *compilerInputs) generateDurableArtifactUpload(order *StepOrderTracker, yaml *strings.Builder, data *WorkflowData, plan *DurableExecutionPlan) {
	if plan == nil {
		return
	}
	bundle := durableStateDirectory + "/bundle/"
	order.RecordArtifactUpload("Upload durable checkpoint artifact", []string{bundle})
	condition := "always() && steps.stage_durable_files.outcome == 'success' && steps.stage_durable_files.outputs.present == 'true' && " + secretRedactionSuccessCondition(data)
	if data.Engine.ID == "copilot" {
		condition += " && steps.redact_secrets.outputs.durable_checkpoint_safe != 'false'"
	}
	yaml.WriteString("      - name: Validate durable checkpoint artifact\n")
	yaml.WriteString("        id: validate_durable_checkpoint\n")
	yaml.WriteString("        if: " + condition + "\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_DURABLE_ENGINE: " + strconv.Quote(data.Engine.ID) + "\n")
	plan.writeFilesEnv(yaml)
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { validateFiles } = require('${{ runner.temp }}/gh-aw/actions/durable_files.cjs');\n")
	yaml.WriteString("            validateFiles({ core });\n")
	yaml.WriteString("      - name: Upload durable checkpoint artifact\n")
	yaml.WriteString("        id: upload_durable_checkpoint\n")
	yaml.WriteString("        if: always() && steps.validate_durable_checkpoint.outputs.present == 'true' && steps.validate_durable_checkpoint.outcome == 'success'\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/upload-artifact") + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          name: ${{ steps.durable_checkpoint.outputs.artifact-name }}\n")
	yaml.WriteString("          path: " + bundle + "\n")
	yaml.WriteString("          retention-days: " + strconv.Itoa(data.Engine.Durable.RetentionDays) + "\n")
	yaml.WriteString("          if-no-files-found: error\n")
}
