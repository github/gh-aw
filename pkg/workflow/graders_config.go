// Package workflow - Deterministic graders configuration types and parser.
package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/actions/setup"
	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
)

var gradersConfigLog = logger.New("workflow:graders_config")

// BuiltinGraderMeta describes a built-in deterministic grader with its default metadata.
type BuiltinGraderMeta struct {
	ID          string
	Name        string
	Description string
	Unit        string
	Direction   string // "higher_is_better" | "lower_is_better"
	Threshold   *float64
	Max         *float64
	Min         *float64
}

// BuiltinGraderRegistry is the ordered list of all built-in grader definitions.
var BuiltinGraderRegistry = []BuiltinGraderMeta{
	{ID: "tool-success-rate", Name: "Tool Success Rate", Description: "Fraction of tool calls that succeeded", Unit: "ratio", Direction: "higher_is_better", Threshold: new(0.8), Min: new(0.0), Max: new(1.0)},
	{ID: "tool-failure-count", Name: "Tool Failure Count", Description: "Number of tool calls that failed", Unit: "count", Direction: "lower_is_better", Threshold: new(5.0)},
	{ID: "retries", Name: "Retries", Description: "Number of retry events detected in gateway logs", Unit: "count", Direction: "lower_is_better", Threshold: new(10.0)},
	{ID: "loops", Name: "Loops", Description: "Consecutive identical tool calls (same name and arguments)", Unit: "count", Direction: "lower_is_better", Threshold: new(3.0)},
	{ID: "trajectory-efficiency", Name: "Trajectory Efficiency", Description: "Ratio of unique tool names to total tool calls (higher = more diverse usage)", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "execution-step-count", Name: "Execution Step Count", Description: "Total LLM request count", Unit: "count", Direction: "lower_is_better"},
	{ID: "execution-duration", Name: "Execution Duration", Description: "Total execution duration", Unit: "ms", Direction: "lower_is_better"},
	{ID: "working-set-rebuild-factor", Name: "Working-Set Rebuild Factor", Description: "Cumulative input tokens divided by peak invocation input tokens", Unit: "factor", Direction: "lower_is_better", Min: new(1.0)},
	{ID: "context-growth", Name: "Context Growth", Description: "Ratio of total tokens to first-request tokens", Unit: "factor", Direction: "lower_is_better"},
	{ID: "artifact-production", Name: "Artifact Production", Description: "Count of outputs/artifacts produced by the agent", Unit: "count", Direction: "higher_is_better"},
	// Trajectory analyses use projections of the unified session and report
	// unavailable when the required evidence is absent.
	{ID: "policy-near-miss", Name: "Policy Near-Miss Rate", Description: "Fraction of successful traces that left guard or policy objectives unsatisfied", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "skill-constraint-coverage", Name: "Skill Constraint Coverage", Description: "Fraction of configured skill constraints that were exercised and passed", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "exploration-error", Name: "Exploration Error", Description: "Unmet objectives attributable to insufficient search", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "exploitation-error", Name: "Exploitation Error", Description: "Unmet objectives attributable to gathered evidence that was never used", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "state-revisit-probability-rep", Name: "State Revisit Probability REP", Description: "Fraction of canonical state visits that revisit an already visited state", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "recurrence-determinism", Name: "Recurrence Determinism (RQA DET)", Description: "RQA DET: fraction of recurrent points forming diagonal (repeated-subsequence) lines", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "recurrence-laminarity", Name: "Recurrence Laminarity (RQA LAM)", Description: "RQA LAM: fraction of recurrent points forming vertical (stagnation) lines", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "recurrence-trapping-time", Name: "Recurrence Trapping Time (RQA TT)", Description: "RQA TT: average length of vertical recurrence lines", Unit: "steps", Direction: "lower_is_better", Min: new(0.0)},
	{ID: "recurrence-rate", Name: "Recurrence Rate (RQA RR)", Description: "RQA RR: density of recurrent state pairs across the run", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "event-entropy-rate", Name: "Event Entropy Rate", Description: "Normalized conditional Shannon entropy rate of the ordered event sequence", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "lempel-ziv-trajectory-complexity", Name: "Lempel-Ziv Trajectory Complexity", Description: "Normalized LZ76 complexity of the canonical event sequence", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "tool-output-consumption-rate", Name: "Tool Output Consumption Rate", Description: "Fraction of tool outputs referenced by a later action", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "end-to-end-lineage-completeness", Name: "End-to-End Lineage Completeness", Description: "Fraction of final outputs traceable to tool or observation evidence roots", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "action-provenance-coverage", Name: "Action Provenance Coverage", Description: "Fraction of consequential actions with a provenance path to tool or observation evidence", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "premature-termination-gap", Name: "Premature Termination Gap", Description: "Declared completion conditions still unsatisfied at termination", Unit: "count", Direction: "lower_is_better", Min: new(0.0)},
	{ID: "evidence-saturation-stopping-lag", Name: "Evidence Saturation Stopping Lag", Description: "Events elapsed between all objectives being satisfied and the run stopping", Unit: "count", Direction: "lower_is_better", Min: new(0.0)},
	{ID: "dependency-order-violation-rate", Name: "Dependency Order Violation Rate", Description: "Fraction of dependent objectives satisfied before their prerequisites", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "objective-coverage", Name: "Objective Coverage", Description: "Fraction of declared objectives that were completed", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "grounding-accuracy", Name: "Grounding Accuracy", Description: "Fraction of actions that were valid in the state in which they were issued", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "tool-wise-score", Name: "Tool-Wise Score", Description: "Longest correct execution prefix against a reference trajectory, with parameter credit", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "trajectory-ndtw", Name: "Trajectory nDTW", Description: "Normalized dynamic time warping similarity to a reference state trajectory", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "code-search-recall", Name: "Code Search Recall", Description: "Fraction of reference patch files located during the run", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "code-read-precision", Name: "Code Read Precision", Description: "Fraction of distinct read or inspected files touched by the reference patch", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "code-edit-precision", Name: "Code Edit Precision", Description: "Fraction of distinct edited files touched by the reference patch", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "process-alignment-fitness", Name: "Process Alignment Fitness", Description: "Fraction of observed tool-sequence checks allowed by a configured process model", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	// Evidence diagnostics have no default thresholds. An empty direction
	// means the measurement has no inherent optimization direction.
	{ID: "peak-context-input-tokens", Name: "Peak Context Input Tokens", Description: "Maximum logical input tokens on a recorded agent-phase proxy request", Unit: "tokens", Min: new(0.0)},
	{ID: "peak-context-tokens", Name: "Peak Context Tokens", Description: "Maximum cached-inclusive input plus generated output across inference calls", Unit: "tokens", Min: new(0.0)},
	{ID: "mean-context-tokens", Name: "Mean Context Tokens", Description: "Arithmetic mean of cached-inclusive inference input lengths", Unit: "tokens", Min: new(0.0)},
	{ID: "p95-context-tokens", Name: "P95 Context Tokens", Description: "Nearest-rank 95th percentile of cached-inclusive inference input lengths", Unit: "tokens", Min: new(0.0)},
	{ID: "total-conversation-tokens", Name: "Total Conversation Tokens", Description: "Sum of final observed context lengths across task context segments", Unit: "tokens", Min: new(0.0)},
	{ID: "context-depth-work", Name: "Context Depth Work", Description: "Cumulative context-depth-weighted output generation", Unit: "token²", Min: new(0.0)},
	{ID: "output-weighted-context-depth", Name: "Output-Weighted Context Depth", Description: "Context-depth work divided by total generated tokens", Unit: "tokens", Min: new(0.0)},
	{ID: "context-window-utilization", Name: "Context Window Utilization", Description: "Maximum observed inference context occupancy relative to effective model capacity", Unit: "ratio", Min: new(0.0)},
	{ID: "context-growth-rate", Name: "Context Growth Rate", Description: "Mean net input context growth per consecutive task call within a segment", Unit: "tokens/call"},
	{ID: "compaction-count", Name: "Compaction Count", Description: "Number of successfully applied compactions", Unit: "events", Min: new(0.0)},
	{ID: "compaction-failure-rate", Name: "Compaction Failure Rate", Description: "Failed compaction attempts divided by all compaction attempts", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "compaction-overhead-ratio", Name: "Compaction Overhead Ratio", Description: "Share of inference input and output tokens processed specifically for compaction", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "compaction-retention-ratio", Name: "Compaction Retention Ratio", Description: "Sum of post-compaction sizes divided by sum of pre-compaction sizes", Unit: "ratio", Min: new(0.0)},
	{ID: "compaction-tokens-reclaimed", Name: "Compaction Tokens Reclaimed", Description: "Sum of positive pre-to-post context token reductions", Unit: "tokens", Min: new(0.0)},
	{ID: "actions-per-compaction", Name: "Actions per Compaction", Description: "Completed task-tool actions divided by successful compactions", Unit: "actions", Min: new(0.0)},
	{ID: "compaction-summary-tokens", Name: "Compaction Summary Tokens", Description: "Tokens generated specifically for compaction summaries", Unit: "tokens", Min: new(0.0)},
	{ID: "post-compaction-repetition-rate", Name: "Post-Compaction Repetition Rate", Description: "Share of eligible post-compaction actions equivalent to an action before the boundary", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "compaction-latency", Name: "Compaction Latency", Description: "Total measured duration of compaction attempts", Unit: "ms", Min: new(0.0)},
	{ID: "history-retrieval-count", Name: "History Retrieval Count", Description: "Number of explicitly instrumented historical retrieval attempts", Unit: "calls", Min: new(0.0)},
	{ID: "history-retrieval-hit-rate", Name: "History Retrieval Hit Rate", Description: "Share of historical retrieval attempts that succeed with at least one match", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "history-retrieval-failure-rate", Name: "History Retrieval Failure Rate", Description: "Share of historical retrieval attempts that fail", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "history-retrieval-tokens", Name: "History Retrieval Tokens", Description: "Historical evidence tokens returned to the agent", Unit: "tokens", Min: new(0.0)},
	{ID: "history-retrieval-overhead", Name: "History Retrieval Overhead", Description: "Explicitly attributed historical evidence tokens divided by all inference input tokens", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "history-retrieval-redundancy-rate", Name: "History Retrieval Redundancy Rate", Description: "Share of returned evidence identifiers already returned in the same agent conversation", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "history-retrieval-latency", Name: "History Retrieval Latency", Description: "Total measured duration of historical retrieval attempts", Unit: "ms", Min: new(0.0)},
	{ID: "history-retrieval-truncation-rate", Name: "History Retrieval Truncation Rate", Description: "Share of historical retrieval attempts with explicitly truncated results", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "post-compaction-recall-rate", Name: "Post-Compaction Recall Rate", Description: "Share of successful compactions followed by a historical retrieval attempt within the action window", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "history-retrieval-depth", Name: "History Retrieval Depth", Description: "Mean source-local event distance from retrieval to returned evidence", Unit: "events", Min: new(0.0)},
	{ID: "token-accounting-coverage", Name: "Token Accounting Coverage", Description: "Fraction of recorded proxy requests with input and output token counts", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "subagent-token-ratio", Name: "Subagent Token Ratio", Description: "Subagent share of explicitly attributed agent and subagent request tokens", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "model-routing-call-count", Name: "Model Routing Call Count", Description: "Recorded proxy requests explicitly attributed to the model-routing classifier", Unit: "count", Min: new(0.0)},
	{ID: "model-routing-input-token-ratio", Name: "Model Routing Input Token Ratio", Description: "Model-routing classifier share of recorded proxy input tokens", Unit: "ratio", Min: new(0.0), Max: new(1.0)},
	{ID: "retry-duration-overhead", Name: "Retry Duration Overhead", Description: "Cumulative harness attempt time spent in recorded retries, excluding backoff", Unit: "ms", Min: new(0.0)},
	{ID: "retry-recovery-rate", Name: "Retry Recovery Rate", Description: "Fraction of closed failed-first harness retry chains ending in process success", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "repeated-failure-signature-count", Name: "Repeated Failure Signature Count", Description: "Repeated exit-code and failure-class signatures within harness retry chains", Unit: "count", Min: new(0.0)},
	{ID: "tool-result-coverage", Name: "Tool Result Coverage", Description: "Fraction of identifiable native tool starts with matching terminal evidence", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "subagent-trace-coverage", Name: "Subagent Trace Coverage", Description: "Fraction of identifiable recorded subagent starts with matching terminal evidence", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "subagent-fanout", Name: "Subagent Fanout", Description: "Distinct recorded direct child launches with explicit root relationship", Unit: "count", Min: new(0.0)},
	{ID: "recursion-depth", Name: "Recursion Depth", Description: "Maximum explicit spawn depth among identified recorded child launches", Unit: "count", Min: new(0.0)},
	{ID: "repo-memory-saved-version-coverage", Name: "Saved Memory Version Coverage", Description: "Fraction of observed saved repo memories with a landing branch and full commit ID", Unit: "ratio", Direction: "higher_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "unconfirmed-publication-head-rate", Name: "Unconfirmed Publication Head Rate", Description: "Fraction of successful PR publication revision verdicts explicitly unconfirmed", Unit: "ratio", Direction: "lower_is_better", Min: new(0.0), Max: new(1.0)},
	{ID: "network-denial-count", Name: "Network Denial Count", Description: "Explicitly denied access records in the recorded agent firewall audit stream", Unit: "count", Min: new(0.0)},
}

// BuiltinGraderIDs is the ordered list of built-in grader IDs (derived from registry).
var BuiltinGraderIDs = func() []string {
	ids := make([]string, 0, len(BuiltinGraderRegistry))
	for _, m := range BuiltinGraderRegistry {
		ids = append(ids, m.ID)
	}
	return ids
}()

// builtinGraderMetaByID is a lookup map for BuiltinGraderRegistry.
var builtinGraderMetaByID = func() map[string]*BuiltinGraderMeta {
	m := make(map[string]*BuiltinGraderMeta, len(BuiltinGraderRegistry))
	for i := range BuiltinGraderRegistry {
		m[BuiltinGraderRegistry[i].ID] = &BuiltinGraderRegistry[i]
	}
	return m
}()

// GraderDefinition represents a single grader entry in the graders map.
type GraderDefinition struct {
	ID          string         // grader identifier (must be unique)
	Explicit    bool           // declared in workflow frontmatter rather than implicitly enabled
	Enabled     *bool          // explicit enable/disable; nil means use default (true for built-ins)
	Name        string         // human-readable name (defaults from registry for built-ins)
	Description string         // description of the metric
	Unit        string         // e.g. "ratio", "count", "ms", "factor"
	Direction   string         // "higher_is_better" or "lower_is_better"
	Threshold   *float64       // quality threshold (pass/fail boundary)
	Max         *float64       // theoretical maximum
	Min         *float64       // theoretical minimum
	Config      map[string]any // arbitrary config passed to grader at runtime
	Script      string         // JavaScript executed only in the isolated graders job
}

// GradersConfig holds deterministic grader configuration. Built-ins run in
// conclusion; executable JavaScript runs in the downstream graders job.
type GradersConfig struct {
	// Graders is the map of grader ID to definition.
	Graders map[string]*GraderDefinition
}

// HasGraders returns true when the config contains at least one enabled grader.
func (gc *GradersConfig) HasGraders() bool {
	if gc == nil {
		return false
	}
	for _, g := range gc.Graders {
		if g.Enabled == nil || *g.Enabled {
			return true
		}
	}
	return false
}

// EnabledGraderIDs returns the sorted list of enabled grader IDs.
func (gc *GradersConfig) EnabledGraderIDs() []string {
	if gc == nil {
		return nil
	}
	enabledSet := make(map[string]struct{})
	for id, g := range gc.Graders {
		if g.Enabled == nil || *g.Enabled {
			enabledSet[id] = struct{}{}
		}
	}
	// Stable canonical order.
	var result []string
	for _, bid := range BuiltinGraderIDs {
		if _, ok := enabledSet[bid]; ok {
			result = append(result, bid)
		}
	}
	var custom []string
	for id := range enabledSet {
		if _, builtin := builtinGraderMetaByID[id]; !builtin {
			custom = append(custom, id)
		}
	}
	slices.Sort(custom)
	result = append(result, custom...)
	return result
}

// CustomGraderIDs returns enabled custom graders in stable order.
func (gc *GradersConfig) CustomGraderIDs() []string {
	var ids []string
	for _, id := range gc.EnabledGraderIDs() {
		if _, builtin := builtinGraderMetaByID[id]; !builtin {
			ids = append(ids, id)
		}
	}
	return ids
}

// DefaultGraderIDs is the ordered runtime allowlist. Graders requiring a
// reference or workflow-specific configuration remain opt-in.
var DefaultGraderIDs, defaultGraderLoadErr = loadDefaultGraderIDs()

func loadDefaultGraderIDs() ([]string, error) {
	var ids []string
	if err := json.Unmarshal(setup.DefaultGraders, &ids); err != nil {
		return nil, fmt.Errorf("decode embedded grader defaults: %w", err)
	}
	for _, id := range ids {
		if builtinGraderMetaByID[id] == nil {
			return nil, fmt.Errorf("embedded grader defaults reference unknown built-in %q", id)
		}
	}
	return ids, nil
}

// graderIDPattern validates grader IDs: lowercase alphanumeric + hyphens, 1-64 chars.
var graderIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// parseGradersFromFrontmatter extracts and validates the graders configuration from the
// raw frontmatter map. Fast built-ins are enabled even when the field is absent.
//
// Supported forms:
//
//	# Zero-config: fast built-ins enabled
//	graders: {}
//
//	# Selective disable
//	graders:
//	  loops:
//	    enabled: false
//
//	# Built-in with threshold override
//	graders:
//	  tool-success-rate:
//	    threshold: 0.95
func (c *Compiler) parseGradersFromFrontmatter(frontmatter map[string]any) (*GradersConfig, error) { //nolint:largefunc
	if defaultGraderLoadErr != nil {
		return nil, defaultGraderLoadErr
	}
	raw := frontmatter["graders"]
	cfg := &GradersConfig{
		Graders: make(map[string]*GraderDefinition),
	}
	for _, id := range DefaultGraderIDs {
		cfg.Graders[id] = builtinDefFromMeta(builtinGraderMetaByID[id])
	}
	if raw == nil {
		return cfg, nil
	}

	m, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("graders must be a map of grader IDs to configuration objects (or {} for all built-in defaults). Example:\ngraders:\n  tool-success-rate:\n    enabled: true")
	}

	if len(m) == 0 {
		return cfg, nil
	}

	// Parse explicit entries
	seenNormalizedIDs := make(map[string]string, len(m))
	for id, entryRaw := range m {
		rawID := id
		id = strings.TrimSpace(id)
		if existingRawID, exists := seenNormalizedIDs[id]; exists {
			return nil, fmt.Errorf("graders has duplicate id %q after normalization. Remove whitespace variants (for example %q and %q)", id, existingRawID, rawID)
		}
		seenNormalizedIDs[id] = rawID
		if !graderIDPattern.MatchString(id) {
			return nil, fmt.Errorf("graders has invalid id %q: must match %s", id, graderIDPattern.String())
		}

		meta, isBuiltin := builtinGraderMetaByID[id]
		def := &GraderDefinition{ID: id, Name: id}
		if isBuiltin {
			def = builtinDefFromMeta(meta)
		} else if id == "operational-value" {
			def.Name = "Operational Value"
			def.Direction = "higher_is_better"
		}
		def.Explicit = true
		if entryRaw == nil {
			if !isBuiltin {
				if id == "operational-value" {
					return nil, errors.New("graders.operational-value requires script: restricted JavaScript over the unified session")
				}
				return nil, fmt.Errorf("graders.%s requires a JavaScript script over the in-memory session", id)
			}
			cfg.Graders[id] = def
			continue
		}

		entry, ok := entryRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("graders.%s must be a map or null, got %T. Example:\ngraders:\n  %s:\n    enabled: true", id, entryRaw, id)
		}

		if err := parseGraderEntryFields(def, entry, id); err != nil {
			return nil, err
		}
		if id == "operational-value" && def.Script == "" {
			return nil, errors.New("graders.operational-value requires script: restricted JavaScript over the unified session")
		}
		if !isBuiltin && id != "operational-value" && def.Script == "" {
			return nil, fmt.Errorf("graders.%s requires a JavaScript script over the in-memory session", id)
		}
		if def.Threshold != nil && def.Direction == "" {
			return nil, fmt.Errorf("graders.%s.direction is required when declaring a threshold without a default direction", id)
		}

		cfg.Graders[id] = def
	}

	enabledCount := len(cfg.EnabledGraderIDs())
	gradersConfigLog.Printf("Parsed %d grader definitions (%d enabled)", len(cfg.Graders), enabledCount)
	return cfg, nil
}

// builtinDefFromMeta creates a GraderDefinition from built-in metadata.
func builtinDefFromMeta(meta *BuiltinGraderMeta) *GraderDefinition {
	def := &GraderDefinition{
		ID:          meta.ID,
		Name:        meta.Name,
		Description: meta.Description,
		Unit:        meta.Unit,
		Direction:   meta.Direction,
	}
	if meta.Threshold != nil {
		v := *meta.Threshold
		def.Threshold = &v
	}
	if meta.Max != nil {
		v := *meta.Max
		def.Max = &v
	}
	if meta.Min != nil {
		v := *meta.Min
		def.Min = &v
	}
	return def
}

// parseGraderEntryFields parses individual fields from a grader entry map into the definition.
func parseGraderEntryFields(def *GraderDefinition, entry map[string]any, id string) error { //nolint:largefunc
	for key := range entry {
		if key == "run" {
			if id == "operational-value" {
				return errors.New("graders.operational-value.run has been removed; use graders.operational-value.script with restricted JavaScript")
			}
			return fmt.Errorf("graders.%s.run is unsupported; use graders.%s.script with restricted JavaScript", id, id)
		}
		switch key {
		case "enabled", "name", "description", "unit", "direction", "threshold", "max", "min", "config", "script":
		default:
			return fmt.Errorf("graders.%s.%s is not supported; use data-only built-in configuration or an inline JavaScript script for a custom grader", id, key)
		}
	}
	if raw, exists := entry["script"]; exists {
		if _, builtin := builtinGraderMetaByID[id]; builtin {
			return fmt.Errorf("graders.%s.script cannot override a built-in grader; choose a custom grader ID", id)
		}
		script, valid := raw.(string)
		if !valid || strings.TrimSpace(script) == "" || len(script) > 256*1024 {
			return fmt.Errorf("graders.%s.script must be nonempty JavaScript of at most 256 KiB", id)
		}
		def.Script = script
	}
	if v, ok := entry["enabled"]; ok {
		b, ok := v.(bool)
		if !ok {
			return fmt.Errorf("graders.%s.enabled must be a boolean, got %T", id, v)
		}
		def.Enabled = &b
	}

	if v, ok := entry["name"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.name must be a string, got %T", id, v)
		}
		def.Name = s
	}
	if v, ok := entry["description"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.description must be a string, got %T", id, v)
		}
		def.Description = s
	}
	if v, ok := entry["unit"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.unit must be a string, got %T", id, v)
		}
		def.Unit = s
	}
	if v, ok := entry["direction"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("graders.%s.direction must be a string, got %T", id, v)
		}
		if s != "higher_is_better" && s != "lower_is_better" {
			return fmt.Errorf("graders.%s.direction must be 'higher_is_better' or 'lower_is_better', got %q", id, s)
		}
		def.Direction = s
	}
	if err := parseOptionalFloat(entry, "threshold", id, &def.Threshold); err != nil {
		return err
	}
	if err := parseOptionalFloat(entry, "max", id, &def.Max); err != nil {
		return err
	}
	if err := parseOptionalFloat(entry, "min", id, &def.Min); err != nil {
		return err
	}

	if v, ok := entry["config"]; ok {
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("graders.%s.config must be an object, got %T", id, v)
		}
		def.Config = m
		if mode, found := m["evidence-mode"]; found && def.Script == "" {
			if err := validateGraderEvidenceMode(def, mode); err != nil {
				return err
			}
		}
		if id == "post-compaction-repetition-rate" || id == "post-compaction-recall-rate" {
			if raw, found := m["action-window"]; found {
				n, valid := extractIntField(raw)
				if !valid || n < 1 || n > 1000 {
					return fmt.Errorf("graders.%s.config.action-window must be an integer from 1 to 1000", id)
				}
			}
		}
	}

	return nil
}

func validateGraderEvidenceMode(def *GraderDefinition, raw any) error {
	switch def.ID {
	case "peak-context-tokens", "mean-context-tokens", "p95-context-tokens", "context-depth-work", "output-weighted-context-depth", "context-window-utilization",
		"compaction-count", "compaction-failure-rate", "compaction-overhead-ratio", "compaction-retention-ratio", "compaction-tokens-reclaimed", "compaction-summary-tokens", "compaction-latency",
		"history-retrieval-count", "history-retrieval-hit-rate", "history-retrieval-failure-rate", "history-retrieval-tokens", "history-retrieval-latency", "history-retrieval-truncation-rate":
	default:
		return fmt.Errorf("graders.%s.config.evidence-mode is not supported by this grader", def.ID)
	}
	mode, ok := raw.(string)
	if !ok || mode != "observed" && mode != "whole-run" {
		return fmt.Errorf("graders.%s.config.evidence-mode must be observed or whole-run", def.ID)
	}
	if mode == "observed" && def.Threshold != nil {
		return fmt.Errorf("graders.%s.config.evidence-mode observed does not support a threshold", def.ID)
	}
	return nil
}

// parseOptionalFloat parses an optional float64 field from a map.
func parseOptionalFloat(m map[string]any, key string, graderID string, target **float64) error {
	v, ok := m[key]
	if !ok {
		return nil
	}
	n, valid := extractFloat(v)
	if !valid {
		return fmt.Errorf("graders.%s.%s must be a number, got %T", graderID, key, v)
	}
	*target = &n
	return nil
}

func extractIntField(val any) (int, bool) {
	switch n := val.(type) {
	case int:
		if n < 0 {
			return 0, false
		}
		return n, true
	case int64:
		if n < 0 || n > math.MaxInt {
			return 0, false
		}
		return int(n), true
	case uint64:
		if n > uint64(math.MaxInt) {
			return 0, false
		}
		return int(n), true
	case float64:
		if n < 0 || n > float64(math.MaxInt) || n != math.Trunc(n) {
			return 0, false
		}
		return int(n), true
	}
	return 0, false
}

func extractFloat(raw any) (float64, bool) {
	var value float64
	switch number := raw.(type) {
	case float64:
		value = number
	case float32:
		value = float64(number)
	case int:
		value = float64(number)
	case int64:
		value = float64(number)
	case uint64:
		value = float64(number)
	default:
		return 0, false
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func deepMergeMaps(dst, src map[string]any) map[string]any {
	if dst == nil {
		dst = make(map[string]any)
	}
	for key, value := range src {
		if current, ok := dst[key]; ok {
			currentMap, currentIsMap := current.(map[string]any)
			incomingMap, incomingIsMap := value.(map[string]any)
			if currentIsMap && incomingIsMap {
				dst[key] = deepMergeMaps(currentMap, incomingMap)
				continue
			}
		}
		dst[key] = value
	}
	return dst
}

func mergeImportedGradersFrontmatter(frontmatter map[string]any, importedGraders string) (map[string]any, error) {
	if strings.TrimSpace(importedGraders) == "" {
		return frontmatter, nil
	}

	mergedGraders := make(map[string]any)
	for line := range strings.SplitSeq(importedGraders, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var imported map[string]any
		if err := jsonutil.UnmarshalString(line, &imported); err != nil {
			return nil, fmt.Errorf("imported graders configuration is not valid JSON: %w", err)
		}
		mergedGraders = deepMergeMaps(mergedGraders, imported)
	}

	if raw, ok := frontmatter["graders"].(map[string]any); ok {
		mergedGraders = deepMergeMaps(mergedGraders, raw)
	}
	if len(mergedGraders) == 0 {
		return frontmatter, nil
	}

	mergedFrontmatter := make(map[string]any, len(frontmatter)+1)
	maps.Copy(mergedFrontmatter, frontmatter)
	mergedFrontmatter["graders"] = mergedGraders
	return mergedFrontmatter, nil
}

// ParseGradersFromFrontmatter is a public standalone convenience wrapper.
func ParseGradersFromFrontmatter(frontmatter map[string]any) (*GradersConfig, error) {
	var c Compiler
	return c.parseGradersFromFrontmatter(frontmatter)
}
