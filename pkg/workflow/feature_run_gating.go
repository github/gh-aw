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

	var existingStopTime string
	if cfg.NeedsLockStopTime() && !c.refreshStopTime {
		existingStopTime = ExtractStopTimeFromLockFile(stringutil.MarkdownToLockFile(markdownPath))
	}

	var repoAdmission *bool
	if repoConfig, err := c.loadRepoConfig(); err == nil && repoConfig != nil {
		repoAdmission = repoConfig.Admission
	}

	resolved, infoMsg, err := rungating.Resolve(cfg, rungating.ResolveOptions{
		Now:                   time.Now().UTC(),
		ExistingLockStopTime:  existingStopTime,
		RefreshStopTime:       c.refreshStopTime,
		RepoAdmissionOverride: repoAdmission,
	})
	if err != nil {
		return err
	}
	if infoMsg != "" {
		runGatingLog.Print(infoMsg)
		if c.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(infoMsg))
		}
	}
	workflowData.Slices.RunGating = resolved
	return nil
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
	compilerActivationJobsLog.Printf("Adding cooldown check step: cooldown=%s", data.Slices.RunGating.Cooldown)
	steps = append(steps, "      - name: Check workflow cooldown\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckCooldownStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_COOLDOWN_SECONDS: \"%d\"\n", data.Slices.RunGating.CooldownSeconds()))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_cooldown.cjs"))
}

// Dry-run execution keeps its own credit limits, but conclusion still records
// metadata from the admission step, which remains in the dry-run graph.
func admissionBudgetOutputsEnabled(data *WorkflowData) bool {
	return data != nil && !data.DryRun && data.Slices.RunGating.AdmissionBudgetOutputsEnabled()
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
		fmt.Sprintf("          GH_AW_ADMISSION_WORKFLOW_HASH: %q\n", data.FrontmatterHash+":"+data.BodyHash),
		"          GH_AW_INFO_WORKFLOW_ID: ${{ job.workflow_ref }}\n",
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
	if data == nil || !isSHA256Hex(data.FrontmatterHash) || !isSHA256Hex(data.BodyHash) {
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
	if !ctx.data.Slices.RunGating.Admission {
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
		fmt.Sprintf("          GH_AW_ADMISSION_WORKFLOW_HASH: %q\n", data.FrontmatterHash+":"+data.BodyHash),
		"          GH_AW_INFO_WORKFLOW_ID: ${{ job.workflow_ref }}\n",
		"          GITHUB_ACTOR: ${{ github.actor }}\n",
		"          GITHUB_TRIGGERING_ACTOR: ${{ github.triggering_actor }}\n",
		"        with:\n",
		"          script: |\n",
		"            await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'activation_admission.cjs')).main(core, github, context, exec, io, getOctokit);\n",
	)
	return nil
}
