package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
)

const sbomEntryHeader = "# gh-aw-sbom-entry: "

// WithSBOMMetadata records allowlisted effective compiler dependencies only when
// SBOM export is requested. No environment, headers, or arbitrary arguments are
// copied. The resulting exact lock is sufficient for historical regeneration.
func WithSBOMMetadata(lock []byte, data *WorkflowData, result *CompileResult) ([]byte, error) {
	if data == nil && result == nil {
		return lock, nil
	}
	input := bom.Input{}
	if data != nil {
		for _, spec := range data.Document.ImportedFiles {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "import", "file"))
		}
		for _, spec := range data.Document.IncludedFiles {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "include", "file"))
		}
		for _, spec := range data.Document.RepositoryImports {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(spec), "repository-import", "file"))
		}
		if data.Document.AgentImportSpec != "" {
			input.Entries = append(input.Entries, sbomReference(sbomLogicalImport(data.Document.AgentImportSpec), "agent-import", "file"))
		}
		for _, source := range []map[string]any{data.Tools.MCPConnectionTools(), data.Tools.MCPServerDeclarations()} {
			for name, raw := range source {
				config, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if nested, ok := config["mcp"].(map[string]any); ok {
					config = nested
				}
				collectSBOMMCPMetadata(&input, name, config)
			}
		}
	}
	if result != nil {
		if result.CompiledVersion != "" {
			input.Entries = append(input.Entries, bom.Entry{
				Type: "application", Name: "gh-aw", Version: result.CompiledVersion, Kind: "compiler", State: "declared",
			})
		}
		for _, requirement := range result.RuntimeRequirements {
			if requirement.Runtime == nil {
				continue
			}
			version := requirement.Version
			if version == "" {
				version = requirement.Runtime.DefaultVersion
			}
			input.Entries = append(input.Entries, bom.Entry{
				Type: "platform", Name: requirement.Runtime.ID, Version: version, Kind: "runtime", State: sbomVersionState(version),
			})
		}
	}
	var headers []string
	for _, entry := range mergeSBOMEntries(input.Entries) {
		encoded, err := json.Marshal(entry)
		if err != nil {
			return nil, fmt.Errorf("encode workflow SBOM metadata: %w", err)
		}
		headers = append(headers, sbomEntryHeader+string(encoded))
	}
	slices.Sort(headers)
	headers = slices.Compact(headers)
	// Replacing rather than accumulating headers keeps repeated export stable.
	var clean bytes.Buffer
	inHeader := true
	for line := range bytes.SplitAfterSeq(lock, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("#")) && len(bytes.TrimSpace(line)) != 0 {
			inHeader = false
		}
		if !inHeader || !bytes.HasPrefix(line, []byte(sbomEntryHeader)) {
			clean.Write(line)
		}
	}
	content := clean.Bytes()
	offset := 0
	for line := range bytes.SplitAfterSeq(content, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("# gh-aw-metadata:")) &&
			!bytes.HasPrefix(line, []byte("# frontmatter-hash:")) &&
			!bytes.HasPrefix(line, []byte("# gh-aw-manifest:")) {
			break
		}
		offset += len(line)
	}
	if len(headers) == 0 {
		return content, nil
	}
	var output bytes.Buffer
	output.Write(content[:offset])
	if offset > 0 && content[offset-1] != '\n' {
		output.WriteByte('\n')
	}
	for _, header := range headers {
		output.WriteString(header)
		output.WriteByte('\n')
	}
	output.Write(content[offset:])
	return output.Bytes(), nil
}

func sbomLogicalImport(spec string) string {
	spec = filepath.ToSlash(spec)
	if filepath.IsAbs(spec) {
		return path.Base(spec)
	}
	return spec
}

func collectSBOMMCPMetadata(input *bom.Input, name string, config map[string]any) {
	if endpoint, ok := config["url"].(string); ok {
		if parsed, err := url.Parse(endpoint); err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") {
			origin := parsed.Scheme + "://" + parsed.Host
			entry := sbomReference(name, "mcp-server", "service")
			entry.Endpoints = []string{origin}
			input.Entries = append(input.Entries, entry)
		}
	}
	for _, key := range []string{"container", "image"} {
		if image, ok := config[key].(string); ok && !strings.ContainsAny(image, "?${ \t\n") {
			input.Entries = append(input.Entries, sbomContainer(image))
		}
	}
	command, _ := config["command"].(string)
	if command != "npx" && command != "uvx" {
		return
	}
	var args []string
	switch raw := config["args"].(type) {
	case []string:
		args = raw
	case []any:
		for _, value := range raw {
			if arg, ok := value.(string); ok {
				args = append(args, arg)
			}
		}
	}
	for _, arg := range args {
		if arg == "-y" || arg == "--yes" {
			continue
		}
		collectSBOMPackages(input, command+" "+arg)
		break
	}
}

func collectSBOMMetadata(input *bom.Input, lock string) error {
	for line := range strings.SplitSeq(lock, "\n") {
		if !strings.HasPrefix(line, "#") && strings.TrimSpace(line) != "" {
			break
		}
		if raw, found := strings.CutPrefix(line, sbomEntryHeader); found {
			var entry bom.Entry
			if err := json.Unmarshal([]byte(raw), &entry); err != nil {
				return fmt.Errorf("parse workflow SBOM metadata: %w", err)
			}
			input.Entries = append(input.Entries, entry)
			if entry.Kind == "compiler" && entry.Name == "gh-aw" && input.CompilerVersion == "" {
				input.CompilerVersion = entry.Version
			}
		}
	}
	return nil
}
