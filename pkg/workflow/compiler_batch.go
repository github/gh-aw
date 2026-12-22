package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/actionpins"
)

// StartBatch prepares the compiler for another batch after all workers finish.
// Only container mapping notices repeat; other pin warnings last for the session.
func (c *Compiler) StartBatch() {
	c.ResetWarningCount()
	actionpins.ResetContainerMappingNotices(c.GetSharedActionPinWarnings())
	resolver := c.GetSharedActionResolver()
	resolver.ResetResolutionMemo()
	resolver.ResetCommitReachability()
}

// fileContribution holds what a worker counted while processing one file,
// even if compilation failed. The parent adds it before replay decides
// once-per-release attribution and notice suppression.
type fileContribution struct {
	warningCount         int
	experimentalWarnings int // Also included in warningCount
	lowSeverityWarnings  int // Also included in warningCount
	scheduleWarnings     []string
	copilotTipNeeded     bool
	featureUsage         map[string]int
}

func (total *fileContribution) addFileContribution(file fileContribution) {
	total.warningCount += file.warningCount
	total.experimentalWarnings += file.experimentalWarnings
	total.lowSeverityWarnings += file.lowSeverityWarnings
	total.scheduleWarnings = append(total.scheduleWarnings, file.scheduleWarnings...)
	total.copilotTipNeeded = total.copilotTipNeeded || file.copilotTipNeeded
	for feature, count := range file.featureUsage {
		total.featureUsage[feature] += count
	}
}

type batchState struct {
	fileContribution
	safeUpdateWarnings            []string        // Accumulated safe update warnings (new secrets/actions requiring review)
	tipsShown                     map[string]bool // Tracks tip messages already emitted across workflows in this compiler instance
	defaultRoutingCount           int             // Counts workflows given the implicit model-routing default in batch mode
	engineReleaseWarnings         map[string]bool // One metadata warning per engine release per compiler instance.
	engineReleaseDetails          []EngineReleaseMetadataWarning
	diagnostics                   []CompilerDiagnostic
	engineReleaseMetadataWarnings int // Missing release metadata warnings, also included in warningCount.
}

func newBatchState() *batchState {
	return &batchState{
		fileContribution: fileContribution{featureUsage: make(map[string]int)},
		tipsShown:        make(map[string]bool),
	}
}

// Standalone helpers also accept a zero-value Compiler.
func (c *compilerInputs) reporting() *batchState {
	if c.batchState == nil {
		c.batchState = newBatchState()
	}
	return c.batchState
}

// BatchReport is a detached snapshot of the accepted workflows, in publication order.
type BatchReport struct {
	WarningCount, ExperimentalWarnings, LowSeverityWarnings int
	EngineReleaseMetadataWarnings                           int
	EngineReleaseDetails                                    []EngineReleaseMetadataWarning
	Diagnostics                                             []CompilerDiagnostic
	ScheduleWarnings, SafeUpdateWarnings                    []string
	CopilotTipNeeded                                        bool
	DefaultRoutingCount                                     int
	FeatureUsage                                            map[string]int
}

func (c *compilerInputs) BatchReport() BatchReport {
	if c.batchState == nil {
		return BatchReport{}
	}
	return BatchReport{
		WarningCount: c.warningCount, ExperimentalWarnings: c.experimentalWarnings,
		LowSeverityWarnings: c.lowSeverityWarnings, EngineReleaseMetadataWarnings: c.engineReleaseMetadataWarnings,
		EngineReleaseDetails: slices.Clone(c.engineReleaseDetails), Diagnostics: slices.Clone(c.diagnostics),
		ScheduleWarnings: slices.Clone(c.scheduleWarnings), SafeUpdateWarnings: slices.Clone(c.safeUpdateWarnings),
		CopilotTipNeeded: c.copilotTipNeeded, DefaultRoutingCount: c.defaultRoutingCount,
		FeatureUsage: maps.Clone(c.featureUsage),
	}
}
