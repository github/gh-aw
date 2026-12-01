package workflow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var programLog = logger.New("workflow:program")

// programPathPattern accepts a relative path of plain segments below the workflow
// directory. Segments cannot start with "." so ".." and hidden directories are rejected.
var programPathPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_][A-Za-z0-9_.-]*)*\.(?:ts|mts|cts|js|mjs|cjs)$`)

const maxProgramPathLength = 256

// resolveProgram validates frontmatter program: against the engine's Program capability
// and returns the program path relative to the repository root ("" when the engine runs no program).
// The program is resolved next to the workflow markdown file at markdownPath.
func (c *Compiler) resolveProgram(frontmatter map[string]any, engine CodingAgentEngine, markdownPath string) (string, error) {
	raw, declared := frontmatter["program"]
	supports := engine.GetCapabilities().Program
	if !declared && !supports {
		return "", nil
	}
	if !supports {
		return "", fmt.Errorf("program: is not supported by engine %q. Use an engine with the program capability, for example:\nengine:\n  id: program\nimports:\n  - shared/program.md\nprogram: programs/dispatcher.ts", engine.GetID())
	}
	if !declared {
		return "", fmt.Errorf("engine %q runs a program; set program: to the TypeScript or JavaScript file to run, relative to the workflow directory.\n\nExample:\nprogram: programs/dispatcher.ts", engine.GetID())
	}
	program, ok := raw.(string)
	if !ok || len(program) > maxProgramPathLength || !programPathPattern.MatchString(program) {
		return "", fmt.Errorf("program: %v is invalid. Expected a relative path of at most %d bytes with plain segments (no '..' or hidden directories), ending in .ts, .mts, .cts, .js, .mjs or .cjs.\n\nExample:\nprogram: programs/dispatcher.ts", raw, maxProgramPathLength)
	}

	root := c.gitRoot
	if root == "" {
		root = findGitRoot()
	}
	if root == "" || markdownPath == "" {
		return "", errors.New("program: requires a git repository and a workflow file path to resolve the program location")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("program: cannot resolve repository root: %w", err)
	}
	markdown, err := filepath.Abs(markdownPath)
	if err != nil {
		return "", fmt.Errorf("program: cannot resolve workflow path: %w", err)
	}
	full := filepath.Join(filepath.Dir(markdown), filepath.FromSlash(program))
	if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("program: %s was not found next to the workflow (%s)", program, full)
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || filepath.IsAbs(rel) {
		return "", errors.New("program: workflow and program must be inside the repository root")
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", errors.New("program: workflow and program must be inside the repository root")
	}
	programLog.Printf("Resolved program %s to %s", program, rel)
	return rel, nil
}
