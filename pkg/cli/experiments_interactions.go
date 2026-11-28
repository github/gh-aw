package cli

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow"
)

const (
	interactionRiskBounded    = "BOUNDED"
	interactionRiskSparseCell = "SPARSE_CELL_RISK"
)

// ExperimentInteractionCell records assignment coverage for one factorial cell.
type ExperimentInteractionCell struct {
	VariantA string `json:"variant_a"`
	VariantB string `json:"variant_b"`
	Count    int    `json:"n"`
	Sparse   bool   `json:"sparse"`
}

// ExperimentInteraction summarizes pairwise factorial assignment coverage.
type ExperimentInteraction struct {
	ExperimentA       string                      `json:"experiment_a"`
	ExperimentB       string                      `json:"experiment_b"`
	MinSamples        int                         `json:"min_samples"`
	Cells             []ExperimentInteractionCell `json:"cells"`
	InteractionPValue *float64                    `json:"interaction_p_value,omitempty"`
	RiskStatus        string                      `json:"interaction_risk_status"`
}

// applyExperimentInteractions adds normalized factorial coverage signals to each
// analysis and recalculates decisions so a sparse cell cannot produce PROMOTE.
func applyExperimentInteractions(
	analyses []ExperimentAnalysis,
	configs map[string]*workflow.ExperimentConfig,
	runs []ExperimentRunRecord,
) {
	analysisIndices := make(map[string]int, len(analyses))
	for i := range analyses {
		analysisIndices[analyses[i].ExperimentName] = i
	}
	experimentNames := make([]string, 0, len(configs))
	for name, cfg := range configs {
		if cfg != nil && len(cfg.Variants) >= 2 {
			if _, ok := analysisIndices[name]; ok {
				experimentNames = append(experimentNames, name)
			}
		}
	}
	slices.Sort(experimentNames)

	for i, experimentA := range experimentNames {
		for _, experimentB := range experimentNames[i+1:] {
			interaction := analyzeExperimentInteraction(experimentA, experimentB, configs, runs)
			analyses[analysisIndices[experimentA]].Interactions = append(
				analyses[analysisIndices[experimentA]].Interactions, interaction,
			)
			analyses[analysisIndices[experimentB]].Interactions = append(
				analyses[analysisIndices[experimentB]].Interactions, interaction,
			)
		}
	}
	for i := range analyses {
		analyses[i].ExperimentDecisionResult = DecideExperiment(analyses[i])
	}
}

func analyzeExperimentInteraction(
	experimentA, experimentB string,
	configs map[string]*workflow.ExperimentConfig,
	runs []ExperimentRunRecord,
) ExperimentInteraction {
	configA := configs[experimentA]
	configB := configs[experimentB]
	minSamples := max(experimentMinSamples(configA), experimentMinSamples(configB))
	cellCounts := make(map[string]int)
	seenRuns := make(map[string]struct{}, len(runs))
	for _, run := range runs {
		if run.RunID == "" {
			continue
		}
		if _, seen := seenRuns[run.RunID]; seen {
			continue
		}
		variantA, hasA := run.Assignments[experimentA]
		variantB, hasB := run.Assignments[experimentB]
		if !hasA || !hasB {
			continue
		}
		seenRuns[run.RunID] = struct{}{}
		cellCounts[interactionCellKey(variantA, variantB)]++
	}

	result := ExperimentInteraction{
		ExperimentA: experimentA,
		ExperimentB: experimentB,
		MinSamples:  minSamples,
	}
	hasSparseCell := false
	for _, variantA := range configA.Variants {
		for _, variantB := range configB.Variants {
			count := cellCounts[interactionCellKey(variantA, variantB)]
			sparse := count < minSamples
			hasSparseCell = hasSparseCell || sparse
			result.Cells = append(result.Cells, ExperimentInteractionCell{
				VariantA: variantA,
				VariantB: variantB,
				Count:    count,
				Sparse:   sparse,
			})
		}
	}
	if hasSparseCell {
		result.RiskStatus = interactionRiskSparseCell
	} else {
		result.RiskStatus = interactionRiskBounded
	}
	result.InteractionPValue = factorialAssignmentIndependencePValue(
		configA.Variants, configB.Variants, cellCounts,
	)
	return result
}

func experimentMinSamples(config *workflow.ExperimentConfig) int {
	if config != nil && config.MinSamples > 0 {
		return config.MinSamples
	}
	return defaultMinSamples
}

func interactionCellKey(variantA, variantB string) string {
	return variantA + "\x00" + variantB
}

// factorialAssignmentIndependencePValue reports the Pearson chi-square p-value
// for independence between two assignment factors, using only observed levels.
func factorialAssignmentIndependencePValue(
	variantsA, variantsB []string,
	cellCounts map[string]int,
) *float64 {
	rowTotals := make(map[string]int, len(variantsA))
	columnTotals := make(map[string]int, len(variantsB))
	total := 0
	for _, variantA := range variantsA {
		for _, variantB := range variantsB {
			count := cellCounts[interactionCellKey(variantA, variantB)]
			rowTotals[variantA] += count
			columnTotals[variantB] += count
			total += count
		}
	}
	if total == 0 {
		return nil
	}
	rows := 0
	for _, count := range rowTotals {
		if count > 0 {
			rows++
		}
	}
	columns := 0
	for _, count := range columnTotals {
		if count > 0 {
			columns++
		}
	}
	degreesOfFreedom := (rows - 1) * (columns - 1)
	if degreesOfFreedom <= 0 {
		return nil
	}

	chiSquare := 0.0
	for _, variantA := range variantsA {
		for _, variantB := range variantsB {
			expected := float64(rowTotals[variantA]) * float64(columnTotals[variantB]) / float64(total)
			if expected == 0 {
				continue
			}
			delta := float64(cellCounts[interactionCellKey(variantA, variantB)]) - expected
			chiSquare += delta * delta / expected
		}
	}
	pValue := chiSquarePValue(chiSquare, degreesOfFreedom)
	return &pValue
}

func interactionRiskStatus(interactions []ExperimentInteraction) string {
	for _, interaction := range interactions {
		if interaction.RiskStatus == interactionRiskSparseCell {
			return interactionRiskSparseCell
		}
	}
	if len(interactions) > 0 {
		return interactionRiskBounded
	}
	return ""
}
