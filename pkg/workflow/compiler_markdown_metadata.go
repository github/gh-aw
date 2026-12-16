package workflow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
)

type GHAWMarkdownMetadataRecord struct {
	SHA256     string            `json:"sha256"`
	Kind       string            `json:"kind"`
	Value      json.RawMessage   `json:"value"`
	References map[string]string `json:"references,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type GHAWMarkdownMetadata struct {
	Version int                          `json:"version"`
	Records []GHAWMarkdownMetadataRecord `json:"records"`
}

// collectMarkdownMetadata records author syntax before expression substitution.
// The source is an exact lookup key, so stale repository files cannot acquire
// metadata by matching only a name or path.
func (c *Compiler) collectMarkdownMetadata(data *WorkflowData) *GHAWMarkdownMetadata {
	full, _ := c.collectMarkdownMetadataCatalogs(data)
	return full
}

// collectMarkdownMetadataCatalogs scans workflow content once and returns the
// full catalog and the workflow-only catalog. The workflow-only catalog omits
// repository agents that the workflow does not reference; they live in the
// checkout and its compiled lock headers.
func (c *Compiler) collectMarkdownMetadataCatalogs(data *WorkflowData) (full, workflow *GHAWMarkdownMetadata) {
	records := map[string]GHAWMarkdownMetadataRecord{}
	includeInlineSkillDescriptions := data.Engine != nil && data.Engine.ID == "pi"
	scan := func(content, documentKind string) {
		scanMarkdownMetadata(records, content, documentKind, includeInlineSkillDescriptions)
	}
	scan(data.Document.RawMarkdown, "workflow")
	for _, content := range []string{data.Prompt.MarkdownContent, data.Prompt.MainWorkflowMarkdown, data.Prompt.ImportedMarkdown} {
		scan(content, "artifact")
	}
	for _, content := range c.compileState.compiledPromptMarkdown {
		scan(content, "artifact")
	}
	for _, agent := range data.SubAgents {
		scan(agent.Content, "artifact")
	}
	root := markdownMetadataRoot(c.markdownPath)
	scanRuntimeImportMetadata(&c.workflowReads, root, data, c.compileState.compiledPromptMarkdown, scan)
	scanImportedDocumentMetadata(&c.workflowReads, root, c.markdownPath, data, scan)
	workflow = sortedMarkdownMetadata(records)
	// Records are keyed by kind and digest and the first entry wins, so adding
	// repository records afterwards matches a single combined scan.
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	scanRepositoryArtifactMetadata(ctx, &c.workflowReads, root, scan)
	return sortedMarkdownMetadata(records), workflow
}

func sortedMarkdownMetadata(records map[string]GHAWMarkdownMetadataRecord) *GHAWMarkdownMetadata {
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := &GHAWMarkdownMetadata{Version: 2, Records: make([]GHAWMarkdownMetadataRecord, 0, len(keys))}
	for _, key := range keys {
		result.Records = append(result.Records, records[key])
	}
	return result
}

func addMarkdownMetadataRecord(records map[string]GHAWMarkdownMetadataRecord, source, kind string) {
	source = strings.ReplaceAll(source, "\r\n", "\n")
	hash := sha256.Sum256([]byte(source))
	digest := hex.EncodeToString(hash[:])
	key := kind + ":" + digest
	if _, exists := records[key]; exists {
		return
	}
	var value any
	var err error
	if kind == "artifact" {
		value, err = parser.CompileAgentMetadata(source)
	} else {
		value, err = parser.CompileMarkdownMetadata(source)
	}
	encoded, encodeErr := json.Marshal(value)
	record := GHAWMarkdownMetadataRecord{SHA256: digest, Kind: kind, Value: encoded}
	if err != nil {
		record.Error = err.Error()
	} else if encodeErr != nil {
		record.Error = "Markdown metadata is not JSON-compatible"
	}
	records[key] = record
}

func scanMarkdownMetadata(records map[string]GHAWMarkdownMetadataRecord, content, documentKind string, includeInlineSkillDescriptions bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	for _, block := range parser.ExtractMarkdownMetadataBlocks(content) {
		if block.Skill {
			if includeInlineSkillDescriptions && block.Error == "" {
				addInlineSkillDescription(records, block.Source)
			}
			continue
		}
		if block.Document && documentKind == "skill" {
			continue
		}
		if block.Document && documentKind == "workflow" {
			continue
		}
		kind := "artifact"
		if block.Document {
			kind = documentKind
		}
		addMarkdownMetadataRecord(records, block.Source, kind)
		if block.Error != "" {
			hash := sha256.Sum256([]byte(block.Source))
			key := kind + ":" + hex.EncodeToString(hash[:])
			record := records[key]
			record.Error = block.Error
			records[key] = record
		}
	}
}

func addInlineSkillDescription(records map[string]GHAWMarkdownMetadataRecord, source string) {
	// Separate skill projections from agent records even for identical frontmatter.
	hash := sha256.Sum256([]byte("inline-skill\x00" + source))
	digest := hex.EncodeToString(hash[:])
	key := "artifact:" + digest
	if _, exists := records[key]; exists {
		return
	}
	value, err := parser.CompileMarkdownMetadata(source)
	if err != nil {
		return
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return
	}
	description, ok := fields["description"].(string)
	if !ok || strings.TrimSpace(description) == "" {
		return
	}
	encoded, _ := json.Marshal(map[string]string{"skill_description": description}) //nolint:jsonmarshalignoredeerror // A string-only map cannot fail.
	records[key] = GHAWMarkdownMetadataRecord{SHA256: digest, Kind: "artifact", Value: encoded}
}

func markdownMetadataRoot(markdownPath string) string {
	root := filepath.Dir(markdownPath)
	if root == "." || root == "" {
		if cwd, err := os.Getwd(); err == nil {
			root = cwd
		} else {
			workflowLog.Printf("Cannot resolve Markdown metadata working directory: %v", err)
		}
	}
	sourceRoot := root
	for {
		if info, err := os.Stat(filepath.Join(root, constants.GithubDir)); err == nil && info.IsDir() {
			break
		}
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			root = sourceRoot
			break
		}
		root = parent
	}
	return root
}

func scanRuntimeImportMetadata(reads *workflowReadRecorder, root string, data *WorkflowData, compiledPrompts []string, scan func(string, string)) {
	var scanRuntimeImports func(string)
	seenImports := map[string]struct{}{}
	scanRuntimeImports = func(content string) {
		for _, ref := range extractRuntimeImportReferences(removeXMLComments(content)) {
			for _, candidate := range runtimeImportAnalysisCandidatePaths(ref.importPath, root) {
				key := fmt.Sprintf("%s:%d-%d", candidate, ref.startLine, ref.endLine)
				if _, seen := seenImports[key]; seen || !runtimeImportAnalysisRealPathAllowed(reads, candidate, root) {
					continue
				}
				raw, err := parser.ReadFile(candidate)
				if err != nil {
					workflowLog.Printf("Skipping unavailable runtime-import metadata %s: %v", candidate, err)
					continue
				}
				seenImports[key] = struct{}{}
				imported := string(raw)
				if ref.startLine > 0 || ref.endLine > 0 {
					imported = applyRuntimeImportLineRangeForAnalysis(imported, ref.startLine, ref.endLine)
				}
				relative, err := filepath.Rel(root, candidate)
				if err != nil {
					workflowLog.Printf("Cannot resolve runtime-import metadata path %s: %v", candidate, err)
					continue
				}
				slash := strings.TrimPrefix(filepath.ToSlash(relative), constants.GithubDir)
				kind := "workflow"
				if strings.HasPrefix(slash, "agents/") || strings.Contains(slash, "/agents/") {
					kind = "artifact"
				} else if strings.HasPrefix(slash, "skills/") || strings.Contains(slash, "/skills/") || filepath.Base(slash) == "SKILL.md" {
					kind = "skill"
				}
				scan(imported, kind)
				scanRuntimeImports(imported)
				break
			}
		}
	}
	for _, content := range append([]string{data.Document.RawMarkdown, data.Prompt.MarkdownContent, data.Prompt.MainWorkflowMarkdown, data.Prompt.ImportedMarkdown}, compiledPrompts...) {
		scanRuntimeImports(content)
	}
}

func scanImportedDocumentMetadata(reads *workflowReadRecorder, root, markdownPath string, data *WorkflowData, scan func(string, string)) {
	for file, content := range data.Document.ImportedMetadataDocuments {
		kind := "workflow"
		if strings.Contains(filepath.ToSlash(file), "/agents/") {
			kind = "artifact"
		} else if strings.Contains(filepath.ToSlash(file), "/skills/") || strings.HasSuffix(file, "SKILL.md") {
			kind = "skill"
		}
		scan(content, kind)
	}
	for _, imported := range append(append([]string{}, data.Document.ImportedFiles...), data.Prompt.ImportPaths...) {
		imported, _, _ = strings.Cut(imported, "#")
		candidates := []string{filepath.Join(root, imported), filepath.Join(filepath.Dir(markdownPath), imported)}
		if filepath.IsAbs(imported) {
			candidates = []string{imported}
		}
		for _, file := range candidates {
			if !runtimeImportAnalysisRealPathAllowed(reads, file, root) {
				continue
			}
			if content, err := os.ReadFile(file); err == nil {
				kind := "workflow"
				if strings.Contains(filepath.ToSlash(file), "/agents/") {
					kind = "artifact"
				} else if strings.Contains(filepath.ToSlash(file), "/skills/") || strings.HasSuffix(file, "SKILL.md") {
					kind = "skill"
				}
				scan(string(content), kind)
				break
			} else {
				workflowLog.Printf("Skipping unavailable imported Markdown metadata %s: %v", file, err)
			}
		}
	}
}

func scanRepositoryArtifactMetadata(ctx context.Context, reads *workflowReadRecorder, root string, scan func(string, string)) {
	directories := []string{activationSymlinkAgentDir, ".agents/agents", ".claude/agents", ".codex/agents", ".gemini/agents", ".pi/agents"}
	var files []string
	for _, directory := range directories {
		err := filepath.WalkDir(filepath.Join(root, directory), func(file string, entry fs.DirEntry, entryErr error) error {
			if entryErr != nil {
				if !errors.Is(entryErr, fs.ErrNotExist) {
					workflowLog.Printf("Skipping unavailable artifact metadata path %s: %v", file, entryErr)
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" || entry.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(entry.Name(), ".md") {
				files = append(files, file)
			}
			return nil
		})
		if err != nil {
			workflowLog.Printf("Cannot scan artifact metadata directory %s: %v", directory, err)
		}
	}
	ignored := ignoredArtifactPaths(ctx, root, files)
	for _, file := range files {
		if _, ok := ignored[file]; ok {
			continue
		}
		reads.recordPath(file)
		if content, err := os.ReadFile(file); err == nil {
			scan(string(content), "artifact")
		} else {
			workflowLog.Printf("Skipping unreadable artifact metadata %s: %v", file, err)
		}
	}
}

func ignoredArtifactPaths(ctx context.Context, root string, files []string) map[string]struct{} {
	ignored := make(map[string]struct{})
	if len(files) == 0 {
		return ignored
	}
	var input bytes.Buffer
	paths := make(map[string]string, len(files))
	for _, file := range files {
		relative, err := filepath.Rel(root, file)
		if err != nil {
			workflowLog.Printf("Cannot resolve artifact metadata path %s: %v", file, err)
			continue
		}
		relative = filepath.ToSlash(relative)
		paths[relative] = file
		input.WriteString(relative)
		input.WriteByte(0)
	}
	// Keep the Git check cancellable with the compiler so it cannot outlive a canceled compilation.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = &input
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() != 1 {
				workflowLog.Printf("Cannot check ignored artifact metadata paths in %s: %v: %s", root, err, exitErr.Stderr)
				return ignored
			}
		} else {
			workflowLog.Printf("Cannot check ignored artifact metadata paths in %s: %v", root, err)
			return ignored
		}
	}
	for path := range bytes.SplitSeq(output, []byte{0}) {
		if file, ok := paths[string(path)]; ok {
			ignored[file] = struct{}{}
		}
	}
	return ignored
}
