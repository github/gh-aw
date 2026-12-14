package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
)

var frontmatterTypesLog = logger.New("workflow:frontmatter_types")

// Experiment metadata types shared with CLI consumers.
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
	Intent                      string                       `json:"intent,omitempty"`
	Emoji                       string                       `json:"emoji,omitempty"` // Optional emoji to represent the workflow visually
	Source                      string                       `json:"source,omitempty"`
	SourceSHA                   string                       `json:"source-sha,omitempty"`
	Redirect                    string                       `json:"redirect,omitempty"`
	TrackerID                   string                       `json:"tracker-id,omitempty"`
	ThreatDetectionSuppressions []ThreatDetectionSuppression `json:"threat-detection-suppress,omitempty"`
	TimeoutMinutes              *TemplatableInt32            `json:"timeout-minutes,omitempty"`
	Private                     *bool                        `json:"private,omitempty"` // If true, workflow cannot be added to other repositories
	Labels                      []string                     `json:"labels,omitempty"`

	// Event and trigger configuration
	On map[string]any `json:"on,omitempty"` // Complex trigger config with many variants (too dynamic to type)
	If string         `json:"if,omitempty"`

	// Secrets
	Secrets map[string]any `json:"secrets,omitempty"`

	// Workflow execution settings
	RunName     string         `json:"run-name,omitempty"`
	Environment map[string]any `json:"environment,omitempty"` // GitHub environment
	Container   map[string]any `json:"container,omitempty"`

	// Import and inclusion
	Imports      any            `json:"imports,omitempty"`       // Can be string or array
	ImportSchema map[string]any `json:"import-schema,omitempty"` // Schema for validating 'with' values when this workflow is imported
	Resources    []string       `json:"resources,omitempty"`     // Additional workflow .md or action .yml files to fetch alongside this workflow

	// Metadata
	Metadata map[string]string `json:"metadata,omitempty"` // Custom metadata key-value pairs
}
