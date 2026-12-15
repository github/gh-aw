package workflow

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
)

func (c *Compiler) lintCompiledWorkflow(data *WorkflowData, content, sourcePath string) error {
	if !c.lint {
		return nil
	}
	defer func() { c.compileState.pullRequestTargetWarned = false }()
	workflowLog.Print("Linting generated Actions graph and authored AW document")
	graph, err := actions.Parse([]byte(content))
	if err != nil {
		return formatCompilerError(sourcePath, "error", "cannot parse generated Actions AST for linting", nil)
	}
	rules := workflowlint.Default().Rules()
	rules = slices.DeleteFunc(rules, func(rule workflowlint.Rule) bool {
		return rule.ID == "safe-output-credentials"
	})
	runner, err := workflowlint.New(rules...)
	if err != nil {
		return fmt.Errorf("configure compiler workflow linter: %w", err)
	}
	input := c.compilerLintInput(data, graph, sourcePath)
	input.ActionAdvisories = c.actionAdvisoryIndex(content)
	if c.worker != nil && input.CommitVerifier != nil {
		if err := c.deferCommitReachabilityLint(runner, input, data.ThreatDetectionSuppressions); err != nil {
			return err
		}
		input.CommitVerifier = nil
	}
	diagnostics, err := runner.Run(c.requestContext(), input)
	var failures []error
	if err != nil {
		failures = append(failures, fmt.Errorf("workflow lint analysis failed: %w", err))
	}
	checkouts, checkoutErr := c.artipackedCheckoutLintPaths(graph)
	if checkoutErr != nil {
		failures = append(failures, checkoutErr)
	}
	for _, diagnostic := range diagnostics {
		if c.omitCompilerLintWarning(diagnostic, checkouts) {
			continue
		}
		if err := c.reportCompilerLintDiagnostic(sourcePath, diagnostic, data.ThreatDetectionSuppressions); err != nil {
			failures = append(failures, err)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return formatCompilerError(sourcePath, "error", err.Error(), err)
	}
	return nil
}

func (c *Compiler) deferCommitReachabilityLint(runner *workflowlint.Runner, input workflowlint.Input, suppressions []ThreatDetectionSuppression) error {
	reachability, err := runner.Select(workflowlint.ImpostorCommitRule().ID)
	if err != nil {
		return fmt.Errorf("configure ordered commit reachability lint: %w", err)
	}
	ctx := c.requestContext()
	// Only accepted workflows may advance the shared reachability circuit breaker.
	input = workflowlint.Input{
		Workflow: input.Workflow, Document: input.Document, SourcePath: input.SourcePath, CommitVerifier: input.CommitVerifier,
	}
	c.worker.lint = func(parent *Compiler) error {
		diagnostics, err := reachability.Run(ctx, input)
		failures := []error{err}
		for _, diagnostic := range diagnostics {
			failures = append(failures, parent.reportCompilerLintDiagnostic(input.SourcePath, diagnostic, suppressions))
		}
		if err := errors.Join(failures...); err != nil {
			return formatCompilerError(input.SourcePath, "error", err.Error(), err)
		}
		return nil
	}
	return nil
}

func (c *Compiler) reportCompilerLintDiagnostic(sourcePath string, diagnostic workflowlint.Diagnostic, suppressions []ThreatDetectionSuppression) error {
	message := fmt.Sprintf("[%s] %s at %s (script line %d)",
		diagnostic.RuleID, diagnostic.Message, diagnostic.Path, diagnostic.Line)
	if diagnostic.ThreatRuleID != "" {
		message = diagnostic.ThreatRuleID + ": " + message
		if diagnostic.RuleID != "overprovisioned-secrets" &&
			isThreatDetectionRuleSuppressed(suppressions, diagnostic.ThreatRuleID, time.Now()) {
			return nil
		}
	}
	if diagnostic.Severity == workflowlint.Error {
		return errors.New(message)
	}
	err := c.writeCheckedDiagnostic("write workflow lint warning", formatCompilerMessage(sourcePath, "warning", message))
	c.IncrementWarningCount()
	return err
}

// actionAdvisoryIndex resolves compiled action pins against GitHub Security
// Advisories. Lookup failures (offline, unauthenticated, WASM) only warn so
// that advisory checks never block compilation on network availability.
func (c *Compiler) actionAdvisoryIndex(content string) map[string][]workflowlint.ActionAdvisory {
	if c.actionAdvisories == nil {
		return nil
	}
	index, err := c.actionAdvisories.index(c.requestContext(), c.GetSharedActionCache(), content)
	if err == nil {
		return index
	}
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.warnAdvisoryUnavailable(err)
		})
	} else {
		c.warnAdvisoryUnavailable(err)
	}
	return index
}

func (c *Compiler) warnAdvisoryUnavailable(err error) {
	if c.actionAdvisories.reportOnce(err) != nil {
		c.emitDiagnostic(console.FormatWarningMessage(
			"Skipped GitHub Security Advisory checks for the remaining actions: " + err.Error() +
				". " + ActionAdvisoryUnavailableHint + "."))
	}
}

func (c *Compiler) omitCompilerLintWarning(diagnostic workflowlint.Diagnostic, checkouts map[string]struct{}) bool {
	if diagnostic.Severity != workflowlint.Warning {
		return false
	}
	// Deduplicate CTR-008 only when validation emitted the equivalent warning.
	if diagnostic.RuleID == "dangerous-triggers" && diagnostic.ThreatRuleID == "CTR-008" &&
		c.compileState.pullRequestTargetWarned {
		return true
	}
	_, exemptCheckout := checkouts[diagnostic.Path]
	return diagnostic.RuleID == "artipacked" && exemptCheckout ||
		diagnostic.RuleID == "secret-leak" || diagnostic.RuleID == "grader-file-io" ||
		diagnostic.RuleID == "environment-file-injection" ||
		diagnostic.RuleID == "template-injection" && strings.HasPrefix(diagnostic.Message, "Incomplete template-injection output-flow analysis:")
}

func (c *Compiler) compilerLintInput(data *WorkflowData, graph *actions.Workflow, sourcePath string) workflowlint.Input {
	resolvedTools := data.Tools.ToMap()
	if _, disabled := data.effectiveTools().explicitlyDisabledTools["github"]; disabled {
		resolvedTools["github"] = false
	}
	if caches := data.Slices.Memory.Cache.DeclaredCacheEntries(); caches != nil {
		entries := make([]any, 0, len(caches))
		for _, cache := range caches {
			entries = append(entries, map[string]any{"id": cache.ID})
		}
		resolvedTools["cache-memory"] = entries
	}
	if data.Slices.Memory.Repo != nil && !data.Tools.isDisabled("repo-memory") {
		resolvedTools["repo-memory"] = true
	}
	generatedActionRefs := c.compilerGeneratedActionRefs(data)
	// An explicit --action-tag is a caller-selected reference override. Do not
	// let compiler ownership downgrade mutable fallback refs; callers must opt in
	// with --allow-action-refs when the override cannot be resolved to a SHA.
	if c.actionTag != "" {
		generatedActionRefs = nil
	}
	resolvedScripts := make(map[string]string)
	for name, tool := range data.Slices.MCPScripts.Tools {
		if tool != nil && tool.Run != "" {
			resolvedScripts[name] = tool.Run
		}
	}
	var resolvedAgentSandbox *bool
	if data.Slices.Sandbox.Configured() {
		enabled := isSandboxEnabled(&data.Slices.Sandbox, &data.Slices.Network)
		resolvedAgentSandbox = &enabled
	}
	input := workflowlint.Input{
		Workflow: graph, Document: c.lintPolicyDocument(data), AuthoredJobs: data.Jobs, SourcePath: sourcePath,
		ResolvedTools: resolvedTools, ResolvedRoles: c.dryRunWorkflowData(data).Slices.TriggerAccess.Roles, ResolvedMCPScripts: resolvedScripts,
		ResolvedAgentSandbox: resolvedAgentSandbox,
		AllowActionRefs:      c.allowActionRefs, SafeOutputJobs: safeOutputLintJobs(data), GeneratedActionRefs: generatedActionRefs,
		CompiledWorkflow: true,
	}
	// Containment checks are github.com-only; never send enterprise pins there.
	host := requestGHHost(c.requestContext())
	if !c.verifyAuthorization && !c.ghesArtifactCompat && (host == "" || host == "github.com") {
		if resolver := c.GetSharedActionResolver(); resolver != nil {
			input.CommitVerifier = resolver
		}
	}
	return input
}

func (c *Compiler) compilerGeneratedActionRefs(data *WorkflowData) map[string]struct{} {
	generated := maps.Clone(c.compileState.generatedActionRefs)
	// Authored pin failures must not inherit a matching compiler-generated fallback.
	// Authored pre-/post-/agent steps are pinned before rendering; unresolved
	// literal collisions are covered here without re-parsing their YAML strings.
	for _, failure := range c.allActionResolutionFailures(data) {
		if failure.compilerGenerated {
			continue
		}
		for reference := range generated {
			if extractActionRepo(reference) == failure.Repo &&
				extractActionVersion(reference) == failure.Ref {
				delete(generated, reference)
			}
		}
	}
	for _, value := range data.Jobs {
		if job, ok := value.(map[string]any); ok {
			removeAuthoredActionRef(generated, job)
			for _, field := range []string{"steps", "pre-steps", "post-steps"} {
				removeAuthoredStepActionRefs(generated, job[field])
			}
		}
	}
	for _, step := range data.Slices.ActivationHooks.Steps {
		removeAuthoredActionRef(generated, step)
	}
	for _, step := range secretMaskingSteps(data) {
		removeAuthoredActionRef(generated, step)
	}
	if data.SafeOutputs != nil {
		removeAuthoredStepActionRefs(generated, data.SafeOutputs.Steps)
		actions := c.compileState.resolvedSafeOutputActions
		if len(actions) == 0 {
			actions = data.SafeOutputs.Actions
		}
		for _, action := range actions {
			reference := action.ResolvedRef
			if reference == "" {
				reference = action.Uses
			}
			reference, _, _ = strings.Cut(reference, " # ")
			delete(generated, reference)
		}
		for _, job := range data.SafeOutputs.Jobs {
			removeAuthoredStepActionRefs(generated, job.Steps)
		}
		if detection := data.SafeOutputs.ThreatDetection; detection != nil {
			removeAuthoredStepActionRefs(generated, detection.Steps)
			removeAuthoredStepActionRefs(generated, detection.PostSteps)
		}
	}
	return generated
}

func removeAuthoredStepActionRefs(generated map[string]struct{}, value any) {
	if steps, ok := value.([]any); ok {
		for _, value := range steps {
			if step, ok := value.(map[string]any); ok {
				removeAuthoredActionRef(generated, step)
			}
		}
	}
}

func removeAuthoredActionRef(generated map[string]struct{}, value map[string]any) {
	if uses, ok := value["uses"].(string); ok {
		delete(generated, uses)
	}
}

func (c *Compiler) lintPolicyDocument(data *WorkflowData) *aw.Document {
	if data.SourceDocument == nil {
		return nil
	}
	document := *data.SourceDocument
	document.Frontmatter = data.SourceDocument.FrontmatterResult().Frontmatter
	document.Frontmatter["strict"] = c.workflowStrict(data)
	return &document
}

func safeOutputLintJobs(data *WorkflowData) []string {
	var jobs []string
	if data.SafeOutputs != nil {
		for name := range data.SafeOutputs.Jobs {
			jobs = append(jobs, stringutil.NormalizeSafeOutputIdentifier(name))
		}
	}
	slices.Sort(jobs)
	return jobs
}
