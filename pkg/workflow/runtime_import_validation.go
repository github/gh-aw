// This file provides validation for runtime-import file paths and their expressions.
//
// # Runtime Import Validation
//
// This file validates runtime-import file references in workflow markdown:
// - Extracts file paths from {{#runtime-import}} macros
// - Validates that imported files contain only allowed expressions
//
// # Validation Functions
//
//   - extractRuntimeImportReferences() - Extracts file paths and expressions from {{#runtime-import}} macros
//   - validateRuntimeImportFiles() - Validates expressions in all runtime-import files
//
// The conditions package owns expression syntax and allowlist validation.

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var expressionValidationLog = logger.New("workflow:expression_safety_validation")

// Local imported files are author sources and use the main prompt's allowlist.
func validateRuntimeImportExpressionSafety(markdownContent string) error {
	return wrapConditionValidationError(conditions.ValidateExpressionSafety(removeXMLComments(markdownContent)))
}

// runtimeImportMacroRe matches {{#runtime-import filepath}}, {{#runtime-import? filepath}},
// and deprecated body-level {{#import}} forms normalized by the runtime.
var runtimeImportMacroRe = regexp.MustCompile(`\{\{#(?:runtime-import|import)\??(?:[ \t]+|[ \t]*:[ \t]*)((?:\$\{\{[^{}]*\}\}|\$\{[^{}]*\}|[^{}])+?)\}\}`)

// lineRangeRe matches a line range suffix of the form "digits-digits" (e.g., "10-20").
var lineRangeRe = regexp.MustCompile(`^\d+-\d+$`)

var runtimeImportNonLocalPattern = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:|^[/\\]{2}`)

type runtimeImportReference struct {
	importPath string
	startLine  int
	endLine    int
}

func extractRuntimeImportReferences(markdownContent string) []runtimeImportReference {
	if markdownContent == "" {
		return nil
	}

	var refs []runtimeImportReference
	seen := make(map[string]struct {
	})

	matches := runtimeImportMacroRe.FindAllStringSubmatch(removeXMLComments(markdownContent), -1)

	for _, match := range matches {
		if len(match) > 1 {
			//nolint:uncheckedsliceindex // The preceding guard requires the captured target.
			pathWithRange := strings.TrimSpace(match[1])

			// Skip macros with empty or whitespace-only targets
			if pathWithRange == "" {
				expressionValidationLog.Print("Skipping runtime-import macro with empty target")
				continue
			}

			// Remove line range if present (e.g., "file.md:10-20" -> "file.md")
			importPath := pathWithRange
			startLine := 0
			endLine := 0
			if colonIdx := strings.Index(pathWithRange, ":"); colonIdx > 0 {
				// Check if what follows colon looks like a line range (digits-digits)
				afterColon := pathWithRange[colonIdx+1:]
				if lineRangeRe.MatchString(afterColon) {
					importPath = pathWithRange[:colonIdx]
					rangeParts := strings.SplitN(afterColon, "-", 2)
					//nolint:uncheckedsliceindex // The line-range regex requires two numeric parts.
					fmt.Sscanf(rangeParts[0], "%d", &startLine)
					//nolint:uncheckedsliceindex // The line-range regex requires two numeric parts.
					fmt.Sscanf(rangeParts[1], "%d", &endLine)
				}
			}

			ref := runtimeImportReference{importPath: importPath, startLine: startLine, endLine: endLine}

			key := fmt.Sprintf("%s:%d-%d", ref.importPath, ref.startLine, ref.endLine)
			if !setutil.Contains(seen, key) {
				refs = append(refs, ref)
				seen[key] = struct {
				}{}
			}
		}
	}

	return refs
}

func resolveRuntimeImportValidationPath(filePath, workspaceDir string) (string, string, string, bool) {
	normalizedPath := strings.TrimLeft(filePath, "/")
	baseFolder := filepath.Join(workspaceDir, strings.TrimSuffix(constants.GithubDir, "/"))
	if strings.HasPrefix(normalizedPath, ".agents/") || strings.HasPrefix(normalizedPath, ".agents\\") {
		baseFolder = filepath.Join(workspaceDir, ".agents")
		normalizedPath = normalizedPath[8:]
	} else if strings.HasPrefix(normalizedPath, constants.GithubDir) {
		normalizedPath = normalizedPath[len(constants.GithubDir):] // Remove ".github/"
	} else if strings.HasPrefix(normalizedPath, ".github\\") {
		normalizedPath = normalizedPath[8:] // Remove ".github\" (Windows)
	}
	if strings.HasPrefix(normalizedPath, "./") {
		normalizedPath = normalizedPath[2:] // Remove "./"
	} else if strings.HasPrefix(normalizedPath, ".\\") {
		normalizedPath = normalizedPath[2:] // Remove ".\" (Windows)
	}

	absolutePath := filepath.Join(baseFolder, normalizedPath)
	normalizedBaseFolder := filepath.Clean(baseFolder)
	normalizedAbsolutePath := filepath.Clean(absolutePath)
	relativePath, err := filepath.Rel(normalizedBaseFolder, normalizedAbsolutePath)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) || filepath.IsAbs(relativePath) {
		return absolutePath, relativePath, baseFolder, false
	}
	return absolutePath, relativePath, baseFolder, true
}

type runtimeImportValidationResult struct {
	validationErrors []string
	subAgentWarnings []string
}

// validateRuntimeImportFiles validates expressions in all runtime-import files at compile time.
// This catches expression errors early, before the workflow runs.
// workspaceDir should be the root of the repository (containing .github folder).
// It returns any best-effort sub-agent frontmatter warnings and a non-nil error for fatal
// expression validation failures.
func validateRuntimeImportFiles(reads *workflowReadRecorder, markdownContent string, workspaceDir string) ([]string, error) {
	expressionValidationLog.Print("Validating runtime-import files")

	refs := extractRuntimeImportReferences(markdownContent)
	if len(refs) == 0 {
		expressionValidationLog.Print("No runtime-import files to validate")
		return nil, nil
	}

	expressionValidationLog.Printf("Found %d runtime-import file(s) to validate", len(refs))

	result := runtimeImportValidationResult{}
	seen := map[string]struct{}{}
	for _, ref := range refs {
		validateRuntimeImportFileReference(reads, ref.importPath, workspaceDir, seen, &result)
	}

	if len(result.validationErrors) > 0 {
		expressionValidationLog.Printf("Runtime-import validation failed: %d file(s) with errors", len(result.validationErrors))
		return result.subAgentWarnings, newRuntimeImportValidationError(result.validationErrors)
	}

	expressionValidationLog.Print("All runtime-import files validated successfully")
	return result.subAgentWarnings, nil
}

func validateRuntimeImportFileReference(reads *workflowReadRecorder, filePath, workspaceDir string, seen map[string]struct{}, result *runtimeImportValidationResult) {
	repoRootPath := strings.TrimLeft(filePath, "/")
	isRepoRootPath := strings.HasPrefix(filePath, "/") && (strings.HasPrefix(repoRootPath, constants.GithubDir) || strings.HasPrefix(repoRootPath, ".github\\") || strings.HasPrefix(repoRootPath, ".agents/") || strings.HasPrefix(repoRootPath, ".agents\\"))
	if runtimeImportNonLocalPattern.MatchString(filePath) && !isRepoRootPath {
		result.validationErrors = append(result.validationErrors, "Runtime imports require local files; ask the agent to fetch external content inside the AWF sandbox")
		return
	}
	absolutePath, relativePath, baseFolder, ok := resolveRuntimeImportValidationPath(filePath, workspaceDir)
	if !ok {
		result.validationErrors = append(result.validationErrors, fmt.Sprintf("%s: Security: Path must be within .github folder (resolves to: %s)", filePath, relativePath))
		return
	}
	// Match the runtime's workflows-relative paths as well as legacy compiler candidates.
	normalized := strings.TrimPrefix(strings.TrimPrefix(repoRootPath, "./"), ".\\")
	if !strings.HasPrefix(normalized, constants.GithubDir) && !strings.HasPrefix(normalized, ".github\\") && !strings.HasPrefix(normalized, ".agents/") && !strings.HasPrefix(normalized, ".agents\\") {
		validateRuntimeImportFileReference(reads, constants.WorkflowsDirSlash+filePath, workspaceDir, seen, result)
	}
	if _, alreadySeen := seen[absolutePath]; alreadySeen {
		return
	}
	seen[absolutePath] = struct{}{}

	reads.recordRuntimeImport(absolutePath)
	content, ok := readRuntimeImportFileForValidation(filePath, absolutePath, baseFolder, result)
	if !ok {
		return
	}
	body := runtimeImportValidationBody(content)
	validateRuntimeImportContent(filePath, body, result)
	for _, ref := range extractRuntimeImportReferences(string(body)) {
		validateRuntimeImportFileReference(reads, ref.importPath, workspaceDir, seen, result)
	}
}

func readRuntimeImportFileForValidation(filePath, absolutePath, baseFolder string, result *runtimeImportValidationResult) ([]byte, bool) {
	if _, err := os.Stat(absolutePath); os.IsNotExist(err) {
		expressionValidationLog.Printf("Skipping validation for non-existent file: %s", filePath)
		return nil, false
	}
	if !realPathWithinBase(absolutePath, baseFolder) {
		result.validationErrors = append(result.validationErrors, filePath+": Security: Path must remain within "+filepath.Base(baseFolder)+" folder after resolving symlinks")
		return nil, false
	}

	content, err := os.ReadFile(absolutePath)
	if err != nil {
		result.validationErrors = append(result.validationErrors, fmt.Sprintf("%s: failed to read file: %v", filePath, err))
		return nil, false
	}
	return content, true
}

func runtimeImportValidationBody(content []byte) []byte {
	body, err := parser.ExtractMarkdownContent(string(content))
	if err != nil {
		return content
	}
	return []byte(body)
}

func validateRuntimeImportContent(filePath string, content []byte, result *runtimeImportValidationResult) {
	if err := validateRuntimeImportExpressionSafety(string(content)); err != nil {
		result.validationErrors = append(result.validationErrors, fmt.Sprintf("%s: %v", filePath, err))
	} else {
		expressionValidationLog.Printf("✓ Validated expressions in %s", filePath)
	}

	for _, w := range parser.ValidateInlineSubAgentsFrontmatter(string(content)) {
		result.subAgentWarnings = append(result.subAgentWarnings, fmt.Sprintf("runtime-import %q: %s", filePath, w))
	}
	_, agents, err := parser.ExtractInlineSubAgents(string(content))
	if err == nil {
		for _, agent := range agents {
			model, err := parser.ExtractFrontmatterFromContent(agent.Content)
			if err == nil {
				if value, ok := model.Frontmatter["model"].(string); ok && isReservedRouterModelName(strings.TrimSpace(value)) {
					result.validationErrors = append(result.validationErrors, fmt.Sprintf("%s: sub-agent %q uses a router model in a runtime import; declare it inline in the compiled workflow", filePath, agent.Name))
				}
			}
		}
	}
	for _, w := range parser.ValidateInlineSkillsFrontmatter(string(content)) {
		result.subAgentWarnings = append(result.subAgentWarnings, fmt.Sprintf("runtime-import %q: %s", filePath, w))
	}
}

func newRuntimeImportValidationError(validationErrors []string) error {
	return NewValidationError(
		"runtime-import",
		fmt.Sprintf("%d files with errors", len(validationErrors)),
		"runtime-import validation failed:\n\n"+strings.Join(validationErrors, "\n\n"),
		"Use local files within .github or explicit .agents/ paths for runtime imports, with compiler-selected non-secret author bindings. Ask the agent to fetch external content inside the AWF sandbox instead. See runtime import documentation for details.",
	)
}
