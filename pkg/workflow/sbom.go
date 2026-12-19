package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/bom"
	"go.yaml.in/yaml/v3"
)

// SBOMWorkflowHash returns the authored workflow body binding recorded in the lock.
// The exact lock digest additionally binds the body and all generated instructions.
func SBOMWorkflowHash(lock []byte) string {
	metadata, _, err := ExtractMetadataFromLockFile(string(lock))
	if err != nil || metadata == nil {
		return ""
	}
	return metadata.BodyHash
}

// ExportSBOM inventories only the supplied lock bytes. It never reads a checkout,
// resolves mutable references, or substitutes versions from the current compiler.
// This makes historical regeneration identical to compile-time export.
func ExportSBOM(lock []byte, name string) ([]byte, error) {
	input, err := collectSBOM(lock, name)
	if err != nil {
		return nil, err
	}
	return bom.Export(input)
}

func collectSBOM(lock []byte, name string) (bom.Input, error) {
	input := bom.Input{
		Name: name, Kind: "sbom", LockSHA256: bom.LockHash(lock),
		Missing: []string{
			"action transitive dependencies are not resolved",
			"container package inventories are not available",
			"script-installed and runtime-resolved dependencies may be incomplete",
			"import content digests and complete recursive import graph are not available",
		},
	}
	text := string(lock)
	metadata, _, err := ExtractMetadataFromLockFile(text)
	if err != nil {
		return input, err
	}
	if metadata != nil {
		input.WorkflowHash = metadata.BodyHash
		input.CompilerVersion = metadata.CompilerVersion
		input.Entries = append(input.Entries, bom.Entry{
			Type: "application", Name: "gh-aw", Version: metadata.CompilerVersion,
			Kind: "compiler", State: sbomVersionState(metadata.CompilerVersion),
		})
		if metadata.BodyHash != "" {
			input.Entries = append(input.Entries, bom.Entry{
				Type: "file", Name: "workflow-markdown-body", Kind: "workflow-body", State: "declared",
				Hashes: map[string]string{"SHA-256": metadata.BodyHash},
			})
		}
		for engine, version := range metadata.EngineVersions {
			input.Entries = append(input.Entries, bom.Entry{
				Type: "application", Name: engine, Version: version, Kind: "engine", State: sbomVersionState(version),
			})
		}
		for _, model := range []string{metadata.AgentModel, metadata.DetectionAgentModel} {
			if model != "" {
				input.Entries = append(input.Entries, bom.Entry{
					Type: "machine-learning-model", Name: model, Kind: "model", State: sbomVersionState(model),
				})
			}
		}
		if metadata.AgentID != "" && metadata.EngineVersions[metadata.AgentID] == "" {
			input.Entries = append(input.Entries, bom.Entry{Type: "application", Name: metadata.AgentID, Kind: "engine", State: "unresolved"})
		}
	} else {
		input.Missing = append(input.Missing, "compiler and engine lock metadata are not available")
	}
	manifest, err := lockmanifest.Extract(text)
	if err != nil {
		return input, err
	}
	if manifest == nil {
		input.Missing = append(input.Missing, "compiled dependency manifest is not available")
	} else if err := collectSBOMManifest(&input, manifest); err != nil {
		return input, err
	}
	collectSBOMImports(&input, text)
	var document yaml.Node
	if err := yaml.Unmarshal(lock, &document); err != nil {
		return input, fmt.Errorf("parse workflow lock for SBOM: %w", err)
	}
	collectSBOMYAML(&input, &document)
	if err := collectSBOMMetadata(&input, text); err != nil {
		return input, err
	}
	input.Entries = mergeSBOMEntries(input.Entries)
	return input, nil
}

func mergeSBOMEntries(entries []bom.Entry) []bom.Entry {
	indexes := make(map[string]int)
	var merged []bom.Entry
	for _, entry := range entries {
		key := entry.Type + "\x00" + entry.Kind + "\x00" + entry.Name + "\x00" + entry.Version + "\x00" + entry.State + "\x00" + entry.Properties["gh-aw:ecosystem"]
		if index, exists := indexes[key]; exists {
			merged[index].Endpoints = append(merged[index].Endpoints, entry.Endpoints...)
			slices.Sort(merged[index].Endpoints)
			merged[index].Endpoints = slices.Compact(merged[index].Endpoints)
			for key, value := range entry.Properties {
				if merged[index].Properties == nil {
					merged[index].Properties = make(map[string]string)
				}
				merged[index].Properties[key] = value
			}
			for key, value := range entry.Hashes {
				if merged[index].Hashes == nil {
					merged[index].Hashes = make(map[string]string)
				}
				merged[index].Hashes[key] = value
			}
			continue
		}
		indexes[key] = len(merged)
		merged = append(merged, entry)
	}
	return merged
}

func collectSBOMManifest(input *bom.Input, manifest *lockmanifest.Manifest) error {
	for _, action := range manifest.Actions {
		entry := sbomReference(action.Repo+"@"+action.SHA, "action", "application")
		if action.Version != "" {
			entry.Properties = map[string]string{"gh-aw:declared-version": action.Version}
		}
		input.Entries = append(input.Entries, entry)
	}
	for _, failure := range manifest.ResolutionFailures {
		input.Entries = append(input.Entries, bom.Entry{
			Type: "application", Name: failure.Repo, Version: failure.Ref, Kind: "action", State: "unresolved",
		})
	}
	for _, container := range manifest.Containers {
		ref := container.PinnedImage
		if ref == "" {
			ref = container.Image
		}
		input.Entries = append(input.Entries, sbomContainer(ref))
	}
	for _, spec := range manifest.Skills {
		input.Entries = append(input.Entries, sbomReference(spec, "skill", "file"))
	}
	for _, spec := range manifest.Plugins {
		input.Entries = append(input.Entries, sbomReference(spec, "plugin", "library"))
	}
	for _, server := range manifest.MCPServers {
		properties := map[string]string{
			"gh-aw:tool-count": strconv.Itoa(len(server.Tools)),
		}
		if len(server.Tools) > 0 {
			tools, err := redactedMCPTools(server.Tools)
			if err != nil {
				return fmt.Errorf("redact SBOM tools for MCP server: %w", err)
			}
			encodedTools, err := json.Marshal(tools)
			if err != nil {
				return fmt.Errorf("encode SBOM tools for MCP server: %w", err)
			}
			properties["gh-aw:tools"] = string(encodedTools)
		}
		entry := sbomReference(server.Name, "mcp-server", "service")
		entry.Properties = properties
		input.Entries = append(input.Entries, entry)
	}
	return nil
}

const maxSBOMMCPToolNameBytes = 256

func redactedMCPTools(tools []string) ([]string, error) {
	hashes := make([]string, 0, len(tools))
	for _, tool := range tools {
		normalized := strings.TrimSpace(tool)
		if len(normalized) > maxSBOMMCPToolNameBytes {
			return nil, fmt.Errorf("MCP tool name exceeds %d bytes", maxSBOMMCPToolNameBytes)
		}
		hashes = append(hashes, hashToolName(normalized))
	}
	slices.Sort(hashes)
	return hashes, nil
}

func hashToolName(tool string) string {
	hash := sha256.Sum256([]byte(tool))
	return hex.EncodeToString(hash[:])
}

func sbomVersionState(version string) string {
	if version == "" || strings.Contains(version, "${{") {
		return "unresolved"
	}
	return "declared"
}

func sbomReference(ref, kind, componentType string) bom.Entry {
	if strings.HasPrefix(ref, "docker://") {
		return sbomContainer(ref)
	}
	if parsed, err := url.Parse(ref); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin := parsed.Scheme + "://" + parsed.Host
		entry := bom.Entry{Type: componentType, Name: origin, Kind: kind, State: "unresolved"}
		if componentType == "service" && (parsed.Scheme == "http" || parsed.Scheme == "https") {
			entry.Endpoints = []string{origin}
		}
		return entry
	}
	name, version, found := ref, "", false
	if at := strings.LastIndex(ref, "@"); at > 0 {
		name, version, found = ref[:at], ref[at+1:], true
	}
	state := sbomVersionState(version)
	if !found || strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") {
		state = "unresolved"
	}
	return bom.Entry{Type: componentType, Name: name, Version: version, Kind: kind, State: state}
}

func sbomContainer(ref string) bom.Entry {
	ref = strings.TrimPrefix(ref, "docker://")
	if !sbomContainerReference.MatchString(ref) {
		return bom.Entry{Type: "container", Name: "unresolved-container-reference", Kind: "container", State: "unresolved"}
	}
	name, digest, pinned := strings.Cut(ref, "@sha256:")
	entry := bom.Entry{Type: "container", Name: name, Kind: "container", State: "unresolved"}
	if pinned {
		entry.Version = "sha256:" + digest
		entry.State = "declared"
		if sbomSHA256.MatchString(digest) {
			entry.Hashes = map[string]string{"SHA-256": digest}
		}
	} else if colon := strings.LastIndex(name, ":"); colon > strings.LastIndex(name, "/") {
		entry.Name, entry.Version = name[:colon], name[colon+1:]
	}
	return entry
}

var sbomSHA256 = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
var sbomContainerReference = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*(?:@sha256:[a-fA-F0-9]{64})?$`)

func collectSBOMImports(input *bom.Input, lock string) {
	kind := ""
	for line := range strings.SplitSeq(lock, "\n") {
		if !strings.HasPrefix(line, "#") && strings.TrimSpace(line) != "" {
			break
		}
		switch line {
		case "#   Imports:":
			kind = "import"
		case "#   Includes:":
			kind = "include"
		default:
			if kind != "" && strings.HasPrefix(line, "#     - ") {
				input.Entries = append(input.Entries, sbomReference(strings.TrimPrefix(line, "#     - "), kind, "file"))
			} else {
				kind = ""
			}
		}
	}
}
