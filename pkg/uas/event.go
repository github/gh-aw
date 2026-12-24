// Package uas exposes the native grader's Unified Agent Session event envelope.
package uas

// Event retains source-dependent fields in data and provenance. Array position
// is the stable reference, not the optional native identifier. An adapter
// expanding retained events can preserve their positions with SourceIndex.
type Event struct {
	Type        string         `json:"type"`
	Data        map[string]any `json:"data"`
	Provenance  map[string]any `json:"provenance"`
	ID          any            `json:"id,omitempty"`
	ParentID    any            `json:"parentId,omitempty"`
	AgentID     any            `json:"agentId,omitempty"`
	SourceIndex *int           `json:"-"`
}

// WorkflowInfoSource matches the collector's metadata locations for
// workflow.info and model.config. Native extensions are not configuration.
func WorkflowInfoSource(component, phase, path string) bool {
	return component == "workflow" && (path == "aw_info.json" || path == "runtime/aw_info.json" && phase == "agent" || path == "activation/aw_info.json" || path == "usage/aw_info.json")
}
