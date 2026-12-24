package uasdtw

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/uas"
)

// MaxEvents bounds linear projection work before the per-alignment DP
// budget applies. Embedded permission denials each expand to an observation.
const MaxEvents = 100_000

// Discover caller relationships before projecting. Collection order can put
// untimed lifecycle events after the child's first timed operation.
func inspect(ctx context.Context, events []uas.Event) (*lineage, bool, error) {
	if len(events) > MaxEvents {
		return nil, false, fmt.Errorf("UAS DTW input exceeds %d events", MaxEvents)
	}
	remaining := MaxEvents
	tree := &lineage{parents: make(map[link]string), launchers: make(map[link]string)}
	warning := false
	for i, e := range events {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if e.Data == nil || e.Provenance == nil || !strings.Contains(e.Type, ".") {
			return nil, false, fmt.Errorf("invalid UAS envelope at index %d", i)
		}
		if e.Type == "session.result" && e.Provenance["component"] == "agent" {
			denials, _ := e.Data["permissionDenials"].([]any)
			remaining -= len(denials)
			if remaining < 0 {
				return nil, false, fmt.Errorf("UAS DTW input exceeds %d permission observations", MaxEvents)
			}
		}
		if e.Provenance["component"] == "collector" {
			switch e.Type {
			case "session.format":
				if i != 0 || numberID(e.Data["version"]) != "1" {
					return nil, false, errors.New("invalid UAS format header")
				}
			case "session.collection_warning":
				warning = true
			case "session.collection":
				if n, ok := numeric(e.Data["warnings"]); ok && n > 0 {
					warning = true
				}
			}
		}
		if e.Type == "subagent.started" && e.Provenance["component"] == "agent" {
			s := eventScope(e)
			if id := text(e.AgentID); id != "" && !maskedID(id) && !s.masked() {
				// Payload parentId names an agent; envelope parentId names an event.
				parent := field(e.Data, "parentId", "agentId", "parentToolCallId", "parentToolUseId")
				if caller := text(e.Data["agentId"]); caller != "" && caller != parent && !maskedID(caller) && !maskedID(parent) {
					return nil, false, fmt.Errorf("ambiguous UAS parent at index %d", i)
				}
				key := link{s, "agent", id}
				if prior, ok := tree.parents[key]; ok && parent != prior {
					return nil, false, fmt.Errorf("ambiguous UAS parent at index %d", i)
				}
				tree.parents[key] = parent
				if tool := text(e.Data["toolCallId"]); tool != "" && !maskedID(tool) {
					launcher := link{s, "tool", tool}
					if previous, ok := tree.launchers[launcher]; ok && previous != id {
						// A launcher with multiple children cannot identify one.
						tree.launchers[launcher] = ""
					} else {
						tree.launchers[launcher] = id
					}
				}
			}
		}
	}
	return tree, warning, nil
}

func retryCount(e uas.Event, s scope) int {
	if s.phase != "agent" {
		return 0
	}
	switch s.component + ":" + e.Type {
	case "agent:engine.retry":
		return 1
	case "agent:tool.execution_start":
		if e.Data["contextActionKind"] == "retry" {
			return 1
		}
	case "harness:harness.retry":
		if attempts, ok := numeric(e.Data["attempts"]); ok && attempts > 1 && attempts <= 101 {
			return int(attempts) - 1
		}
	}
	return 0
}

func mark(v any) bool {
	switch text(v) {
	case "***", "***REDACTED***", "[REDACTED]", "<redacted>":
		return true
	}
	return false
}

func maskedID(id string) bool {
	return mark(id) || strings.Contains(id, "***")
}

func containsMask(v any) bool {
	switch value := v.(type) {
	case []any:
		return slices.ContainsFunc(value, containsMask)
	case map[string]any:
		for key, item := range value {
			if mark(key) || containsMask(item) {
				return true
			}
		}
	case string:
		return mark(value)
	}
	return false
}

// Only inspect marks on fields used by this projection, never free text
// results or messages. Caller evidence restrictions take precedence.
func masked(name string, e uas.Event) bool {
	d := e.Data
	switch name {
	case "behavior":
		if e.Type == "tool.execution_start" {
			input, _ := d["input"].(map[string]any)
			return mark(d["toolName"]) || mark(d["mcpServerName"]) || mark(d["command"]) || mark(d["input"]) || mark(input["command"]) || mark(input["cmd"])
		}
	case "network":
		if e.Type == "firewall.upstream_error" {
			return mark(upstreamStatus(d))
		}
		return e.Type == "firewall.http_access" && (mark(d["decision"]) || mark(d["host"]))
	case "model":
		id, requested := modelIDs(d)
		return mark(id) || mark(requested)
	case "resources":
		s := eventScope(e)
		if s.phase != "agent" || priority[s.component+":"+e.Type] == 0 {
			return false
		}
		if mark(d["usage"]) {
			return true
		}
		tokens, _ := tokenValues(e)
		for _, v := range tokens {
			if mark(v) {
				return true
			}
		}
	case "outcome", "execution":
		return e.Type == "session.result" && mark(d["status"])
	case "security":
		return strings.HasPrefix(e.Type, "detection.") && mark(d["conclusion"])
	}
	return false
}
