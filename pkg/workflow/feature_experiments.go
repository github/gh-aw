package workflow

import (
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
)

func decodeMainExperiments(frontmatter map[string]any) (experiments.Config, error) {
	cfg, err := decodeSection(frontmatter, experiments.FieldName, experiments.Decode)
	if err != nil {
		return experiments.Config{}, &frontmatterConfigError{
			field: experiments.FieldName,
			cause: err,
		}
	}
	return cfg, nil
}

func (c *Compiler) resolveExperiments(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	mainCfg, err := decodeSection(frontmatter, experiments.FieldName, experiments.Decode)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, experiments.FieldName, experiments.DecodeImport)
	if err != nil {
		return err
	}
	resolved, err := experiments.Resolve(mainCfg, importedCfgs)
	if err != nil {
		return err
	}
	workflowData.Slices.Experiments = resolved
	// Compatibility copies populated for downstream compiler builders until 02n
	// switches readers directly onto workflowData.Slices.Experiments.
	workflowData.ExperimentConfigs = resolved.Experiments
	workflowData.Experiments = resolved.Variants()
	workflowData.ExperimentsStorage = resolved.EffectiveStorage()
	workflowData.ExperimentsBrokerURL = resolved.BrokerURL
	return nil
}

// validateExperimentMetricReferences validates experiment metric references
// against declared evals and enabled graders.
func validateExperimentMetricReferences(configs map[string]*ExperimentConfig, evalsCfg evals.Config, graders *GradersConfig) error {
	if len(configs) == 0 {
		return nil
	}

	evalIDs := make(map[string]struct{}, len(evalsCfg.Questions))
	for _, q := range evalsCfg.Questions {
		if q.ID != "" {
			evalIDs[q.ID] = struct{}{}
		}
	}

	var graderIDs map[string]struct{}
	if graders != nil {
		graderIDs = make(map[string]struct{}, len(graders.Graders))
		for id, def := range graders.Graders {
			if id == "" || def == nil || (def.Enabled != nil && !*def.Enabled) {
				continue
			}
			graderIDs[id] = struct{}{}
		}
	}

	return (experiments.Config{Experiments: configs}).ValidateMetricReferences(evalIDs, graderIDs)
}
