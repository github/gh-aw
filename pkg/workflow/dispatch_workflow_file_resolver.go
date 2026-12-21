package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/parser"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/goccy/go-yaml"
)

// getCurrentWorkflowName extracts the workflow name from the file path
func getCurrentWorkflowName(workflowPath string) string {
	filename := filepath.Base(workflowPath)
	// Remove .md or .lock.yml extension
	filename = strings.TrimSuffix(filename, ".md")
	filename = strings.TrimSuffix(filename, ".lock.yml")
	return filename
}

// isPathWithinDir checks if a path is within a given directory (prevents path traversal)
func isPathWithinDir(path, dir string) bool {
	// Get absolute paths
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}

	// Get the relative path from dir to path
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}

	// Check if the relative path tries to go outside the directory
	// If it starts with "..", it's trying to escape
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

// Keep this outside compileState so even a failed compile can be replayed
// when an earlier workflow changes a lock file that was stale or missing.
type workflowReadRecorder struct {
	paths      map[string]struct{}
	namedLock  bool
	unresolved bool
}

// ReadOtherWorkflow reports explicit lock lookups, including missing targets.
// Plain source files can still alias a written lock by identity during replay.
func (c *Compiler) ReadOtherWorkflow() bool {
	// Standalone policy queries can inspect includes before WorkerOutcome
	// combines the import cache's observations with direct reads.
	return c.workflowReads.readOtherWorkflow() || (c.worker != nil && c.worker.includes.readOtherWorkflow())
}

func (reads *workflowReadRecorder) readOtherWorkflow() bool {
	return reads.namedLock || reads.unresolved
}

func (reads *workflowReadRecorder) recordPath(path string) {
	if reads.paths == nil {
		reads.paths = make(map[string]struct{})
	}
	// Stat must follow directory symlinks before resolving any subsequent "..".
	reads.paths[path] = struct{}{}
}

func (reads *workflowReadRecorder) recordRuntimeImport(path string) {
	// Check each alias before following it: a lock may be missing or itself be a symlink.
	const maxSymlinkHops = 255 // Match filepath.EvalSymlinks' limit.
	for range maxSymlinkHops {
		reads.recordPath(path)
		if strings.HasSuffix(strings.ToLower(path), ".lock.yml") {
			reads.namedLock = true
		}
		target, err := os.Readlink(path)
		if err != nil {
			return
		}
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(path)
			target = dir + target
		}
		path = target
	}
	// An unresolved chain (including a cycle) must not rule out replay.
	reads.unresolved = true
}

// Hashing scans raw Markdown, including imports skipped by prompt validation.
func (reads *workflowReadRecorder) readHashFile(path string) ([]byte, error) {
	reads.recordRuntimeImport(path)
	return parser.DefaultFileReader(path)
}

// findWorkflowFileResult holds the result of finding a workflow file
type findWorkflowFileResult struct {
	mdPath     string
	lockPath   string
	ymlPath    string
	mdExists   bool
	lockExists bool
	ymlExists  bool
}

// toolSource resolves which workflow file should be used to build a dynamic safe-output tool.
// Priority: .lock.yml > .yml > .md. For .md sources the compiled extension is always .lock.yml
// and useMD is true so callers extract inputs from the markdown frontmatter.
// found is false when none of the files exist.
func (r *findWorkflowFileResult) toolSource() (path, extension string, useMD, found bool) {
	switch {
	case r.lockExists:
		return r.lockPath, ".lock.yml", false, true
	case r.ymlExists:
		return r.ymlPath, filepath.Ext(r.ymlPath), false, true
	case r.mdExists:
		return r.mdPath, ".lock.yml", true, true
	}
	return "", "", false, false
}

// findWorkflowFile searches for a workflow file in the configured workflows directory only.
// Returns paths and existence flags for .md, .lock.yml, and .yml files
func findWorkflowFile(reads *workflowReadRecorder, workflowName string, currentWorkflowPath string) (*findWorkflowFileResult, error) {
	dispatchWorkflowValidationLog.Printf("Finding workflow file: name=%s, current_path=%s", workflowName, currentWorkflowPath)
	result := &findWorkflowFileResult{}

	// Get the current workflow's directory
	currentDir := filepath.Dir(currentWorkflowPath)

	// Get repo root by going up from the current workflow directory.
	// Assume structure: <repo-root>/<configured-workflows-dir>/file.md or <repo-root>/.github/aw/file.md.
	githubDir := filepath.Dir(currentDir) // .github
	repoRoot := filepath.Dir(githubDir)   // repo root

	// Only search in the configured workflows directory.
	searchDir := filepath.Join(repoRoot, constants.GetWorkflowDir())

	// Build paths for the workflows directory
	mdPath := filepath.Clean(filepath.Join(searchDir, workflowName+".md"))
	lockPath := filepath.Clean(filepath.Join(searchDir, workflowName+".lock.yml"))
	ymlPath := filepath.Clean(filepath.Join(searchDir, workflowName+".yml"))
	yamlPath := filepath.Clean(filepath.Join(searchDir, workflowName+".yaml"))

	// Validate paths are within the search directory (prevent path traversal)
	if !isPathWithinDir(mdPath, searchDir) || !isPathWithinDir(lockPath, searchDir) ||
		!isPathWithinDir(ymlPath, searchDir) || !isPathWithinDir(yamlPath, searchDir) {
		dispatchWorkflowValidationLog.Printf("Rejecting workflow name '%s': resolved paths escape search dir %s", workflowName, searchDir)
		return result, fmt.Errorf("invalid workflow name '%s' (path traversal not allowed)", workflowName)
	}

	// Check which files exist
	reads.recordRuntimeImport(lockPath)
	reads.recordPath(mdPath)
	result.mdPath = mdPath
	result.lockPath = lockPath
	result.mdExists = fileutil.FileExists(mdPath)
	result.lockExists = fileutil.FileExists(lockPath)

	result.ymlPath = ymlPath
	for _, candidate := range []string{ymlPath, yamlPath} {
		if !result.lockExists {
			// A fallback YAML workflow can itself be an alias of another lock.
			reads.recordPath(candidate)
		}
		if fileutil.FileExists(candidate) {
			result.ymlPath = candidate
			result.ymlExists = true
			break
		}
	}

	dispatchWorkflowValidationLog.Printf("Workflow file search results: md_exists=%v, lock_exists=%v, yml_exists=%v (path=%s)", result.mdExists, result.lockExists, result.ymlExists, result.ymlPath)
	return result, nil
}

// mdHasWorkflowDispatch reads a .md workflow file's frontmatter and reports whether
// the workflow includes a workflow_dispatch trigger in its 'on:' section.
// This is used to validate same-batch dispatch-workflow targets whose .lock.yml has
// not yet been generated.
func optionalImportCache(caches []*parser.ImportCache) *parser.ImportCache {
	if len(caches) > 0 {
		return caches[0]
	}
	return nil
}

func mdHasWorkflowDispatch(mdPath string, caches ...*parser.ImportCache) (bool, error) {
	dispatchWorkflowValidationLog.Printf("Checking for workflow_dispatch trigger in: %s", mdPath)
	content, err := os.ReadFile(mdPath) // #nosec G304 -- mdPath is validated via isPathWithinDir in findWorkflowFile
	if err != nil {
		dispatchWorkflowValidationLog.Printf("Failed to read %s: %v", mdPath, err)
		return false, err
	}
	result, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(filepath.Dir(mdPath), optionalImportCache(caches)))
	if err != nil || result == nil {
		return false, err
	}
	onSection, hasOn := result.Frontmatter["on"]
	if !hasOn {
		return false, nil
	}
	return containsWorkflowDispatch(onSection), nil
}

// mdWorkQueueDeclaration inspects a workflow source's raw tools.work-queue
// declaration once, returning whether work-queue is enabled and whether it
// declares worker: true.
func mdWorkQueueDeclaration(mdPath string, caches ...*parser.ImportCache) (enabled, worker bool, err error) {
	content, err := os.ReadFile(mdPath) // #nosec G304 -- mdPath is validated via isPathWithinDir in findWorkflowFile
	if err != nil {
		return false, false, err
	}
	result, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(filepath.Dir(mdPath), optionalImportCache(caches)))
	if err != nil || result == nil {
		return false, false, err
	}
	tools, ok := result.Frontmatter["tools"].(map[string]any)
	if !ok {
		return false, false, nil
	}
	enabled, worker = workqueueslice.InspectToolsDeclaration(tools)
	return enabled, worker, nil
}

// mdHasWorkQueueTools reports whether a workflow source enables the work-queue tool.
func mdHasWorkQueueTools(mdPath string, caches ...*parser.ImportCache) (bool, error) {
	enabled, _, err := mdWorkQueueDeclaration(mdPath, caches...)
	return enabled, err
}

// mdHasWorkQueueWorker reports whether a workflow source declares itself as a queue worker.
func mdHasWorkQueueWorker(mdPath string, caches ...*parser.ImportCache) (bool, error) {
	_, worker, err := mdWorkQueueDeclaration(mdPath, caches...)
	return worker, err
}

// lockHasWorkQueueProtocol reports whether a compiled workflow includes both the queue snapshot and the worker finish step.
func lockHasWorkQueueProtocol(lockPath string) (bool, error) {
	content, err := os.ReadFile(lockPath) // #nosec G304 -- lockPath is validated via isPathWithinDir in findWorkflowFile
	if err != nil {
		return false, err
	}
	var compiled struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				ID   string `yaml:"id"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(content, &compiled); err != nil {
		return false, err
	}
	hasStep := func(jobName, stepName, stepID string) bool {
		job, ok := compiled.Jobs[jobName]
		if !ok {
			return false
		}
		for _, step := range job.Steps {
			if step.Name == stepName && (stepID == "" || step.ID == stepID) {
				return true
			}
		}
		return false
	}
	return hasStep(string(constants.ActivationJobName), "Snapshot work queue state", "") &&
		hasStep(string(constants.SafeOutputsJobName), "Finish work queue claim", "work_queue_finish"), nil
}

// extractMDWorkflowDispatchInputs reads a .md workflow file's frontmatter and extracts
// the workflow_dispatch inputs schema, mirroring extractWorkflowDispatchInputs for .md sources.
func extractMDWorkflowDispatchInputs(mdPath string, caches ...*parser.ImportCache) (map[string]any, error) {
	dispatchWorkflowValidationLog.Printf("Extracting workflow_dispatch inputs from: %s", mdPath)
	inputs, err := extractInputsFromMarkdown(mdPath, "workflow_dispatch", caches...)
	if err != nil {
		return nil, err
	}
	dispatchWorkflowValidationLog.Printf("Extracted %d workflow_dispatch input(s) from: %s", len(inputs), mdPath)
	return inputs, nil
}
