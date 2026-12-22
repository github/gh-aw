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

// FrontmatterConfig holds core workflow settings. The parser owns import
// declarations and feature slices own their respective settings.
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
	Split                       *bool                        `json:"split,omitempty"` // If true, compile as a split reusable workflow and callers

	If string `json:"if,omitempty"`

	// Secrets
	Secrets map[string]any `json:"secrets,omitempty"`

	// Workflow execution settings
	RunName     string         `json:"run-name,omitempty"`
	Environment map[string]any `json:"environment,omitempty"` // GitHub environment
	Container   map[string]any `json:"container,omitempty"`

	// Direct CLI callers rely on decoding to reject non-object schemas even
	// when no import resolution runs.
	ImportSchema map[string]any `json:"import-schema,omitempty"`
	Resources    []string       `json:"resources,omitempty"` // Additional workflow .md or action .yml files to fetch alongside this workflow

	// Metadata
	Metadata map[string]string `json:"metadata,omitempty"` // Custom metadata key-value pairs
}
