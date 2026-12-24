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
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type lintOrigins struct {
	actions   map[string]struct{}
	checkouts checkoutPositions
}

func (c *compilation) lintFinalWorkflow(data *WorkflowData, content, sourcePath string, origins lintOrigins) error {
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
	input := c.settings.compilerLintInput(data, graph, sourcePath)
	input.GeneratedActionRefs = origins.actions
	input.ActionAdvisories = c.actionAdvisoryIndex(content)
	checkouts, checkoutErr := artipackedCheckoutLintPaths(graph, origins.checkouts)
	warned := c.compileState.pullRequestTargetWarned
	suppressions := data.ThreatDetectionSuppressions
	report := func(parent *diagnostics.Reporter, diagnostics []workflowlint.Diagnostic, analysisErr error) error {
		var failures []error
		if analysisErr != nil {
			failures = append(failures, fmt.Errorf("workflow lint analysis failed: %w", analysisErr))
		}
		if checkoutErr != nil {
			failures = append(failures, checkoutErr)
		}
		for _, diagnostic := range diagnostics {
			if omitCompilerLintWarning(diagnostic, checkouts, warned) {
				continue
			}
			if err := reportCompilerLintDiagnostic(parent, sourcePath, diagnostic, suppressions); err != nil {
				failures = append(failures, err)
			}
		}
		if err := errors.Join(failures...); err != nil {
			return formatCompilerError(sourcePath, "error", err.Error(), err)
		}
		return nil
	}
	if c.worker != nil {
		finish := runner.PrepareWorkerLint(c.settings.requestContext(c.settings.ctx), input)
		c.worker.finishLint = func(parent *diagnostics.Reporter) error {
			diagnostics, err := finish()
			return report(parent, diagnostics, err)
		}
		return nil
	}
	diagnostics, err := runner.Run(c.settings.requestContext(c.settings.ctx), input)
	return report(&c.settings.report, diagnostics, err)
}

func reportCompilerLintDiagnostic(report *diagnostics.Reporter, sourcePath string, diagnostic workflowlint.Diagnostic, suppressions []ThreatDetectionSuppression) error {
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
	err := report.WriteChecked("write workflow lint warning", formatCompilerMessage(sourcePath, "warning", message))
	report.IncrementWarningCount()
	return err
}

// actionAdvisoryIndex resolves compiled action pins against GitHub Security
// Advisories. Lookup failures (offline, unauthenticated, WASM) only warn so
// that advisory checks never block compilation on network availability.
func (c *compilation) actionAdvisoryIndex(content string) map[string][]workflowlint.ActionAdvisory {
	if c.settings.actionAdvisories == nil {
		return nil
	}
	index, err := c.settings.actionAdvisories.LookupIndex(c.settings.requestContext(c.settings.ctx), c.settings.actionCache, content)
	if err == nil {
		return index
	}
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.warnAdvisoryUnavailable(err)
		})
	} else {
		c.settings.warnAdvisoryUnavailable(err)
	}
	return index
}

func (c *operation) warnAdvisoryUnavailable(err error) {
	if c.actionAdvisories.AcceptWarning(err) != nil {
		c.report.Notice(console.FormatWarningMessage(
			"Skipped GitHub Security Advisory checks for the remaining actions: " + err.Error() +
				". " + actioncache.ActionAdvisoryUnavailableHint + "."))
	}
}

func omitCompilerLintWarning(diagnostic workflowlint.Diagnostic, checkouts map[string]struct{}, pullRequestTargetWarned bool) bool {
	if diagnostic.Severity != workflowlint.Warning {
		return false
	}
	// Deduplicate CTR-008 only when validation emitted the equivalent warning.
	if diagnostic.RuleID == "dangerous-triggers" && diagnostic.ThreatRuleID == "CTR-008" &&
		pullRequestTargetWarned {
		return true
	}
	_, exemptCheckout := checkouts[diagnostic.Path]
	return diagnostic.RuleID == "artipacked" && exemptCheckout ||
		diagnostic.RuleID == "secret-leak" || diagnostic.RuleID == "grader-file-io" ||
		diagnostic.RuleID == "environment-file-injection" ||
		diagnostic.RuleID == "template-injection" && strings.HasPrefix(diagnostic.Message, "Incomplete template-injection output-flow analysis:")
}

func (c *operation) compilerLintInput(data *WorkflowData, graph *actions.Workflow, sourcePath string) workflowlint.Input {
	access := data.Triggers.TriggerAccess
	if c.dryRun {
		access = access.DryRun()
	}
	resolvedTools := data.Tools.ToMap()
	if _, disabled := data.EffectiveTools().ExplicitlyDisabledTools["github"]; disabled {
		resolvedTools["github"] = false
	}
	if caches := data.EffectiveTools().Memory.Cache.DeclaredCacheEntries(); caches != nil {
		entries := make([]any, 0, len(caches))
		for _, cache := range caches {
			entries = append(entries, map[string]any{"id": cache.ID})
		}
		resolvedTools["cache-memory"] = entries
	}
	if data.EffectiveTools().Memory.Repo != nil && !data.Tools.IsDisabled("repo-memory") {
		resolvedTools["repo-memory"] = true
	}
	resolvedScripts := make(map[string]string)
	for name, tool := range data.MCPScripts.Tools {
		if tool != nil && tool.Run != "" {
			resolvedScripts[name] = tool.Run
		}
	}
	resolvedAgentSandbox := isSandboxEnabled(&data.Sandbox, &data.Network)
	input := workflowlint.Input{
		Workflow: graph, Document: lintPolicyDocument(data.Document.Source, c.workflowStrict(data.WorkflowPolicy)), AuthoredJobs: data.Jobs, SourcePath: sourcePath,
		ResolvedTools: resolvedTools, ResolvedRoles: access.Roles, ResolvedMCPScripts: resolvedScripts,
		ResolvedAgentSandbox: &resolvedAgentSandbox,
		AllowActionRefs:      c.allowActionRefs, SafeOutputJobs: safeOutputLintJobs(data.SafeOutputs),
		CompiledWorkflow: true,
	}
	// Containment checks are github.com-only; never send enterprise pins there.
	host := ghcli.RequestHost(c.requestContext(c.ctx))
	if !c.verifyAuthorization && !c.ghesArtifactCompat && (host == "" || host == "github.com") {
		if resolver := c.actionResolver; resolver != nil {
			input.CommitVerifier = resolver
		}
	}
	return input
}

// The final YAML tells lint which references are used, not who chose them.
// Match authored declarations against the references emitted by this build.
func (c *compilation) compilerGeneratedActionRefs(data *WorkflowData, rendered *SafeOutputsConfig) map[string]struct{} {
	// An explicit --action-tag is caller-selected, not a compiler fallback.
	if c.settings.actionTag != "" {
		return nil
	}
	pins := c.compileState.pinInventory()
	generated := maps.Clone(pins.generatedActionRefs)
	// Authored pin failures must not inherit a matching compiler-generated fallback.
	// Authored pre-/post-/agent steps are pinned before rendering; unresolved
	// literal collisions are covered here without re-parsing their YAML strings.
	removeFailure := func(repo, ref string) {
		for reference := range generated {
			if extractActionRepo(reference) == repo && extractActionVersion(reference) == ref {
				delete(generated, reference)
			}
		}
	}
	for _, failure := range data.Document.UnresolvedActions {
		removeFailure(failure.Repo, failure.Ref)
	}
	for _, failure := range pins.actionResolutionFailures {
		if !failure.generated {
			removeFailure(failure.Repo, failure.Ref)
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
	for _, step := range data.Triggers.ActivationHooks.Steps {
		removeAuthoredActionRef(generated, step)
	}
	for _, step := range secretMaskingSteps(data) {
		removeAuthoredActionRef(generated, step)
	}
	if data.SafeOutputs != nil {
		removeAuthoredStepActionRefs(generated, data.SafeOutputs.Steps)
		actions := data.SafeOutputs.Actions
		if rendered != nil && len(rendered.Actions) > 0 {
			actions = rendered.Actions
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

func lintPolicyDocument(source *model.SourceDocument, strict bool) *aw.Document {
	if source == nil {
		return nil
	}
	document := source.Snapshot()
	if document.Frontmatter == nil {
		document.Frontmatter = make(map[string]any)
	}
	document.Frontmatter["strict"] = strict
	return document
}

func safeOutputLintJobs(outputs *SafeOutputsConfig) []string {
	var jobs []string
	if outputs != nil {
		for name := range outputs.Jobs {
			jobs = append(jobs, stringutil.NormalizeSafeOutputIdentifier(name))
		}
	}
	slices.Sort(jobs)
	return jobs
}
