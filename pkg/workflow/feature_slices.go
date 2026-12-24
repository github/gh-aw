package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/graders"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
)

type settingsFeatures struct {
	Observability  observability.Resolved
	ExcludedEnv    excludedenv.Config
	AmbientFolders ambientfolders.Config
	SecretMasking  secretmasking.Config
	DailyAICredits dailyaicredits.Resolved
	Evals          evals.Config
	MCPScripts     mcpscripts.Config
	Experiments    experiments.Config
	Graders        graders.Resolved
	Plugins        plugins.Config
}

func resolveSettingsFeatures(fm map[string]any, imports *parser.ImportsResult, engine CodingAgentEngine) (*settingsFeatures, error) {
	var result settingsFeatures
	var err error
	if result.Observability, err = resolveObservability(fm, imports); err != nil {
		return nil, err
	}
	result.ExcludedEnv, err = resolveImportedSectionValue(fm, imports, "excluded-env", excludedenv.Decode, excludedenv.Resolve)
	if err != nil {
		return nil, err
	}
	if result.AmbientFolders, err = resolveAmbientFolders(fm, imports); err != nil {
		return nil, err
	}
	if result.SecretMasking, err = resolveSecretMasking(fm, imports); err != nil {
		return nil, err
	}
	result.DailyAICredits, err = resolveImportedSectionValue(fm, imports, dailyaicredits.FieldName, dailyaicredits.Decode, dailyaicredits.Resolve)
	if err != nil {
		return nil, err
	}
	result.Evals, err = decodeSection(fm, evals.FieldName, evals.Decode)
	if err != nil {
		return nil, fmt.Errorf("invalid evals configuration: %w", err)
	}
	if err := validateProtectedSessionCaptureEvals(engine, result.Evals); err != nil {
		return nil, err
	}
	result.MCPScripts, err = resolveImportedSectionValue(fm, imports, mcpscripts.FieldName, mcpscripts.Decode, mcpscripts.Resolve)
	if err != nil {
		return nil, err
	}
	if result.Experiments, err = resolveExperiments(fm, imports); err != nil {
		return nil, err
	}
	result.Graders, err = resolveImportedSection(fm, imports, graders.FieldName, graders.Decode, graders.Resolve)
	if err != nil {
		return nil, fmt.Errorf("invalid graders configuration: %w", err)
	}
	if result.Plugins, err = resolvePlugins(fm, imports, engine); err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *resolver) resolveActivationSettings(ctx *workflowBuildContext, data *WorkflowData) (*triggerResult, error) {
	fm := ctx.frontmatter.Frontmatter
	imports := ctx.engineSetup.importsResult
	t := data.Triggers
	t.YAML = ctx.schedules.addFriendlyScheduleComments(extractTopLevelYAMLSection(fm, "on"))
	t.ScheduleSources = ctx.schedules.sources
	condition, conclusion, err := extractIfCondition(fm)
	if err != nil {
		return nil, err
	}
	t.WorkflowRunFilter = conclusion
	if t.SkipConditions, err = resolveSkipConditions(fm, imports); err != nil {
		return nil, err
	}
	if t.TriggerAccess, err = resolveTriggerAccess(fm, imports); err != nil {
		return nil, err
	}
	if t.ActivationCredentials, err = resolveActivationCredentials(fm, imports); err != nil {
		return nil, err
	}
	if t.ActivationChecks, err = resolveActivationChecks(c.report.Warning, fm, c.workflowStrict(data.WorkflowPolicy)); err != nil {
		return nil, err
	}
	if t.RunGating, err = c.resolveRunGating(fm, ctx.cleanPath); err != nil {
		return nil, err
	}
	return &triggerResult{summary: t, condition: condition}, nil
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
