package workflow

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
)

var runGatingLog = logger.New("workflow:run_gating")

func (c *resolver) resolveRunGating(
	frontmatter map[string]any,
	markdownPath string,
) (rungating.Resolved, error) {
	runGatingLog.Printf("Resolving run-gating configuration for workflow: %s", markdownPath)
	cfg, err := decodeSection(frontmatter, "on", rungating.Decode)
	if err != nil {
		return rungating.Resolved{}, err
	}

	// Keep parse-only validation and verbose diagnostics at their original
	// boundary. Rebind at compilation, since the host or lock may have changed.
	if cfg.HasStopTime() {
		_, info, err := c.bindRunGating(cfg, markdownPath)
		if err != nil {
			return rungating.Resolved{}, err
		}
		if info != "" {
			runGatingLog.Print(info)
			if c.verbose {
				c.report.Notice(console.FormatInfoMessage(info))
			}
		}
	}
	return cfg, nil
}

func (c *operation) bindRunGating(cfg rungating.Resolved, markdownPath string) (rungating.Bound, string, error) {
	inputs := rungating.BindInputs{Now: time.Now().UTC(), RefreshStopTime: c.refreshStopTime}
	if cfg.NeedsLockStopTime() && !c.refreshStopTime {
		lockFile := stringutil.MarkdownToLockFile(markdownPath)
		c.workflowReads.recordPath(lockFile)
		inputs.ExistingLockStopTime = ExtractStopTimeFromLockFile(lockFile)
	}
	if repo, err := c.loadRepoConfig(c.gitRoot, &c.report); err == nil && repo != nil {
		inputs.RepoAdmissionOverride = repo.Admission
	}
	return rungating.Bind(cfg, inputs)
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

func cooldownCheck(pin string, seconds int64) actions.ActionStep {
	step := activationScript(pin, "Check workflow cooldown", actions.StepID(constants.CheckCooldownStepID), "check_cooldown.cjs", "${{ secrets.GITHUB_TOKEN }}")
	step.SetEnv("GH_AW_COOLDOWN_SECONDS", actions.Literal(strconv.FormatInt(seconds, 10)))
	return step
}

func admissionStep(pin, workflowContext, hash, script string) actions.ActionStep {
	step := actions.GitHubScript(pin, script)
	for _, key := range []string{compilerenv.DefaultAdmissionURL, compilerenv.DefaultAdmissionAudience, compilerenv.DefaultAdmissionOnOutage} {
		step.SetEnv(key, actions.Context("vars."+key))
	}
	step.SetEnv("GH_AW_ADMISSION_WORKFLOW_HASH", actions.Literal(hash))
	step.SetEnv("GH_AW_INFO_WORKFLOW_ID", actions.Context(workflowContext+".workflow_ref"))
	step.SetEnv("GITHUB_ACTOR", actions.Context("github.actor"))
	step.SetEnv("GITHUB_TRIGGERING_ACTOR", actions.Context("github.triggering_actor"))
	return step
}

func conclusionAdmissionStep(pin, workflowContext, hash string) actions.ActionStep {
	const script = `const { setupGlobals } = require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'setup_globals.cjs'));
setupGlobals(core, github, context, exec, io, getOctokit);
await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'conclusion_admission.cjs')).main(core);
`
	step := admissionStep(pin, workflowContext, hash, script)
	step.Name = "Report admission conclusion"
	step.If = actions.Context("always() && vars.GH_AW_DEFAULT_ADMISSION_URL != ''")
	step.ContinueOnError = actions.Boolean(true)
	step.TimeoutMinutes = 2
	step.SetEnv("GH_AW_USAGE_ARTIFACT_ID", actions.Context("steps.upload-usage-artifact.outputs.artifact-id"))
	step.SetEnv("GH_AW_USAGE_ARTIFACT_RETRY_ID", actions.Context("steps.upload-usage-artifact-retry.outputs.artifact-id"))
	return step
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

func (c *compilation) addActivationAdmissionStep(ctx *activationJobBuildContext) error {
	if !c.compileState.features.admission {
		return nil
	}
	data := ctx.data
	if err := validateAdmissionWorkflowHashes(data); err != nil {
		return err
	}
	for _, name := range []string{"result", "max-ai-credits", "max-ai-credits-threat-detection", "max-ai-credits-evals"} {
		ctx.outputs["admission-"+name] = "${{ steps.admission.outputs." + name + " }}"
	}
	step := admissionStep(c.getCachedActionPin("actions/github-script"), c.settings.executingWorkflowContext(data.Triggers.YAML), data.Document.FrontmatterHash+":"+data.Document.BodyHash, "await require(require('node:path').join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'activation_admission.cjs')).main(core, github, context, exec, io, getOctokit);\n")
	step.Name, step.ID = "Check workflow admission", "admission"
	step.If = actions.Context("vars." + compilerenv.DefaultAdmissionURL + " != ''")
	ctx.addGenerated(step)
	return nil
}
