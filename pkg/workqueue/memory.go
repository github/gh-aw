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
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var memoryLog = logger.New("workqueue:memory")

// maxMemoryAssignmentFileBytes is the snapshot assignment bound plus a newline.
const maxMemoryAssignmentFileBytes = protocol.AssignmentBytes + 16*1024 + 1

// assertMemoryData requires finite JSON data with safe integers only.
func assertMemoryData(value any, present bool, depth int) error {
	if depth > 32 {
		return protocol.PlainError("Memory data exceeds 32 nested levels")
	}
	if !present {
		return protocol.PlainError("Memory must contain finite JSON data only")
	}
	switch value := value.(type) {
	case nil, bool, string:
		return nil
	case json.Number:
		if _, ok := protocol.SafeInteger(value); !ok || string(value) == "-0" {
			return protocol.PlainError("Memory numbers must be safe integers; encode fractional or exact quantities as strings")
		}
		return nil
	case []any:
		if len(value) > 16384 {
			return protocol.PlainError("Memory arrays exceed 16384 members")
		}
		for _, item := range value {
			if err := assertMemoryData(item, true, depth+1); err != nil {
				return err
			}
		}
		return nil
	case object:
		for _, key := range sliceutil.SortedKeys(value) {
			if err := assertMemoryData(value[key], true, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return protocol.PlainError("Memory must contain finite JSON data only")
}

// readMemoryAssignment reads the compiler-produced original assignment file.
func readMemoryAssignment(filename string) (any, error) {
	info, err := os.Lstat(filename)
	if err == nil && (!info.Mode().IsRegular() || fileLinkCount(info) != 1 || info.Size() > maxMemoryAssignmentFileBytes) {
		err = protocol.PlainError("Original assignment is not a bounded regular file")
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(filename)
	}
	if err != nil {
		return nil, protocol.PlainError("Memory preparation requires a readable bounded regular original assignment file")
	}
	if !utf8.Valid(data) {
		return nil, protocol.QueueError("request_invalid", "original Claim assignment must be valid UTF-8")
	}
	return protocol.DecodeStrict(data)
}

// memoryFile is one file of a prepared memory snapshot.
type memoryFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// memorySnapshot is a prepared memory snapshot.
type memorySnapshot struct {
	Files []memoryFile `json:"files"`
}

// prepareMemorySnapshot validates a Claim's memory output against its declarative
// configuration and returns the snapshot file. message is the raw message JSON
// (its member order is the file's); assignment, when hasAssignment is false, is
// read from GH_AW_CLAIM_ASSIGNMENT.
func prepareMemorySnapshot(env map[string]string, message json.RawMessage, configValue any, assignment any, hasAssignment bool) (memorySnapshot, error) {
	memoryLog.Print("memory.prepare.start")
	config, err := protocol.Closed(configValue, []string{"max_bytes", "path", "schema"}, nil, "declarative memory configuration", "ledger_invalid")
	if err != nil {
		return memorySnapshot{}, err
	}
	maxBytes, err := protocol.Integer(config["max_bytes"], 1, 262144, "memory max_bytes")
	if err != nil {
		return memorySnapshot{}, err
	}
	filePath, ok := config["path"].(string)
	if !ok || len(filePath) > 256 || strings.HasPrefix(filePath, "/") || path.Clean(filePath) != filePath || strings.HasPrefix(filePath, "../") || forbiddenPathPattern.MatchString(filePath) ||
		slices.ContainsFunc(strings.Split(filePath, "/"), func(component string) bool { return strings.EqualFold(component, ".git") }) || !strings.HasSuffix(filePath, ".json") {
		return memorySnapshot{}, protocol.PlainError("Memory requires a fixed relative JSON path")
	}
	schema, err := compileMemorySchema(config["schema"])
	if err != nil {
		return memorySnapshot{}, err
	}
	if !hasAssignment {
		filename := env["GH_AW_CLAIM_ASSIGNMENT"]
		if filename == "" {
			return memorySnapshot{}, protocol.PlainError("Memory preparation requires the compiler-produced original Claim assignment")
		}
		if assignment, err = readMemoryAssignment(filename); err != nil {
			return memorySnapshot{}, err
		}
	}
	normalizedAssignment, err := normalizeAssignment(assignment)
	if err != nil {
		return memorySnapshot{}, err
	}
	original, err := protocol.DecodeStrict(message)
	if err != nil {
		return memorySnapshot{}, err
	}
	normalized, err := normalizeClaimScope(original, normalizedAssignment)
	if err != nil {
		return memorySnapshot{}, err
	}
	memory, present := normalized["memory"]
	if err := assertMemoryData(memory, present, 0); err != nil {
		return memorySnapshot{}, err
	}
	if err := validateMemoryValue(memory, schema); err != nil {
		return memorySnapshot{}, err
	}
	record, _ := memory.(object)
	if workID, ok := record["work_id"]; ok && workID != assignmentMember(normalizedAssignment)["work_id"] {
		return memorySnapshot{}, protocol.PlainError("Memory work_id conflicts with its original Claim")
	}
	originalMessage, _ := original.(object)
	encoded, err := protocol.CanonicalGeneric(originalMessage["memory"])
	if err != nil {
		return memorySnapshot{}, err
	}
	content := string(encoded) + "\n"
	if int64(len(content)) > maxBytes {
		return memorySnapshot{}, protocol.PlainError("Memory snapshot exceeds max-bytes")
	}
	memoryLog.Printf("memory.prepare.complete bytes=%d", len(content))
	return memorySnapshot{Files: []memoryFile{{Path: filePath, Content: content}}}, nil
}

// memoryRestoreOptions locate a memory history: a legacy branch (with a fallback
// base commit) plus per-Claim snapshot refs.
type memoryRestoreOptions struct {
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
	memoryHistoryFile = regexp.MustCompile(`\.(json|jsonl)$`)
)

func memoryRevision(value any) (string, error) {
	text, ok := value.(string)
	if !ok || !GitRevisionPattern.MatchString(text) {
		return "", protocol.PlainError("Memory history requires an exact native commit, tree or blob identity")
	}
	return text, nil
}

// restoreMemory reads a memory history: the legacy branch's JSON files and every
// Claim snapshot's memory file, each verified against its native blob identity.
func restoreMemory(ctx context.Context, client gitHub, options memoryRestoreOptions) (map[string]any, error) {
	owner, name := splitRepository(options.Repository)
	base := "/repos/" + owner + "/" + name
	native, err := restGet(ctx, client, base)
	if err != nil {
		return nil, err
	}
	if native["full_name"] != options.Repository || protocol.ScalarText(native["id"]) != options.RepositoryID {
		return nil, protocol.PlainError("Memory history repository identity differs from its protected configuration")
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
			return nil, protocol.PlainError("Memory history returned a different native commit")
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
			return nil, protocol.PlainError("Memory history requires a complete bounded immutable tree")
		}
		seen := []string{}
		result := []object{}
		for _, value := range entries {
			entry, _ := value.(object)
			entryPath, ok := entry["path"].(string)
			if !ok || strings.HasPrefix(entryPath, "/") || strings.Contains(entryPath, `\`) || slices.ContainsFunc(strings.Split(entryPath, "/"), func(part string) bool {
				return part == "" || part == "." || part == ".." || part == ".git"
			}) || slices.Contains(seen, entryPath) {
				return nil, protocol.PlainError("Memory history has a malformed or duplicate native path")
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
			number, isNumber := protocol.SafeInteger(size)
			if !isNumber || number < 0 || number > memoryHistoryFileLimit {
				return nil, protocol.PlainError("Memory history file exceeds its protected byte limit")
			}
		}
		sha, _ := entry["sha"].(string)
		data, err := restGet(ctx, client, base+"/git/blobs/"+sha)
		if err != nil {
			return nil, err
		}
		size, sizeOK := protocol.SafeInteger(data["size"])
		encodedContent, _ := data["content"].(string)
		if data["sha"] != sha || data["encoding"] != "base64" || !sizeOK || size < 0 || size > memoryHistoryFileLimit {
			return nil, protocol.PlainError("Memory history has an invalid native blob readback")
		}
		encoded := strings.Map(func(r rune) rune {
			if protocol.IsSpace(r) {
				return -1
			}
			return r
		}, encodedContent)
		decoded, decodeErr := base64.StdEncoding.DecodeString(encoded)
		bytesRead += len(decoded)
		if decodeErr != nil || int64(len(decoded)) != size || base64.StdEncoding.EncodeToString(decoded) != encoded || bytesRead > memoryHistoryLimit {
			return nil, protocol.PlainError("Memory history exceeds its complete readback byte bound")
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
			return nil, protocol.PlainError("Memory history bytes differ from their immutable native blob identity")
		}
		if !utf8.Valid(decoded) {
			return nil, protocol.PlainError("Memory history must contain exact UTF-8 JSON")
		}
		content := string(decoded)
		entryPath, _ := entry["path"].(string)
		if strings.HasSuffix(entryPath, ".jsonl") {
			for line := range strings.SplitSeq(content, "\n") {
				line = strings.TrimSuffix(line, "\r")
				if protocol.IsBlank(line) {
					continue
				}
				if _, err := protocol.DecodeStrict([]byte(line)); err != nil {
					return nil, err
				}
			}
		} else if _, err := protocol.DecodeStrict(decoded); err != nil {
			return nil, err
		}
		return map[string]any{"path": entryPath, "blob": sha, "content": content}, nil
	}
	legacyCommit := options.LegacyBase
	ref, err := restGet(ctx, client, base+"/git/ref/"+options.LegacyRef)
	if err == nil {
		target, _ := ref["object"].(object)
		if ref["ref"] != "refs/"+options.LegacyRef || target["type"] != "commit" {
			return nil, protocol.PlainError("Legacy memory history has a foreign native ref")
		}
		if legacyCommit, err = memoryRevision(target["sha"]); err != nil {
			return nil, err
		}
	} else if httpStatus(err) != http.StatusNotFound {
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
	pages, err := paginate(ctx, client, base+"/git/matching-refs/"+options.SnapshotPrefix+"?per_page=100", "", 0)
	if err != nil {
		return nil, err
	}
	if len(pages) > 128 {
		return nil, protocol.PlainError("Memory history requires at most 128 complete Claim snapshots; archive older history before continuing")
	}
	refs := []object{}
	for _, page := range pages {
		value, err := decodeResponseObject(page)
		if err != nil {
			return nil, err
		}
		refs = append(refs, value)
	}
	slices.SortFunc(refs, func(a, b object) int {
		return strings.Compare(protocol.MemberString(a, "ref"), protocol.MemberString(b, "ref"))
	})
	prefix := "refs/" + options.SnapshotPrefix
	seenRefs := []string{}
	snapshots := []any{}
	for _, ref := range refs {
		name, _ := ref["ref"].(string)
		target, _ := ref["object"].(object)
		if !strings.HasPrefix(name, prefix) || !protocol.Sha256HexPattern.MatchString(name[len(prefix):]) || target["type"] != "commit" || slices.Contains(seenRefs, name) {
			return nil, protocol.PlainError("Memory history has a foreign, duplicated or malformed Claim snapshot ref")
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
			return nil, protocol.PlainError("Claim memory snapshot has no independently readable memory file")
		}
		file, err := readBlob(entries[index])
		if err != nil {
			return nil, err
		}
		content, _ := file["content"].(string)
		memory, err := protocol.DecodeStrict([]byte(content))
		if err != nil {
			return nil, err
		}
		if _, ok := memory.(object); !ok {
			return nil, protocol.PlainError("Claim memory snapshot must contain a JSON object")
		}
		snapshots = append(snapshots, map[string]any{"ref": name, "commit": commit, "blob": file["blob"], "memory": memory})
	}
	return map[string]any{"version": 1, "repository": options.Repository, "legacy": map[string]any{"ref": "refs/" + options.LegacyRef, "commit": legacyCommit, "files": legacyFiles}, "snapshots": snapshots}, nil
}
