//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var (
	claimAdapterRequired = []string{"mode", "effect-type", "target-repo"}
	claimAdapterOptional = []string{"verifier-id", "field-map", "expected", "request", "verifier", "git-tree", "graphql"}
	adapterRepository    = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9._-]+$`)
)

// maxPreparedAdapterBytes bounds a prepared adapter artifact.
const maxPreparedAdapterBytes = 1024 * 1024

// builtinTargetNumber requires the explicit resource numbers of a built-in
// effect to be positive canonical decimals that agree.
func builtinTargetNumber(message object) error {
	numbers := []string{}
	for _, field := range resourceNumberFields {
		value, ok := message[field]
		if !ok {
			continue
		}
		text, isText := value.(string)
		number, isNumber := protocol.SafeInteger(value)
		_, isJSONNumber := value.(json.Number)
		if isJSONNumber && !isNumber || isNumber && number < 1 || !isNumber && !isJSONNumber && (!isText || !nativeDecimalPattern.MatchString(text)) {
			return protocol.PlainError("Native builtin Claim effect requires a positive canonical resource number")
		}
		if isNumber {
			text = strconv.FormatInt(number, 10)
		}
		if !slices.Contains(numbers, text) {
			numbers = append(numbers, text)
		}
	}
	if len(numbers) > 1 {
		return protocol.PlainError("Native builtin Claim effect contains conflicting explicit resource numbers")
	}
	return nil
}

// validateClaimAdapter checks a compiled Claim adapter configuration.
func validateClaimAdapter(value any) (object, error) {
	adapter, err := protocol.Closed(value, claimAdapterRequired, claimAdapterOptional, "trusted Claim adapter", "ledger_invalid")
	if err != nil {
		return nil, err
	}
	mode, _ := adapter["mode"].(string)
	kind, _ := adapter["effect-type"].(string)
	if (mode != "prepared" && mode != "script") || !slices.Contains(AdapterEffects, kind) {
		return nil, protocol.PlainError("Unsupported trusted Claim adapter effect")
	}
	if target, ok := adapter["target-repo"].(string); !ok || !adapterRepository.MatchString(target) {
		return nil, protocol.PlainError("Trusted Claim adapter requires a fixed repository scope")
	}
	allowed := BuiltinAdapterFields(kind)
	for _, name := range []string{"field-map", "expected"} {
		fields, ok := adapter[name].(object)
		if !ok && adapter[name] != nil {
			return nil, protocol.PlainError("Unknown trusted Claim adapter effect field")
		}
		for field := range fields {
			if allowed != nil && !slices.Contains(allowed, field) {
				return nil, protocol.PlainError("Unknown trusted Claim adapter effect field")
			}
		}
	}
	fieldMap, _ := adapter["field-map"].(object)
	expected, _ := adapter["expected"].(object)
	for _, source := range fieldMap {
		if text, ok := source.(string); !ok || !AdapterFieldPattern.MatchString(text) {
			return nil, protocol.PlainError("Trusted Claim adapter field mappings must be explicit message fields")
		}
	}
	for field := range fieldMap {
		if protocol.Has(expected, field) {
			return nil, protocol.PlainError("Trusted Claim adapter cannot map and fix the same effect field")
		}
	}
	if kind == "github_rest" {
		if err := validateRESTAdapter(adapter); err != nil {
			return nil, err
		}
	} else if protocol.Has(adapter, "request") {
		return nil, protocol.PlainError("REST request configuration requires github_rest effect-type")
	}
	if kind == "git_tree" {
		if err := validateGitTreeAdapter(adapter); err != nil {
			return nil, err
		}
	} else if protocol.Has(adapter, "git-tree") {
		return nil, protocol.PlainError("Code configuration requires git_tree effect-type")
	}
	if kind == "github_graphql" {
		if err := validateGraphQLAdapter(adapter); err != nil {
			return nil, err
		}
	} else if protocol.Has(adapter, "graphql") {
		return nil, protocol.PlainError("GraphQL configuration requires github_graphql effect-type")
	}
	return adapter, nil
}

// adapterDeclarations are the effect fields an adapter maps or fixes.
func adapterDeclarations(adapter object) []string {
	declared := []string{}
	if expected, ok := adapter["expected"].(object); ok {
		declared = append(declared, sliceutil.SortedKeys(expected)...)
	}
	if fieldMap, ok := adapter["field-map"].(object); ok {
		for _, field := range sliceutil.SortedKeys(fieldMap) {
			if !slices.Contains(declared, field) {
				declared = append(declared, field)
			}
		}
	}
	return declared
}

// preparedAdapterPath is the Claim's prepared payload file of an adapter type.
func preparedAdapterPath(base, handle, kind string, assignment object) (string, error) {
	directory, err := claimArtifactPath(base, handle, assignment)
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "adapters", protocol.Sha256Text(kind)+".json"), nil
}

// projectAdapterMessage projects a prepared payload onto the adapter's fixed
// effect type, repository, mapped and fixed fields.
func (x *claimExecution) projectAdapterMessage(message any, adapterValue any, payload object) (object, error) {
	adapter, err := validateClaimAdapter(adapterValue)
	if err != nil {
		return nil, err
	}
	normalized, err := x.normalize(message)
	if err != nil {
		return nil, err
	}
	projected := object{"type": adapter["effect-type"], "claim_handle": normalized["claim_handle"], "repo": adapter["target-repo"]}
	fieldMap, _ := adapter["field-map"].(object)
	for _, destination := range sliceutil.SortedKeys(fieldMap) {
		source, _ := fieldMap[destination].(string)
		value, ok := payload[source]
		if !ok {
			return nil, protocol.PlainError("Prepared Claim adapter is missing mapped field " + source)
		}
		projected[destination] = value
	}
	if expected, ok := adapter["expected"].(object); ok {
		maps.Copy(projected, expected)
	}
	if effectType, _ := adapter["effect-type"].(string); BuiltinAdapterFields(effectType) != nil {
		if err := builtinTargetNumber(projected); err != nil {
			return nil, err
		}
	}
	return x.normalize(projected)
}

// loadPreparedPayload reads the Claim's prepared payload for message.
func (x *claimExecution) loadPreparedPayload(message object, adapter object, filename string) (object, error) {
	if err := assertClaimArtifactFile(filename, filepath.Dir(filepath.Dir(filename)), x.identity.ClaimHandle, x.assignment); err != nil {
		return nil, err
	}
	data, err := readIsolatedFile(filename, maxPreparedAdapterBytes, "Prepared Claim adapter artifact is not a bounded regular file")
	if err != nil {
		return nil, err
	}
	value, err := protocol.DecodeStrict(data)
	if err != nil {
		return nil, err
	}
	prepared, err := protocol.Closed(value, []string{"version", "claim_handle", "type", "messages"}, nil, "prepared Claim adapter artifact", "ledger_invalid")
	if err != nil {
		return nil, err
	}
	messages, ok := prepared["messages"].([]any)
	if prepared["version"] != json.Number("3") || prepared["claim_handle"] != x.identity.ClaimHandle || prepared["type"] != message["type"] || !ok || len(messages) > 128 {
		return nil, protocol.PlainError("Prepared Claim adapter artifact has foreign immutable attribution")
	}
	original, err := protocol.CanonicalGeneric(message)
	if err != nil {
		return nil, err
	}
	var payload object
	matches := 0
	for _, value := range messages {
		entry, err := protocol.Closed(value, []string{"input", "payload"}, nil, "prepared Claim adapter message", "ledger_invalid")
		if err != nil {
			return nil, err
		}
		candidate, ok := entry["payload"].(object)
		if !ok {
			return nil, protocol.PlainError("Prepared Claim adapter payload must be an object")
		}
		input, err := protocol.CanonicalGeneric(entry["input"])
		if err != nil {
			return nil, err
		}
		if bytes.Equal(input, original) {
			matches++
			payload = candidate
		}
	}
	if matches != 1 {
		return nil, protocol.PlainError("Prepared Claim adapter requires one exact original scoped input")
	}
	allowed := []string{}
	if fieldMap, ok := adapter["field-map"].(object); ok {
		for _, source := range fieldMap {
			if text, ok := source.(string); ok {
				allowed = append(allowed, text)
			}
		}
	}
	for key := range payload {
		if !slices.Contains(allowed, key) {
			return nil, protocol.PlainError("Prepared Claim adapter emitted an undeclared effect field or selector")
		}
	}
	return payload, nil
}

// projectClaimAdapter is the consuming half of a Claim adapter: the original
// message's prepared payload projected onto the adapter's effect.
func (x *claimExecution) projectClaimAdapter(message any, adapterValue any, kind, filename string) (object, error) {
	adapter, err := validateClaimAdapter(jsonClone(adapterValue))
	if err != nil {
		return nil, err
	}
	original, err := x.normalize(message)
	if err != nil {
		return nil, err
	}
	if repo, ok := original["repo"]; ok && repo != adapter["target-repo"] {
		return nil, protocol.PlainError("Custom Claim output explicit repository conflicts with its trusted adapter")
	}
	scoped := object{}
	maps.Copy(scoped, original)
	scoped["repo"] = adapter["target-repo"]
	if filename == "" {
		messageType, _ := original["type"].(string)
		if filename, err = preparedAdapterPath(filepath.Join("/tmp/gh-aw/claim-adapters", kind, "0"), x.identity.ClaimHandle, messageType, x.assignment); err != nil {
			return nil, err
		}
	}
	payload, err := x.loadPreparedPayload(original, adapter, filename)
	if err != nil {
		return nil, err
	}
	return x.projectAdapterMessage(scoped, adapter, payload)
}

// preparedAdapter is the result of preparing one Claim adapter slot.
type preparedAdapter struct {
	Active         bool
	ClaimHandle    string
	Directory      string
	InputFile      string
	OutputFile     string
	AssignmentFile string
	Payload        any
}

// prepareAdapterContext writes the Claim's adapter input for its messages of kind
// (agent output items).
func prepareAdapterContext(ctx context.Context, rt *runtime, client gitHub, assignmentValue any, adapterValue any, index string, kind string, messages []any, artifactRoot string) (preparedAdapter, error) {
	assignment, err := normalizeAssignment(assignmentValue)
	if err != nil {
		return preparedAdapter{}, err
	}
	adapter, err := validateClaimAdapter(adapterValue)
	if err != nil {
		return preparedAdapter{}, err
	}
	slot, ok := protocol.ParseSafeInteger(index)
	if !ok {
		return preparedAdapter{}, protocol.QueueError("request_invalid", "GH_AW_CLAIM_ADAPTER_INDEX must be a decimal integer")
	}
	if slot < 0 || slot > 15 {
		return preparedAdapter{}, protocol.PlainError("ERR_VALIDATION: Claim adapter slot must be within the original bounded assignment")
	}
	if slot != 0 {
		return preparedAdapter{}, nil
	}
	x, err := newClaimExecution(rt, assignment, client)
	if err != nil {
		return preparedAdapter{}, err
	}
	handle := x.identity.ClaimHandle
	selected := []any{}
	for _, input := range messages {
		message, err := normalizeClaimScope(input, assignment)
		record, ok := input.(object)
		if err == nil && ok && message["type"] == kind && message["claim_handle"] == handle {
			scoped := maps.Clone(record)
			scoped["claim_handle"] = handle
			selected = append(selected, scoped)
		}
	}
	if len(selected) == 0 {
		return preparedAdapter{ClaimHandle: handle}, nil
	}
	target := adapter["target-repo"]
	message := object{"type": "work_queue_adapter_prepare", "claim_handle": handle, "repo": target}
	if _, _, err := x.authorize(ctx, message, claimAuthorizeOptions{}); err != nil {
		return preparedAdapter{}, err
	}
	resource, err := resolveRepositoryTarget(ctx, rt.Env, client, object{"repository": target})
	if err != nil {
		return preparedAdapter{}, err
	}
	if _, _, err := x.authorize(ctx, message, claimAuthorizeOptions{resource: resource, hasResource: true}); err != nil {
		return preparedAdapter{}, err
	}
	artifactRoot = cmp.Or(artifactRoot, "/tmp/gh-aw")
	directory, err := claimArtifactPath(artifactRoot, handle, assignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	if err := os.MkdirAll(filepath.Join(directory, "adapters"), constants.DirPermOwnerOnly); err != nil {
		return preparedAdapter{}, err
	}
	if _, err := assertClaimArtifactDirectory(directory, handle, assignment); err != nil {
		return preparedAdapter{}, err
	}
	outputFile, err := preparedAdapterPath(artifactRoot, handle, kind, assignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	prepared := preparedAdapter{Active: true, ClaimHandle: handle, Directory: directory, InputFile: filepath.Join(directory, "adapter-input.json"), OutputFile: outputFile, AssignmentFile: filepath.Join(directory, "original-assignment.json"), Payload: selected[0]}
	input, err := protocol.CanonicalGeneric(object{"version": json.Number("3"), "claim_handle": handle, "type": kind, "messages": selected})
	if err != nil {
		return preparedAdapter{}, err
	}
	original, err := protocol.CanonicalGeneric(assignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	for _, file := range []struct {
		path    string
		content []byte
	}{{prepared.InputFile, input}, {prepared.AssignmentFile, original}} {
		if err := writeExclusiveFile(file.path, string(file.content)+"\n", 0o400); err != nil {
			return preparedAdapter{}, err
		}
	}
	return prepared, nil
}

// writeExclusiveFile creates a new file (flag wx) with mode.
func writeExclusiveFile(path, content string, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(content); err != nil {
		return err
	}
	return file.Close()
}
