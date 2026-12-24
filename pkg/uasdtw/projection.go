package uasdtw

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/uas"
)

type branchKey struct {
	scope
	agent, parent, unlinked string
}
type lineage struct {
	parents, launchers map[link]string
}
type scope struct{ component, phase, path, session, conversation, attempt, startup string }
type link struct {
	scope
	kind, id string
}

type step struct {
	index                  int
	label, identity, model string
	links                  []link
	values                 *measurements
	masked                 bool
	shell                  []string
}

type projection struct {
	first    int
	steps    map[string][]step
	coverage map[string]Status
	pending  map[link][]int
}

type projected struct {
	trace        Trace
	branches     map[branchKey]*projection
	order        []branchKey
	static       map[string][]string
	security     []step
	maskedDenial bool
}

func (p *projection) status(name string) Status {
	state := p.coverage[name]
	if len(p.steps[name]) > 0 {
		if state == "" {
			return Available
		}
		return state
	}
	if state == "" || state == Partial {
		return Missing
	}
	return state
}

func branchOrder(a, b projected) []branchKey {
	order := slices.Clone(a.order)
	for _, k := range b.order {
		if a.branches[k] == nil {
			order = append(order, k)
		}
	}
	return order
}

func text(v any) string { s, _ := v.(string); return s }
func field(d map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := text(d[k]); s != "" {
			return s
		}
	}
	return ""
}

func numberID(v any) string {
	s := text(v)
	if n, ok := numeric(v); ok {
		s = strconv.FormatFloat(n, 'f', -1, 64)
	}
	if n, err := strconv.ParseUint(s, 10, 64); err == nil && n > 0 {
		return strconv.FormatUint(n, 10)
	}
	return ""
}

// Internal comparison keys never cross the result boundary. Encoding selected
// fields as tuples avoids collisions between user-controlled string values.
func tuple(values ...any) string {
	b, err := json.Marshal(values)
	if err != nil {
		// Empty is not a valid encoded tuple; reject at the projection boundary.
		return ""
	}
	return string(b)
}

func eventScope(e uas.Event) scope {
	return scope{text(e.Provenance["component"]), text(e.Provenance["phase"]), text(e.Provenance["path"]), text(e.Data["sessionId"]), text(e.Data["conversationId"]), text(e.Provenance["attemptId"]), text(e.Provenance["startupAttemptId"])}
}

func (s scope) masked() bool {
	return maskedID(s.path) || maskedID(s.session) || maskedID(s.conversation) || maskedID(s.attempt) || maskedID(s.startup)
}

func links(e uas.Event, s scope, primary bool) []link {
	var result []link
	add := func(kind, id string) {
		if id != "" && !maskedID(id) {
			result = append(result, link{s, kind, id})
		}
	}
	if primary {
		add("event", text(e.ID))
	} else {
		add("event", text(e.ParentID))
	}
	add("tool", text(e.Data["toolCallId"]))
	add("turn", text(e.Data["turnId"]))
	add("message", text(e.Data["messageId"]))
	return result
}

func (tree *lineage) agentBranch(e uas.Event, s scope, side string, index int) branchKey {
	agent := text(e.AgentID)
	if agent == "" {
		agent = text(e.Data["agentId"])
		if _, child := tree.parents[link{s, "agent", agent}]; agent == "main" && !child {
			agent = ""
		}
	}
	launcher := field(e.Data, "parentToolCallId", "parentToolUseId")
	if agent == "" && launcher != "" {
		agent = tree.launchers[link{s, "tool", launcher}]
	}
	parent, resolved := tree.parents[link{s, "agent", agent}]
	if !resolved {
		parent = launcher
	}
	if agent == "" && parent == "" {
		return branchKey{}
	}
	if s.masked() || maskedID(agent) || maskedID(parent) {
		// A masked branch is neither the root nor a match for another mask.
		return branchKey{unlinked: side + strconv.Itoa(index)}
	}
	return branchKey{scope: s, agent: agent, parent: parent}
}

func project(ctx context.Context, events []uas.Event, coverage map[string]Status, names []string, shared bool, side string) (projected, error) {
	out := projected{branches: make(map[branchKey]*projection), static: make(map[string][]string)}
	out.trace.Events = len(events)
	out.trace.Totals = make(map[string]float64)
	for name, state := range coverage {
		if _, ok := registry[name]; !ok || !slices.Contains([]Status{Missing, Redacted, Unsupported, Partial, Empty}, state) {
			return out, errors.New("invalid channel evidence declaration")
		}
	}
	branch := func(k branchKey, i int) *projection {
		p := out.branches[k]
		if p == nil {
			p = &projection{first: i, steps: make(map[string][]step), coverage: make(map[string]Status), pending: make(map[link][]int)}
			maps.Copy(p.coverage, coverage)
			out.branches[k] = p
			out.order = append(out.order, k)
		}
		return p
	}
	root := branch(branchKey{}, 0)
	tree, warning, err := inspect(ctx, events)
	if err != nil {
		return out, err
	}
	denials := 0
	decisions := coverage["network"] == Empty
	securityCount := 0
	resourceSource := 0
	for i, e := range events {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		s := eventScope(e)
		d := e.Data
		key := branchKey{}
		if s.component == "agent" {
			key = tree.agentBranch(e, s, side, i)
		}
		index := i
		if e.SourceIndex != nil {
			index = *e.SourceIndex
			if index < 0 || index >= MaxEvents {
				return out, fmt.Errorf("invalid UAS source index at event %d", i)
			}
		}
		p := branch(key, index)
		if err := out.recordStatic(e, s, coverage); err != nil {
			return out, err
		}
		if coverage["execution"] == "" || coverage["execution"] == Partial {
			count := retryCount(e, s)
			if count > 0 || s.phase == "agent" && (s.component == "agent" || s.component == "harness") {
				if out.trace.Retries == nil {
					out.trace.Retries = new(int)
				}
				*out.trace.Retries += count
			}
		}
		canLink := !s.masked() && key.unlinked == ""
		if canLink && s.component == "agent" && e.Type == "tool.execution_complete" {
			p.complete(e, s)
		}
		for _, name := range profiles["full"] {
			if name != "security" && name != "network" && !slices.Contains(names, name) {
				continue
			}
			if state := coverage[name]; state == Redacted || state == Unsupported || state == Missing {
				continue
			}
			items := registry[name].selectSteps(e, s)
			redacted := (len(items) > 0 || name == "resources") && masked(name, e)
			if redacted && len(items) == 0 {
				p.coverage[name] = Redacted
			}
			if len(items) == 0 {
				continue
			}
			if p.coverage[name] == Empty {
				return out, fmt.Errorf("observed-empty contradicts %s evidence", name)
			}
			for _, item := range items {
				item.index = index
				if redacted || item.masked {
					p.coverage[name] = Redacted
					// A known denial with a withheld identity still happened.
					// Keep it visible but never cancel or score it as a match.
					if name == "security" || name == "network" && item.label != "network.allowed" && !mark(d["decision"]) {
						item.masked = true
						out.security = append(out.security, item)
						if name == "security" {
							securityCount++
						} else if item.label == "network.denied" {
							out.maskedDenial, decisions = true, true
							denials++
						}
					}
					continue
				}
				if item.identity == "" {
					return out, fmt.Errorf("invalid %s evidence at index %d", name, i)
				}
				if p.coverage[name] == Redacted {
					p.coverage[name] = Partial
				}
				if shared && canLink {
					item.links = links(e, s, name == "behavior")
				}
				if name == "behavior" {
					if id := text(d["toolCallId"]); canLink && id != "" && !maskedID(id) {
						k := link{s, "tool", id}
						p.pending[k] = append(p.pending[k], len(p.steps[name]))
					}
					if item.label == "unknown" || d["inputTruncated"] == true {
						p.coverage[name] = Partial
					}
				}
				if name == "resources" {
					resourceSource = max(resourceSource, priority[item.identity])
				}
				if name == "network" {
					switch item.label {
					case "network.allowed", "network.denied":
						decisions = true
					case "network.unknown":
						p.coverage[name] = Partial
					}
				}
				if name == "security" {
					securityCount++
				}
				if name == "security" || name == "network" && item.label != "network.allowed" {
					out.security = append(out.security, item)
					if item.label == "network.denied" {
						denials++
					}
				}
				p.steps[name] = append(p.steps[name], item)
			}
		}
		if s.component == "agent" && e.Type == "session.result" && key == (branchKey{}) && (coverage["resources"] == "" || coverage["resources"] == Partial) {
			for _, k := range []string{"totalCostUsd", "durationMs"} {
				if v, ok := numeric(d[k]); ok {
					out.trace.Totals[k] = v
				}
			}
		}
	}
	for _, k := range out.order {
		p := out.branches[k]
		p.finishResources(out.trace.Totals, resourceSource)
		for name := range p.steps {
			if warning || p.coverage[name] == Redacted {
				p.coverage[name] = Partial
			}
		}
	}
	if decisions {
		out.trace.Denials = &denials
	}
	out.trace.NetworkStatus = root.status("network")
	out.trace.SecurityStatus = root.status("security")
	if securityCount > 0 || out.trace.SecurityStatus == Empty {
		out.trace.SecurityEvents = &securityCount
		if out.trace.SecurityStatus == Missing {
			out.trace.SecurityStatus = Partial
		}
	}
	slices.Sort(out.static["structuralEdits"])
	if policies := out.static["network.accessPolicy"]; len(policies) > 0 {
		slices.Sort(policies)
		out.static["network.accessPolicy"] = slices.Compact(policies)
	}
	return out, nil
}

func (p *projection) complete(e uas.Event, s scope) {
	k := link{s, "tool", text(e.Data["toolCallId"])}
	if maskedID(k.id) {
		return
	}
	queue := p.pending[k]
	if len(queue) == 0 {
		return
	}
	p.pending[k] = queue[1:]
	call := &p.steps["behavior"][queue[0]]
	if success, ok := e.Data["success"].(bool); ok {
		call.identity = tuple(call.identity, success)
	} else if e.Data["isError"] == true || e.Data["error"] != nil {
		call.identity = tuple(call.identity, false)
	}
}

func (out *projected) recordStatic(e uas.Event, s scope, coverage map[string]Status) error {
	if (e.Type == "model.config" || e.Type == "workflow.info") && !uas.WorkflowInfoSource(s.component, s.phase, s.path) {
		return nil
	}
	d := e.Data
	var err error
	add := func(key string, value any) {
		if coverage["model"] == Redacted && strings.Contains(strings.ToLower(key), "model") || coverage["network"] == Redacted && key == "network" {
			return
		}
		if value != nil {
			encoded := tuple(value)
			if encoded == "" {
				err = fmt.Errorf("invalid UAS configuration field %s", key)
				return
			}
			out.static[key] = append(out.static[key], encoded)
		}
	}
	switch s.component + ":" + e.Type {
	case "workflow:workflow.info":
		out.trace.RunID = numberID(d["runId"])
		out.trace.Attempt = numberID(d["runAttempt"])
		for _, k := range []string{"engineId", "engineHarness", "agentVersion", "model", "requestedModel", "fallbackModel", "modelRouting", "modelSelection", "workflowSha", "executionEnvironment", "permissions", "network", "subagentModels"} {
			add(k, d[k])
		}
	case "workflow:model.config", "experiment:experiment.assignment", "mcp:mcp.configuration":
		add(e.Type, d)
	case "experiment:experiment.state":
		add("experiment.state.assignments", d["assignments"])
	case "firewall:firewall.http_access":
		if s.phase == "agent" && (coverage["network"] == "" || coverage["network"] == Partial) && d["policy"] != nil {
			add("network.accessPolicy", d["policy"])
		}
	case "agent:session.init", "agent:session.start":
		for _, k := range []string{"sourceEngine", "model", "reasoningEffort", "tools", "availableTools", "mcpServers"} {
			add("session."+k, d[k])
		}
	case "skill:skill.inventory":
		add("skills", d["skills"])
	case "mcp:mcp.inventory":
		add("mcp.tools", d["servers"])
	case "runtime:runtime.container":
		add("runtime.imageId", d["imageId"])
	case "sdiff:sdiff.observation":
		// Local path IDs and fp are run-scoped. Only opt-in xfp is portable.
		if s.phase == "conclusion" && s.path == "structural-diffs.json" {
			edits, _ := d["edits"].([]any)
			for _, raw := range edits {
				edit, _ := raw.(map[string]any)
				xfp, _ := edit["xfp"].(map[string]any)
				hash := text(xfp["sha256"])
				if numberID(xfp["version"]) == "1" && len(hash) == 64 {
					if _, err := hex.DecodeString(hash); err == nil {
						add("structuralEdits", []any{edit["op"], hash})
					}
				}
			}
		}
	}
	return err
}

func compareStatic(a, b map[string][]string) map[string]string {
	result := make(map[string]string)
	for k, l := range a {
		if r, ok := b[k]; !ok {
			result[k] = "left-only"
		} else if !slices.Equal(l, r) {
			result[k] = "changed"
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			result[k] = "right-only"
		}
	}
	return result
}

func differences(a, b []step, side string) []Change {
	counts := make(map[string]int)
	for _, s := range b {
		if !s.masked {
			counts[s.identity]++
		}
	}
	var changes []Change
	for _, s := range a {
		if !s.masked && counts[s.identity] > 0 {
			counts[s.identity]--
			continue
		}
		changes = append(changes, Change{Kind: s.label, Side: side, Event: s.index})
	}
	return changes
}

func modelFamily(model string) string {
	for _, family := range []string{"gpt", "claude", "gemini", "o1", "o3", "o4", "grok", "llama", "mistral"} {
		if strings.HasPrefix(strings.ToLower(model), family) {
			return family
		}
	}
	return "unknown"
}
