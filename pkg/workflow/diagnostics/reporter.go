// Package diagnostics collects compiler messages for one command or worker.
package diagnostics

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/scanfindings"
)

var log = logger.New("workflow:compiler")

// CompilerDiagnostic is a warning or error produced during compilation.
type CompilerDiagnostic struct {
	Path     string                     `json:"path,omitempty"`
	Level    string                     `json:"level"`
	Message  string                     `json:"message"`
	Severity scanfindings.SeverityLevel `json:"severity,omitempty"`
}

// EngineReleaseMetadataWarning describes an engine release whose cooldown
// could not be verified from public release metadata.
type EngineReleaseMetadataWarning struct {
	Workflow    string `json:"workflow"`
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	MetadataURL string `json:"metadata_url"`
	Reason      string `json:"reason"`
}

// FileContribution holds what a worker counted while processing one file,
// even if compilation failed. The parent adds it before replay decides
// once-per-release attribution and notice suppression.
type FileContribution struct {
	WarningCount         int
	ExperimentalWarnings int // Also included in WarningCount
	LowSeverityWarnings  int // Also included in WarningCount
	ScheduleWarnings     []string
	CopilotTipNeeded     bool
	FeatureUsage         map[string]int
}

func (total *FileContribution) AddFileContribution(file FileContribution) {
	total.WarningCount += file.WarningCount
	total.ExperimentalWarnings += file.ExperimentalWarnings
	total.LowSeverityWarnings += file.LowSeverityWarnings
	total.ScheduleWarnings = append(total.ScheduleWarnings, file.ScheduleWarnings...)
	total.CopilotTipNeeded = total.CopilotTipNeeded || file.CopilotTipNeeded
	for feature, count := range file.FeatureUsage {
		total.FeatureUsage[feature] += count
	}
}

type Batch struct {
	FileContribution
	SafeUpdateWarnings            []string        // Accumulated safe update warnings (new secrets/actions requiring review)
	TipsShown                     map[string]bool // Tracks tip messages already emitted across workflows in this compiler instance
	DefaultRoutingCount           int             // Counts workflows given the implicit model-routing default in batch mode
	EngineReleaseWarnings         map[string]bool // One metadata warning per engine release per compiler instance.
	EngineReleaseDetails          []EngineReleaseMetadataWarning
	Diagnostics                   []CompilerDiagnostic
	EngineReleaseMetadataWarnings int // Missing release metadata warnings, also included in WarningCount.
}

func NewBatch() *Batch {
	return &Batch{
		FileContribution: FileContribution{FeatureUsage: make(map[string]int)},
		TipsShown:        make(map[string]bool),
	}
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

func (c *Reporter) BatchReport() BatchReport {
	if c.Batch == nil {
		return BatchReport{}
	}
	return BatchReport{
		WarningCount: c.WarningCount, ExperimentalWarnings: c.ExperimentalWarnings,
		LowSeverityWarnings: c.LowSeverityWarnings, EngineReleaseMetadataWarnings: c.EngineReleaseMetadataWarnings,
		EngineReleaseDetails: slices.Clone(c.EngineReleaseDetails), Diagnostics: slices.Clone(c.Diagnostics),
		ScheduleWarnings: slices.Clone(c.ScheduleWarnings), SafeUpdateWarnings: slices.Clone(c.SafeUpdateWarnings),
		CopilotTipNeeded: c.CopilotTipNeeded, DefaultRoutingCount: c.DefaultRoutingCount,
		FeatureUsage: maps.Clone(c.FeatureUsage),
	}
}

type Sink struct{ Writer io.Writer }

func (s Sink) Destination() io.Writer {
	if s.Writer == nil {
		return os.Stderr
	}
	return s.Writer
}

func (s Sink) Notice(line string) {
	if _, err := fmt.Fprintln(s.Destination(), line); err != nil {
		log.Printf("Failed to write compiler diagnostic: %v", err)
	}
}

// Reporter copies share batch totals unless a resolver starts a fresh Batch.
type Reporter struct {
	Sink
	*Batch
	ActionPinWarnings      map[string]struct{}
	PermissionWarningShown map[string]string
	// Workers enqueue conditional effects alongside lint and output events.
	Defer func(func(*Reporter) error)
}

// Totals initializes a zero-value reporter before it is copied into a build.
func (c *Reporter) Totals() *Batch {
	if c.Batch == nil {
		c.Batch = NewBatch()
	}
	return c.Batch
}

// IncrementWarningCount increments the warning counter
func (c *Reporter) IncrementWarningCount() {
	c.Totals().WarningCount++
}

// IncrementExperimentalWarningCount records a feature notice without changing its visibility.
func (c *Reporter) IncrementExperimentalWarningCount() {
	c.IncrementWarningCount()
	c.ExperimentalWarnings++
}

// ResetWarningCount resets the warning counter to zero
func (c *Reporter) ResetWarningCount() {
	if c.Batch == nil {
		return
	}
	c.WarningCount = 0
	c.ExperimentalWarnings = 0
	c.LowSeverityWarnings = 0
	c.EngineReleaseMetadataWarnings = 0
	c.EngineReleaseDetails = nil
}

// AddSafeUpdateWarning appends a safe update warning to the compiler's accumulated list.
// Callers should invoke this when a safe update violation is detected instead of
// returning a compilation error, so that compilation still succeeds and the agent
// receives actionable guidance.
func (c *Reporter) AddSafeUpdateWarning(warning string) {
	report := c.Totals()
	report.SafeUpdateWarnings = append(report.SafeUpdateWarnings, warning)
}

// Warning is for ordinary warnings that count once per occurrence,
// even if delivery fails. Use Notice for notices and CheckedWarning
// when the warning only counts after successful delivery.
func (c *Reporter) Warning(line string) {
	c.Notice(line)
	c.IncrementWarningCount()
}

// Keep the count with the checked write, not in the worker's unconditional totals.
func (c *Reporter) CheckedWarning(operation, line string) error {
	if c.Defer != nil {
		c.Defer(func(parent *Reporter) error {
			return parent.CheckedWarning(operation, line)
		})
		return nil
	}
	if err := c.WriteChecked(operation, line); err != nil {
		return err
	}
	c.IncrementWarningCount()
	return nil
}

func (c *Reporter) WriteChecked(operation, line string) error {
	if _, err := fmt.Fprintln(c.Destination(), line); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// RecordDiagnostic keeps worker diagnostics in order with deferred release warnings.
func (c *Reporter) RecordDiagnostic(d CompilerDiagnostic) {
	if c.Defer != nil {
		c.Defer(func(parent *Reporter) error {
			parent.RecordDiagnostic(d)
			return nil
		})
		return
	}
	batch := c.Totals()
	batch.Diagnostics = append(batch.Diagnostics, d)
}

// TipOnce prints each distinct tip only once across workflows compiled by c.
func (c *Reporter) TipOnce(filePath, message string) {
	if c.Totals().TipsShown[message] {
		return
	}
	c.TipsShown[message] = true
	if c.Defer != nil {
		c.Defer(func(parent *Reporter) error {
			parent.TipOnce(filePath, message)
			return nil
		})
		return
	}
	c.Notice(Message(filePath, "info", message))
}
