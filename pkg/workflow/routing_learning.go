// This file implements model-routing.learning ("observe" and true/"live"). In both
// modes, when the effective AWF release and apiProxy image support routing learning
// (v0.29.24+), a trusted prepare step in the agent job reads the workflow's history on
// memory/adaptive-routing/<workflow>, verifies earlier saves, computes overlapping-run
// test turns, and writes a bounded evidence summary for AWF (actions/setup/js/prepare_routing_history.cjs).
// After conclusion publishes the unified session, push_routing_history records the run
// (actions/setup/js/push_routing_history.cjs). Workflows that do not opt in, or that a
// repository default skips, compile unchanged.

package workflow

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/goccy/go-yaml"
)

var routingLearningLog = logger.New("workflow:routing_learning")

const (
	routingLearningObserve = "observe"
	routingLearningLive    = "live"
	// routingHistoryBranchRoot is reserved for the routing histories; no repo-memory
	// entry may write it, so the agent can never edit its own record.
	routingHistoryBranchRoot = "memory/adaptive-routing"

	prepareRoutingHistoryStepID          = "prepare_routing_history"
	routingLearningMaxRunTimePlaceholder = "__GH_AW_ROUTING_MAX_RUN_TIME_MINUTES__"
	githubActionsDefaultJobTimeout       = 360
)

// The workflow ID names the history branch, so it must be a valid ref component.
var routingHistoryWorkflowIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$`)

// routingLearningSetting is the effective model-routing.learning value. explicit marks a value
// from the workflow or an import, where an unsupported workflow is an error; a
// repository default skips such a workflow silently.
type routingLearningSetting struct {
	mode     string
	explicit bool
}

// resolveRoutingLearningSetting applies the precedence: the workflow's own value
// (including false), then the first import that sets it, then aw.json, then off.
func resolveRoutingLearningSetting(frontmatter map[string]any, imported string, repoConfig *RepoConfig) (routingLearningSetting, error) {
	value, ok := ExtractMapField(frontmatter, "model-routing")["learning"]
	if !ok && imported != "" {
		if err := decodeModelRoutingJSONDocument(imported, &value); err != nil {
			return routingLearningSetting{}, fmt.Errorf("imported model-routing.learning value is not recognized: %w", err)
		}
		ok = true
	}
	if !ok {
		if repoConfig != nil && (repoConfig.RoutingLearning == routingLearningObserve || repoConfig.RoutingLearning == routingLearningLive) {
			return routingLearningSetting{mode: repoConfig.RoutingLearning}, nil
		}
		return routingLearningSetting{}, nil
	}
	switch v := value.(type) {
	case string:
		if v == routingLearningObserve {
			return routingLearningSetting{mode: v, explicit: true}, nil
		}
	case bool:
		if v {
			return routingLearningSetting{mode: routingLearningLive, explicit: true}, nil
		}
		return routingLearningSetting{explicit: true}, nil
	}
	return routingLearningSetting{}, NewValidationError("model-routing.learning", fmt.Sprint(value), "unsupported learning mode", "Use observe, true, or false.")
}

// apiProxySupportsRoutingLearning reports whether the workflow's effective AWF release
// and apiProxy image support the simplified adaptive selector, last_ok incumbent guard,
// and minimal v2 summaries (AWF v0.29.24+).
func apiProxySupportsRoutingLearning(data *WorkflowData) bool {
	return apiProxySupportsVersion(data, constants.AWFRoutingLearningMinVersion, apiProxyCheckRoutedImage)
}

// shouldEmitRoutingLearningSummaryFile reports whether the primary agent's AWF config
// should include apiProxy.routing.adaptiveSummaryFile.
func shouldEmitRoutingLearningSummaryFile(data *WorkflowData) bool {
	return data != nil &&
		data.RoutingLearningMode != "" &&
		!data.DryRun &&
		!data.UseSamples &&
		!data.IsDetectionRun &&
		!data.IsEvalsRun &&
		apiProxySupportsRoutingLearning(data)
}

// shouldPrepareRoutingLearning reports whether the agent job should run the pre-AWF
// routing-learning prepare step and expose its trusted explore outputs.
func (c *Compiler) shouldPrepareRoutingLearning(data *WorkflowData) bool {
	return !c.dryRun && !c.useSamples && shouldEmitRoutingLearningSummaryFile(data)
}

// routingLearningIneligibility returns why the workflow cannot keep a routing history,
// or "" when it can: its primary model must be chosen by AWF model routing on a
// Copilot, Claude, or Codex engine, it must emit a conclusion job to publish the
// unified session, and it must not be a work-queue worker, a reusable workflow, or
// run experiments.
func routingLearningIneligibility(data *WorkflowData) string {
	if !isModelRoutingEnabled(data) {
		return "its primary model is not chosen by model routing"
	}
	switch strings.ToLower(data.EngineConfig.ID) {
	case string(constants.CopilotEngine), string(constants.ClaudeEngine), string(constants.CodexEngine):
	default:
		return fmt.Sprintf("the %s engine is not supported; recording routing history requires Copilot, Claude, or Codex", data.EngineConfig.ID)
	}
	if isWorkQueueWorker(data) {
		return "work-queue workers are not supported"
	}
	if len(data.Experiments) > 0 {
		return "workflows that run experiments are not supported"
	}
	if hasWorkflowCallTrigger(data.On) {
		return "reusable workflows (on: workflow_call) are not supported, because each caller numbers its own runs"
	}
	if excluded, hasOther := routingLearningPullRequestTriggers(data.On); len(excluded) > 0 && !hasOther {
		return fmt.Sprintf("pull request triggers (%s) run from the pull request branch and are excluded from routing history", strings.Join(excluded, ", "))
	}
	if id := data.WorkflowID; len(id) > 100 || strings.HasSuffix(id, ".lock") || !routingHistoryWorkflowIDPattern.MatchString(id) {
		return fmt.Sprintf("the workflow ID %q cannot name a history branch", id)
	}
	if data.SafeOutputs == nil {
		return "the workflow has no conclusion job to publish the run's unified session"
	}
	return ""
}

// routingLearningPermissionConflict reports when a workflow explicitly denies read
// permissions (at workflow level or in jobs.agent.permissions) that the pre-AWF
// routing-learning prepare step requires. Explicit denials are never widened.
func routingLearningPermissionConflict(data *WorkflowData, mode string) string {
	if data == nil || !apiProxySupportsRoutingLearning(data) {
		return ""
	}
	if strings.TrimSpace(data.Permissions) == "permissions: {}" {
		return "permissions: {} denies contents: read required by routing learning"
	}
	needsActions := mode == routingLearningLive || routingLearningConcurrencyMode(data) == "overlapping"
	checkPerms := func(perms *Permissions, source string) string {
		if perms == nil {
			return ""
		}
		if level, exists := perms.Get(PermissionContents); exists && level == PermissionNone {
			return source + ".contents: none conflicts with routing learning (requires contents: read)"
		}
		if needsActions {
			if level, exists := perms.Get(PermissionActions); exists && level == PermissionNone {
				return source + ".actions: none conflicts with routing learning (requires actions: read)"
			}
		}
		return ""
	}
	if data.Permissions != "" {
		if reason := checkPerms(NewPermissionsParser(data.Permissions).ToPermissions(), "permissions"); reason != "" {
			return reason
		}
	}
	if agentJobCfg, ok := data.Jobs[string(constants.AgentJobName)].(map[string]any); ok {
		if rawPerms, exists := agentJobCfg["permissions"]; exists && rawPerms != nil {
			if permMap, ok := rawPerms.(map[string]any); ok && len(permMap) == 0 {
				return "jobs.agent.permissions: {} denies contents: read required by routing learning"
			}
			if reason := checkPerms(NewPermissionsParserFromValue(rawPerms).ToPermissions(), "jobs.agent.permissions"); reason != "" {
				return reason
			}
		}
	}
	return ""
}

// applyRoutingLearning resolves model-routing.learning once the routing configuration
// is final.
func (c *Compiler) applyRoutingLearning(ctx *workflowBuildContext) error {
	repoConfig, err := c.loadRepoConfig()
	if err != nil {
		repoConfig = nil
	}
	setting, err := resolveRoutingLearningSetting(ctx.frontmatter.Frontmatter, ctx.engineSetup.importsResult.MergedRoutingLearning, repoConfig)
	if err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if setting.mode == "" {
		return nil
	}
	data := ctx.workflowData
	if reason := routingLearningIneligibility(data); reason != "" {
		if !setting.explicit {
			routingLearningLog.Printf("Repository default model-routing.learning skipped for %s: %s", data.WorkflowID, reason)
			return nil
		}
		err := NewValidationError("model-routing.learning", setting.mode, "cannot record routing history: "+reason,
			"Learning needs a router-selected primary model (for example model: router/balanced) on a Copilot, Claude, or Codex engine, and a conclusion job (for example via safe-outputs). Remove learning or set it to false.")
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	mode := setting.mode
	if mode == routingLearningLive && !apiProxySupportsRoutingLearning(data) {
		warning := fmt.Sprintf("model-routing.learning: true requires AWF %s or newer (and a matching apiProxy image); running %s in observe mode without overriding the pinned firewall version",
			constants.AWFRoutingLearningMinVersion, data.WorkflowID)
		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(warning))
		c.IncrementWarningCount()
		mode = routingLearningObserve
	}
	if reason := routingLearningPermissionConflict(data, mode); reason != "" {
		if !setting.explicit {
			routingLearningLog.Printf("Repository default model-routing.learning skipped for %s: %s", data.WorkflowID, reason)
			return nil
		}
		err := NewValidationError("model-routing.learning", mode, "cannot enable routing learning: "+reason,
			"Grant the required read permission (contents: read, plus actions: read for live or overlapping workflows), or set learning to false.")
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if setting.explicit {
		if excluded, hasOther := routingLearningPullRequestTriggers(data.On); len(excluded) > 0 && hasOther {
			warning := fmt.Sprintf("model-routing.learning on %s skips %s runs because they execute from the pull request branch; only default-branch triggers will record routing history",
				data.WorkflowID, strings.Join(excluded, ", "))
			fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(warning))
			c.IncrementWarningCount()
		}
	}
	data.RoutingLearningMode = mode
	routingLearningLog.Printf("model-routing.learning set to %s for %s", mode, data.WorkflowID)
	return nil
}

// routingLearningPullRequestTriggers returns the trigger names in a rendered on: YAML
// section that routing_save_guard.cjs excludes (/^pull_request(?!_target)/), alongside
// whether any other eligible trigger is declared.
func routingLearningPullRequestTriggers(onSection string) ([]string, bool) {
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
	for _, rawName := range rawOnSectionTriggerNames(onValue) {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "pull_request") && name != "pull_request_target" {
			excluded = append(excluded, name)
		} else {
			hasOther = true
		}
	}
	slices.Sort(excluded)
	excluded = slices.Compact(excluded)
	return excluded, hasOther
}

// routingLearningConcurrencyMode classifies the workflow's run-level concurrency as
// "queued" only when the compiled group is gh-aw's one-per-workflow group without
// cancellation. Accepts both scalar (`concurrency: <group>`) and mapping YAML forms.
func routingLearningConcurrencyMode(data *WorkflowData) string {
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
	if data.EngineConfig != nil && data.EngineConfig.Durable != nil &&
		group == "gh-aw-durable-"+durableWorkflowID(data) {
		return "queued"
	}
	return "overlapping"
}

// routingLearningMaxRunTimeMinutes returns the longest DAG path of job timeouts in
// minutes from `agent` through `push_routing_history`, counting GitHub Actions'
// 360-minute default for any job without a static positive `timeout-minutes`.
func routingLearningMaxRunTimeMinutes(byName map[string]*Job) int {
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
// routing tier, goal, and learning settings preserves learned failure history
// across tier-only edits.
func routingGenerationHash(data *WorkflowData) string {
	if data == nil || !isSHA256Hex(data.RoutingFrontmatterHash) || !isSHA256Hex(data.BodyHash) {
		return ""
	}
	return data.RoutingFrontmatterHash + ":" + data.BodyHash
}

// generatePrepareRoutingLearningStep emits the trusted pre-AWF step in the agent job
// that builds the routing-learning evidence summary and exports explore outputs.
func (c *Compiler) generatePrepareRoutingLearningStep(yaml *strings.Builder, data *WorkflowData) {
	if !c.shouldPrepareRoutingLearning(data) {
		return
	}
	engineID := strings.ToLower(data.EngineConfig.ID)
	yaml.WriteString("      - name: Prepare routing learning summary\n")
	yaml.WriteString("        id: " + prepareRoutingHistoryStepID + "\n")
	yaml.WriteString("        uses: " + getCachedActionPin("actions/github-script", data) + "\n")
	yaml.WriteString("        env:\n")
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_WORKFLOW: %q\n", data.WorkflowID)                 //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_GENERATION: %q\n", routingGenerationHash(data))   //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_MODE: %q\n", data.RoutingLearningMode)            //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_ENGINE: %q\n", engineID)                          //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_GOAL: %q\n", data.EngineConfig.ModelRouting.Goal) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if isModelRoutingDynamic(data) {
		yaml.WriteString("          GH_AW_ROUTING_LEVEL: ${{ " + modelRoutingModeDownstream + " }}\n")
		yaml.WriteString("          GH_AW_ROUTING_DYNAMIC_LEVEL: \"true\"\n")
	} else {
		fmt.Fprintf(yaml, "          GH_AW_ROUTING_LEVEL: %q\n", data.EngineConfig.ModelRouting.Mode) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	fmt.Fprintf(yaml, "          GH_AW_ROUTING_CONCURRENCY_MODE: %q\n", routingLearningConcurrencyMode(data)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("          GH_AW_ROUTING_MAX_RUN_TIME_MINUTES: \"" + routingLearningMaxRunTimePlaceholder + "\"\n")
	yaml.WriteString("          GH_AW_ROUTING_SUMMARY_FILE: ${{ runner.temp }}/awf-routing-learning-summary.json\n")
	if isModelRoutingRuntimeGuarded(data) {
		yaml.WriteString("          GH_AW_ROUTING_ENABLED: ${{ " + modelRoutingActiveDownstream + " && 'true' || 'false' }}\n")
	}
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const path = require('node:path');\n")
	yaml.WriteString("            const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');\n")
	yaml.WriteString("            const { setupGlobals } = require(path.join(actionsDir, 'setup_globals.cjs'));\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require(path.join(actionsDir, 'prepare_routing_history.cjs'));\n")
	yaml.WriteString("            await main();\n")
}

// finalizeRoutingLearningMaxRunTime patches GH_AW_ROUTING_MAX_RUN_TIME_MINUTES in the
// agent job's prepare step once all workflow jobs and needs edges have been finalized.
func (c *Compiler) finalizeRoutingLearningMaxRunTime(data *WorkflowData) {
	if !c.shouldPrepareRoutingLearning(data) {
		return
	}
	agentJob, exists := c.jobManager.GetJob(string(constants.AgentJobName))
	if !exists || agentJob == nil {
		return
	}
	maxMinutes := strconv.Itoa(routingLearningMaxRunTimeMinutes(c.jobManager.GetAllJobs()))
	for i, step := range agentJob.Steps {
		if strings.Contains(step, routingLearningMaxRunTimePlaceholder) {
			agentJob.Steps[i] = strings.ReplaceAll(step, routingLearningMaxRunTimePlaceholder, maxMinutes)
		}
	}
}

// augmentPermissionsForRoutingLearning grants the agent job missing read permissions
// required by the pre-AWF routing-learning prepare step without ever overriding explicit
// denials (permissions: {} or explicit none).
func (c *Compiler) augmentPermissionsForRoutingLearning(data *WorkflowData, permissions string) string {
	if !c.shouldPrepareRoutingLearning(data) {
		return permissions
	}
	if strings.TrimSpace(data.Permissions) == "permissions: {}" {
		return permissions
	}
	parsed := NewPermissionsParser(permissions).ToPermissions()
	changed := false
	if _, exists := parsed.Get(PermissionContents); !exists {
		parsed.Set(PermissionContents, PermissionRead)
		changed = true
	}
	if data.RoutingLearningMode == routingLearningLive || routingLearningConcurrencyMode(data) == "overlapping" {
		if _, exists := parsed.Get(PermissionActions); !exists {
			parsed.Set(PermissionActions, PermissionRead)
			changed = true
		}
	}
	if !changed {
		return permissions
	}
	return filterJobLevelPermissions(parsed.RenderToYAML())
}

// validateRepoMemoryBranchesNotReserved rejects repo-memory branches inside the routing
// histories' namespace, which only push_routing_history and gh aw routing reset write.
func validateRepoMemoryBranchesNotReserved(config *RepoMemoryConfig) error {
	if config == nil {
		return nil
	}
	for _, memory := range config.Memories {
		if memory.Wiki {
			continue
		}
		if memory.BranchName == routingHistoryBranchRoot || strings.HasPrefix(memory.BranchName, routingHistoryBranchRoot+"/") {
			return NewValidationError("tools.repo-memory.branch-name", memory.BranchName, routingHistoryBranchRoot+"/ is reserved for adaptive routing histories",
				"Choose another branch name or branch-prefix for this repo-memory entry.")
		}
	}
	return nil
}

func (c *Compiler) routingJudgeEnabled(data *WorkflowData) bool {
	return data.RoutingLearningMode != "" && !data.DryRun && !c.dryRun && !data.UseSamples && !c.useSamples
}

// addPushRoutingHistoryJob adds the job that records the run in its routing history.
// It runs after conclusion, which builds the unified session the verdict lives in,
// and writes through repo-memory's save loop with its own contents: write token.
// No concurrency group: the save loop converges concurrent writers itself.
func (c *Compiler) addPushRoutingHistoryJob(data *WorkflowData) error {
	if !c.routingJudgeEnabled(data) {
		return nil
	}
	if _, exists := c.jobManager.GetJob(string(constants.ConclusionJobName)); !exists {
		return errors.New("model-routing.learning requires the conclusion job, which publishes the run's unified session")
	}
	if routingGenerationHash(data) == "" {
		return errors.New("model-routing.learning requires the workflow's frontmatter and body hashes, which identify its definition")
	}
	permissions := NewPermissionsFromMap(map[PermissionScope]PermissionLevel{PermissionActions: PermissionRead, PermissionContents: PermissionWrite})
	agentRan := BuildNotEquals(BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)), BuildStringLiteral("skipped"))
	return c.jobManager.AddJob(&Job{
		Name:           pushRoutingHistoryJobName,
		RunsOn:         c.formatFrameworkJobRunsOn(data),
		Needs:          []string{string(constants.ActivationJobName), string(constants.AgentJobName), string(constants.ConclusionJobName)},
		If:             RenderCondition(BuildAnd(BuildFunctionCall("always"), agentRan)),
		Permissions:    permissions.RenderToYAML(),
		TimeoutMinutes: 10,
		Steps:          c.buildPushRoutingHistorySteps(data),
	})
}

func (c *Compiler) buildPushRoutingHistorySteps(data *WorkflowData) []string {
	var steps []string
	setupRef := c.resolveActionReference("./actions/setup", data)
	if setupRef != "" || c.actionMode.IsScript() {
		traceID := fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", constants.ActivationJobName)
		steps = append(steps, c.generateCheckoutActionsFolder(data)...)
		steps = append(steps, c.generateSetupStepForJob(pushRoutingHistoryJobName, data, setupRef, SetupActionDestination, false, traceID, setupParentSpanNeedsExpr(constants.ActivationJobName), "")...)
	}
	downloadCondition := ""
	if isModelRoutingRuntimeGuarded(data) {
		downloadCondition = modelRoutingActiveDownstream
	}
	steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		ArtifactName:    artifactPrefixExprForDownstreamJob(data) + constants.UsageArtifactName.String(),
		DownloadPath:    path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String()),
		StepName:        "Download usage artifact",
		IfCondition:     downloadCondition,
		ContinueOnError: new(false),
	}, c.getActionPin)...)
	steps = append(steps, c.buildPushRoutingHistoryScriptStep(data))
	if c.actionMode.IsDev() {
		steps = append(steps, c.generateRestoreActionsSetupStep())
	}
	if c.actionMode.IsScript() {
		steps = append(steps, c.generateScriptModeCleanupStepWithJobResult(data))
	} else if setupRef != "" {
		steps = append(steps, generateRecordJobResultStep())
	}
	return steps
}

func (c *Compiler) buildPushRoutingHistoryScriptStep(data *WorkflowData) string {
	engineID := strings.ToLower(data.EngineConfig.ID)
	var step strings.Builder
	step.WriteString("      - name: Record the run in the routing history\n")
	step.WriteString("        id: push_routing_history\n")
	step.WriteString("        uses: " + getCachedActionPin("actions/github-script", data) + "\n")
	step.WriteString("        env:\n")
	step.WriteString("          GH_TOKEN: ${{ github.token }}\n")
	// Quoted, so a workflow ID such as null or 1e3 stays a string.
	fmt.Fprintf(&step, "          GH_AW_ROUTING_WORKFLOW: %q\n", data.WorkflowID)                 //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          GH_AW_ROUTING_GENERATION: %q\n", routingGenerationHash(data))   //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          GH_AW_ROUTING_MODE: %q\n", data.RoutingLearningMode)            //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          GH_AW_ROUTING_ENGINE: %q\n", engineID)                          //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(&step, "          GH_AW_ROUTING_GOAL: %q\n", data.EngineConfig.ModelRouting.Goal) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	// A level chosen at run time keeps its own records; otherwise levels share them.
	if isModelRoutingDynamic(data) {
		step.WriteString("          GH_AW_ROUTING_LEVEL: ${{ " + modelRoutingModeDownstream + " }}\n")
	}
	if isModelRoutingRuntimeGuarded(data) {
		step.WriteString("          GH_AW_ROUTING_ENABLED: ${{ " + modelRoutingActiveDownstream + " && 'true' || 'false' }}\n")
	}
	if c.shouldPrepareRoutingLearning(data) {
		step.WriteString("          GH_AW_ROUTING_EXPLORE_ALLOWED: ${{ needs." + string(constants.AgentJobName) + ".outputs.routing_learning_explore_allowed }}\n")
		step.WriteString("          GH_AW_ROUTING_EXPLORE_REASON: ${{ needs." + string(constants.AgentJobName) + ".outputs.routing_learning_explore_reason }}\n")
	}
	step.WriteString("          GH_AW_ROUTING_SESSION_FILE: " + path.Join(constants.TmpGhAwDir, constants.UsageArtifactName.String(), "aw_session.jsonl") + "\n")
	writeSubagentModelDeclarations(&step, data, engineID)
	step.WriteString("        with:\n")
	step.WriteString("          script: |\n")
	step.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	step.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	step.WriteString("            const { main } = require('" + SetupActionDestination + "/push_routing_history.cjs');\n")
	step.WriteString("            await main();\n")
	return step.String()
}

// generateRecordJobResultStep exports the job's final GitHub Actions status to
// GITHUB_ENV so the setup action's post-hook (actions/setup/post.js) sees it
// without emitting a second conclusion span.
func generateRecordJobResultStep() string {
	return `      - name: Record job result for OTLP
        if: always()
        continue-on-error: true
        shell: bash
        env:
          GH_AW_JOB_RESULT: ${{ job.status }}
        run: | # zizmor: ignore[github-env] - job.status is set by GitHub Actions, not user input.
          if [ -n "${GITHUB_ENV:-}" ]; then
            echo "GH_AW_JOB_RESULT=${GH_AW_JOB_RESULT}" >> "$GITHUB_ENV"
          fi
`
}
