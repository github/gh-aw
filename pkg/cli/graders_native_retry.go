package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var nativeRetryGraderIDs = []string{
	"retry-duration-overhead",
	"retry-recovery-rate",
	"repeated-failure-signature-count",
}

type nativeRetryChainKey struct {
	path, scope string
}

type nativeRetryAttemptKey struct {
	nativeRetryChainKey
	layer   string
	ordinal int
}

type nativeRetrySource struct {
	scopes  map[string]bool
	parents map[string]nativeRetryAttempt
}

func gradeNativeRetry(grader graderRunDefinition, payload json.RawMessage) (map[string]any, error) {
	events, err := nativeRetryEvents(payload)
	if err != nil {
		return nil, err
	}
	summary, issue := nativeRetryAnalyze(events)
	if issue != "" {
		return nativeRetryUnavailable(issue, map[string]any{}), nil
	}
	switch grader.ID {
	case "retry-duration-overhead":
		diagnostics := map[string]any{"chains": summary.chains, "retries": summary.retries, "untimed": summary.untimed}
		if summary.untimed != 0 || summary.retryMS > nativeMaxSafeCount {
			return nativeRetryUnavailable("incomplete or unrepresentable retry duration", diagnostics), nil
		}
		return map[string]any{"value": float64(summary.retryMS), "diagnostics": diagnostics}, nil
	case "retry-recovery-rate":
		diagnostics := map[string]any{"recovered": summary.recovered, "eligible": summary.retriedChains, "censored": summary.censoredRetries}
		if summary.censoredRetries != 0 {
			return nativeRetryUnavailable("censored retry outcome", diagnostics), nil
		}
		if summary.retriedChains == 0 {
			return nativeRetryUnavailable("no failed-first harness chain with a reached retry", diagnostics), nil
		}
		return map[string]any{"value": float64(summary.recovered) / float64(summary.retriedChains), "diagnostics": diagnostics}, nil
	case "repeated-failure-signature-count":
		diagnostics := map[string]any{"chains": summary.chains, "failures": summary.failures, "unsigned": summary.unsigned, "censored": summary.censored}
		if summary.censored != 0 {
			return nativeRetryUnavailable("censored process outcome", diagnostics), nil
		}
		if summary.unsigned != 0 {
			return nativeRetryUnavailable("failed process lacks an allowlisted failure signature", diagnostics), nil
		}
		return map[string]any{"value": float64(summary.repeats), "diagnostics": diagnostics}, nil
	default:
		return nil, fmt.Errorf("unsupported native retry grader %q", grader.ID)
	}
}

func nativeRetryUnavailable(reason string, diagnostics map[string]any) map[string]any {
	return map[string]any{"value": nil, "message": "unavailable: " + reason, "diagnostics": diagnostics}
}

func nativeRetryEvents(payload json.RawMessage) ([]nativeSessionEvent, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var rawEvents []map[string]any
	if err := decoder.Decode(&rawEvents); err != nil {
		return nil, err
	}
	if rawEvents == nil {
		return nil, errors.New("graders require an in-memory unified session event array")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON")
	}
	var events []nativeSessionEvent
	for index, raw := range rawEvents {
		kind, validKind := raw["type"].(string)
		data, validData := raw["data"].(map[string]any)
		provenance, validProvenance := raw["provenance"].(map[string]any)
		if !validKind || !validData || !validProvenance {
			return nil, fmt.Errorf("invalid unified session event at index %d", index)
		}
		if provenance["phase"] == "agent" && provenance["component"] == "harness" && (kind == "harness.retry" || kind == "harness.attempt") {
			events = append(events, nativeSessionEvent{Type: kind, Data: data, Provenance: provenance})
		}
	}
	return events, nil
}

func nativeRetryManifestPath(raw any) string {
	path := nativeString(raw)
	if path == "usage/agent/harness_retry.json" {
		return "agent/harness_retry.json"
	}
	return path
}

func nativeRetryNonblank(path string) bool {
	return strings.ContainsFunc(path, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', '\u2028', '\u2029', '\ufeff':
			return false
		default:
			return !unicode.Is(unicode.Zs, r)
		}
	})
}

type nativeRetrySummary struct {
	retryMS                                   int64
	chains, retries, untimed                  int
	recovered, retriedChains, censoredRetries int
	repeats, failures, unsigned, censored     int
}

func nativeRetryAnalyze(events []nativeSessionEvent) (nativeRetrySummary, string) {
	var summary nativeRetrySummary
	manifests := make(map[nativeRetryChainKey]nativeRetryManifest)
	expected := make(map[nativeRetryAttemptKey]nativeRetryAttempt)
	sources := make(map[string]*nativeRetrySource)
	var sourceOrder []string
	finishedWrappers := make(map[nativeRetryChainKey]bool)

	for _, event := range events {
		if event.Type != "harness.retry" {
			continue
		}
		path := nativeRetryManifestPath(event.Provenance["path"])
		manifest, ok := nativeRetryNormalizeManifest(event.Data)
		if !nativeRetryNonblank(path) || !ok {
			return summary, "missing or malformed harness manifest"
		}
		var scope string
		if len(manifest.children) != 0 {
			scope = manifest.children[0].scope
			for _, child := range manifest.children {
				if child.scope != scope {
					return summary, "manifest mixes harness invocations"
				}
			}
		} else if len(manifest.parents) != 0 {
			scope = manifest.parents[len(manifest.parents)-1].id
		}
		key := nativeRetryChainKey{path, scope}
		if previous, exists := manifests[key]; exists && !nativeRetryEqualManifest(previous, manifest) {
			return summary, "conflicting harness manifests"
		}
		manifests[key] = manifest

		source := sources[path]
		if source == nil {
			source = &nativeRetrySource{scopes: make(map[string]bool), parents: make(map[string]nativeRetryAttempt)}
			sources[path] = source
			sourceOrder = append(sourceOrder, path)
		}
		source.scopes[scope] = true
		for _, parent := range manifest.parents {
			source.parents[parent.id] = parent
			if parent.id == scope && parent.finished.set && (parent.outcome == "success" || parent.outcome == "failure") {
				finishedWrappers[key] = true
			}
		}
		for _, layer := range []struct {
			name string
			rows []nativeRetryAttempt
		}{{"harness", manifest.children}, {"startup", manifest.parents}} {
			for _, row := range layer.rows {
				if row.id == "" {
					return summary, "manifest lacks explicit attempt identity"
				}
				id := nativeRetryAttemptKey{nativeRetryChainKey{path, row.scope}, layer.name, row.ordinal}
				fingerprint := row.fingerprint()
				if previous, exists := expected[id]; exists && previous != fingerprint {
					return summary, "conflicting manifest attempt records"
				}
				expected[id] = fingerprint
			}
		}
	}
	for _, event := range events {
		if event.Type != "harness.attempt" {
			continue
		}
		layer := nativeString(event.Data["layer"])
		row, ok := nativeRetryNormalizeAttempt(event.Data, layer)
		path := nativeRetryManifestPath(event.Provenance["path"])
		key := nativeRetryAttemptKey{nativeRetryChainKey{path, row.scope}, layer, row.ordinal}
		startupID, hasStartupID := event.Provenance["startupAttemptId"]
		attemptID, hasAttemptID := event.Provenance["attemptId"]
		if (layer != "harness" && layer != "startup") || !ok || row.id == "" ||
			(hasStartupID && startupID != row.scope) || (hasAttemptID && attemptID != row.id) ||
			expected[key] != row.fingerprint() {
			return summary, "attempt conflicts with or lacks its complete manifest"
		}
	}
	if len(manifests) == 0 {
		return summary, "no main-agent harness manifest"
	}

	chains := make(map[nativeRetryChainKey][]nativeRetryAttempt)
	var chainOrder []nativeRetryChainKey
	seen := make(map[nativeRetryAttemptKey]bool)
	for _, row := range nativeRetryProjectAttempts(events) {
		attempt, ok := nativeRetryNormalizeAttempt(row.data, row.layer)
		if !ok || attempt.id == "" {
			return summary, "malformed indexed attempt"
		}
		chain := nativeRetryChainKey{nativeRetryManifestPath(row.path), attempt.scope}
		key := nativeRetryAttemptKey{chain, row.layer, attempt.ordinal}
		if expected[key] != attempt.fingerprint() {
			return summary, "attempt index disagrees with manifest"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if row.layer != "harness" {
			continue
		}
		if source := sources[chain.path]; source != nil {
			if parent, ok := source.parents[chain.scope]; ok && (parent.hasFailureClass("startup_error") ||
				nativeRetryOutside(attempt.started, parent) || nativeRetryOutside(attempt.finished, parent)) {
				return summary, "harness attempt contradicts its enclosing startup"
			}
		}
		if len(chains[chain]) == 0 {
			chainOrder = append(chainOrder, chain)
		}
		chains[chain] = append(chains[chain], attempt)
	}
	if len(seen) != len(expected) {
		return summary, "incomplete harness attempt projection"
	}

	for _, path := range sourceOrder {
		if issue := nativeRetryValidateStartups(path, sources[path], chains); issue != "" {
			return summary, issue
		}
	}
	if len(chains) == 0 {
		return summary, "no reached harness process"
	}
	summary.chains = len(chains)
	for _, key := range chainOrder {
		chain := chains[key]
		if issue := nativeRetryValidateSequence(chain); issue != "" {
			return summary, issue
		}
		terminal := chain[len(chain)-1].outcome
		if terminal == "failure" && !finishedWrappers[key] {
			return summary, "failure-ending harness manifest lacks a completed enclosing wrapper"
		}
		summary.addChain(chain, terminal)
	}
	return summary, ""
}

func nativeRetryEqualManifest(a, b nativeRetryManifest) bool {
	equal := func(left, right nativeRetryAttempt) bool { return left.fingerprint() == right.fingerprint() }
	return a.exitCode == b.exitCode && slices.EqualFunc(a.children, b.children, equal) && slices.EqualFunc(a.parents, b.parents, equal)
}

func (attempt nativeRetryAttempt) hasFailureClass(class string) bool {
	return slices.Contains(strings.Split(attempt.failureClasses, ","), class)
}

func nativeRetryOutside(clock nativeRetryClock, parent nativeRetryAttempt) bool {
	return clock.set && ((parent.started.set && clock.ms < parent.started.ms) ||
		(parent.finished.set && clock.ms > parent.finished.ms))
}

func nativeRetryValidateStartups(path string, source *nativeRetrySource, chains map[nativeRetryChainKey][]nativeRetryAttempt) string {
	if len(source.parents) == 0 && len(source.scopes) == 1 && source.scopes[""] {
		return ""
	}
	if source.scopes[""] {
		return "missing enclosing startup identity"
	}
	var parents []nativeRetryAttempt
	observed := make(map[string]struct{}, len(source.scopes))
	for scope := range source.scopes {
		if _, ok := source.parents[scope]; len(source.parents) != 0 && !ok {
			return "missing enclosing startup identity"
		}
		observed[scope] = struct{}{}
	}
	for scope, parent := range source.parents {
		if !source.scopes[scope] && !parent.hasFailureClass("startup_error") {
			return "unaccounted startup invocation"
		}
		observed[scope] = struct{}{}
		parents = append(parents, parent)
	}
	var latest int64
	for ordinal := range len(observed) {
		scope := "startup:" + strconv.Itoa(ordinal+1)
		if _, exists := observed[scope]; !exists {
			return "gapped startup history"
		}
		end := latest
		check := func(attempt nativeRetryAttempt) bool {
			for _, clock := range []nativeRetryClock{attempt.started, attempt.finished} {
				if !clock.set {
					continue
				}
				if clock.ms < latest {
					return false
				}
				end = max(end, clock.ms)
			}
			return true
		}
		for _, child := range chains[nativeRetryChainKey{path, scope}] {
			if !check(child) {
				return "overlapping or reversed startup invocations"
			}
		}
		if parent, ok := source.parents[scope]; ok && !check(parent) {
			return "overlapping or reversed startup invocations"
		}
		latest = end
	}
	return nativeRetryValidateSequence(parents)
}

func nativeRetryValidateSequence(chain []nativeRetryAttempt) string {
	slices.SortFunc(chain, func(a, b nativeRetryAttempt) int { return cmp.Compare(a.ordinal, b.ordinal) })
	var latest int64
	for index, row := range chain {
		if row.ordinal != index+1 || (index > 0 && chain[index-1].outcome != "failure") {
			return "gapped or noncausal process sequence"
		}
		if row.outcome == "" || row.outcome == "running" {
			return "incomplete process outcome"
		}
		if row.hasExitCode == (row.outcome == "interrupted") ||
			(row.outcome == "failure" && row.exitCode == 0) ||
			(row.outcome == "success" && (row.exitCode != 0 || row.failureClasses != "")) {
			return "conflicting process outcome"
		}
		if row.finished.null || (row.started.set && row.started.ms < latest) || (row.finished.set && row.finished.ms < latest) {
			return "conflicting process timestamps"
		}
		if row.finished.set {
			latest = row.finished.ms
		} else if row.started.set {
			latest = row.started.ms
		}
	}
	return ""
}

func (summary *nativeRetrySummary) addChain(chain []nativeRetryAttempt, terminal string) {
	type signature struct {
		exitCode int64
		classes  string
	}
	signatures := make(map[signature]bool)
	for _, row := range chain {
		if row.ordinal > 1 {
			summary.retries++
			if !row.started.set || !row.finished.set {
				summary.untimed++
			} else if elapsed := row.finished.ms - row.started.ms; elapsed > nativeMaxSafeCount-summary.retryMS {
				summary.retryMS = nativeMaxSafeCount + 1
			} else {
				summary.retryMS += elapsed
			}
		}
		if row.outcome == "failure" {
			summary.failures++
			if row.failureClasses == "" {
				summary.unsigned++
				continue
			}
			key := signature{row.exitCode, row.failureClasses}
			if signatures[key] {
				summary.repeats++
			}
			signatures[key] = true
		}
	}
	if terminal == "cancelled" || terminal == "interrupted" {
		summary.censored++
		if len(chain) > 1 {
			summary.censoredRetries++
		}
	} else if len(chain) > 1 {
		summary.retriedChains++
		if terminal == "success" {
			summary.recovered++
		}
	}
}
