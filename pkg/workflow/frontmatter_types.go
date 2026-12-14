package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
)

var frontmatterTypesLog = logger.New("workflow:frontmatter_types")

// Compatibility type aliases for experiment metadata owned by pkg/workflow/feature/experiments
// until 02n switches downstream compiler and CLI readers directly onto the slice.
type (
	GuardrailMetric           = experiments.GuardrailMetric
	ContinualExperimentConfig = experiments.ContinualConfig
	ExperimentNotify          = experiments.Notify
	ExperimentDecisionConfig  = experiments.DecisionConfig
	ExperimentConfig          = experiments.Experiment
)

// FrontmatterConfig represents the structured configuration from workflow frontmatter
// This provides compile-time type safety and clearer error messages compared to map[string]any
type FrontmatterConfig struct {
	// Core workflow fields
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Intent captures the durable outcome the workflow exists to achieve
	// (why it exists), as opposed to Description (what it does).
	Intent string `json:"intent,omitempty"`
	Emoji  string `json:"emoji,omitempty"` // Optional emoji to represent the workflow visually
	// Engine accepts both a plain string engine name (e.g. "copilot") and an object-style
	// configuration (e.g. {id: copilot, max-continuations: 2}).  Using any prevents
	// JSON unmarshal failures when the engine is an object, which would otherwise cause
	// ParseFrontmatterConfig to return nil and break features that depend on it (e.g. OTLP).
	Engine                      any                          `json:"engine,omitempty"`
	Source                      string                       `json:"source,omitempty"`
	SourceSHA                   string                       `json:"source-sha,omitempty"`
	Redirect                    string                       `json:"redirect,omitempty"`
	TrackerID                   string                       `json:"tracker-id,omitempty"`
	ThreatDetectionSuppressions []ThreatDetectionSuppression `json:"threat-detection-suppress,omitempty"`
	TimeoutMinutes              *TemplatableInt32            `json:"timeout-minutes,omitempty"`
	Strict                      *bool                        `json:"strict,omitempty"`  // Pointer to distinguish unset from false
	Private                     *bool                        `json:"private,omitempty"` // If true, workflow cannot be added to other repositories
	Labels                      []string                     `json:"labels,omitempty"`
	GitHubApp                   *GitHubAppConfig             `json:"github-app,omitempty"`

	// Event and trigger configuration
	On map[string]any `json:"on,omitempty"` // Complex trigger config with many variants (too dynamic to type)
	If string         `json:"if,omitempty"`

	// Feature flags and other settings
	Features map[string]any `json:"features,omitempty"` // Dynamic feature flags
	Secrets  map[string]any `json:"secrets,omitempty"`

	// Workflow execution settings
	RunName     string         `json:"run-name,omitempty"`
	Environment map[string]any `json:"environment,omitempty"` // GitHub environment
	Container   map[string]any `json:"container,omitempty"`

	// Import and inclusion
	Imports        any            `json:"imports,omitempty"`         // Can be string or array
	ImportSchema   map[string]any `json:"import-schema,omitempty"`   // Schema for validating 'with' values when this workflow is imported
	InlinedImports bool           `json:"inlined-imports,omitempty"` // If true, inline all imports at compile time instead of using runtime-import macros
	Resources      []string       `json:"resources,omitempty"`       // Additional workflow .md or action .yml files to fetch alongside this workflow

	// Metadata
	Metadata map[string]string `json:"metadata,omitempty"` // Custom metadata key-value pairs

	// A/B testing experiments: maps experiment name to either a bare variant array or an
	// object-form ExperimentConfig.  Typed as map[string]any so JSON unmarshaling succeeds
	// for both the legacy bare-array form and the new object form; use ExperimentConfigs for
	// typed access (populated via pkg/workflow/feature/experiments.Decode).
	Experiments map[string]any `json:"experiments,omitempty"`

	// ExperimentConfigs holds the fully-typed experiment metadata, populated alongside
	// Experiments during frontmatter parsing.  Keys match those of Experiments.
	ExperimentConfigs map[string]*ExperimentConfig `json:"-"`
}
