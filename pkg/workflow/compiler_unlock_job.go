package workflow

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

var compilerUnlockJobLog = logger.New("workflow:compiler_unlock_job")

// buildUnlockJob creates a dedicated job that unlocks issues after agent workflow execution.
// This job is separate from the conclusion job to ensure it always runs, even if other jobs fail.
// The job runs when:
// 1. always() - runs even if agent or other jobs fail
// 2. activation.outputs.issue_locked == 'true' - only if issue was actually locked
// 3. Event type is 'issues' or 'issue_comment' - only for applicable events
// The job depends on agent and detection (if enabled) to ensure unlock happens after workflow execution.
func (c *compilation) prepareUnlockJob(engines engineBinding, data *WorkflowData, threatDetectionEnabled bool) (*Job, error) {
	compilerUnlockJobLog.Print("Building dedicated unlock job")

	if !data.Triggers.ActivationFeedback.LockForAgent {
		compilerUnlockJobLog.Print("Lock-for-agent not enabled, skipping unlock job")
		return nil, nil
	}

	// Add setup step to copy scripts
	setupActionRef := c.resolveActionReference("./actions/setup", data)
	if setupActionRef == "" && !c.settings.GetActionMode().IsScript() {
		return nil, errors.New("setup action reference is required but could not be resolved")
	}

	checkout := c.generateCheckoutActionsFolder(data)

	// Unlock job doesn't need project support
	// Unlock job depends on activation, reuse its trace ID
	unlockTraceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
	unlockParentSpanID := setupParentSpanNeedsExpr(constants.ActivationJobName)
	setup := c.generateBoundSetupStep(engines, checkout, "unlock", data, setupActionRef, SetupActionDestination, false, unlockTraceID, unlockParentSpanID, "")
	var cleanup string
	if c.settings.GetActionMode().IsScript() {
		cleanup = c.generateScriptModeCleanupStep(data)
	}
	return buildUnlockJob(c.references().generated, unlockJobInputs{
		setup: setup, cleanup: cleanup, runsOn: c.formatFrameworkJobRunsOn(data), detection: threatDetectionEnabled,
	}), nil
}

type unlockJobInputs struct {
	setup           setupResult
	runsOn, cleanup string
	detection       bool
}

func buildUnlockJob(refs actionrefs.References, in unlockJobInputs) *Job {
	setup := in.setup
	steps := setup.steps

	// Add unlock step
	// Build condition: only unlock if issue was locked by activation job
	// Must match lock condition: event type is 'issues' or 'issue_comment'
	eventTypeCheck := BuildOr(
		BuildEventTypeEquals("issues"),
		BuildEventTypeEquals("issue_comment"),
	)
	lockedOutputCheck := BuildEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.issue_locked", constants.ActivationJobName)),
		BuildStringLiteral("true"),
	)

	unlockCondition := BuildAnd(eventTypeCheck, lockedOutputCheck)

	steps = append(steps, "      - name: Unlock issue after agentic workflow\n")
	steps = append(steps, "        id: unlock-issue\n")
	steps = append(steps, fmt.Sprintf("        if: %s\n", RenderCondition(unlockCondition)))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", refs.Pin("actions/github-script")))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          script: |\n")
	steps = append(steps, generateGitHubScriptWithRequire("unlock-issue.cjs"))

	compilerUnlockJobLog.Print("Added unlock issue step to dedicated unlock job")

	// Build the condition for this job:
	// 1. always() - run even if agent or other jobs fail
	// 2. activation was not skipped - skip unlock when activation was never triggered
	//    (e.g. the event did not match any trigger condition, so no locking occurred)
	// 3. issue was locked (checked at step level for clarity in workflow YAML)
	alwaysFunc := BuildFunctionCall("always")
	activationNotSkipped := BuildNotEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.ActivationJobName)),
		BuildStringLiteral("skipped"),
	)
	jobCondition := BuildAnd(alwaysFunc, activationNotSkipped)

	// Create the unlock job
	// This job depends on activation (for issue_locked output) and agent (to run after workflow)
	// When threat detection is enabled, it also depends on the detection job
	needs := []string{string(constants.ActivationJobName), string(constants.AgentJobName)}
	if in.detection {
		needs = append(needs, string(constants.DetectionJobName))
		compilerUnlockJobLog.Print("Added detection job dependency to unlock job")
	}

	// Determine permissions - need contents: read for dev mode checkout, issues: write for unlocking
	permissions := tokenperms.NewIssuesWrite()
	if setup.requirements.actionsCheckout {
		permissions.Set(PermissionContents, PermissionRead)
	}

	compilerUnlockJobLog.Printf("Job built successfully: dependencies=%v", needs)

	// In script mode, explicitly add a cleanup step (mirrors post.js in dev/release/action mode).
	if in.cleanup != "" {
		steps = append(steps, in.cleanup)
	}

	return &Job{
		Name:           "unlock",
		Needs:          needs,
		If:             RenderCondition(jobCondition),
		RunsOn:         in.runsOn,
		Permissions:    permissions,
		steps:          jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: setup.preStepSlots()}),
		setup:          setup.requirements,
		TimeoutMinutes: 5, // Short timeout - unlock is a quick operation
	}

}
