package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Native port of actions/setup/js/revision_evidence_graders.cjs.

var nativeRevisionGraderIDs = []string{"repo-memory-saved-version-coverage", "unconfirmed-publication-head-rate"}

const (
	nativeRevisionCollectorPath   = "usage/aw_session.jsonl"
	nativeRevisionPublicationPath = "safe-output-items.jsonl"
)

type nativeRevisionEvent struct {
	value      *nativeJSValue
	kind       string
	data       *nativeJSValue
	provenance *nativeJSValue
}

func (event nativeRevisionEvent) from(component, phase, path string) bool {
	p := event.provenance
	return p.get("component").isString(component) && p.get("phase").isString(phase) && p.get("path").isString(path)
}

// gradeNativeRevision returns the raw JavaScript grader value. Errors match
// the JavaScript runtime's failures: malformed JSON or a non-session payload.
func gradeNativeRevision(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	root, err := parseNativeJS(payload)
	if err != nil {
		return nil, err
	}
	if root.kind != nativeJSArray {
		return nil, errors.New("graders require an in-memory unified session event array")
	}
	events := make([]nativeRevisionEvent, 0, len(root.items))
	for _, item := range root.items {
		kind, ok := item.get("type").stringValue()
		if !item.isRecord() || !ok || !item.get("data").isRecord() || !item.get("provenance").isRecord() {
			return nil, errors.New("graders require an in-memory unified session event array")
		}
		// Collector checkpoints and legacy Agy checkpoint migration only affect
		// session.checkpoint events, which no revision evidence lookup selects.
		events = append(events, nativeRevisionEvent{value: item, kind: kind, data: item.get("data"), provenance: item.get("provenance")})
	}
	switch grader.ID {
	case "repo-memory-saved-version-coverage":
		return nativeMemoryCoverage(events), nil
	case "unconfirmed-publication-head-rate":
		return nativePublicationHeadRate(events), nil
	}
	return nil, fmt.Errorf("unsupported native revision grader %s", grader.ID)
}

// nativeRevisionInventoryIssue mirrors sourceInventoryIssue for one source path.
func nativeRevisionInventoryIssue(events []nativeRevisionEvent, component, phase, path string) string {
	var manifests []nativeRevisionEvent
	for _, event := range events {
		if !event.from("collector", "conclusion", nativeRevisionCollectorPath) {
			continue
		}
		switch event.kind {
		case "session.collection_warning":
			if event.data.get("path").isString(path) {
				return "Collector reported an incomplete source."
			}
		case "session.collection":
			manifests = append(manifests, event)
		}
	}
	if len(manifests) == 0 {
		return ""
	}
	actual := make(map[int64]*nativeJSValue)
	for _, row := range events {
		if !row.from(component, phase, path) {
			continue
		}
		index, ok := row.provenance.get("index").safeIndex()
		if !ok {
			return "Invalid source coordinate."
		}
		if previous, ok := actual[index]; ok && !previous.deepStrictEqual(row.value) {
			return "Conflicting records at one source coordinate."
		}
		actual[index] = row.value
	}
	for _, manifest := range manifests {
		sources := manifest.data.get("sources")
		if sources == nil || sources.kind != nativeJSArray {
			return "Missing collector source inventory."
		}
		declared := false
		for _, source := range sources.items {
			if !source.get("component").isString(component) || !source.get("phase").isString(phase) || !source.get("path").isString(path) {
				continue
			}
			count, ok := source.get("events").safeIndex()
			if declared || !ok || int64(len(actual)) != count {
				return "Recorded rows disagree with the collector source inventory."
			}
			for index := range actual {
				if index >= count {
					return "Source coordinate exceeds the collector inventory."
				}
			}
			declared = true
		}
		if len(actual) > 0 && !declared {
			return "Recorded source is absent from the collector inventory."
		}
	}
	return ""
}

func isNativeKnownCommit(value *nativeJSValue) bool {
	s, ok := value.stringValue()
	if !ok || (len(s) != 40 && len(s) != 64) || strings.Trim(s, "0") == "" {
		return false
	}
	return strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

func isNativeBranch(value *nativeJSValue) bool {
	s, ok := value.stringValue()
	if !ok || utf16Length(s) > 1024 || s == "@" || s == "HEAD" || strings.HasPrefix(s, "-") || strings.HasSuffix(s, ".") {
		return false
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || strings.ContainsRune("\x7f~^:?*[\\", r) }) ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") {
		return false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func isNativeMemoryID(value *nativeJSValue) bool {
	s, ok := value.stringValue()
	return ok && s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
}

type nativeRevisionObservation struct {
	fingerprint, state string
}

// observeNativeRevision keeps the first observation; disagreement is sticky.
func observeNativeRevision[K comparable](records map[K]*nativeRevisionObservation, key K, fingerprint, state string) {
	if first, ok := records[key]; !ok {
		records[key] = &nativeRevisionObservation{fingerprint: fingerprint, state: state}
	} else if first.fingerprint != fingerprint {
		first.state = "conflicting"
	}
}

func nativeRevisionResult(value any, diagnostics map[string]any, message string) map[string]any {
	result := map[string]any{"value": value, "diagnostics": diagnostics}
	if message != "" {
		result["message"] = message
	}
	return result
}

func nativeMemoryCoverage(events []nativeRevisionEvent) map[string]any {
	issue := nativeRevisionInventoryIssue(events, "memory", "conclusion", nativeRevisionCollectorPath)
	memories := make(map[string]*nativeRevisionObservation)
	var saved, versioned, excluded, excludedSource, malformed, conflicting int
	for _, event := range events {
		if event.kind != "memory.push" {
			continue
		}
		if !event.from("memory", "conclusion", nativeRevisionCollectorPath) {
			excludedSource++
			continue
		}
		data := event.data
		if !isNativeMemoryID(data.get("memoryId")) {
			malformed++
			continue
		}
		fingerprint, state := "not-saved", "excluded"
		if data.get("status").isString("saved") {
			commit := data.get("commit")
			state = "unversioned"
			if s, _ := commit.stringValue(); isNativeBranch(data.get("branch")) && isNativeKnownCommit(commit) && s == strings.ToLower(s) {
				state = "versioned"
			}
			fingerprint = nativeJSStringify(data.get("status"), data.get("branch"), commit)
		}
		observeNativeRevision(memories, data.get("memoryId").str, fingerprint, state)
	}
	for _, memory := range memories {
		switch memory.state {
		case "conflicting":
			conflicting++
		case "excluded":
			excluded++
		default:
			saved++
			if memory.state == "versioned" {
				versioned++
			}
		}
	}
	diagnostics := map[string]any{
		"savedMemories": saved, "versionedMemories": versioned, "excludedMemories": excluded,
		"excludedSourceRecords": excludedSource, "malformedRecords": malformed, "conflictingMemories": conflicting,
		"incompleteInventory": issue != "",
	}
	switch {
	case issue != "":
		return nativeRevisionResult(nil, diagnostics, "Unavailable: "+issue)
	case malformed != 0 || conflicting != 0:
		return nativeRevisionResult(nil, diagnostics, "Unavailable: malformed or conflicting memory push evidence.")
	case saved == 0:
		return nativeRevisionResult(nil, diagnostics, "Unavailable: no recorded saved repo-memory IDs.")
	}
	return nativeRevisionResult(float64(versioned)/float64(saved), diagnostics, "")
}

func nativePublicationState(data *nativeJSValue) string {
	switch {
	case !data.get("status").isString("success") || data.get("staged").isTrue() || data.get("operation_outcome").isString("indeterminate"):
		return "excluded"
	case !data.has("revisionStatus"):
		return "missing"
	case data.get("revisionStatus").isString("confirmed") && isNativeKnownCommit(data.get("headSha")):
		return "confirmed"
	case data.get("revisionStatus").isString("unavailable") && !data.has("headSha"):
		return "unavailable"
	}
	return "malformed"
}

func nativeLowerOrNull(value *nativeJSValue) *nativeJSValue {
	if s, ok := value.stringValue(); ok {
		return newNativeJSString(nativeJSToLowerCase(s))
	}
	return nativeJSNullValue
}

func nativePublicationHeadRate(events []nativeRevisionEvent) map[string]any {
	issue := nativeRevisionInventoryIssue(events, "safe_output", "safe_outputs", nativeRevisionPublicationPath)
	items := make(map[int64]*nativeRevisionObservation)
	counts := map[string]int{"confirmed": 0, "unavailable": 0, "missing": 0, "excluded": 0, "malformed": 0, "conflicting": 0}
	excludedSource := 0
	for _, event := range events {
		data := event.data
		if event.kind != "safe_output.result" || (!data.get("type").isString("create_pull_request") && !data.get("type").isString("push_to_pull_request_branch")) {
			continue
		}
		if !event.from("safe_output", "safe_outputs", nativeRevisionPublicationPath) {
			excludedSource++
			continue
		}
		index, ok := event.provenance.get("index").safeIndex()
		if !ok {
			counts["malformed"]++
			continue
		}
		// The collector index identifies an item; distinct pushes can share a PR URL, number or head.
		state := nativePublicationState(data)
		fingerprint := nativeJSStringify(data.get("type"), newNativeJSString(state), nativeLowerOrNull(data.get("headSha")), nativeLowerOrNull(data.get("commitSha")),
			data.get("headRepo"), data.get("repo"), data.get("number"), data.get("url"), data.get("output_id"), data.get("messageIndex"))
		observeNativeRevision(items, index, fingerprint, state)
	}
	for _, item := range items {
		counts[item.state]++
	}
	diagnostics := map[string]any{"excludedSourceRecords": excludedSource, "incompleteManifest": issue != ""}
	for state, count := range counts {
		diagnostics[state] = count
	}
	eligible := counts["confirmed"] + counts["unavailable"]
	switch {
	case issue != "":
		return nativeRevisionResult(nil, diagnostics, "Unavailable: "+issue)
	case counts["malformed"] != 0 || counts["conflicting"] != 0:
		return nativeRevisionResult(nil, diagnostics, "Unavailable: malformed or conflicting publication evidence.")
	case eligible == 0:
		return nativeRevisionResult(nil, diagnostics, "Unavailable: no successful executed publication items with an explicit revision verdict.")
	}
	return nativeRevisionResult(float64(counts["unavailable"])/float64(eligible), diagnostics, "")
}
