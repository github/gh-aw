package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/graders"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
)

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
	ctx.workflowData.ExcludedEnv = excludedEnv
	if err := c.resolveAmbientFolders(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	if err := c.resolveSecretMasking(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	dailyAICredits, err := resolveImportedSectionValue(
		ctx.frontmatter.Frontmatter,
		ctx.engineSetup.importsResult,
		dailyaicredits.FieldName,
		dailyaicredits.Decode,
		dailyaicredits.Resolve,
	)
	if err != nil {
		return err
	}
	ctx.workflowData.DailyAICredits = dailyAICredits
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
	ctx.workflowData.Evals = evalsCfg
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
	ctx.workflowData.MCPScripts = mcpScriptsCfg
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
	ctx.workflowData.Graders = gradersCfg
	if err := c.resolvePlugins(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult, ctx.engineSetup.agenticEngine); err != nil {
		return err
	}
	return nil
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
