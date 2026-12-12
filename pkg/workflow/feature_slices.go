package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/reactions"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
)

// FeatureSlices holds resolved per-feature slice state on WorkflowData.
// Each field is a plain value whose zero value means not configured.
// Separate exported fields with blank lines to avoid gofmt rebase conflicts.
type FeatureSlices struct {
	SkipConditions skipconditions.Config

	Observability observability.Resolved

	ExcludedEnv excludedenv.Config

	AmbientFolders ambientfolders.Config

	Reactions reactions.Config

	SecretMasking secretmasking.Config

	DailyAICredits dailyaicredits.Resolved

	SkipIfDecision skipifdecision.Config
}

// resolveSettingsFeatures resolves settings-only feature slices from the main
// workflow and ordered imports before environment merging and trigger lowering.
func (c *Compiler) resolveSettingsFeatures(ctx *workflowBuildContext) error {
	if err := c.resolveSkipConditions(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveObservability(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveExcludedEnv(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveAmbientFolders(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveSecretMasking(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveDailyAICredits(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	return c.resolveSkipIfDecision(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.agenticEngine)
}

// resolveTriggerFeatures resolves trigger-dependent feature slices after
// command trigger parsing establishes cross-feature facts.
func (c *Compiler) resolveTriggerFeatures(
	workflowData *WorkflowData,
	hasCommandTrigger bool,
) error {
	return c.resolveReactions(workflowData, hasCommandTrigger)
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
