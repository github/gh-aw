// Package lint provides an extensible, in-process linter for Actions/AW ASTs.
// Rules inspect read-only ASTs and report structured, value-free diagnostics.
package lint

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"runtime/trace"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/taint"
)

type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

type ASTTargets uint8

const (
	ActionsAST ASTTargets = 1 << iota
	AWAST
)

func (targets ASTTargets) String() string {
	switch targets {
	case AWAST:
		return "aw"
	case ActionsAST | AWAST:
		return "actions,aw"
	default:
		return "actions"
	}
}

type Input struct {
	Workflow *actions.Workflow
	// SourcePath identifies the declaring AW source, including imported fragments
	// and companion Markdown when Workflow is a compiled Actions AST.
	SourcePath string
	// Document optionally supplies authored AW fields, including the prompt.
	// Either AST may be supplied independently. Workflow is never a projection
	// of AW frontmatter; when both are supplied it is the compiled graph.
	Document *aw.Document
	// AuthoredJobs contains resolved custom job declarations, including imports,
	// when linting a compiled workflow.
	AuthoredJobs map[string]any
	// ResolvedTools supplies compiler-resolved tool declarations, including imports.
	// Standalone AW lint uses authored tools instead.
	ResolvedTools map[string]any
	// ResolvedAgentSandbox supplies the compiler's effective agent sandbox state.
	// Nil means standalone lint must use authored configuration.
	ResolvedAgentSandbox *bool
	// ResolvedMCPScripts contains shell scripts after imports are merged.
	// A nil map means that authored declarations should be used instead.
	ResolvedMCPScripts map[string]string
	// ResolvedRoles supplies the compiler's effective actor-admission roles.
	// Standalone AW lint uses on.roles and its trusted defaults instead.
	ResolvedRoles []string
	JavaScript    *taint.JavaScriptOptions
	// AllowActionRefs permits well-formed mutable references as warnings.
	// Malformed references remain errors regardless of this compiler allowance.
	AllowActionRefs bool
	// GeneratedActionRefs records exact compiler-owned action references. Their
	// well-formed tag fallbacks remain warnings; authored pinning is enforced separately.
	GeneratedActionRefs map[string]struct{}
	// SafeOutputJobs includes imported integration jobs resolved by the compiler.
	SafeOutputJobs []string
	// ActionAdvisories maps exact uses references (owner/repo[/path]@ref) to
	// GitHub Security Advisories affecting their resolved versions. Nil disables
	// known-vulnerable-actions, keeping lint offline by default.
	ActionAdvisories map[string][]ActionAdvisory
	// CompiledWorkflow marks Workflow as a gh-aw lock file. Its uses sites that
	// Document does not author and that match gh-aw's built-in pins are
	// attributed to gh-aw by known-vulnerable-actions.
	CompiledWorkflow bool
	// CommitVerifier optionally checks that SHA-pinned remote references are
	// reachable from the referenced repository. Nil disables impostor-commit.
	CommitVerifier CommitVerifier `json:"-"`
}

type Diagnostic struct {
	// Source identifies the AST owning this finding. Zero uses the rule's
	// primary available AST; mixed-source checks set it for individual findings.
	Source       ASTTargets        `json:"-"`
	RuleID       string            `json:"rule_id"`
	ThreatRuleID string            `json:"threat_rule_id,omitempty"`
	Severity     Severity          `json:"severity"`
	Path         string            `json:"path"`
	Line         int               `json:"script_line,omitempty"`
	Message      string            `json:"message"`
	Related      []RelatedLocation `json:"related,omitempty"`
}

type RelatedLocation struct {
	Path   string `json:"path"`
	Symbol string `json:"symbol"`
}

// Rule is independent of the taint engine: future structural and semantic
// checkers can share the registry, selection, diagnostics, and CLI integration.
// Check must not mutate Input or include sensitive values in diagnostics.
type Rule struct {
	ID string
	// ThreatRuleID optionally identifies the corresponding compiler threat
	// specification rule; a mapping does not imply full rule conformance.
	ThreatRuleID string
	// FindingThreatRuleIDs lists compiler threat IDs that individual findings
	// may select when one rule covers several threats. Other finding values
	// are replaced by ThreatRuleID, so the registry still owns all mappings.
	FindingThreatRuleIDs []string
	Description          string
	Severity             Severity
	// Zero preserves the Actions-only contract of existing extension rules.
	Targets ASTTargets
	Check   func(context.Context, Input) ([]Diagnostic, error)
}

type Runner struct {
	rules      []Rule
	registered map[string]struct{}
}

var ruleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
var threatRuleIDPattern = regexp.MustCompile(`^CTR-[0-9]{3}$`)

func New(rules ...Rule) (*Runner, error) {
	seen := make(map[string]struct{})
	for _, rule := range rules {
		if !ruleIDPattern.MatchString(rule.ID) || rule.Description == "" || rule.Check == nil {
			return nil, errors.New("lint rule requires a kebab-case id, description, and check")
		}
		if rule.Severity != Error && rule.Severity != Warning {
			return nil, fmt.Errorf("lint rule %q requires error or warning severity", rule.ID)
		}
		if rule.ThreatRuleID != "" && !threatRuleIDPattern.MatchString(rule.ThreatRuleID) {
			return nil, fmt.Errorf("lint rule %q requires a compiler threat ID in CTR-NNN form", rule.ID)
		}
		for _, id := range rule.FindingThreatRuleIDs {
			if !threatRuleIDPattern.MatchString(id) {
				return nil, fmt.Errorf("lint rule %q requires a compiler threat ID in CTR-NNN form", rule.ID)
			}
		}
		if rule.Targets & ^(ActionsAST|AWAST) != 0 {
			return nil, errors.New("lint rule targets must be Actions or AW ASTs")
		}
		if _, exists := seen[rule.ID]; exists {
			return nil, fmt.Errorf("duplicate lint rule %q", rule.ID)
		}
		seen[rule.ID] = struct{}{}
	}
	return &Runner{rules: cloneRules(rules), registered: seen}, nil
}

func (r *Runner) Rules() []Rule {
	return cloneRules(r.rules)
}

func cloneRules(rules []Rule) []Rule {
	cloned := slices.Clone(rules)
	for index := range cloned {
		cloned[index].FindingThreatRuleIDs = slices.Clone(cloned[index].FindingThreatRuleIDs)
	}
	return cloned
}

// Select rejects unknown IDs rather than silently skipping a requested check.
// An empty selection runs every registered rule.
func (r *Runner) Select(ids ...string) (*Runner, error) {
	if len(ids) == 0 {
		for _, rule := range r.rules {
			ids = append(ids, rule.ID)
		}
	}
	var selected []Rule
	seen := make(map[string]struct{})
	for _, id := range ids {
		found := false
		for _, rule := range r.rules {
			if rule.ID != id {
				continue
			}
			found = true
			if _, exists := seen[id]; !exists {
				selected = append(selected, rule)
				seen[id] = struct{}{}
			}
			break
		}
		if !found {
			return nil, fmt.Errorf("unknown workflow lint rule %q", id)
		}
	}
	result, err := New(selected...)
	if err == nil {
		result.registered = r.suppressionRuleIDs()
	}
	return result, err
}

// Run returns diagnostics even when another rule fails. Tooling failures are
// errors, not successful empty reports. Rule IDs/severities are registry-owned.
func (r *Runner) Run(ctx context.Context, input Input) ([]Diagnostic, error) {
	return r.prepare(ctx, input, false)()
}

// PrepareWorkerLint runs local checks now and returns the ordered completion
// step. Only accepted workflows may advance the reachability circuit breaker.
func (r *Runner) PrepareWorkerLint(ctx context.Context, input Input) func() ([]Diagnostic, error) {
	return r.prepare(ctx, input, true)
}

func (r *Runner) prepare(ctx context.Context, input Input, worker bool) func() ([]Diagnostic, error) {
	if input.Workflow == nil && input.Document == nil {
		return func() ([]Diagnostic, error) {
			return nil, errors.New("workflow lint requires an Actions or AW AST")
		}
	}
	var diagnostics []Diagnostic
	suppressions, suppressionErr := r.commentSuppressions(input)
	failures := []error{suppressionErr}
	region := trace.StartRegion(ctx, "workflow:lint")
	defer region.End()
	checked := 0
	var started time.Time
	if performanceLog.Enabled() {
		started = time.Now()
	}
	var verifier CommitVerifier
	if worker {
		verifier, input.CommitVerifier = input.CommitVerifier, nil
	}
	var reachability func()
	for _, rule := range r.rules {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			reachability = nil
			break
		}
		targets := rule.Targets
		if targets == 0 {
			targets = ActionsAST
		}
		if (input.Workflow == nil || targets&ActionsAST == 0) && (input.Document == nil || targets&AWAST == 0) {
			continue
		}
		checked++
		if verifier != nil && rule.ID == ImpostorCommitRule().ID {
			// Keep analysis errors in registry order even if later rules fail.
			slot := len(failures)
			failures = append(failures, nil)
			ordered := Input{Workflow: input.Workflow, Document: input.Document, SourcePath: input.SourcePath, CommitVerifier: verifier}
			reachability = func() {
				if err := ctx.Err(); err != nil {
					failures[slot] = err
					return
				}
				diagnostics, failures[slot] = rule.appendDiagnostics(ctx, ordered, suppressions, diagnostics)
			}
			continue
		}
		var err error
		diagnostics, err = rule.appendDiagnostics(ctx, input, suppressions, diagnostics)
		if err != nil {
			failures = append(failures, err)
		}
	}
	var elapsed time.Duration
	if !started.IsZero() {
		elapsed = time.Since(started)
	}
	return func() ([]Diagnostic, error) {
		if !started.IsZero() {
			started = time.Now()
		}
		if reachability != nil {
			reachability()
		}
		normalized := normalizeDiagnosticsPerformance(ctx, diagnostics)
		err := errors.Join(failures...)
		if !started.IsZero() {
			performanceLog.Printf("run_complete duration_ns=%d rules=%d diagnostics=%d failed=%t",
				(elapsed + time.Since(started)).Nanoseconds(), checked, len(normalized), err != nil || ctx.Err() != nil)
		}
		return normalized, err
	}
}

func (rule Rule) appendDiagnostics(ctx context.Context, input Input, suppressions lintSuppressions, diagnostics []Diagnostic) ([]Diagnostic, error) {
	findings, err := checkRulePerformance(ctx, rule, input)
	if err != nil {
		err = fmt.Errorf("lint rule %s: %w", rule.ID, err)
	}
	for _, diagnostic := range findings {
		if diagnostic.Source == 0 {
			diagnostic.Source = AWAST
			if input.Workflow != nil && (rule.Targets == 0 || rule.Targets&ActionsAST != 0) {
				diagnostic.Source = ActionsAST
			}
		}
		if suppressions.contains(rule.ID, diagnostic) {
			continue
		}
		diagnostic.RuleID = rule.ID
		if !slices.Contains(rule.FindingThreatRuleIDs, diagnostic.ThreatRuleID) {
			diagnostic.ThreatRuleID = rule.ThreatRuleID
		}
		if diagnostic.Severity == "" {
			diagnostic.Severity = rule.Severity
		}
		diagnostics = append(diagnostics, diagnostic)
	}
	return diagnostics, err
}

func sortDiagnostics(diagnostics []Diagnostic) {
	slices.SortFunc(diagnostics, func(a, b Diagnostic) int {
		for _, pair := range [][2]string{{a.Path, b.Path}, {a.RuleID, b.RuleID}} {
			if order := strings.Compare(pair[0], pair[1]); order != 0 {
				return order
			}
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if order := strings.Compare(string(a.Severity), string(b.Severity)); order != 0 {
			return order
		}
		return strings.Compare(a.Message, b.Message)
	})
}

func Default() *Runner {
	return &Runner{rules: []Rule{
		SecretLeakRule(),
		OTLPSecretLeakRule(),
		OverprovisionedSecretsRule(),
		ActionPinRule(),
		JobTimeoutRule(),
		NeedsConsistencyRule(),
		StepReferenceRule(),
		TemplateInjectionRule(),
		DangerousTriggersRule(),
		WorkflowRunScopeRule(),
		PermissionScopeRule(),
		VersionCheckRule(),
		ConditionalImportRule(),
		PrivateToPublicRule(),
		InstallScriptsRule(),
		AllowedLabelsRule(),
		NetworkScopeRule(),
		PushTargetRule(),
		ToolScopeRule(),
		SandboxConfigRule(),
		ImageArgumentRule(),
		UnpinnedImagesRule(),
		HardcodedContainerCredentialsRule(),
		EnvironmentFileInjectionRule(),
		CheckoutModeRule(),
		ForkAssociationRule(),
		PullRequestTargetRolesRule(),
		UntrustedRolesDetectionRule(),
		SafeOutputShellExpansionRule(),
		SafeOutputCredentialsRule(),
		FirewallSSLBumpRule(),
		CustomJobDetectionRule(),
		GraderFileIORule(),
		PullRequestTargetCheckoutRule(),
		PromptExpressionRule(),
		PromptConditionSyntaxRule(),
		FileAccessRule(),
		GatewayDispatchLiteralsRule(),
		ArtipackedRule(),
		CachePoisoningRule(),
		ExcessivePermissionsRule(),
		ObfuscationRule(),
		BashCasePatternRule(),
		UnquotedCommandAssignmentRule(),
		PrivilegedCheckoutRule(),
		ArtifactExecutionRule(),
		BotConditionsRule(),
		UnsoundContainsRule(),
		InsecureCommandsRule(),
		RemoteScriptExecutionRule(),
		KnownVulnerableActionsRule(),
		ImpostorCommitRule(),
		UnpinnedPackageExecRule(),
	}}
}
