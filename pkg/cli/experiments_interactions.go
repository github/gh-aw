package cli

import (
	"slices"
	"time"

	"github.com/github/gh-aw/pkg/workflow"
)

const (
	interactionRiskBounded     = "BOUNDED"
	interactionRiskSparseCell  = "SPARSE_CELL_RISK"
	interactionRiskUnavailable = "UNAVAILABLE"
	maxInteractionCells        = 10_000
)

// ExperimentInteractionCell records assignment coverage for one factorial cell.
type ExperimentInteractionCell struct {
	VariantA                   string `json:"variant_a"`
	VariantB                   string `json:"variant_b"`
	Count                      int    `json:"n"`
	Sparse                     bool   `json:"sparse"`
	UsablePrimaryObservationsA int    `json:"usable_primary_observations_a"`
	UsablePrimaryObservationsB int    `json:"usable_primary_observations_b"`
	PrimarySparseA             bool   `json:"primary_sparse_a"`
	PrimarySparseB             bool   `json:"primary_sparse_b"`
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
	baselineCounts []ExperimentInteractionCount,
) {
	analysisByName := make(map[string]*ExperimentAnalysis, len(analyses))
	for i := range analyses {
		analysisByName[analyses[i].ExperimentName] = &analyses[i]
	}
	experimentNames := interactionExperimentNames(configs, analysisByName)
	accumulator := &experimentInteractionAccumulator{
		configs: configs, pairCells: make(map[experimentInteractionPair]map[string]experimentInteractionCounts),
	}
	if !accumulator.addBaselineCounts(experimentNames, baselineCounts) ||
		!accumulator.addRunCounts(experimentNames, runs, experimentPrimaryObservationIDs(analyses)) {
		markExperimentInteractionsUnavailable(analyses)
		return
	}
	for i, experimentA := range experimentNames {
		for _, experimentB := range experimentNames[i+1:] {
			pair := experimentInteractionPair{experimentA, experimentB}
			cellCounts, coActive := accumulator.pairCells[pair]
			if !coActive {
				continue
			}
			interaction := analyzeExperimentInteraction(experimentA, experimentB, configs, cellCounts)
			analysisByName[experimentA].Interactions = append(analysisByName[experimentA].Interactions, interaction)
			analysisByName[experimentB].Interactions = append(analysisByName[experimentB].Interactions, interaction)
		}
	}
	for i := range analyses {
		analyses[i].InteractionRiskStatus = interactionRiskStatus(analyses[i].Interactions, analyses[i].ExperimentName)
		analyses[i].ExperimentDecisionResult = DecideExperiment(analyses[i])
	}
}

func interactionExperimentNames(
	configs map[string]*workflow.ExperimentConfig,
	analyses map[string]*ExperimentAnalysis,
) []string {
	names := make([]string, 0, len(configs))
	for name, config := range configs {
		if config != nil && len(config.Variants) >= 2 && analyses[name] != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func markExperimentInteractionsUnavailable(analyses []ExperimentAnalysis) {
	for index := range analyses {
		analyses[index].InteractionRiskStatus = interactionRiskUnavailable
		analyses[index].ExperimentDecisionResult = DecideExperiment(analyses[index])
	}
}

type experimentInteractionAccumulator struct {
	configs        map[string]*workflow.ExperimentConfig
	pairCells      map[experimentInteractionPair]map[string]experimentInteractionCounts
	allocatedCells int
}

func (a *experimentInteractionAccumulator) ensurePair(pair experimentInteractionPair) (map[string]experimentInteractionCounts, bool) {
	if cells, exists := a.pairCells[pair]; exists {
		return cells, true
	}
	cellCount, ok := interactionCellAllocationCost(a.configs[pair.experimentA].Variants, a.configs[pair.experimentB].Variants)
	if !ok || cellCount > maxInteractionCells-a.allocatedCells {
		return nil, false
	}
	a.allocatedCells += cellCount
	cells := make(map[string]experimentInteractionCounts)
	a.pairCells[pair] = cells
	return cells, true
}

func (a *experimentInteractionAccumulator) addBaselineCounts(
	experimentNames []string,
	baselineCounts []ExperimentInteractionCount,
) bool {
	activeExperiments := make(map[string]struct{}, len(experimentNames))
	for _, name := range experimentNames {
		activeExperiments[name] = struct{}{}
	}
	for _, entry := range baselineCounts {
		if entry.Count <= 0 || entry.ExperimentA >= entry.ExperimentB {
			continue
		}
		configA, existsA := a.configs[entry.ExperimentA]
		configB, existsB := a.configs[entry.ExperimentB]
		_, activeA := activeExperiments[entry.ExperimentA]
		_, activeB := activeExperiments[entry.ExperimentB]
		if !existsA || !existsB || configA == nil || configB == nil || !activeA || !activeB ||
			!slices.Contains(configA.Variants, entry.VariantA) ||
			!slices.Contains(configB.Variants, entry.VariantB) ||
			!experimentDateInWindow(entry.Date, configA) ||
			!experimentDateInWindow(entry.Date, configB) {
			continue
		}
		pair := experimentInteractionPair{entry.ExperimentA, entry.ExperimentB}
		cells, ok := a.ensurePair(pair)
		if !ok {
			return false
		}
		key := interactionCellKey(entry.VariantA, entry.VariantB)
		counts := cells[key]
		if entry.Count > int(^uint(0)>>1)-counts.Assignments {
			return false
		}
		counts.Assignments += entry.Count
		cells[key] = counts
	}
	return true
}

func (a *experimentInteractionAccumulator) addRunCounts(
	experimentNames []string,
	runs []ExperimentRunRecord,
	primaryObservationIDs map[string]map[string]string,
) bool {
	seenRuns := make(map[string]struct{}, len(runs))
	for _, run := range runs {
		if run.RunID == "" {
			continue
		}
		if _, seen := seenRuns[run.RunID]; seen {
			continue
		}
		seenRuns[run.RunID] = struct{}{}
		assignments := run.ActiveAssignments
		if assignments == nil {
			assignments = run.Assignments
		}
		active := activeInteractionExperiments(experimentNames, run, assignments, a.configs)
		for i, experimentA := range active {
			for _, experimentB := range active[i+1:] {
				if !a.addRunCell(experimentA, experimentB, run, assignments, primaryObservationIDs) {
					return false
				}
			}
		}
	}
	return true
}

func activeInteractionExperiments(
	names []string,
	run ExperimentRunRecord,
	assignments map[string]string,
	configs map[string]*workflow.ExperimentConfig,
) []string {
	active := make([]string, 0, len(names))
	for _, name := range names {
		variant, assigned := assignments[name]
		if assigned && slices.Contains(configs[name].Variants, variant) && experimentRunInDateWindow(run, configs[name]) {
			active = append(active, name)
		}
	}
	return active
}

func (a *experimentInteractionAccumulator) addRunCell(
	experimentA, experimentB string,
	run ExperimentRunRecord,
	assignments map[string]string,
	primaryObservationIDs map[string]map[string]string,
) bool {
	pair := experimentInteractionPair{experimentA, experimentB}
	cells, ok := a.ensurePair(pair)
	if !ok {
		return false
	}
	variantA := assignments[experimentA]
	variantB := assignments[experimentB]
	key := interactionCellKey(variantA, variantB)
	counts := cells[key]
	if counts.Assignments < int(^uint(0)>>1) {
		counts.Assignments++
	}
	if observedVariant, observed := primaryObservationIDs[experimentA][run.RunID]; observed && observedVariant == variantA {
		counts.ObservationsA++
	}
	if observedVariant, observed := primaryObservationIDs[experimentB][run.RunID]; observed && observedVariant == variantB {
		counts.ObservationsB++
	}
	cells[key] = counts
	return true
}

type experimentInteractionPair struct {
	experimentA string
	experimentB string
}

type experimentInteractionCounts struct {
	Assignments   int
	ObservationsA int
	ObservationsB int
}

func experimentPrimaryObservationIDs(analyses []ExperimentAnalysis) map[string]map[string]string {
	result := make(map[string]map[string]string, len(analyses))
	for _, analysis := range analyses {
		ids := make(map[string]string)
		for _, variant := range analysis.Variants {
			for _, observation := range variant.Observations {
				if observation.RunID != "" {
					ids[observation.RunID] = variant.Name
				}
			}
		}
		result[analysis.ExperimentName] = ids
	}
	return result
}

func interactionCellAllocationCost(variantsA, variantsB []string) (int, bool) {
	if len(variantsA) == 0 || len(variantsB) == 0 || len(variantsA) > maxInteractionCells/len(variantsB) {
		return 0, false
	}
	return len(variantsA) * len(variantsB), true
}

func experimentRunInDateWindow(run ExperimentRunRecord, config *workflow.ExperimentConfig) bool {
	if config == nil || config.StartDate == "" && config.EndDate == "" {
		return true
	}
	timestamp, err := time.Parse(time.RFC3339Nano, run.Timestamp)
	if err != nil {
		return false
	}
	return experimentDateInWindow(timestamp.UTC().Format("2006-01-02"), config)
}

func experimentDateInWindow(date string, config *workflow.ExperimentConfig) bool {
	if config == nil || config.StartDate == "" && config.EndDate == "" {
		return true
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return false
	}
	if config.StartDate != "" && date < config.StartDate {
		return false
	}
	return config.EndDate == "" || date <= config.EndDate
}

func analyzeExperimentInteraction(
	experimentA, experimentB string,
	configs map[string]*workflow.ExperimentConfig,
	cellCounts map[string]experimentInteractionCounts,
) ExperimentInteraction {
	configA := configs[experimentA]
	configB := configs[experimentB]
	minSamples := max(experimentMinSamples(configA), experimentMinSamples(configB))

	result := ExperimentInteraction{
		ExperimentA: experimentA,
		ExperimentB: experimentB,
		MinSamples:  minSamples,
	}
	hasSparseCell := false
	for _, variantA := range configA.Variants {
		for _, variantB := range configB.Variants {
			counts := cellCounts[interactionCellKey(variantA, variantB)]
			count := counts.Assignments
			sparse := count < minSamples
			hasSparseCell = hasSparseCell || sparse
			result.Cells = append(result.Cells, ExperimentInteractionCell{
				VariantA: variantA, VariantB: variantB, Count: count, Sparse: sparse,
				UsablePrimaryObservationsA: counts.ObservationsA,
				UsablePrimaryObservationsB: counts.ObservationsB,
				PrimarySparseA:             counts.ObservationsA < minSamples,
				PrimarySparseB:             counts.ObservationsB < minSamples,
			})
			hasSparseCell = hasSparseCell || counts.ObservationsA < minSamples || counts.ObservationsB < minSamples
		}
	}
	if hasSparseCell {
		result.RiskStatus = interactionRiskSparseCell
	} else {
		result.RiskStatus = interactionRiskBounded
	}
	result.InteractionPValue = factorialAssignmentIndependencePValue(
		configA.Variants, configB.Variants, interactionAssignmentCounts(cellCounts),
	)
	return result
}

func interactionAssignmentCounts(counts map[string]experimentInteractionCounts) map[string]int {
	result := make(map[string]int, len(counts))
	for key, count := range counts {
		result[key] = count.Assignments
	}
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
			if count < 0 || count > int(^uint(0)>>1)-total {
				return nil
			}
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

func interactionRiskStatus(interactions []ExperimentInteraction, experimentName string) string {
	for _, interaction := range interactions {
		for _, cell := range interaction.Cells {
			if interaction.ExperimentA == experimentName && cell.PrimarySparseA ||
				interaction.ExperimentB == experimentName && cell.PrimarySparseB {
				return interactionRiskSparseCell
			}
		}
	}
	if len(interactions) > 0 {
		return interactionRiskBounded
	}
	return ""
}
