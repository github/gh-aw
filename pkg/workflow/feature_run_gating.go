package workflow

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
)

var runGatingLog = logger.New("workflow:run_gating")

func (c *Compiler) resolveRunGating(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	markdownPath string,
) error {
	runGatingLog.Printf("Resolving run-gating configuration for workflow: %s", markdownPath)
	cfg, err := decodeSection(frontmatter, "on", rungating.Decode)
	if err != nil {
		return err
	}

	workflowData.Triggers.RunGating = cfg
	// Keep parse-only validation and verbose diagnostics at their original
	// boundary. Rebind at compilation, since the host or lock may have changed.
	if cfg.HasStopTime() {
		_, info, err := c.bindRunGating(cfg, markdownPath)
		if err != nil {
			return err
		}
		if info != "" {
			runGatingLog.Print(info)
			if c.verbose {
				c.emitDiagnostic(console.FormatInfoMessage(info))
			}
		}
	}
	return nil
}

func (c *Compiler) bindRunGating(cfg rungating.Resolved, markdownPath string) (rungating.Bound, string, error) {
	inputs := rungating.BindInputs{Now: time.Now().UTC(), RefreshStopTime: c.refreshStopTime}
	if cfg.NeedsLockStopTime() && !c.refreshStopTime {
		lockFile := stringutil.MarkdownToLockFile(markdownPath)
		c.workflowReads.recordPath(lockFile)
		inputs.ExistingLockStopTime = ExtractStopTimeFromLockFile(lockFile)
	}
	if repo, err := c.loadRepoConfig(); err == nil && repo != nil {
		inputs.RepoAdmissionOverride = repo.Admission
	}
	return rungating.Bind(cfg, inputs)
}

func (c *Compiler) stopTime(data *WorkflowData) string {
	if c.compileState.active {
		return c.compileState.features.gates.StopTime
	}
	return data.Triggers.RunGating.StopAfter
}

func (c *Compiler) admissionEnabled(data *WorkflowData) bool {
	if c.compileState.active {
		return c.compileState.features.gates.Admission
	}
	return data.Triggers.RunGating.Admission
}

// ExtractStopTimeFromLockFile extracts the STOP_TIME value from a compiled workflow lock file.
func ExtractStopTimeFromLockFile(lockFilePath string) string {
	content, err := os.ReadFile(lockFilePath)
	if err != nil {
		return ""
	}

	contentStr := string(content)

	// Try to extract from metadata first.
	metadata, isLegacy, err := ExtractMetadataFromLockFile(contentStr)
	if err != nil {
		runGatingLog.Printf("Warning: Failed to parse metadata from %s: %v. Falling back to legacy extraction.", lockFilePath, err)
	} else if metadata != nil && metadata.StopTime != "" {
		runGatingLog.Printf("Extracted stop time from metadata: %s", metadata.StopTime)
		return metadata.StopTime
	}

	if err := ValidateLockSchemaCompatibility(contentStr, lockFilePath); err != nil {
		runGatingLog.Printf("Warning: Lock file schema validation failed for %s: %v", lockFilePath, err)
	}

	// Legacy fallback: look for GH_AW_STOP_TIME in the workflow body.
	if err != nil || metadata == nil || isLegacy || metadata.StopTime == "" {
		for line := range strings.SplitSeq(contentStr, "\n") {
			if strings.Contains(line, "GH_AW_STOP_TIME:") {
				if _, after, ok := strings.Cut(line, "GH_AW_STOP_TIME:"); ok {
					return strings.Trim(strings.TrimSpace(after), "\"")
				}
			}
		}
	}
	return ""
}

func (c *Compiler) generateCooldownCheck(data *WorkflowData, steps []string) []string {
	compilerActivationJobsLog.Printf("Adding cooldown check step: cooldown=%s", data.Triggers.RunGating.Cooldown)
	steps = append(steps, "      - name: Check workflow cooldown\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckCooldownStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_COOLDOWN_SECONDS: \"%d\"\n", data.Triggers.RunGating.CooldownSeconds()))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_cooldown.cjs"))
}

func (c *Compiler) buildConclusionAdmissionStep(data *WorkflowData) []string {
	return []string{
		"      - name: Report admission conclusion\n",
		"        if: always() && vars.GH_AW_DEFAULT_ADMISSION_URL != ''\n",
		"        continue-on-error: true\n",
		"        timeout-minutes: 2\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        env:\n",
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionURL, compilerenv.DefaultAdmissionURL),
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionAudience, compilerenv.DefaultAdmissionAudience),
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionOnOutage, compilerenv.DefaultAdmissionOnOutage),
		fmt.Sprintf("          GH_AW_ADMISSION_WORKFLOW_HASH: %q\n", data.Document.FrontmatterHash+":"+data.Document.BodyHash),
		fmt.Sprintf("          GH_AW_INFO_WORKFLOW_ID: ${{ %s.workflow_ref }}\n", c.executingWorkflowContext(data)),
		"          GITHUB_ACTOR: ${{ github.actor }}\n",
		"          GITHUB_TRIGGERING_ACTOR: ${{ github.triggering_actor }}\n",
		"          GH_AW_USAGE_ARTIFACT_ID: ${{ steps.upload-usage-artifact.outputs.artifact-id }}\n",
		"          GH_AW_USAGE_ARTIFACT_RETRY_ID: ${{ steps.upload-usage-artifact-retry.outputs.artifact-id }}\n",
		"        with:\n",
		"          script: |\n",
		"            const { setupGlobals } = require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'setup_globals.cjs'));\n",
		"            setupGlobals(core, github, context, exec, io, getOctokit);\n",
		"            await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'conclusion_admission.cjs')).main(core);\n",
	}
}

func validateAdmissionWorkflowHashes(data *WorkflowData) error {
	if data == nil || !isSHA256Hex(data.Document.FrontmatterHash) || !isSHA256Hex(data.Document.BodyHash) {
		return errors.New("admission requires 64-character lowercase SHA-256 workflow hashes")
	}
	return nil
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func (c *Compiler) addActivationAdmissionStep(ctx *activationJobBuildContext) error {
	if !c.admissionEnabled(ctx.data) {
		return nil
	}
	data := ctx.data
	if err := validateAdmissionWorkflowHashes(data); err != nil {
		return err
	}
	for _, name := range []string{"result", "max-ai-credits", "max-ai-credits-threat-detection", "max-ai-credits-evals"} {
		ctx.outputs["admission-"+name] = "${{ steps.admission.outputs." + name + " }}"
	}
	ctx.steps = append(ctx.steps,
		"      - name: Check workflow admission\n",
		"        id: admission\n",
		fmt.Sprintf("        if: vars.%s != ''\n", compilerenv.DefaultAdmissionURL),
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        env:\n",
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionURL, compilerenv.DefaultAdmissionURL),
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionAudience, compilerenv.DefaultAdmissionAudience),
		fmt.Sprintf("          %s: ${{ vars.%s }}\n", compilerenv.DefaultAdmissionOnOutage, compilerenv.DefaultAdmissionOnOutage),
		fmt.Sprintf("          GH_AW_ADMISSION_WORKFLOW_HASH: %q\n", data.Document.FrontmatterHash+":"+data.Document.BodyHash),
		fmt.Sprintf("          GH_AW_INFO_WORKFLOW_ID: ${{ %s.workflow_ref }}\n", c.executingWorkflowContext(data)),
		"          GITHUB_ACTOR: ${{ github.actor }}\n",
		"          GITHUB_TRIGGERING_ACTOR: ${{ github.triggering_actor }}\n",
		"        with:\n",
		"          script: |\n",
		"            await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'activation_admission.cjs')).main(core, github, context, exec, io, getOctokit);\n",
	)
	return nil
}
