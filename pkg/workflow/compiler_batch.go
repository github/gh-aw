package workflow

import (
	"maps"
	"slices"
)

type batchState struct {
	warningCount                  int             // Number of warnings encountered during compilation
	experimentalWarnings          int             // Experimental-feature notices, also included in warningCount
	lowSeverityWarnings           int             // Advisory compiler diagnostics, also included in warningCount
	scheduleWarnings              []string        // Accumulated schedule warnings for this compiler instance
	safeUpdateWarnings            []string        // Accumulated safe update warnings (new secrets/actions requiring review)
	tipsShown                     map[string]bool // Tracks tip messages already emitted across workflows in this compiler instance
	copilotTipNeeded              bool            // Tracks whether batch output should include the copilot-requests enable tip
	defaultRoutingCount           int             // Counts workflows given the implicit model-routing default in batch mode
	featureUsage                  map[string]int  // Counts experimental feature usage across workflows in batch mode
	engineReleaseWarnings         map[string]bool // One metadata warning per engine release per compiler instance.
	engineReleaseDetails          []EngineReleaseMetadataWarning
	diagnostics                   []CompilerDiagnostic
	engineReleaseMetadataWarnings int // Missing release metadata warnings, also included in warningCount.
}

func newBatchState() batchState {
	return batchState{tipsShown: make(map[string]bool), featureUsage: make(map[string]int)}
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

func (c *Compiler) BatchReport() BatchReport {
	return BatchReport{
		WarningCount: c.warningCount, ExperimentalWarnings: c.experimentalWarnings,
		LowSeverityWarnings: c.lowSeverityWarnings, EngineReleaseMetadataWarnings: c.engineReleaseMetadataWarnings,
		EngineReleaseDetails: slices.Clone(c.engineReleaseDetails), Diagnostics: slices.Clone(c.diagnostics),
		ScheduleWarnings: slices.Clone(c.scheduleWarnings), SafeUpdateWarnings: slices.Clone(c.safeUpdateWarnings),
		CopilotTipNeeded: c.copilotTipNeeded, DefaultRoutingCount: c.defaultRoutingCount,
		FeatureUsage: maps.Clone(c.featureUsage),
	}
}
