// With model-routing.adaptive enabled, a trusted prepare step in the agent job
// reads the workflow's history on
// memory/adaptive-routing/<workflow>, verifies earlier saves, computes overlapping-run
// test turns, and writes a bounded evidence summary for AWF (actions/setup/js/prepare_routing_history.cjs).
// After conclusion publishes the unified session, push_routing_history records the run
// (actions/setup/js/push_routing_history.cjs). Workflows that do not opt in, or that a
// repository default skips, compile unchanged.

package workflow

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/triggers"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/goccy/go-yaml"
)

var adaptiveRoutingLog = logger.New("workflow:adaptive_routing")

const (
	// RoutingHistoryBranchPrefix is the prefix of per-workflow routing history branches.
	RoutingHistoryBranchPrefix = memory.RoutingHistoryBranchPrefix

	prepareRoutingHistoryStepID    = "prepare_routing_history"
	verifyRoutingTrustStepID       = "verify_routing_trust"
	githubActionsDefaultJobTimeout = 360
)

// The workflow ID names the history branch, so it must be a valid ref component.
var routingHistoryWorkflowIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$`)

// RoutingHistoryBranchName returns the history branch for a valid workflow ID.
// The second result is false when the ID cannot name a history branch.
func RoutingHistoryBranchName(workflowID string) (string, bool) {
	if len(workflowID) > 100 || strings.HasSuffix(workflowID, ".lock") || !routingHistoryWorkflowIDPattern.MatchString(workflowID) {
		return "", false
	}
	return RoutingHistoryBranchPrefix + workflowID, true
}

func (c *compilation) adaptiveRoutingActive(data *WorkflowData) bool {
	return !c.settings.useSamples && adaptiveRoutingActive(data)
}

func adaptiveRoutingActive(data *WorkflowData) bool {
	return data != nil &&
		data.ModelPolicy.AdaptiveSetting.Enabled &&
		!data.WorkflowPolicy.SamplesEnabled()
}

// adaptiveRoutingIneligibilityWithCache returns why the workflow cannot keep a routing history,
// or "" when it can: its primary model must be chosen by AWF model routing on a
// Copilot, Claude, Codex, or Pi engine, it must emit a conclusion job to publish the
// unified session, and it must not be a work-queue worker, a reusable workflow, or
// run experiments.
func adaptiveRoutingIneligibilityWithCache(data *WorkflowData, cache *actioncache.ActionCache) string {
	routed := isModelRoutingEnabled(data)
	imageCheck := apiProxyCheckOptionalImage
	if routed {
		imageCheck = apiProxyCheckRoutedImage
	}
	if !apiProxySupportsVersionWithCache(data, constants.AWFAdaptiveRoutingMinVersion, imageCheck, cache) {
		return fmt.Sprintf("adaptive routing requires AWF %s or newer and a compatible apiProxy image", constants.AWFAdaptiveRoutingMinVersion)
	}
	if !routed {
		return "its primary model is not chosen by model routing"
	}
	switch strings.ToLower(data.Engine.ID) {
	case string(constants.CopilotEngine), string(constants.ClaudeEngine), string(constants.CodexEngine), string(constants.PiEngine):
	default:
		return fmt.Sprintf("the %s engine is not supported; recording routing history requires Copilot, Claude, Codex, or Pi", data.Engine.ID)
	}
	if isWorkQueueWorker(data) {
		return "work-queue workers are not supported"
	}
	if len(data.Experiments.Experiments) > 0 {
		return "workflows that run experiments are not supported"
	}
	if hasWorkflowCallTrigger(data.Triggers.YAML) {
		return "reusable workflows (on: workflow_call) are not supported, because each caller numbers its own runs"
	}
	if excluded, hasOther := adaptiveRoutingPullRequestTriggers(data.Triggers.YAML); len(excluded) > 0 && !hasOther {
		return fmt.Sprintf("pull request triggers (%s) run from the pull request branch and are excluded from routing history", strings.Join(excluded, ", "))
	}
	if _, valid := RoutingHistoryBranchName(data.WorkflowID); !valid {
		return fmt.Sprintf("the workflow ID %q cannot name a history branch", data.WorkflowID)
	}
	if data.SafeOutputs == nil {
		return "the workflow has no conclusion job to publish the run's unified session"
	}
	return adaptiveRoutingPermissionConflict(data)
}

var adaptiveRoutingRequiredReads = [...]PermissionScope{PermissionContents, PermissionActions}

// adaptiveRoutingPermissionConflict reports when a workflow explicitly denies read
// permissions (at workflow level or in jobs.agent.permissions) that the pre-AWF
// prepare step requires. Explicit denials are never widened.
func adaptiveRoutingPermissionConflict(data *WorkflowData) string {
	if data.Permissions.IsExplicitEmpty() {
		return "permissions: {} denies contents: read and actions: read required by adaptive routing"
	}
	checkPerms := func(perms *Permissions, source string) string {
		if perms == nil {
			return ""
		}
		for _, scope := range adaptiveRoutingRequiredReads {
			if level, exists := perms.Get(scope); exists && level == PermissionNone {
				return fmt.Sprintf("%s.%s: none conflicts with adaptive routing (requires %s: read)", source, scope, scope)
			}
		}
		return ""
	}
	if data.Permissions != nil {
		if reason := checkPerms(data.Permissions, "permissions"); reason != "" {
			return reason
		}
	}
	if agentJobCfg, ok := data.Jobs[string(constants.AgentJobName)].(map[string]any); ok {
		if rawPerms, exists := agentJobCfg["permissions"]; exists && rawPerms != nil {
			if permMap, ok := rawPerms.(map[string]any); ok && len(permMap) == 0 {
				return "jobs.agent.permissions: {} denies contents: read and actions: read required by adaptive routing"
			}
			if reason := checkPerms(tokenperms.NewParserFromValue(rawPerms).ToPermissions(), "jobs.agent.permissions"); reason != "" {
				return reason
			}
		}
	}
	return ""
}

func (c *resolver) validateAdaptiveRouting(ctx *workflowBuildContext) error {
	data := ctx.workflowData
	if err := wrapModelPolicyError(ctx.engineSetup.modelDiagnostics.Adaptive); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	setting := data.ModelPolicy.AdaptiveSetting
	if !setting.Enabled {
		return nil
	}
	if reason := adaptiveRoutingIneligibilityWithCache(data, c.actionCache); reason != "" {
		err := NewValidationError("model-routing.adaptive", "true", "cannot enable adaptive routing: "+reason,
			"Update the workflow to meet the requirement, or set adaptive to false.")
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if excluded, hasOther := adaptiveRoutingPullRequestTriggers(data.Triggers.YAML); len(excluded) > 0 && hasOther {
		warning := fmt.Sprintf("model-routing.adaptive on %s skips %s runs because they execute from the pull request branch; these runs will not record routing history",
			data.WorkflowID, strings.Join(excluded, ", "))
		c.emitCountedWarning(console.FormatWarningMessageStderr(warning))
	}
	adaptiveRoutingLog.Printf("model-routing.adaptive enabled for %s", data.WorkflowID)
	return nil
}

// adaptiveRoutingPullRequestTriggers returns the trigger names in a rendered on: YAML
// section that adaptive routing excludes, alongside whether any eligible trigger is declared.
func adaptiveRoutingPullRequestTriggers(onSection string) ([]string, bool) {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(onSection), &parsed); err != nil {
		return nil, false
	}
	var onValue any = parsed
	if v, ok := parsed["on"]; ok {
		onValue = v
	}
	var excluded []string
	hasOther := false
	for _, rawName := range triggers.RawNames(onValue) {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		isExcludedPR := strings.HasPrefix(name, "pull_request_") && name != "pull_request_target"
		if isExcludedPR {
			excluded = append(excluded, name)
		} else {
			hasOther = true
		}
	}
	slices.Sort(excluded)
	excluded = slices.Compact(excluded)
	return excluded, hasOther
}

// adaptiveRoutingPullRequestBaseEligibility builds the conjunction that identifies
// first-attempt, same-repository, non-bot pull_request runs targeting the
// repository's default branch.
func adaptiveRoutingPullRequestBaseEligibility() conditions.ConditionNode {
	return BuildAnd(
		BuildAnd(
			BuildAnd(
				BuildEquals(BuildPropertyAccess("github.run_attempt"), BuildStringLiteral("1")),
				BuildNotFromFork(),
			),
			BuildAnd(
				BuildNotEquals(BuildPropertyAccess("github.event.sender.type"), BuildStringLiteral("Bot")),
				BuildNotEquals(BuildPropertyAccess("github.event.pull_request.user.type"), BuildStringLiteral("Bot")),
			),
		),
		BuildEquals(
			BuildPropertyAccess("github.event.pull_request.base.ref"),
			BuildPropertyAccess("github.event.repository.default_branch"),
		),
	)
}

// adaptiveRoutingPullRequestPrepareCondition gates the pre-run prepare step on
// workflows with a pull_request trigger so fork, bot, non-default-base, and
// re-run PR contexts skip preparation and run ordinary routing cleanly.
func adaptiveRoutingPullRequestPrepareCondition(data *WorkflowData) conditions.ConditionNode {
	if data == nil || !onSectionHasAnyTrigger(data.Triggers.YAML, "pull_request") {
		return nil
	}
	notPR := BuildNotEquals(BuildPropertyAccess("github.event_name"), BuildStringLiteral("pull_request"))
	if data.Triggers.ActivationChecks.UsesCurrentActivationContext() {
		// The lockfile does not pin activation inputs loaded from the PR commit.
		return notPR
	}
	return BuildOr(notPR, adaptiveRoutingPullRequestBaseEligibility())
}

// adaptiveRoutingPullRequestDownstreamCondition gates judge-only evals and
// push_routing_history on workflows with a pull_request trigger. Pull request
// runs must pass prepare-time trust checks.
func adaptiveRoutingPullRequestDownstreamCondition(data *WorkflowData) conditions.ConditionNode {
	if data == nil || !onSectionHasAnyTrigger(data.Triggers.YAML, "pull_request") {
		return nil
	}
	notPR := BuildNotEquals(BuildPropertyAccess("github.event_name"), BuildStringLiteral("pull_request"))
	prepareTrusted := BuildEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.outputs.adaptive_routing_trusted", constants.AgentJobName)),
		BuildStringLiteral("true"),
	)
	return BuildOr(notPR, BuildAnd(adaptiveRoutingPullRequestBaseEligibility(), prepareTrusted))
}

// adaptiveRoutingConcurrencyMode classifies the workflow's run-level concurrency as
// "queued" only when the compiled group is gh-aw's one-per-workflow group without
// cancellation. Accepts both scalar (`concurrency: <group>`) and mapping YAML forms.
func adaptiveRoutingConcurrencyMode(data *WorkflowData) string {
	if data == nil || strings.TrimSpace(data.Concurrency) == "" {
		return "overlapping"
	}
	var parsed struct {
		Concurrency any `yaml:"concurrency"`
	}
	if err := yaml.Unmarshal([]byte(data.Concurrency), &parsed); err != nil {
		return "overlapping"
	}
	var group string
	switch v := parsed.Concurrency.(type) {
	case string:
		group = strings.TrimSpace(v)
	case map[string]any:
		if rawCancel, hasCancel := v["cancel-in-progress"]; hasCancel && rawCancel != nil {
			if cancel, ok := rawCancel.(bool); !ok || cancel {
				return "overlapping"
			}
		}
		if rawGroup, ok := v["group"].(string); ok {
			group = strings.TrimSpace(rawGroup)
		}
	default:
		return "overlapping"
	}
	if group == "gh-aw-${{ github.workflow }}" {
		return "queued"
	}
	if data.Engine != nil && data.Engine.Durable != nil &&
		group == "gh-aw-durable-"+durableWorkflowID(data) {
		return "queued"
	}
	return "overlapping"
}

// adaptiveRoutingMaxRunTimeMinutes returns the longest DAG path of job timeouts in
// minutes from `agent` through `push_routing_history`, counting GitHub Actions'
// 360-minute default for any job without a static positive `timeout-minutes`.
func adaptiveRoutingMaxRunTimeMinutes(byName map[string]*Job) int {
	agentName := string(constants.AgentJobName)
	if byName[agentName] == nil || byName[pushRoutingHistoryJobName] == nil {
		return githubActionsDefaultJobTimeout
	}
	type result struct {
		minutes int
		ok      bool
	}
	memo := map[string]result{agentName: {minutes: effectiveJobTimeoutMinutes(byName[agentName]), ok: true}}
	visiting := map[string]struct{}{}
	var longest func(string) result
	longest = func(name string) result {
		if r, ok := memo[name]; ok {
			return r
		}
		if _, active := visiting[name]; active {
			return result{}
		}
		visiting[name] = struct{}{}
		best := result{}
		if job := byName[name]; job != nil {
			for _, dep := range job.Needs {
				if cand := longest(dep); cand.ok && (!best.ok || cand.minutes > best.minutes) {
					best = cand
				}
			}
			if best.ok {
				best.minutes += effectiveJobTimeoutMinutes(job)
			}
		}
		delete(visiting, name)
		memo[name] = best
		return best
	}
	if r := longest(pushRoutingHistoryJobName); r.ok {
		return r.minutes
	}
	return githubActionsDefaultJobTimeout
}

func effectiveJobTimeoutMinutes(job *Job) int {
	if job == nil {
		return githubActionsDefaultJobTimeout
	}
	if expr := strings.TrimSpace(job.TimeoutMinutesExpression); expr != "" {
		// The compiler stores literal job timeouts (such as "60" for agent or "10" for detection)
		// in TimeoutMinutesExpression; parse positive integer literals before falling back to 360.
		if minutes, err := strconv.Atoi(expr); err == nil && minutes > 0 {
			return minutes
		}
		return githubActionsDefaultJobTimeout
	}
	if job.TimeoutMinutes > 0 {
		return job.TimeoutMinutes
	}
	return githubActionsDefaultJobTimeout
}

// routingGenerationHash returns the workflow definition hash emitted in
// GH_AW_ROUTING_GENERATION (<routingFrontmatterHash>:<bodyHash>). Excluding
// routing tier, goal, and the adaptive setting preserves learned failure history
// across tier-only edits.
func routingGenerationHash(data *WorkflowData) string {
	if data == nil || !isSHA256Hex(data.Document.RoutingFrontmatterHash) || !isSHA256Hex(data.Document.BodyHash) {
		return ""
	}
	return data.Document.RoutingFrontmatterHash + ":" + data.Document.BodyHash
}

func setRoutingCoreEnv(opts *actions.StepOptions, workflowID, generation, engineID, goal string) {
	opts.SetEnv("GH_AW_ROUTING_WORKFLOW", actions.Literal(workflowID))
	opts.SetEnv("GH_AW_ROUTING_GENERATION", actions.Literal(generation))
	opts.SetEnv("GH_AW_ROUTING_ENGINE", actions.Literal(engineID))
	opts.SetEnv("GH_AW_ROUTING_GOAL", actions.Literal(goal))
}

const routingEnabledExpr = actions.Literal("${{ " + modelRoutingActiveDownstream + " && 'true' || 'false' }}")
const routingTrustedExpr = actions.Literal("${{ needs." + string(constants.AgentJobName) + ".outputs.adaptive_routing_trusted }}")

func (c *compilation) generatePrepareAdaptiveRoutingStep(data *WorkflowData) actions.Step {
	step := actions.GitHubScript(c.getCachedActionPin("actions/github-script"), `const path = require('node:path');
const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');
const { setupGlobals } = require(path.join(actionsDir, 'setup_globals.cjs'));
setupGlobals(core, github, context, exec, io, getOctokit);
const { main } = require(path.join(actionsDir, 'prepare_routing_history.cjs'));
await main({ mode: "live" });
`)
	setRoutingCoreEnv(&step.StepOptions, data.WorkflowID, routingGenerationHash(data), strings.ToLower(data.Engine.ID), data.Engine.ModelRouting.Goal)
	step.Name, step.ID = "Prepare adaptive routing summary", prepareRoutingHistoryStepID
	if pr := adaptiveRoutingPullRequestPrepareCondition(data); pr != nil {
		step.If = actions.Literal(RenderCondition(pr))
	}
	if isModelRoutingDynamic(data) {
		step.SetEnv("GH_AW_ROUTING_LEVEL", actions.Literal("${{ "+modelRoutingModeDownstream+" }}"))
		step.SetEnv("GH_AW_ROUTING_DYNAMIC_LEVEL", actions.Literal("true"))
	} else {
		step.SetEnv("GH_AW_ROUTING_LEVEL", actions.Literal(data.Engine.ModelRouting.Mode))
	}
	step.SetEnv("GH_AW_ROUTING_CONCURRENCY_MODE", actions.Literal(adaptiveRoutingConcurrencyMode(data)))
	step.SetEnv("GH_AW_ROUTING_SUMMARY_FILE", actions.Literal("${{ runner.temp }}/awf-adaptive-routing-summary.json"))
	if isModelRoutingRuntimeGuarded(data) {
		step.SetEnv("GH_AW_ROUTING_ENABLED", routingEnabledExpr)
	}
	return step
}

func (c *compilation) finalizeAdaptiveRoutingMaxRunTime(jobs *JobManager, data *WorkflowData) error {
	if !c.adaptiveRoutingActive(data) {
		return nil
	}
	agentJob, exists := jobs.GetJob(string(constants.AgentJobName))
	if !exists || agentJob == nil {
		return errors.New("agent job missing: cannot set adaptive routing time limit")
	}
	minutes := strconv.Itoa(adaptiveRoutingMaxRunTimeMinutes(jobs.GetAllJobs()))
	env := jobsteps.EnvEntry{Key: "GH_AW_ROUTING_MAX_RUN_TIME_MINUTES", Value: minutes, LegacyValue: `"` + minutes + `"`, StepID: prepareRoutingHistoryStepID, Before: "GH_AW_ROUTING_SUMMARY_FILE"}
	return agentJob.steps.FillEnv(prepareRoutingHistoryStepID, env, errors.New("adaptive routing prepare step missing"), errors.New("adaptive routing prepare environment missing"))
}

// augmentPermissionsForAdaptiveRouting grants the agent job missing read permissions
// required by the prepare step without ever overriding explicit
// denials (permissions: {} or explicit none).
func (c *compilation) augmentPermissionsForAdaptiveRouting(data *WorkflowData, permissions *Permissions) {
	if !c.adaptiveRoutingActive(data) || permissions.IsExplicitEmpty() {
		return
	}
	for _, scope := range adaptiveRoutingRequiredReads {
		if _, exists := permissions.Get(scope); !exists {
			permissions.Set(scope, PermissionRead)
		}
	}
}

// addPushRoutingHistoryJob adds the job that records the run in its routing history.
// It runs after conclusion, which builds the unified session the verdict lives in,
// and writes through repo-memory's save loop with its own contents: write token.
// No concurrency group: the save loop converges concurrent writers itself.
func (c *compilation) addPushRoutingHistoryJob(jobs *JobManager, data *WorkflowData) error {
	if !c.adaptiveRoutingActive(data) {
		return nil
	}
	if _, exists := jobs.GetJob(string(constants.ConclusionJobName)); !exists {
		return errors.New("model-routing.adaptive requires the conclusion job, which publishes the run's unified session")
	}
	agentRan := BuildNotEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)), BuildStringLiteral("skipped"))
	jobCond := BuildAnd(BuildFunctionCall("always"), agentRan)
	if prCond := adaptiveRoutingPullRequestDownstreamCondition(data); prCond != nil {
		jobCond = BuildAnd(jobCond, prCond)
	}
	setup := c.prepareStateSetup(data, pushRoutingHistoryJobName)

	if c.settings.GetActionMode().IsScript() {
		setup.cleanup = scriptModeCleanupStepWithJobResult(c.generateScriptModeCleanupStep(data))
	} else if setup.hasRef {
		setup.cleanup = generateRecordJobResultStep()
	}
	history := routingHistoryInput{
		verifyPR: shouldVerifyPullRequestRoutingTrust(data), guarded: isModelRoutingRuntimeGuarded(data),
		artifact: artifactPrefixExprForDownstreamJob(data) + constants.UsageArtifactName.String(),
		env:      c.routingHistoryEnv(data),
	}
	return jobs.AddJob(buildPushRoutingHistoryJob(c.references().generated, setup, history, c.formatFrameworkJobRunsOn(data), RenderCondition(jobCond)))
}

type routingHistoryInput struct {
	verifyPR, guarded bool
	artifact          string
	env               actions.StepOptions
}

func buildPushRoutingHistoryJob(refs actionrefs.References, setup stateJobSetup, history routingHistoryInput, runsOn, condition string) *Job {
	setup.stepSlots = buildPushRoutingHistorySteps(refs, setup, history)
	permissions := tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionActions: PermissionRead, PermissionContents: PermissionWrite})
	job := &Job{
		Name:           pushRoutingHistoryJobName,
		RunsOn:         runsOn,
		Needs:          []string{string(constants.ActivationJobName), string(constants.AgentJobName), string(constants.ConclusionJobName)},
		If:             condition,
		Permissions:    permissions,
		TimeoutMinutes: 10,
	}
	job.addSetup(setup.setupResult)
	return job
}

func shouldVerifyPullRequestRoutingTrust(data *WorkflowData) bool {
	return adaptiveRoutingActive(data) && onSectionHasAnyTrigger(data.Triggers.YAML, "pull_request")
}

func buildVerifyPullRequestRoutingTrustStep(refs actionrefs.References, guarded bool) actions.Step {
	step := runnerTempScriptStep(refs.Pin("actions/github-script"), workflowyaml.GitHubScriptSetupBody(false)+"const { verifyTrustMain } = require('"+SetupActionDestination+"/push_routing_history.cjs');\nawait verifyTrustMain();\n")
	step.Name, step.ID = "Verify pull request routing lockfile", verifyRoutingTrustStepID
	step.If = actions.Literal("github.event_name == 'pull_request'")
	step.SetEnv("GH_AW_ROUTING_PR_TRUSTED", routingTrustedExpr)
	if guarded {
		step.SetEnv("GH_AW_ROUTING_ENABLED", routingEnabledExpr)
	}
	return step
}

func buildPushRoutingHistorySteps(refs actionrefs.References, setup stateJobSetup, history routingHistoryInput) []jobsteps.Slot {
	var steps []actions.Step
	verifyPR := history.verifyPR
	verifiedCond := ""
	if verifyPR {
		steps = append(steps, buildVerifyPullRequestRoutingTrustStep(refs, history.guarded))
		verifiedCond = "github.event_name != 'pull_request' || steps." + verifyRoutingTrustStepID + ".outputs.verified == 'true'"
	}
	downloadCondition := ""
	switch {
	case history.guarded && verifyPR:
		downloadCondition = "(" + modelRoutingActiveDownstream + ") && (" + verifiedCond + ")"
	case history.guarded:
		downloadCondition = modelRoutingActiveDownstream
	case verifyPR:
		downloadCondition = verifiedCond
	}
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    history.artifact,
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download usage artifact",
		IfCondition:     downloadCondition,
		ContinueOnError: new(false),
	}, refs.StrictPin)...)
	steps = append(steps, buildPushRoutingHistoryScriptStep(refs, history.env, verifiedCond))
	setup.slots = append(setup.stepSlots, generatedAt(len(setup.steps), steps...))
	slots := setup.finish(refs, setup.steps)
	if setup.cleanup != nil {
		slots = append(slots, generatedAt(len(setup.steps), setup.cleanup))
	}
	return slots
}

func (c *compilation) routingHistoryEnv(data *WorkflowData) actions.StepOptions {
	engineID := strings.ToLower(data.Engine.ID)
	var env actions.StepOptions
	env.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
	setRoutingCoreEnv(&env, data.WorkflowID, routingGenerationHash(data), engineID, data.Engine.ModelRouting.Goal)
	// A level chosen at run time keeps its own records; otherwise levels share them.
	if isModelRoutingDynamic(data) {
		env.SetEnv("GH_AW_ROUTING_LEVEL", actions.Literal("${{ "+modelRoutingModeDownstream+" }}"))
	}
	if isModelRoutingRuntimeGuarded(data) {
		env.SetEnv("GH_AW_ROUTING_ENABLED", routingEnabledExpr)
	}
	env.SetEnv("GH_AW_ROUTING_EXPLORE_ALLOWED", actions.Literal("${{ needs."+string(constants.AgentJobName)+".outputs.adaptive_routing_explore_allowed }}"))
	env.SetEnv("GH_AW_ROUTING_EXPLORE_REASON", actions.Literal("${{ needs."+string(constants.AgentJobName)+".outputs.adaptive_routing_explore_reason }}"))
	if shouldVerifyPullRequestRoutingTrust(data) {
		env.SetEnv("GH_AW_ROUTING_PR_TRUSTED", routingTrustedExpr)
	}
	env.SetEnv("GH_AW_ROUTING_SESSION_FILE", actions.Literal(path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String(), "aw_session.jsonl")))
	if models := subagentModelDeclarations(data, engineID, false, c.settings.actionCache); models != "" {
		env.SetEnv("GH_AW_INFO_SUB_AGENT_MODELS", actions.Literal(models))
	}
	return env
}

func buildPushRoutingHistoryScriptStep(refs actionrefs.References, env actions.StepOptions, condition string) actions.Step {
	step := runnerTempScriptStep(refs.Pin("actions/github-script"), workflowyaml.GitHubScriptSetupBody(false)+"const { main } = require('"+SetupActionDestination+"/push_routing_history.cjs');\nawait main({ mode: \"live\" });\n")
	step.StepOptions = env
	step.Name, step.ID = "Record the run in the routing history", "push_routing_history"
	if condition != "" {
		step.If = actions.Literal(condition)
	}
	return step
}

// generateRecordJobResultStep exports the job's final GitHub Actions status to
// GITHUB_ENV so the setup action's post-hook (actions/setup/post.js) sees it
// without emitting a second conclusion span.
func generateRecordJobResultStep() actions.Step {
	step := actions.RunStep{Shell: "bash", RunComment: "zizmor: ignore[github-env] - job.status is set by GitHub Actions, not user input.", Run: `if [ -n "${GITHUB_ENV:-}" ]; then
  echo "GH_AW_JOB_RESULT=${GH_AW_JOB_RESULT}" >> "$GITHUB_ENV"
fi
`}
	step.Name = "Record job result for OTLP"
	step.If = actions.Literal("always()")
	step.ContinueOnError = actions.Boolean(true)
	step.SetEnv("GH_AW_JOB_RESULT", actions.Literal("${{ job.status }}"))
	return step
}
