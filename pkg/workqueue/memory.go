//go:build !js && !wasm

package workqueue

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
)

var memoryLog = logger.New("workqueue:memory")

var (
	memorySchemaTypes    = []string{"object", "array", "string", "number", "integer", "boolean", "null"}
	memorySchemaOptional = []string{"description", "properties", "required", "additionalProperties", "items", "enum", "minimum", "maximum", "minLength", "maxLength", "minItems", "maxItems"}
	memoryPathForbidden  = regexp.MustCompile(`[\\\x00-\x1f\x7f]`)
)

// maxMemoryAssignmentFileBytes is the snapshot assignment bound plus a newline.
const maxMemoryAssignmentFileBytes = AssignmentBytes + 16*1024 + 1

// jsNumberValue is a JSON number as a float64, or ok=false.
func jsNumberValue(value any) (float64, bool) {
	switch value := value.(type) {
	case json.Number:
		number, err := strconv.ParseFloat(string(value), 64)
		return number, err == nil
	case int64:
		return float64(value), true
	case int:
		return float64(value), true
	case float64:
		return value, true
	}
	return 0, false
}

// validateMemorySchema checks the declarative JSON-schema subset of memory.
func validateMemorySchema(value any, depth int) error {
	if depth > 16 {
		return plainError("Memory schema exceeds 16 nested schemas")
	}
	schema, err := closed(value, []string{"type"}, memorySchemaOptional, "declarative memory schema", "ledger_invalid")
	if err != nil {
		return err
	}
	if kind, _ := schema["type"].(string); !slices.Contains(memorySchemaTypes, kind) {
		return plainError("Memory schema requires one supported type")
	}
	if description, ok := schema["description"]; ok {
		if _, ok := description.(string); !ok {
			return plainError("Memory schema description must be a string")
		}
	}
	if additional, ok := schema["additionalProperties"]; ok {
		if _, ok := additional.(bool); !ok {
			return plainError("Memory additionalProperties must be boolean")
		}
	}
	if properties, ok := schema["properties"]; ok {
		record, ok := properties.(object)
		if !ok {
			return plainError("Memory properties must be an object")
		}
		for _, key := range sortedKeys(record) {
			if err := validateMemorySchema(record[key], depth+1); err != nil {
				return err
			}
		}
	}
	if items, ok := schema["items"]; ok {
		if err := validateMemorySchema(items, depth+1); err != nil {
			return err
		}
	}
	if required, ok := schema["required"]; ok {
		list, ok := required.([]any)
		seen := []string{}
		for _, key := range list {
			text, isText := key.(string)
			if !isText || slices.Contains(seen, text) {
				ok = false
			}
			seen = append(seen, text)
		}
		if !ok {
			return plainError("Memory required must contain unique property names")
		}
	}
	for _, key := range []string{"minLength", "maxLength", "minItems", "maxItems"} {
		if bound, ok := schema[key]; ok {
			number, isNumber := jsNumberValue(bound)
			if !isNumber || number != math.Trunc(number) || number < 0 {
				return plainError("Memory length bounds must be nonnegative integers")
			}
		}
	}
	for _, key := range []string{"minimum", "maximum"} {
		if bound, ok := schema[key]; ok {
			if number, isNumber := jsNumberValue(bound); !isNumber || math.IsInf(number, 0) || math.IsNaN(number) {
				return plainError("Memory numeric bounds must be finite numbers")
			}
		}
	}
	if choices, ok := schema["enum"]; ok {
		list, ok := choices.([]any)
		if !ok || len(list) == 0 || slices.ContainsFunc(list, func(choice any) bool {
			switch choice.(type) {
			case nil, string, bool, json.Number:
				return false
			}
			return true
		}) {
			return plainError("Memory enum requires scalar choices")
		}
		seen := []string{}
		for _, choice := range list {
			key := fmt.Sprintf("%T:%v", choice, choice)
			if number, ok := jsNumberValue(choice); ok {
				key = "number:" + strconv.FormatFloat(number, 'g', -1, 64)
			}
			if slices.Contains(seen, key) {
				return plainError("Memory enum choices must be unique")
			}
			seen = append(seen, key)
		}
	}
	return nil
}

// assertMemoryData requires finite JSON data with safe integers only.
func assertMemoryData(value any, present bool, depth int) error {
	if depth > 32 {
		return plainError("Memory data exceeds 32 nested levels")
	}
	if !present {
		return plainError("Memory must contain finite JSON data only")
	}
	switch value := value.(type) {
	case nil, bool, string:
		return nil
	case json.Number:
		if _, ok := jsSafeInteger(value); !ok || string(value) == "-0" {
			return plainError("Memory numbers must be safe integers; encode fractional or exact quantities as strings")
		}
		return nil
	case []any:
		if len(value) > 16384 {
			return plainError("Memory arrays exceed 16384 members")
		}
		for _, item := range value {
			if err := assertMemoryData(item, true, depth+1); err != nil {
				return err
			}
		}
		return nil
	case object:
		for _, key := range sortedKeys(value) {
			if err := assertMemoryData(value[key], true, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return plainError("Memory must contain finite JSON data only")
}

// validateMemoryValue checks memory against its declarative schema.
func validateMemoryValue(value any, schema object, location string) error {
	fail := func(reason string) error { return plainError(location + ": " + reason) }
	record, isObject := value.(object)
	list, isArray := value.([]any)
	number, isNumber := jsNumberValue(value)
	text, isString := value.(string)
	_, isBool := value.(bool)
	var valid bool
	switch schema["type"] {
	case "object":
		valid = isObject
	case "array":
		valid = isArray
	case "integer":
		valid = isNumber && number == math.Trunc(number)
	case "null":
		valid = value == nil
	case "string":
		valid = isString
	case "number":
		valid = isNumber
	case "boolean":
		valid = isBool
	}
	if !valid {
		return fail(fmt.Sprintf("must have type %v", schema["type"]))
	}
	if choices, ok := schema["enum"].([]any); ok {
		if !slices.ContainsFunc(choices, func(choice any) bool {
			if choiceNumber, ok := jsNumberValue(choice); ok {
				return isNumber && choiceNumber == number
			}
			return choice == value
		}) {
			return fail("is not a configured enum choice")
		}
	}
	if isNumber {
		if minimum, ok := jsNumberValue(schema["minimum"]); ok && number < minimum {
			return fail("is below minimum")
		}
		if maximum, ok := jsNumberValue(schema["maximum"]); ok && number > maximum {
			return fail("exceeds maximum")
		}
	}
	if isString {
		length := float64(utf8.RuneCountInString(text))
		if minimum, ok := jsNumberValue(schema["minLength"]); ok && length < minimum {
			return fail("is shorter than minLength")
		}
		if maximum, ok := jsNumberValue(schema["maxLength"]); ok && length > maximum {
			return fail("exceeds maxLength")
		}
	}
	if isArray {
		if minimum, ok := jsNumberValue(schema["minItems"]); ok && float64(len(list)) < minimum {
			return fail("has fewer than minItems")
		}
		if maximum, ok := jsNumberValue(schema["maxItems"]); ok && float64(len(list)) > maximum {
			return fail("exceeds maxItems")
		}
		if items, ok := schema["items"].(object); ok {
			for index, child := range list {
				if err := validateMemoryValue(child, items, fmt.Sprintf("%s[%d]", location, index)); err != nil {
					return err
				}
			}
		}
	}
	if isObject {
		if required, ok := schema["required"].([]any); ok {
			for _, key := range required {
				if name, _ := key.(string); !has(record, name) {
					return fail(fmt.Sprintf("requires %s", key))
				}
			}
		}
		properties, _ := schema["properties"].(object)
		for _, key := range sortedKeys(record) {
			if child, ok := properties[key].(object); ok {
				if err := validateMemoryValue(record[key], child, location+"."+key); err != nil {
					return err
				}
			} else if schema["additionalProperties"] == false {
				return fail("does not allow undeclared properties")
			}
		}
	}
	return nil
}

// readMemoryAssignment reads the compiler-produced original assignment file.
func readMemoryAssignment(filename string) (any, error) {
	info, err := os.Lstat(filename)
	if err == nil && (!info.Mode().IsRegular() || fileLinkCount(info) != 1 || info.Size() > maxMemoryAssignmentFileBytes) {
		err = plainError("Original assignment is not a bounded regular file")
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(filename)
	}
	if err != nil {
		return nil, plainError("Memory preparation requires a readable bounded regular original assignment file")
	}
	if !utf8.Valid(data) {
		return nil, typeError("The encoded data was not valid for encoding utf-8")
	}
	return decodeStrict(data)
}

// MemoryFile is one file of a prepared memory snapshot.
type MemoryFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// MemorySnapshot is a prepared memory snapshot.
type MemorySnapshot struct {
	Files []MemoryFile `json:"files"`
}

// PrepareMemorySnapshot validates a Claim's memory output against its declarative
// configuration and returns the snapshot file. message is the raw message JSON
// (its member order is the file's); assignment, when hasAssignment is false, is
// read from GH_AW_CLAIM_ASSIGNMENT.
func PrepareMemorySnapshot(env map[string]string, message json.RawMessage, configValue any, assignment any, hasAssignment bool) (MemorySnapshot, error) {
	memoryLog.Print("memory.prepare.start")
	config, err := closed(configValue, []string{"max_bytes", "path", "schema"}, nil, "declarative memory configuration", "ledger_invalid")
	if err != nil {
		return MemorySnapshot{}, err
	}
	maxBytes, err := integer(config["max_bytes"], 1, 262144, "memory max_bytes")
	if err != nil {
		return MemorySnapshot{}, err
	}
	filePath, ok := config["path"].(string)
	if !ok || len(filePath) > 256 || strings.HasPrefix(filePath, "/") || path.Clean(filePath) != filePath || strings.HasPrefix(filePath, "../") || memoryPathForbidden.MatchString(filePath) ||
		slices.ContainsFunc(strings.Split(filePath, "/"), func(component string) bool { return strings.EqualFold(component, ".git") }) || !strings.HasSuffix(filePath, ".json") {
		return MemorySnapshot{}, plainError("Memory requires a fixed relative JSON path")
	}
	if err := validateMemorySchema(config["schema"], 0); err != nil {
		return MemorySnapshot{}, err
	}
	schema, _ := config["schema"].(object)
	encodedSchema, err := stringifyCompact(schema)
	if err != nil {
		return MemorySnapshot{}, err
	}
	if schema["type"] != "object" || len(encodedSchema) > 16384 {
		return MemorySnapshot{}, plainError("Memory requires a bounded object schema")
	}
	if !hasAssignment {
		filename := env["GH_AW_CLAIM_ASSIGNMENT"]
		if filename == "" {
			return MemorySnapshot{}, plainError("Memory preparation requires the compiler-produced original Claim assignment")
		}
		if assignment, err = readMemoryAssignment(filename); err != nil {
			return MemorySnapshot{}, err
		}
	}
	normalizedAssignment, err := NormalizeAssignment(assignment)
	if err != nil {
		return MemorySnapshot{}, err
	}
	ordered, err := decodeOrdered(message)
	if err != nil {
		return MemorySnapshot{}, err
	}
	normalized, err := NormalizeClaimScope(orderedGeneric(ordered), normalizedAssignment)
	if err != nil {
		return MemorySnapshot{}, err
	}
	memory, present := normalized["memory"]
	if err := assertMemoryData(memory, present, 0); err != nil {
		return MemorySnapshot{}, err
	}
	if err := validateMemoryValue(memory, schema, "memory"); err != nil {
		return MemorySnapshot{}, err
	}
	record, _ := memory.(object)
	if workID, ok := record["work_id"]; ok && workID != assignmentMember(normalizedAssignment)["work_id"] {
		return MemorySnapshot{}, plainError("Memory work_id conflicts with its original Claim")
	}
	orderedMemory, _ := orderedMember(ordered, "memory")
	content, err := jsStringify(orderedMemory)
	if err != nil {
		return MemorySnapshot{}, err
	}
	content += "\n"
	if int64(len(content)) > maxBytes {
		return MemorySnapshot{}, plainError("Memory snapshot exceeds max-bytes")
	}
	memoryLog.Printf("memory.prepare.complete bytes=%d", len(content))
	return MemorySnapshot{Files: []MemoryFile{{Path: filePath, Content: content}}}, nil
}

// MemoryRestoreOptions locate a memory history: a legacy branch (with a fallback
// base commit) plus per-Claim snapshot refs.
type MemoryRestoreOptions struct {
	Repository     string
	RepositoryID   string
	LegacyRef      string
	LegacyBase     string
	SnapshotPrefix string
	File           string
}

const (
	memoryHistoryFileLimit = 1024 * 1024
	memoryHistoryLimit     = 16 * memoryHistoryFileLimit
)

var (
	memoryRevisionPattern = regexp.MustCompile(`^[a-f0-9]{40}(?:[a-f0-9]{24})?$`)
	memorySnapshotSuffix  = regexp.MustCompile(`^[a-f0-9]{64}$`)
	memoryHistoryFile     = regexp.MustCompile(`\.(json|jsonl)$`)
)

func memoryRevision(value any) (string, error) {
	text, ok := value.(string)
	if !ok || !memoryRevisionPattern.MatchString(text) {
		return "", plainError("Memory history requires an exact native commit, tree or blob identity")
	}
	return text, nil
}

// RestoreMemory reads a memory history: the legacy branch's JSON files and every
// Claim snapshot's memory file, each verified against its native blob identity.
func RestoreMemory(ctx context.Context, client GitHub, options MemoryRestoreOptions) (map[string]any, error) {
	owner, name := splitRepository(options.Repository)
	base := "/repos/" + owner + "/" + name
	native, err := restGet(ctx, client, base)
	if err != nil {
		return nil, err
	}
	if native["full_name"] != options.Repository || jsString(native["id"]) != options.RepositoryID {
		return nil, plainError("Memory history repository identity differs from its protected configuration")
	}
	bytesRead := 0
	readTree := func(commit string) ([]object, error) {
		if _, err := memoryRevision(commit); err != nil {
			return nil, err
		}
		data, err := restGet(ctx, client, base+"/git/commits/"+commit)
		if err != nil {
			return nil, err
		}
		if data["sha"] != commit {
			return nil, plainError("Memory history returned a different native commit")
		}
		treeRecord, _ := data["tree"].(object)
		treeSHA, err := memoryRevision(treeRecord["sha"])
		if err != nil {
			return nil, err
		}
		tree, err := restGet(ctx, client, base+"/git/trees/"+treeSHA+"?recursive=1")
		if err != nil {
			return nil, err
		}
		entries, ok := tree["tree"].([]any)
		if tree["sha"] != treeSHA || tree["truncated"] != false || !ok || len(entries) > 4096 {
			return nil, plainError("Memory history requires a complete bounded immutable tree")
		}
		seen := []string{}
		result := []object{}
		for _, value := range entries {
			entry, _ := value.(object)
			entryPath, ok := entry["path"].(string)
			if !ok || strings.HasPrefix(entryPath, "/") || strings.Contains(entryPath, `\`) || slices.ContainsFunc(strings.Split(entryPath, "/"), func(part string) bool {
				return part == "" || part == "." || part == ".." || part == ".git"
			}) || slices.Contains(seen, entryPath) {
				return nil, plainError("Memory history has a malformed or duplicate native path")
			}
			seen = append(seen, entryPath)
			if _, err := memoryRevision(entry["sha"]); err != nil {
				return nil, err
			}
			result = append(result, entry)
		}
		return result, nil
	}
	readBlob := func(entry object) (map[string]any, error) {
		if size, ok := entry["size"]; ok {
			number, isNumber := jsSafeInteger(size)
			if !isNumber || number < 0 || number > memoryHistoryFileLimit {
				return nil, plainError("Memory history file exceeds its protected byte limit")
			}
		}
		sha, _ := entry["sha"].(string)
		data, err := restGet(ctx, client, base+"/git/blobs/"+sha)
		if err != nil {
			return nil, err
		}
		size, sizeOK := jsSafeInteger(data["size"])
		encodedContent, _ := data["content"].(string)
		if data["sha"] != sha || data["encoding"] != "base64" || !sizeOK || size < 0 || size > memoryHistoryFileLimit {
			return nil, plainError("Memory history has an invalid native blob readback")
		}
		encoded := strings.Map(func(r rune) rune {
			if jsWhitespace(r) {
				return -1
			}
			return r
		}, encodedContent)
		decoded, decodeErr := base64.StdEncoding.DecodeString(encoded)
		bytesRead += len(decoded)
		if decodeErr != nil || int64(len(decoded)) != size || base64.StdEncoding.EncodeToString(decoded) != encoded || bytesRead > memoryHistoryLimit {
			return nil, plainError("Memory history exceeds its complete readback byte bound")
		}
		header := []byte(fmt.Sprintf("blob %d\x00", len(decoded)))
		var hash string
		if len(sha) == 64 {
			sum := sha256.Sum256(append(header, decoded...))
			hash = hex.EncodeToString(sum[:])
		} else {
			sum := sha1.Sum(append(header, decoded...))
			hash = hex.EncodeToString(sum[:])
		}
		if hash != sha {
			return nil, plainError("Memory history bytes differ from their immutable native blob identity")
		}
		if !utf8.Valid(decoded) {
			return nil, plainError("Memory history must contain exact UTF-8 JSON")
		}
		content := string(decoded)
		entryPath, _ := entry["path"].(string)
		if strings.HasSuffix(entryPath, ".jsonl") {
			for line := range strings.SplitSeq(content, "\n") {
				line = strings.TrimSuffix(line, "\r")
				if strings.TrimFunc(line, jsWhitespace) == "" {
					continue
				}
				if _, err := decodeStrict([]byte(line)); err != nil {
					return nil, err
				}
			}
		} else if _, err := decodeStrict(decoded); err != nil {
			return nil, err
		}
		return map[string]any{"path": entryPath, "blob": sha, "content": content}, nil
	}
	legacyCommit := options.LegacyBase
	ref, err := restGet(ctx, client, base+"/git/ref/"+options.LegacyRef)
	if err == nil {
		target, _ := ref["object"].(object)
		if ref["ref"] != "refs/"+options.LegacyRef || target["type"] != "commit" {
			return nil, plainError("Legacy memory history has a foreign native ref")
		}
		if legacyCommit, err = memoryRevision(target["sha"]); err != nil {
			return nil, err
		}
	} else if HTTPStatus(err) != http.StatusNotFound {
		return nil, err
	}
	legacyEntries, err := readTree(legacyCommit)
	if err != nil {
		return nil, err
	}
	legacyFiles := []any{}
	for _, entry := range legacyEntries {
		if entryPath, _ := entry["path"].(string); entry["type"] == "blob" && entry["mode"] == "100644" && memoryHistoryFile.MatchString(entryPath) {
			file, err := readBlob(entry)
			if err != nil {
				return nil, err
			}
			legacyFiles = append(legacyFiles, file)
		}
	}
	pages, err := Paginate(ctx, client, base+"/git/matching-refs/"+options.SnapshotPrefix+"?per_page=100", "", 0)
	if err != nil {
		return nil, err
	}
	if len(pages) > 128 {
		return nil, plainError("Memory history requires at most 128 complete Claim snapshots; archive older history before continuing")
	}
	refs := []object{}
	for _, page := range pages {
		value, err := decodeResponseObject(page)
		if err != nil {
			return nil, err
		}
		refs = append(refs, value)
	}
	slices.SortFunc(refs, func(a, b object) int { return strings.Compare(jsString(a["ref"]), jsString(b["ref"])) })
	prefix := "refs/" + options.SnapshotPrefix
	seenRefs := []string{}
	snapshots := []any{}
	for _, ref := range refs {
		name, _ := ref["ref"].(string)
		target, _ := ref["object"].(object)
		if !strings.HasPrefix(name, prefix) || !memorySnapshotSuffix.MatchString(name[len(prefix):]) || target["type"] != "commit" || slices.Contains(seenRefs, name) {
			return nil, plainError("Memory history has a foreign, duplicated or malformed Claim snapshot ref")
		}
		seenRefs = append(seenRefs, name)
		commit, err := memoryRevision(target["sha"])
		if err != nil {
			return nil, err
		}
		entries, err := readTree(commit)
		if err != nil {
			return nil, err
		}
		index := slices.IndexFunc(entries, func(entry object) bool {
			return entry["path"] == options.File && entry["type"] == "blob" && entry["mode"] == "100644"
		})
		if index < 0 {
			return nil, plainError("Claim memory snapshot has no independently readable memory file")
		}
		file, err := readBlob(entries[index])
		if err != nil {
			return nil, err
		}
		content, _ := file["content"].(string)
		memory, err := decodeStrict([]byte(content))
		if err != nil {
			return nil, err
		}
		if _, ok := memory.(object); !ok {
			return nil, plainError("Claim memory snapshot must contain a JSON object")
		}
		snapshots = append(snapshots, map[string]any{"ref": name, "commit": commit, "blob": file["blob"], "memory": memory})
	}
	return map[string]any{"version": 1, "repository": options.Repository, "legacy": map[string]any{"ref": "refs/" + options.LegacyRef, "commit": legacyCommit, "files": legacyFiles}, "snapshots": snapshots}, nil
}
