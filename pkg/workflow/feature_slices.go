package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/graders"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
)

// FeatureSlices holds resolved per-feature slice state on WorkflowData.
// Each field is a plain value whose zero value means not configured.
// Separate exported fields with blank lines to avoid gofmt rebase conflicts.
type FeatureSlices struct {
	SkipConditions skipconditions.Config

	Observability observability.Resolved

	ExcludedEnv excludedenv.Config

	AmbientFolders ambientfolders.Config

	ActivationFeedback activationfeedback.Config

	SecretMasking secretmasking.Config

	DailyAICredits dailyaicredits.Resolved

	Evals evals.Config

	SkipIfDecision skipifdecision.Config

	ActivationChecks activationchecks.Config

	ActivationCredentials activationcredentials.Config

	ActivationHooks activationhooks.Config

	RunGating rungating.Resolved

	TokenBroker tokenbroker.Resolved

	TriggerAccess triggeraccess.Config

	Checkout checkout.Resolved

	WorkflowPolicy workflowpolicy.Resolved

	Sandbox sandbox.Config

	MCPScripts mcpscripts.Config

	Network network.Config

	Runner runner.Config

	LSP lsp.Resolved

	Commands commands.Config

	Enclaves enclaves.Config

	ModelPolicy modelpolicy.Resolved

	Budgets budgets.Config

	Memory memory.Config

	WorkQueue workqueueslice.Resolved

	Experiments experiments.Config

	Runtimes runtimes.Resolved

	Graders graders.Resolved

	Skills skills.Config

	Plugins plugins.Config
}

// resolveSettingsFeatures resolves settings-only feature slices from the main
// workflow and ordered imports before environment merging and trigger lowering.
func (c *Compiler) resolveSettingsFeatures(ctx *workflowBuildContext) error {
	if err := c.resolveSkipConditions(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveTriggerAccess(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveActivationCredentials(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveActivationChecks(ctx.frontmatter.Frontmatter, ctx.workflowData); err != nil {
		return err
	}
	if err := c.resolveRunGating(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.cleanPath); err != nil {
		return err
	}
	if err := c.resolveObservability(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	excludedEnv, err := resolveImportedSectionValue(
		ctx.frontmatter.Frontmatter,
		ctx.engineSetup.importsResult,
		"excluded-env",
		excludedenv.Decode,
		excludedenv.Resolve,
	)
	if err != nil {
		return err
	}
	ctx.workflowData.Slices.ExcludedEnv = excludedEnv
	if err := c.resolveAmbientFolders(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveSecretMasking(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveDailyAICredits(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveSkipIfDecision(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.agenticEngine); err != nil {
		return err
	}
	evalsCfg, err := decodeSection(ctx.frontmatter.Frontmatter, evals.FieldName, evals.Decode)
	if err != nil {
		return fmt.Errorf("invalid evals configuration: %w", err)
	}
	if err := validateProtectedSessionCaptureEvals(ctx.engineSetup.agenticEngine, evalsCfg); err != nil {
		return err
	}
	ctx.workflowData.Slices.Evals = evalsCfg
	// Populate the compatibility Features map during populateWorkflowBuildContext
	// (matching the previous extractYAMLSections/mergeImportedWorkflowConfiguration
	// lifecycle boundary, after validateWorkflowBuildContext).
	ctx.workflowData.Features = ctx.workflowData.Slices.WorkflowPolicy.Features
	mcpScriptsCfg, err := resolveImportedSectionValue(
		ctx.frontmatter.Frontmatter,
		ctx.engineSetup.importsResult,
		mcpscripts.FieldName,
		mcpscripts.Decode,
		mcpscripts.Resolve,
	)
	if err != nil {
		return err
	}
	ctx.workflowData.Slices.MCPScripts = mcpScriptsCfg
	if mcpScriptsCfg.Enabled() {
		cfg := mcpScriptsCfg
		ctx.workflowData.MCPScripts = &cfg
	} else {
		ctx.workflowData.MCPScripts = nil
	}
	if err := c.resolveExperiments(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	gradersCfg, err := resolveImportedSection(
		ctx.frontmatter.Frontmatter,
		ctx.engineSetup.importsResult,
		graders.FieldName,
		graders.Decode,
		graders.Resolve,
	)
	if err != nil {
		return fmt.Errorf("invalid graders configuration: %w", err)
	}
	ctx.workflowData.Slices.Graders = gradersCfg
	// Compatibility copy populated for downstream compiler builders until 02o
	// switches readers directly onto workflowData.Slices.Graders.
	cfg := gradersCfg
	ctx.workflowData.Graders = &cfg
	if err := c.resolvePlugins(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult, ctx.engineSetup.agenticEngine); err != nil {
		return err
	}
	return nil
}

// resolveTriggerFeatures resolves trigger-dependent feature slices after
// command trigger parsing establishes cross-feature facts.
func (c *Compiler) resolveTriggerFeatures(
	workflowData *WorkflowData,
	hasCommandTrigger bool,
) error {
	return c.resolveActivationFeedback(workflowData, hasCommandTrigger)
}

// decodeSection looks up sectionKey in frontmatter (passing nil when
// frontmatter is nil or the key is absent) and decodes it with decode.
func decodeSection[T any](
	frontmatter map[string]any,
	sectionKey string,
	decode func(any) (T, error),
) (T, error) {
	var section any
	if frontmatter != nil {
		section = frontmatter[sectionKey]
	}
	return decode(section)
}

// decodeImportedSections decodes sectionKey from each ordered imported
// frontmatter using decode, wrapping errors with the import's source path.
// Compiler adapters use this helper so slice packages never import pkg/parser.
func decodeImportedSections[T any](
	importsResult *parser.ImportsResult,
	sectionKey string,
	decode func(any) (T, error),
) ([]T, error) {
	if importsResult == nil || len(importsResult.Frontmatters) == 0 {
		return nil, nil
	}
	var decoded []T
	for _, imp := range importsResult.Frontmatters {
		section, exists := imp.Frontmatter[sectionKey]
		if !exists {
			continue
		}
		cfg, err := decode(section)
		if err != nil {
			return nil, fmt.Errorf("import %q: %w", imp.Path, err)
		}
		decoded = append(decoded, cfg)
	}
	return decoded, nil
}

// decodeImportedOnMappings decodes each imported frontmatter's on: section
// when its value is a non-nil mapping, wrapping decode errors with the
// import's source path. Non-mapping on: values (such as scalar triggers,
// lists, null, or non-workflow Markdown metadata like `on: true`) are skipped.
func decodeImportedOnMappings[T any](
	importsResult *parser.ImportsResult,
	decode func(map[string]any) (T, error),
) ([]T, error) {
	if importsResult == nil || len(importsResult.Frontmatters) == 0 {
		return nil, nil
	}
	var decoded []T
	for _, imp := range importsResult.Frontmatters {
		onMap, ok := imp.Frontmatter["on"].(map[string]any)
		if !ok || onMap == nil {
			continue
		}
		cfg, err := decode(onMap)
		if err != nil {
			return nil, fmt.Errorf("import %q: %w", imp.Path, err)
		}
		decoded = append(decoded, cfg)
	}
	return decoded, nil
}

// resolveImportedSection decodes sectionKey from the main frontmatter and
// ordered imports, then combines them with resolve.
func resolveImportedSection[T, R any](
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
	sectionKey string,
	decode func(any) (T, error),
	resolve func(T, []T) (R, error),
) (R, error) {
	var zero R
	mainCfg, err := decodeSection(frontmatter, sectionKey, decode)
	if err != nil {
		return zero, err
	}
	importedCfgs, err := decodeImportedSections(importsResult, sectionKey, decode)
	if err != nil {
		return zero, err
	}
	return resolve(mainCfg, importedCfgs)
}

// resolveImportedSectionValue decodes sectionKey from the main frontmatter and
// ordered imports, then combines them with an infallible resolve function.
func resolveImportedSectionValue[T, R any](
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
	sectionKey string,
	decode func(any) (T, error),
	resolve func(T, []T) R,
) (R, error) {
	return resolveImportedSection(
		frontmatter,
		importsResult,
		sectionKey,
		decode,
		func(main T, imports []T) (R, error) {
			return resolve(main, imports), nil
		},
	)
}
