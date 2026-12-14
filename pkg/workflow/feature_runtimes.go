package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

func decodeMainRuntimes(frontmatter map[string]any) (runtimes.Config, error) {
	cfg, err := decodeSection(frontmatter, runtimes.FieldName, runtimes.Decode)
	if err != nil {
		return runtimes.Config{}, &frontmatterConfigError{
			field: runtimes.FieldName,
			cause: err,
		}
	}
	return cfg, nil
}

type enginePrerequisites struct {
	PreAgentSteps string
	Runtimes      map[string]runtimes.Entry
}

func resolveRuntimes(
	mainCfg runtimes.Config,
	importsResult *parser.ImportsResult,
) (runtimes.Resolved, map[string]enginePrerequisites, error) {
	if importsResult == nil {
		return runtimes.Resolve(mainCfg, nil), nil, nil
	}

	// Keep the import positions so an isolated detector uses only its definition's settings.
	imported := make([]runtimes.Config, len(importsResult.Frontmatters))
	for i, imp := range importsResult.Frontmatters {
		section := imp.Frontmatter[runtimes.FieldName]
		if imp.RelaxedRuntimeValidation {
			imported[i] = runtimes.DecodeRelaxed(section)
			continue
		}
		cfg, err := runtimes.Decode(section)
		if err != nil {
			return runtimes.Resolved{}, nil, fmt.Errorf("failed to merge runtimes: import %q: %w", imp.Path, err)
		}
		imported[i] = cfg
	}
	var prerequisites map[string]enginePrerequisites
	if len(importsResult.EnginePrerequisites) > 0 {
		prerequisites = make(map[string]enginePrerequisites, len(importsResult.EnginePrerequisites))
		for id, source := range importsResult.EnginePrerequisites {
			prerequisites[id] = enginePrerequisites{
				PreAgentSteps: source.PreAgentSteps,
				Runtimes:      imported[source.FrontmatterIndex].Entries,
			}
		}
	}
	return runtimes.Resolve(mainCfg, imported), prerequisites, nil
}
