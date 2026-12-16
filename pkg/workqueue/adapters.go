//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	claimAdapterRequired   = []string{"mode", "effect-type", "target-repo"}
	claimAdapterOptional   = []string{"verifier-id", "field-map", "expected", "request", "verifier", "git-tree", "graphql"}
	claimAdapterEffects    = []string{"create_issue", "update_issue", "close_issue", "add_comment", "add_labels", "remove_labels", "replace_label", "github_rest", "git_tree", "github_graphql"}
	resourceNumberFields   = []string{"item_number", "issue_number", "pull_request_number"}
	adapterRepository      = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9._-]+$`)
	adapterMessageField    = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)
	builtinAdapterEffects  = map[string][]string{"create_issue": {"title", "body", "labels", "assignees", "milestone"}, "update_issue": {"title", "body", "labels", "assignees", "milestone", "state", "status", "state_reason"}, "close_issue": {"state_reason"}, "add_comment": {"body"}, "add_labels": {"labels"}, "remove_labels": {"labels"}, "replace_label": {"label_to_add", "label_to_remove"}}
	adapterWritePermission = []string{"checks", "contents", "issues", "pull-requests", "deployments", "discussions"}
)

// maxPreparedAdapterBytes bounds a prepared adapter artifact.
const maxPreparedAdapterBytes = 1024 * 1024

// builtinAdapterFields are the effect fields a built-in adapter type may set; nil
// for the native adapters.
func builtinAdapterFields(kind string) []string {
	fields, ok := builtinAdapterEffects[kind]
	if !ok {
		return nil
	}
	if kind == "create_issue" {
		return fields
	}
	return append(slices.Clone(fields), resourceNumberFields...)
}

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
		number, isNumber := jsSafeInteger(value)
		_, isJSONNumber := value.(json.Number)
		if isJSONNumber && !isNumber || isNumber && number < 1 || !isNumber && !isJSONNumber && (!isText || !nativeDecimalPattern.MatchString(text)) {
			return plainError("Native builtin Claim effect requires a positive canonical resource number")
		}
		if isNumber {
			text = jsNumberString(number)
		}
		if !slices.Contains(numbers, text) {
			numbers = append(numbers, text)
		}
	}
	if len(numbers) > 1 {
		return plainError("Native builtin Claim effect contains conflicting explicit resource numbers")
	}
	return nil
}

// adapterFieldRecord is `adapter[field] || {}`.
func adapterFieldRecord(adapter object, field string) any {
	if value := adapter[field]; jsTruthy(value, true) {
		return value
	}
	return object{}
}

// ValidateClaimAdapter checks a compiled Claim adapter configuration.
func ValidateClaimAdapter(value any) (object, error) {
	adapter, err := closed(value, claimAdapterRequired, claimAdapterOptional, "trusted Claim adapter", "ledger_invalid")
	if err != nil {
		return nil, err
	}
	mode, _ := adapter["mode"].(string)
	kind, _ := adapter["effect-type"].(string)
	if (mode != "prepared" && mode != "script") || !slices.Contains(claimAdapterEffects, kind) {
		return nil, plainError("Unsupported trusted Claim adapter effect")
	}
	if target, ok := adapter["target-repo"].(string); !ok || !adapterRepository.MatchString(target) {
		return nil, plainError("Trusted Claim adapter requires a fixed repository scope")
	}
	allowed := builtinAdapterFields(kind)
	for _, name := range []string{"field-map", "expected"} {
		fields, ok := adapterFieldRecord(adapter, name).(object)
		if !ok {
			return nil, plainError("Unknown trusted Claim adapter effect field")
		}
		for field := range fields {
			if allowed != nil && !slices.Contains(allowed, field) {
				return nil, plainError("Unknown trusted Claim adapter effect field")
			}
		}
	}
	fieldMap, _ := adapterFieldRecord(adapter, "field-map").(object)
	expected, _ := adapterFieldRecord(adapter, "expected").(object)
	for _, source := range fieldMap {
		if text, ok := source.(string); !ok || !adapterMessageField.MatchString(text) {
			return nil, plainError("Trusted Claim adapter field mappings must be explicit message fields")
		}
	}
	for field := range fieldMap {
		if has(expected, field) {
			return nil, plainError("Trusted Claim adapter cannot map and fix the same effect field")
		}
	}
	if kind == "github_rest" {
		if err := validateRESTAdapter(adapter); err != nil {
			return nil, err
		}
	} else if has(adapter, "request") {
		return nil, plainError("REST request configuration requires github_rest effect-type")
	}
	if kind == "git_tree" {
		if err := validateGitTreeAdapter(adapter); err != nil {
			return nil, err
		}
	} else if has(adapter, "git-tree") {
		return nil, plainError("Code configuration requires git_tree effect-type")
	}
	if kind == "github_graphql" {
		if err := validateGraphQLAdapter(adapter); err != nil {
			return nil, err
		}
	} else if has(adapter, "graphql") {
		return nil, plainError("GraphQL configuration requires github_graphql effect-type")
	}
	return adapter, nil
}

// adapterDeclarations are the effect fields an adapter maps or fixes.
func adapterDeclarations(adapter object) []string {
	declared := []string{}
	if expected, ok := adapter["expected"].(object); ok {
		declared = append(declared, sortedKeys(expected)...)
	}
	if fieldMap, ok := adapter["field-map"].(object); ok {
		for _, field := range sortedKeys(fieldMap) {
			if !slices.Contains(declared, field) {
				declared = append(declared, field)
			}
		}
	}
	return declared
}

// PreparedAdapterPath is the Claim's prepared payload file of an adapter type.
func PreparedAdapterPath(base, handle, kind string, assignment object) (string, error) {
	directory, err := ClaimArtifactPath(base, handle, assignment)
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "adapters", sha256Text(kind)+".json"), nil
}

// projectAdapterMessage projects a prepared payload onto the adapter's fixed
// effect type, repository, mapped and fixed fields.
func (x *claimExecution) projectAdapterMessage(message any, adapterValue any, payload object) (object, error) {
	adapter, err := ValidateClaimAdapter(adapterValue)
	if err != nil {
		return nil, err
	}
	normalized, err := x.normalize(message)
	if err != nil {
		return nil, err
	}
	projected := object{"type": adapter["effect-type"], "claim_handle": normalized["claim_handle"], "repo": adapter["target-repo"]}
	fieldMap, _ := adapter["field-map"].(object)
	for _, destination := range sortedKeys(fieldMap) {
		source, _ := fieldMap[destination].(string)
		value, ok := payload[source]
		if !ok {
			return nil, plainError("Prepared Claim adapter is missing mapped field " + source)
		}
		projected[destination] = value
	}
	if expected, ok := adapter["expected"].(object); ok {
		for key, value := range expected {
			projected[key] = value
		}
	}
	if effectType, _ := adapter["effect-type"].(string); builtinAdapterFields(effectType) != nil {
		if err := builtinTargetNumber(projected); err != nil {
			return nil, err
		}
	}
	return x.normalize(projected)
}

// loadPreparedPayload reads the Claim's prepared payload for message.
func (x *claimExecution) loadPreparedPayload(message object, adapter object, filename string) (object, error) {
	if err := AssertClaimArtifactFile(filename, filepath.Dir(filepath.Dir(filename)), x.identity.ClaimHandle, x.assignment); err != nil {
		return nil, err
	}
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || fileLinkCount(info) != 1 || info.Size() > maxPreparedAdapterBytes {
		return nil, plainError("Prepared Claim adapter artifact is not a bounded regular file")
	}
	file, err := openNoFollow(filename)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, info) || opened.Size() > maxPreparedAdapterBytes {
		file.Close()
		return nil, plainError("Prepared Claim adapter artifact changed during ingestion")
	}
	data := make([]byte, opened.Size())
	_, err = file.ReadAt(data, 0)
	file.Close()
	if err != nil && opened.Size() > 0 {
		return nil, err
	}
	value, err := decodeStrict(data)
	if err != nil {
		return nil, err
	}
	prepared, err := closed(value, []string{"version", "claim_handle", "type", "messages"}, nil, "prepared Claim adapter artifact", "ledger_invalid")
	if err != nil {
		return nil, err
	}
	messages, ok := prepared["messages"].([]any)
	if prepared["version"] != json.Number("3") || prepared["claim_handle"] != x.identity.ClaimHandle || prepared["type"] != message["type"] || !ok || len(messages) > 128 {
		return nil, plainError("Prepared Claim adapter artifact has foreign immutable attribution")
	}
	original, err := canonicalGeneric(message)
	if err != nil {
		return nil, err
	}
	var payload object
	matches := 0
	for _, value := range messages {
		entry, err := closed(value, []string{"input", "payload"}, nil, "prepared Claim adapter message", "ledger_invalid")
		if err != nil {
			return nil, err
		}
		candidate, ok := entry["payload"].(object)
		if !ok {
			return nil, plainError("Prepared Claim adapter payload must be an object")
		}
		input, err := canonicalGeneric(entry["input"])
		if err != nil {
			return nil, err
		}
		if bytes.Equal(input, original) {
			matches++
			payload = candidate
		}
	}
	if matches != 1 {
		return nil, plainError("Prepared Claim adapter requires one exact original scoped input")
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
			return nil, plainError("Prepared Claim adapter emitted an undeclared effect field or selector")
		}
	}
	return payload, nil
}

// projectClaimAdapter is the consuming half of a Claim adapter: the original
// message's prepared payload projected onto the adapter's effect.
func (x *claimExecution) projectClaimAdapter(message any, adapterValue any, kind, filename string) (object, error) {
	adapter, err := ValidateClaimAdapter(jsonClone(adapterValue))
	if err != nil {
		return nil, err
	}
	original, err := x.normalize(message)
	if err != nil {
		return nil, err
	}
	if repo, ok := original["repo"]; ok && repo != adapter["target-repo"] {
		return nil, plainError("Custom Claim output explicit repository conflicts with its trusted adapter")
	}
	scoped := object{}
	for key, value := range original {
		scoped[key] = value
	}
	scoped["repo"] = adapter["target-repo"]
	if filename == "" {
		messageType, _ := original["type"].(string)
		if filename, err = PreparedAdapterPath(filepath.Join("/tmp/gh-aw/claim-adapters", kind, "0"), x.identity.ClaimHandle, messageType, x.assignment); err != nil {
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

// prepareAdapterContext writes the Claim's adapter input for its messages of kind.
// orderedAssignment is the assignment as decoded from the snapshot (member order
// kept); messages are agent output items (ordered objects).
func prepareAdapterContext(ctx context.Context, rt *Runtime, client GitHub, orderedAssignment any, adapterValue any, index string, kind string, messages []any, artifactRoot string) (preparedAdapter, error) {
	assignment, err := NormalizeAssignment(orderedGeneric(orderedAssignment))
	if err != nil {
		return preparedAdapter{}, err
	}
	adapter, err := ValidateClaimAdapter(adapterValue)
	if err != nil {
		return preparedAdapter{}, err
	}
	slot, ok := jsSafeIntegerFromString(index)
	if !ok || slot < 0 || slot > 15 {
		return preparedAdapter{}, plainError("ERR_VALIDATION: Claim adapter slot must be within the original bounded assignment")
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
		message, err := NormalizeClaimScope(orderedGeneric(input), assignment)
		if err == nil && message["type"] == kind && message["claim_handle"] == handle {
			ordered, ok := input.(*orderedObject)
			if !ok {
				continue
			}
			scoped := &orderedObject{keys: slices.Clone(ordered.keys), values: map[string]any{}}
			for key, value := range ordered.values {
				scoped.values[key] = value
			}
			scoped.set("claim_handle", handle)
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
	if artifactRoot == "" {
		artifactRoot = "/tmp/gh-aw"
	}
	directory, err := ClaimArtifactPath(artifactRoot, handle, assignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	if err := os.MkdirAll(filepath.Join(directory, "adapters"), 0o700); err != nil {
		return preparedAdapter{}, err
	}
	if _, err := AssertClaimArtifactDirectory(directory, handle, assignment); err != nil {
		return preparedAdapter{}, err
	}
	outputFile, err := PreparedAdapterPath(artifactRoot, handle, kind, assignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	prepared := preparedAdapter{Active: true, ClaimHandle: handle, Directory: directory, InputFile: filepath.Join(directory, "adapter-input.json"), OutputFile: outputFile, AssignmentFile: filepath.Join(directory, "original-assignment.json"), Payload: selected[0]}
	input, err := jsStringify(&orderedObject{keys: []string{"version", "claim_handle", "type", "messages"}, values: map[string]any{"version": json.Number("3"), "claim_handle": handle, "type": kind, "messages": selected}})
	if err != nil {
		return preparedAdapter{}, err
	}
	original, err := jsStringify(orderedAssignment)
	if err != nil {
		return preparedAdapter{}, err
	}
	for _, file := range []struct{ path, content string }{{prepared.InputFile, input}, {prepared.AssignmentFile, original}} {
		if err := writeExclusiveFile(file.path, file.content+"\n", 0o400); err != nil {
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

// jsSafeIntegerFromString is Number(text) restricted to safe integers.
func jsSafeIntegerFromString(text string) (int64, bool) {
	trimmed := strings.TrimFunc(text, jsWhitespace)
	if trimmed == "" {
		return 0, text == "" || trimmed == ""
	}
	return jsSafeInteger(json.Number(trimmed))
}

// orderedObject is a JSON object that keeps its member order, so JSON.stringify
// output (insertion order) can be reproduced.
type orderedObject struct {
	keys   []string
	values map[string]any
}

// set assigns a member, appending new keys (JavaScript property order).
func (o *orderedObject) set(key string, value any) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

// decodeOrdered decodes JSON keeping object member order; numbers are json.Number.
func decodeOrdered(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readOrdered(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, queueError("codec_invalid", "trailing JSON data")
	}
	return value, nil
}

func readOrdered(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	if delimiter == '[' {
		items := []any{}
		for decoder.More() {
			item, err := readOrdered(decoder)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err := decoder.Token()
		return items, err
	}
	record := &orderedObject{values: map[string]any{}}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		value, err := readOrdered(decoder)
		if err != nil {
			return nil, err
		}
		name, _ := key.(string)
		record.set(name, value)
	}
	_, err = decoder.Token()
	return record, err
}

// orderedGeneric converts an ordered value to a generic one.
func orderedGeneric(value any) any {
	switch value := value.(type) {
	case *orderedObject:
		record := make(object, len(value.keys))
		for _, key := range value.keys {
			record[key] = orderedGeneric(value.values[key])
		}
		return record
	case []any:
		items := make([]any, len(value))
		for index, item := range value {
			items[index] = orderedGeneric(item)
		}
		return items
	}
	return value
}

// orderedMember returns an ordered object's member.
func orderedMember(value any, key string) (any, bool) {
	record, ok := value.(*orderedObject)
	if !ok {
		return nil, false
	}
	member, ok := record.values[key]
	return member, ok
}

// jsStringify is JSON.stringify: ordered objects keep their member order,
// generic objects are written with sorted keys.
func jsStringify(value any) (string, error) {
	var builder strings.Builder
	if err := writeJSStringify(&builder, value); err != nil {
		return "", err
	}
	return builder.String(), nil
}

func writeJSStringify(builder *strings.Builder, value any) error {
	writeMembers := func(keys []string, get func(string) any) error {
		builder.WriteByte('{')
		for index, key := range keys {
			if index > 0 {
				builder.WriteByte(',')
			}
			builder.WriteString(jsJSONString(key))
			builder.WriteByte(':')
			if err := writeJSStringify(builder, get(key)); err != nil {
				return err
			}
		}
		builder.WriteByte('}')
		return nil
	}
	switch value := value.(type) {
	case *orderedObject:
		return writeMembers(value.keys, func(key string) any { return value.values[key] })
	case object:
		return writeMembers(sortedKeys(value), func(key string) any { return value[key] })
	case []any:
		builder.WriteByte('[')
		for index, item := range value {
			if index > 0 {
				builder.WriteByte(',')
			}
			if err := writeJSStringify(builder, item); err != nil {
				return err
			}
		}
		builder.WriteByte(']')
	case string:
		builder.WriteString(jsJSONString(value))
	case json.Number:
		number, ok := jsSafeInteger(value)
		if !ok {
			return queueError("noncanonical_number", "use finite safe integer numbers or explicit strings for other exact quantities")
		}
		builder.WriteString(jsNumberString(number))
	default:
		data, err := CanonicalValue(value)
		if err != nil {
			return err
		}
		builder.Write(data)
	}
	return nil
}

// jsJSONString is JSON.stringify of a string.
func jsJSONString(text string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			builder.WriteString(`\"`)
		case '\\':
			builder.WriteString(`\\`)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			if r < 0x20 {
				builder.WriteString(`\u00`)
				builder.WriteByte("0123456789abcdef"[r>>4])
				builder.WriteByte("0123456789abcdef"[r&15])
			} else {
				builder.WriteRune(r)
			}
		}
	}
	builder.WriteByte('"')
	return builder.String()
}
