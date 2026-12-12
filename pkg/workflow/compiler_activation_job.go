package workflow

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/goccy/go-yaml"
)

var compilerActivationJobLog = logger.New("workflow:compiler_activation_job")

const (
	activationSymlinkAgentDir  = constants.GithubDir + "agents"
	activationSymlinkSkillDir  = constants.GithubDir + "skills"
	activationSymlinkPromptDir = constants.GithubDir + "prompts"
)

const pullRequestBaseSHAExpression = "(github.event_name == 'pull_request' || github.event_name == 'pull_request_review' || github.event_name == 'pull_request_review_comment') && github.event.pull_request != null && github.event.pull_request.base.sha"

var activationMetadataTriggerFields = map[string]struct{}{
	"activation-context": {},
	"admission":          {},
	"reaction":           {},
	"status-comment":     {},
	"command":            {},
	"slash_command":      {},
	"label_command":      {},
	"stop-after":         {},
	"github-token":       {},
	"github-app":         {},
}

// buildActivationJob creates the activation job that handles timestamp checking, reactions, and locking.
// This job depends on the pre-activation job if it exists, and runs before the main agent job.
func (c *Compiler) buildActivationJob(data *WorkflowData, preActivationJobCreated bool, workflowRunRepoSafety string, lockFilename string) (*Job, error) {
	ctx, err := c.newActivationJobBuildContext(data, preActivationJobCreated, workflowRunRepoSafety, lockFilename)
	if err != nil {
		return nil, fmt.Errorf("failed to create activation job build context: %w", err)
	}
	if !c.effectiveStrictMode(data.RawFrontmatter) {
		ctx.steps = append(ctx.steps, buildPolicyStrictEnforcementStep()...)
	}

	if err := c.addActivationFeedbackAndValidationSteps(ctx); err != nil {
		return nil, fmt.Errorf("failed to add activation feedback and validation steps: %w", err)
	}
	if err := c.addActivationRepositoryAndOutputSteps(ctx); err != nil {
		return nil, fmt.Errorf("failed to add activation repository and output steps: %w", err)
	}
	c.addActivationSkillInstallSteps(ctx)
	if err := c.addActivationCommandAndLabelOutputs(ctx); err != nil {
		return nil, fmt.Errorf("failed to add activation command and label outputs: %w", err)
	}
	ctx.steps = append(ctx.steps, buildRuntimeFeaturesSummaryStep()...)

	c.configureActivationNeedsAndCondition(ctx)
	compilerActivationJobLog.Print("Generating prompt in activation job")
	if err := c.generatePromptInActivationJob(&ctx.steps, data, preActivationJobCreated, ctx.customJobsBeforeActivation, ctx.outputs); err != nil {
		return nil, err
	}
	c.addWorkQueueSnapshotStep(ctx)
	c.addActivationArtifactUploadStep(ctx)
	if len(ctx.steps) == 0 {
		ctx.steps = append(ctx.steps, "      - run: echo \"Activation success\"\n")
	}

	if c.actionMode.IsScript() {
		ctx.steps = append(ctx.steps, c.generateScriptModeCleanupStep(data))
	}

	permissions, err := c.buildActivationPermissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to build activation permissions: %w", err)
	}

	env := buildDailyAICActivationJobEnv(data)
	if env == nil {
		env = map[string]string{}
	}
	return &Job{
		Name:                       string(constants.ActivationJobName),
		If:                         ctx.activationCondition,
		HasWorkflowRunSafetyChecks: workflowRunRepoSafety != "",
		RunsOn:                     c.formatFrameworkJobRunsOn(data),
		Permissions:                permissions,
		Environment:                c.buildActivationEnvironment(ctx),
		Env:                        env,
		Steps:                      ctx.steps,
		Outputs:                    ctx.outputs,
		Needs:                      ctx.activationNeeds,
	}, nil
}

func addActivationInteractionPermissions(
	perms *Permissions,
	options activationInteractionPermissionsOptions,
) {
	if perms == nil {
		return
	}
	permsMap := make(map[PermissionScope]PermissionLevel)
	addActivationInteractionPermissionsMap(permsMap, options)
	for scope, level := range permsMap {
		perms.Set(scope, level)
	}
}

type activationInteractionPermissionsOptions struct {
	onSection                         string
	hasReaction                       bool
	reactionIncludesIssues            bool
	reactionIncludesPullRequests      bool
	reactionIncludesDiscussions       bool
	hasStatusComment                  bool
	statusCommentIncludesIssues       bool
	statusCommentIncludesPullRequests bool
	statusCommentIncludesDiscussions  bool
}

func addActivationInteractionPermissionsMap(
	permsMap map[PermissionScope]PermissionLevel,
	options activationInteractionPermissionsOptions,
) {
	if !options.hasReaction && !options.hasStatusComment {
		return
	}

	// Fallback for unit tests or synthetic WorkflowData instances that do not populate the "on" section.
	// Real compiled workflows always have a populated trigger section.
	if options.onSection == "" {
		compilerActivationJobLog.Print("Empty on section while computing activation permissions; using broad fallback permissions")
		addBroadActivationInteractionPermissions(permsMap, options)
		return
	}

	eventSet, eventSetParsed := activationEventSet(options.onSection)
	if !eventSetParsed {
		compilerActivationJobLog.Print("Unable to parse activation trigger events while computing permissions; using broad fallback permissions")
		addBroadActivationInteractionPermissions(permsMap, options)
		return
	}

	hasIssuesEvent := setutil.Contains(eventSet, "issues")
	hasIssueCommentEvent := setutil.Contains(eventSet, "issue_comment")
	hasPullRequestEvent := setutil.Contains(eventSet, "pull_request")
	hasPullRequestReviewCommentEvent := setutil.Contains(eventSet, "pull_request_review_comment")
	hasDiscussionEvent := setutil.Contains(eventSet, "discussion")
	hasDiscussionCommentEvent := setutil.Contains(eventSet, "discussion_comment")

	if options.hasReaction {
		// Reactions on issues, issue comments, and pull requests use issues endpoints.
		needsIssuesWriteForIssueEvents := options.reactionIncludesIssues && (hasIssuesEvent || hasIssueCommentEvent)
		needsIssuesWriteForPullRequestEvents := options.reactionIncludesPullRequests && hasPullRequestEvent
		needsIssuesWriteForReaction := needsIssuesWriteForIssueEvents || needsIssuesWriteForPullRequestEvents
		if needsIssuesWriteForReaction {
			permsMap[PermissionIssues] = PermissionWrite
		}
		// Reactions on pull requests and PR review comments require pull-requests: write.
		// issue_comment events also fire for PR comments (slash_command with events:[pull_request_comment]
		// compiles to issue_comment), so pull-requests: write is also needed when issue_comment is present.
		if options.reactionIncludesPullRequests && (hasPullRequestEvent || hasPullRequestReviewCommentEvent || hasIssueCommentEvent) {
			permsMap[PermissionPullRequests] = PermissionWrite
		}
		// Reactions on discussions use GraphQL discussion APIs.
		if options.reactionIncludesDiscussions && (hasDiscussionEvent || hasDiscussionCommentEvent) {
			permsMap[PermissionDiscussions] = PermissionWrite
		}
	}

	if options.hasStatusComment {
		// Status comments for issue and pull request related events use issue comment endpoints.
		if (options.statusCommentIncludesIssues && (hasIssuesEvent || hasIssueCommentEvent)) ||
			(options.statusCommentIncludesPullRequests && (hasPullRequestEvent || hasPullRequestReviewCommentEvent)) {
			permsMap[PermissionIssues] = PermissionWrite
		}
		// Status comments for discussions use discussion comment APIs and can be disabled via frontmatter.
		if options.statusCommentIncludesDiscussions && (hasDiscussionEvent || hasDiscussionCommentEvent) {
			permsMap[PermissionDiscussions] = PermissionWrite
		}
	}
}

func addBroadActivationInteractionPermissions(
	permsMap map[PermissionScope]PermissionLevel,
	options activationInteractionPermissionsOptions,
) {
	if !options.hasReaction && !options.hasStatusComment {
		return
	}

	needsIssuesWriteForReaction := options.hasReaction && (options.reactionIncludesIssues || options.reactionIncludesPullRequests)
	needsIssuesWriteForStatusComment := options.hasStatusComment &&
		(options.statusCommentIncludesIssues || options.statusCommentIncludesPullRequests)
	if needsIssuesWriteForReaction || needsIssuesWriteForStatusComment {
		permsMap[PermissionIssues] = PermissionWrite
	}
	if options.hasReaction && options.reactionIncludesPullRequests {
		permsMap[PermissionPullRequests] = PermissionWrite
	}
	if (options.hasReaction && options.reactionIncludesDiscussions) ||
		(options.hasStatusComment && options.statusCommentIncludesDiscussions) {
		permsMap[PermissionDiscussions] = PermissionWrite
	}
}

func shouldIncludeIssueReactions(data *WorkflowData) bool {
	if data == nil || data.ReactionIssues == nil {
		return true
	}
	return *data.ReactionIssues
}

func shouldIncludePullRequestReactions(data *WorkflowData) bool {
	if data == nil || data.ReactionPullRequests == nil {
		return true
	}
	return *data.ReactionPullRequests
}

func shouldIncludeDiscussionReactions(data *WorkflowData) bool {
	if data == nil || data.ReactionDiscussions == nil {
		return true
	}
	return *data.ReactionDiscussions
}

func shouldIncludeIssueStatusComments(data *WorkflowData) bool {
	if data == nil || data.StatusCommentIssues == nil {
		return true
	}
	return *data.StatusCommentIssues
}

func shouldIncludePullRequestStatusComments(data *WorkflowData) bool {
	if data == nil || data.StatusCommentPullRequests == nil {
		return true
	}
	return *data.StatusCommentPullRequests
}

func shouldIncludeDiscussionStatusComments(data *WorkflowData) bool {
	if data == nil || data.StatusCommentDiscussions == nil {
		return true
	}
	return *data.StatusCommentDiscussions
}

func activationEventSet(onSection string) (map[string]struct {
}, bool) {
	events := make(map[string]struct {
	})
	var onData map[string]any
	if err := yaml.Unmarshal([]byte(onSection), &onData); err != nil {
		compilerActivationJobLog.Printf("Failed to parse on section for activation permission scoping: %v", err)
		return events, false
	}

	onValue, hasOn := onData["on"]
	if !hasOn {
		compilerActivationJobLog.Print("No top-level on key found while parsing activation permission events")
		return events, false
	}

	switch v := onValue.(type) {
	case string:
		events[v] = struct {
		}{}
	case []any:
		for _, item := range v {
			if eventName, ok := item.(string); ok {
				events[eventName] = struct {
				}{}
			}
		}
	case map[string]any:
		for eventName := range v {
			if isActivationMetadataTriggerField(eventName) {
				continue
			}
			events[eventName] = struct {
			}{}
		}
	default:
		compilerActivationJobLog.Printf("Unsupported on section type for activation permission scoping: %T", onValue)
		return events, false
	}

	return events, true
}

func isActivationMetadataTriggerField(eventName string) bool {
	_, isMetadataField := activationMetadataTriggerFields[eventName]
	return isMetadataField
}

// buildCentralizedCommandOnSection builds a synthetic "on" YAML section from command events.
// Centralized slash_command workflows compile to workflow_dispatch, so their activation job
// does not expose the original event triggers. This helper reconstructs the equivalent GitHub
// event names to allow addActivationInteractionPermissionsMap to compute the right permissions.
func buildCentralizedCommandOnSection(commandEvents []string) string {
	filteredEvents := FilterCommentEvents(commandEvents)
	// Map to actual GitHub event names and deduplicate.
	eventSet := make(map[string]struct {
	})
	for _, mapping := range filteredEvents {
		eventSet[GetActualGitHubEventName(mapping.EventName)] = struct {
		}{}
	}
	if len(eventSet) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("on:\n")
	// Derive ordering from GetAllCommentEvents to stay consistent with the rest of the codebase.
	seen := make(map[string]struct {
	})
	for _, mapping := range GetAllCommentEvents() {
		name := GetActualGitHubEventName(mapping.EventName)
		if setutil.Contains(eventSet, name) && !setutil.Contains(seen, name) {
			seen[name] = struct {
			}{}
			b.WriteString("  " + name + ":\n    types: [created]\n")
		}
	}
	return b.String()
}

// generatePromptInActivationJob generates the prompt creation steps and adds them to the activation job
// This creates the prompt.txt file that will be uploaded as an artifact and downloaded by the agent job
// beforeActivationJobs is the list of custom job names that run before (i.e., are dependencies of) activation.
// Passing nil or an empty slice means no custom jobs run before activation; expressions referencing any
// custom job will be filtered out of the substitution step to avoid actionlint errors.
func (c *Compiler) generatePromptInActivationJob(steps *[]string, data *WorkflowData, preActivationJobCreated bool, beforeActivationJobs []string, outputs map[string]string) error {
	compilerActivationJobLog.Print("Generating prompt steps in activation job")

	// Use a string builder to collect the YAML
	var yaml strings.Builder

	// Call the existing generatePrompt method to get all the prompt steps
	if err := c.generatePrompt(&yaml, data, preActivationJobCreated, beforeActivationJobs); err != nil {
		return fmt.Errorf("generate credential-free prompt steps: %w", err)
	}
	if systemPromptMode(data) != "" {
		outputs["system_prompt_mode"] = "${{ steps.create-system-prompt.outputs.mode }}"
		if lazySystemPromptSupported(data) {
			outputs["system_prompt_manifest_sha256"] = "${{ steps.create-system-prompt.outputs.system_prompt_manifest_sha256 }}"
		}
	}

	// Append the generated YAML content as a single string to steps
	yamlContent, err := rewriteActivationPromptOutputs(yaml.String(), outputs)
	if err != nil {
		return err
	}
	*steps = append(*steps, yamlContent)

	compilerActivationJobLog.Print("Prompt generation steps added to activation job")
	return nil
}

// generateResolveHostRepoStep generates a step that resolves the platform (host) repository
// for the activation job checkout using the job.workflow_* context fields.
//
// job.workflow_repository provides the owner/repo of the currently executing workflow file,
// correctly identifying the platform repo in all relay patterns (cross-repo workflow_call,
// event-driven relays like on: issue_comment, on: push, and cross-org scenarios).
//
// The step emits two distinct ref outputs:
//   - target_checkout_ref: the immutable commit SHA from job.workflow_sha, used by
//     actions/checkout to pin the activation checkout to the exact executing revision.
//   - target_ref: the branch/tag ref parsed from job.workflow_ref (e.g. refs/heads/main),
//     used by dispatch_workflow safe outputs as the dispatch ref. The GitHub workflow
//     dispatch API only accepts branch/tag refs, not commit SHAs.
func (c *Compiler) generateResolveHostRepoStep(data *WorkflowData) string {
	var step strings.Builder
	step.WriteString("      - name: Resolve host repo for activation checkout\n")
	step.WriteString("        id: resolve-host-repo\n")
	step.WriteString("        uses: " + c.getCachedActionPin("actions/github-script", data) + "\n")
	step.WriteString("        env:\n")
	step.WriteString("          JOB_WORKFLOW_REPOSITORY: ${{ job.workflow_repository }}\n")
	step.WriteString("          JOB_WORKFLOW_SHA: ${{ job.workflow_sha }}\n")
	step.WriteString("          JOB_WORKFLOW_REF: ${{ job.workflow_ref }}\n")
	step.WriteString("          JOB_WORKFLOW_FILE_PATH: ${{ job.workflow_file_path }}\n")
	step.WriteString("        with:\n")
	step.WriteString("          script: |\n")
	step.WriteString(generateGitHubScriptWithRequire("resolve_host_repo.cjs"))
	return step.String()
}

// generateCheckoutGitHubFolderForActivation generates the activation checkout.
// Unlike generateCheckoutGitHubFolder, this method doesn't skip
// the checkout when the agent job will have a full repository checkout, because the activation job
// runs before the agent job and needs independent access to workflow files for runtime imports during
// prompt generation.
func (c *Compiler) generateCheckoutGitHubFolderForActivation(data *WorkflowData, fullCheckout bool) []string {
	// Check if action-tag is specified - if so, skip checkout
	if activationCheckoutDisabledByActionTag(data) {
		compilerActivationJobLog.Print("Skipping .github checkout in activation: action-tag specified")
		return nil
	}

	// Note: We don't check data.Permissions for contents read access here because
	// the activation job ALWAYS gets contents:read added to its permissions (see buildActivationJob
	// around line 720). The workflow's original permissions may not include contents:read,
	// but the activation job will always have it for GitHub API access and runtime imports.
	// The agent job uses only the user-specified permissions (no automatic contents:read augmentation).

	// For workflow_call triggers, checkout the callee (platform) repository using the target_repo
	// and target_checkout_ref outputs from the resolve-host-repo step. That step uses
	// job.workflow_repository and job.workflow_sha to identify the platform repo and pin to the
	// exact commit, correctly handling all relay patterns including cross-repo and cross-org scenarios.
	// (target_checkout_ref carries the SHA; target_ref carries the dispatch-compatible branch/tag ref.)
	//
	// Inlined imports normally need no callee checkout. The SDK still needs it
	// to stage repository agents from the workflow repository, not the caller.
	var extraPaths []string
	if !fullCheckout {
		extraPaths = c.activationSparseCheckoutExtraPaths(data)
	}

	cm := NewCheckoutManager(nil)
	activationToken := c.resolveActivationToken(data)
	if needsActivationHostRepoCheckout(data) {
		compilerActivationJobLog.Print("Adding cross-repo-aware .github checkout for workflow_call trigger")
		cm.SetCrossRepoTargetRepo("${{ steps.resolve-host-repo.outputs.target_repo }}")
		cm.SetCrossRepoTargetRef("${{ steps.resolve-host-repo.outputs.target_checkout_ref }}")
		checkoutRef := cm.GetCrossRepoTargetRef()
		if data.EngineConfig != nil && data.EngineConfig.CopilotSDK {
			if !data.ActivationContextCurrent {
				checkoutRef = fmt.Sprintf("${{ (steps.resolve-host-repo.outputs.target_repo == github.repository && %s) || steps.resolve-host-repo.outputs.target_checkout_ref }}", pullRequestBaseSHAExpression)
			}
		} else if prCheckoutRef := activationCheckoutRef(data, "steps.resolve-host-repo.outputs.target_checkout_ref"); prCheckoutRef != "" {
			checkoutRef = prCheckoutRef
		}
		checkoutSteps := cm.generateActivationCheckoutStep(
			cm.GetCrossRepoTargetRepo(),
			checkoutRef,
			activationToken,
			c.getActionPin,
			fullCheckout,
			extraPaths...,
		)
		// When no custom token is configured, GITHUB_TOKEN is scoped to the calling
		// repository and cannot read a private callee repository in cross-repo invocations
		// (e.g. nbcnews/tvOS-App calling nbcnews/.github). Add an if: condition so the
		// checkout is only attempted for same-repo invocations where GITHUB_TOKEN works.
		// For cross-repo scenarios, users can enable the checkout by configuring
		// activation-github-token or activation-github-app in the workflow frontmatter.
		if activationTokenMayUseGitHubToken(data) {
			compilerActivationJobLog.Print("Activation token may use GITHUB_TOKEN — restricting cross-repo checkout to same-repo invocations")
			checkoutSteps = addSameRepoIfConditionToSteps(checkoutSteps)
		}
		return checkoutSteps
	}

	compilerActivationJobLog.Printf("Adding activation checkout: full=%t", fullCheckout)
	return cm.generateActivationCheckoutStep("", activationCheckoutRef(data, "github.sha"), activationToken, c.getActionPin, fullCheckout, extraPaths...)
}

func needsActivationHostRepoCheckout(data *WorkflowData) bool {
	return data != nil && hasWorkflowCallTrigger(data.On) && (!data.InlinedImports || (data.EngineConfig != nil && data.EngineConfig.CopilotSDK))
}

// activationCheckoutDisabledByActionTag reports whether action-tag supplies setup
// assets outside the workspace, making the activation checkout unnecessary.
func activationCheckoutDisabledByActionTag(data *WorkflowData) bool {
	if data == nil || data.Features == nil {
		return false
	}
	actionTagVal, exists := data.Features["action-tag"]
	actionTagStr, ok := actionTagVal.(string)
	return exists && ok && actionTagStr != ""
}

// activationSparseCheckoutExtraPaths returns additional activation-job sparse checkout
// paths beyond the default .github and .agents directories.
func (c *Compiler) activationSparseCheckoutExtraPaths(data *WorkflowData) []string {
	var extraPaths []string
	if c.actionMode.IsDev() {
		compilerActivationJobLog.Print("Dev mode: adding actions/setup to sparse-checkout to preserve local action post step")
		extraPaths = append(extraPaths, "actions/setup")
	}

	defaultSparseCheckoutDirs := map[string]struct{}{".github": {}, ".agents": {}}
	for _, folder := range c.engineRegistry.GetAllAgentManifestFolders() {
		if !setutil.Contains(defaultSparseCheckoutDirs, folder) {
			extraPaths = append(extraPaths, folder)
		}
	}
	for _, folder := range localSkillSparseCheckoutTopLevelDirs(data) {
		if !setutil.Contains(defaultSparseCheckoutDirs, folder) {
			extraPaths = append(extraPaths, folder)
		}
	}
	if data != nil {
		for _, folder := range data.AmbientFolders {
			if !setutil.Contains(defaultSparseCheckoutDirs, folder) {
				extraPaths = append(extraPaths, folder)
			}
		}
	}
	compilerActivationJobLog.Printf("Adding %d engine-specific dirs to sparse-checkout: %v", len(extraPaths), extraPaths)

	repoRoot := c.gitRoot
	if repoRoot == "" {
		if cwd, err := os.Getwd(); err == nil {
			repoRoot = cwd
		}
	}
	return resolveSymlinkExtraPaths(repoRoot, extraPaths)
}

// activationCheckoutRef returns the ref expression for activation checkout.
// It returns an empty string when the workflow has no pull-request event whose payload
// includes a pull request, or when on.activation-context: current opts out of the base
// SHA pin. fallbackExpression must be a raw GitHub Actions expression without a ${{ }} wrapper.
func activationCheckoutRef(data *WorkflowData, fallbackExpression string) string {
	if data == nil || data.ActivationContextCurrent || !onSectionHasAnyTrigger(data.On, "pull_request", "pull_request_review", "pull_request_review_comment") {
		return ""
	}
	return fmt.Sprintf("${{ %s || %s }}", pullRequestBaseSHAExpression, fallbackExpression)
}

// warnActivationContextCurrentPullRequest warns once per compile when on.activation-context: current
// disables the pull request base SHA activation pin, so PR authors can change the agent's instructions.
func (c *Compiler) warnActivationContextCurrentPullRequest(data *WorkflowData, markdownPath string) {
	if data == nil || !data.ActivationContextCurrent || !onSectionHasAnyTrigger(data.On, "pull_request", "pull_request_review", "pull_request_review_comment") {
		return
	}
	compilerActivationJobLog.Print("on.activation-context: current disables the pull request base SHA activation pin")
	msg := "on.activation-context: current loads the activation prompt, runtime imports, skills, and agent configuration " +
		"from the pull request commit instead of the base SHA, so pull request authors can change the agent's instructions. " +
		"Use the default activation-context: base unless every author who can trigger this workflow is trusted."
	fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", msg))
	c.IncrementWarningCount()
}

// onSectionHasAnyTrigger reports whether a rendered on: YAML section contains a trigger.
// Structured parsing provides exact key matching for security-sensitive triggers,
// unlike the legacy substring check used by hasWorkflowCallTrigger.
func onSectionHasAnyTrigger(onSection string, triggers ...string) bool {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(onSection), &parsed); err != nil {
		return false
	}
	if onValue, ok := parsed["on"]; ok {
		for _, trigger := range triggers {
			if frontmatterHasTrigger(onValue, trigger) {
				return true
			}
		}
		return false
	}
	for _, trigger := range triggers {
		if frontmatterHasTrigger(parsed, trigger) {
			return true
		}
	}
	return false
}

func localSkillSparseCheckoutTopLevelDirs(data *WorkflowData) []string {
	if data == nil {
		return nil
	}
	refs := append([]SkillReference(nil), data.SkillReferences...)
	if len(refs) == 0 && len(data.Skills) > 0 {
		refs = make([]SkillReference, 0, len(data.Skills))
		for _, skill := range data.Skills {
			skill = strings.TrimSpace(skill)
			if skill == "" {
				continue
			}
			refs = append(refs, SkillReference{Skill: skill})
		}
	}
	if len(refs) == 0 {
		return nil
	}

	seen := map[string]struct{}{}
	result := make([]string, 0, len(refs))
	for _, ref := range refs {
		spec := strings.TrimSpace(ref.Skill)
		if !parseSkillRefSpec(spec).isLocal {
			continue
		}
		normalized := strings.TrimPrefix(strings.ReplaceAll(spec, "\\", "/"), "./")
		if normalized == "" {
			continue
		}
		parts := strings.Split(normalized, "/")
		invalid := false
		topLevel := ""
		for i, part := range parts {
			if part == "" || part == "." || part == ".." {
				invalid = true
				break
			}
			if i == 0 {
				topLevel = part
			}
		}
		if invalid {
			continue
		}

		if topLevel == "" {
			continue
		}
		if _, ok := seen[topLevel]; ok {
			continue
		}
		seen[topLevel] = struct{}{}
		result = append(result, topLevel)
	}

	return result
}

// addSameRepoIfConditionToSteps injects an if: condition into each step that restricts
// execution to same-repo workflow_call invocations. This prevents checkout steps from
// failing when GITHUB_TOKEN cannot read a private callee repository in cross-repo scenarios.
func addSameRepoIfConditionToSteps(steps []string) []string {
	const sameRepoCondition = "steps.resolve-host-repo.outputs.target_repo == github.repository"
	result := make([]string, 0, len(steps))
	for _, step := range steps {
		result = append(result, injectIfConditionAfterName(step, sameRepoCondition))
	}
	return result
}

// activationTokenMayUseGitHubToken reports whether activation authentication can
// resolve to the repository-scoped GITHUB_TOKEN at runtime.
func activationTokenMayUseGitHubToken(data *WorkflowData) bool {
	if data.ActivationGitHubApp != nil {
		return data.ActivationGitHubApp.ShouldIgnoreMissingKey()
	}
	return data.ActivationGitHubToken == "" || data.ActivationGitHubToken == "${{ secrets.GITHUB_TOKEN }}"
}

// injectIfConditionAfterName inserts an "if:" field immediately after the "- name:"
// line of a YAML step string. The field indentation is derived from the step's existing
// content so this remains stable if the step formatter changes indentation.
// Returns the step unchanged if a "- name:" line cannot be found, and is idempotent
// (does nothing if an "if:" field is already present).
func injectIfConditionAfterName(step, condition string) string {
	lines := strings.Split(step, "\n")

	// Find the "- name:" line
	nameLineIdx := -1
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "- name:") {
			nameLineIdx = i
			break
		}
	}
	if nameLineIdx < 0 || nameLineIdx >= len(lines) {
		compilerActivationJobLog.Printf("Warning: could not inject if-condition %q — step has no '- name:' line: %q", condition, step)
		return step
	}

	// Idempotency: don't inject if an "if:" field is already present
	for _, line := range lines[nameLineIdx+1:] {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "if:") {
			return step
		}
	}

	// Derive the field indentation from the first non-empty line after "- name:"
	fieldIndent := ""
	for _, line := range lines[nameLineIdx+1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fieldIndent = line[:len(line)-len(strings.TrimLeft(line, " "))]
		break
	}
	if fieldIndent == "" {
		// Fall back: indent = name-line indent + 2 spaces
		nameLine := lines[nameLineIdx]
		nameIndent := nameLine[:len(nameLine)-len(strings.TrimLeft(nameLine, " "))]
		fieldIndent = nameIndent + "  "
	}

	newLines := make([]string, 0, typeutil.SafeAllocationCapacity(len(lines), 1))
	newLines = append(newLines, lines[:nameLineIdx+1]...)
	newLines = append(newLines, fieldIndent+"if: "+condition)
	newLines = append(newLines, lines[nameLineIdx+1:]...)
	return strings.Join(newLines, "\n")
}

// resolveSymlinkExtraPaths includes repository-confined symlink targets found in
// the sparse checkout paths. The compile-time tree may differ from the runtime ref.
func resolveSymlinkExtraPaths(repoRoot string, extraPaths []string) []string {
	if repoRoot == "" {
		return extraPaths
	}
	scan := activationSymlinkScan{
		repoRoot: repoRoot,
		extra:    extraPaths,
		existing: make(map[string]struct{}, len(extraPaths)),
		visited:  make(map[string]struct{}),
		pending:  []string{filepath.Join(repoRoot, ".github"), filepath.Join(repoRoot, ".agents")},
	}
	for _, p := range extraPaths {
		scan.pending = append(scan.pending, filepath.Join(repoRoot, p))
		scan.existing[p] = struct{}{}
	}
	scan.loadCheckoutFiles()
	for len(scan.pending) > 0 {
		candidates := scan.pending
		scan.pending = nil
		for _, candidate := range candidates {
			scan.walk(candidate)
		}
	}
	return scan.extra
}

type activationSymlinkScan struct {
	repoRoot      string
	extra         []string
	pending       []string
	existing      map[string]struct{}
	visited       map[string]struct{}
	checkoutFiles map[string]struct{}
	checkoutDirs  map[string]struct{}
}

func (s *activationSymlinkScan) loadCheckoutFiles() {
	cmd := exec.Command("git", "-C", s.repoRoot, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	output, err := cmd.CombinedOutput()
	if err != nil {
		compilerActivationJobLog.Printf("Cannot list checkout files: %v: %s", err, output)
		return
	}
	s.checkoutFiles = make(map[string]struct{})
	s.checkoutDirs = map[string]struct{}{s.repoRoot: {}}
	for name := range strings.SplitSeq(string(output), "\x00") {
		if name == "" {
			continue
		}
		p := filepath.Join(s.repoRoot, filepath.FromSlash(name))
		s.checkoutFiles[p] = struct{}{}
		for dir := filepath.Dir(p); dir != s.repoRoot && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			s.checkoutDirs[dir] = struct{}{}
		}
	}
}

func (s *activationSymlinkScan) insideRoot(p string) bool {
	rel, err := filepath.Rel(s.repoRoot, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *activationSymlinkScan) walk(candidate string) {
	candidate = filepath.Clean(candidate)
	if !s.insideRoot(candidate) {
		return
	}
	if resolved, err := filepath.EvalSymlinks(candidate); err != nil || !s.insideRoot(resolved) {
		return
	}
	if _, ok := s.visited[candidate]; ok {
		return
	}
	s.visited[candidate] = struct{}{}
	if err := filepath.WalkDir(candidate, s.visit); err != nil {
		compilerActivationJobLog.Printf("Cannot scan sparse checkout path %s: %v", candidate, err)
	}
}

func (s *activationSymlinkScan) visit(p string, entry fs.DirEntry, walkErr error) error {
	if walkErr != nil {
		compilerActivationJobLog.Printf("Cannot inspect sparse checkout path %s: %v", p, walkErr)
		return nil
	}
	if entry.IsDir() && p == filepath.Join(s.repoRoot, ".git") {
		return filepath.SkipDir
	}
	if entry.IsDir() && s.checkoutDirs != nil {
		if _, ok := s.checkoutDirs[p]; !ok {
			return filepath.SkipDir
		}
	}
	if entry.IsDir() && s.checkoutFiles == nil && entry.Name() == "node_modules" {
		return filepath.SkipDir
	}
	if entry.Type()&os.ModeSymlink == 0 {
		return nil
	}
	if s.checkoutFiles != nil {
		if _, ok := s.checkoutFiles[p]; !ok {
			return nil
		}
	}
	s.addTarget(p)
	return nil
}

func (s *activationSymlinkScan) addTarget(p string) {
	target, err := os.Readlink(p)
	if err != nil {
		return
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(p), target)
	}
	target = filepath.Clean(target)
	resolved, err := filepath.EvalSymlinks(target)
	if !s.insideRoot(target) || (err == nil && !s.insideRoot(resolved)) {
		return
	}
	if err == nil {
		s.pending = append(s.pending, target)
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		target = filepath.Dir(target)
	}
	rel, err := filepath.Rel(s.repoRoot, target)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if strings.ContainsAny(rel, "\r\n") {
		return
	}
	if _, ok := s.existing[rel]; !ok {
		s.extra = append(s.extra, rel)
		s.existing[rel] = struct{}{}
	}
}
