package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/workflow"
)

// This file owns the markdown workflow add pipeline: destination validation,
// dependency fetching, frontmatter transformations, writing, and compilation.

func reportAddWorkflowStart(workflowSpec *WorkflowSpec, sourceContent []byte, opts AddOptions) {
	addLog.Printf("Adding workflow: name=%s, content_size=%d bytes", workflowSpec.WorkflowName, len(sourceContent))
	if !opts.Verbose {
		return
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Adding workflow: "+workflowSpec.String()))
	if opts.Force {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Force flag enabled: will overwrite existing files"))
	}
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf("Using pre-fetched workflow content (%d bytes)", len(sourceContent))))
}

func validateWorkflowDestination(githubWorkflowsDir, workflowName, sourceRepo string, opts AddOptions) (bool, error) {
	if err := validateAddedWorkflowDestination(githubWorkflowsDir, workflowName, ".md"); err != nil {
		return false, err
	}
	if err := validateAddedWorkflowDestination(githubWorkflowsDir, workflowName, ".lock.yml"); err != nil {
		return false, err
	}
	existingFile := filepath.Join(githubWorkflowsDir, workflowName+".md")
	if !fileutil.FileExists(existingFile) || opts.Force {
		return false, nil
	}
	if sourceRepo != "" {
		existingSourceRepo := readSourceRepoFromFile(existingFile)
		if existingSourceRepo == sourceRepo {
			addLog.Printf("Destination %s already exists from same source repo %s, skipping", existingFile, sourceRepo)
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Workflow from same source already exists, skipping: "+existingFile))
			return true, nil
		}
	}
	if opts.FromWildcard {
		addLog.Printf("Destination %s already exists, skipping due to wildcard add", existingFile)
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Workflow '%s' already exists in .github/workflows/. Skipping.", workflowName)))
		return true, nil
	}
	addLog.Printf("Destination %s already exists and force/wildcard not set, rejecting", existingFile)
	return false, fmt.Errorf("workflow '%s' already exists in .github/workflows/. Use a different name with -n flag, remove the existing workflow first, or use --force to overwrite", workflowName)
}

func validateAddedWorkflowName(name string) error {
	if name == "" || name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("invalid workflow name %q: expected a filename without path separators or '..'", name)
	}
	return nil
}

func validateAddedWorkflowDestination(baseDir, name, extension string) error {
	if err := validateAddedWorkflowName(name); err != nil {
		return err
	}
	destination := filepath.Join(baseDir, name+extension)
	// A dangling symlink cannot be resolved by the shared containment check.
	if info, err := os.Lstat(destination); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if _, err := filepath.EvalSymlinks(destination); err != nil {
			return fmt.Errorf("invalid workflow destination for %q: cannot resolve symlink: %w", name, err)
		}
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("invalid workflow destination for %q: %w", name, err)
	}
	if err := fileutil.ValidatePathWithinBase(baseDir, destination); err != nil {
		return fmt.Errorf("invalid workflow destination for %q: %w", name, err)
	}
	return nil
}

func compileAddedWorkflow(ctx context.Context, destFile string, workflowSpec *WorkflowSpec, githubWorkflowsDir string, tracker *FileTracker, opts AddOptions) {
	if tracker == nil {
		tracker = NewFileTracker()
	}

	// For remote workflows: now that the main workflow and all its imports are on disk,
	// parse the fully merged safe-outputs configuration to discover any dispatch or
	// call-workflow workers that originate from imported shared workflows (not visible
	// in the raw frontmatter).
	if !isLocalWorkflowPath(workflowSpec.WorkflowPath) {
		fetchAndSaveDispatchWorkflowsFromParsedFile(ctx, destFile, workflowSpec, githubWorkflowsDir, opts.Verbose, opts.Force, tracker)
		fetchAndSaveCallWorkflowsFromParsedFile(ctx, destFile, workflowSpec, githubWorkflowsDir, opts.Verbose, opts.Force, tracker)
	}
	// Compile any dispatch-workflow .md dependencies that were just fetched and lack a
	// .lock.yml. The dispatch-workflow validator requires every .md dispatch target to be
	// compiled before the main workflow can be validated. With --force, always recompile
	// to pick up freshly overwritten worker files.
	compileDeps := compileDepsOptions{
		verbose: opts.Verbose, quiet: opts.Quiet, engineOverride: opts.EngineOverride, actionRef: opts.GhAwRef,
		force: opts.Force, tracker: tracker, noGitattributes: opts.NoGitattributes,
	}
	compileDispatchWorkflowDependenciesWithOptions(ctx, destFile, compileDeps)
	// Compile any call-workflow .md worker dependencies that were just fetched and lack a
	// .lock.yml. Errors are propagated: a missing worker .lock.yml would leave the
	// orchestrator referencing a non-existent file. With --force, always recompile to
	// pick up freshly overwritten worker files.
	compileDeps.propagateErrors = true
	if err := compileCallWorkflowDependenciesWithOptions(ctx, destFile, compileDeps); err != nil {
		printCompilationError(err, opts.Quiet)
		return
	}
	// Compile the workflow
	if err := compileWorkflowWithTrackingAndOptions(ctx, destFile, trackedWorkflowCompileOptions{
		verbose: opts.Verbose, quiet: opts.Quiet, engineOverride: opts.EngineOverride, actionRef: opts.GhAwRef,
		tracker: tracker, noGitattributes: opts.NoGitattributes,
	}); err != nil {
		printCompilationError(err, opts.Quiet)
	}
}

func validateWorkflowSecurity(resolved *ResolvedWorkflow, opts AddOptions) error {
	if !opts.DisableSecurityScanner {
		var findings []workflow.SecurityFinding
		isResource := resolved.IsPackageResourceFile && !strings.EqualFold(filepath.Ext(resolved.Spec.DestinationPath), ".md")
		if isResource {
			findings = workflow.ScanResourceSecurity(resolved.Content)
		} else {
			findings = workflow.ScanMarkdownSecurity(string(resolved.Content))
		}
		if len(findings) > 0 {
			addLog.Printf("Security scan failed for file %s: %d finding(s)", resolved.Spec.WorkflowPath, len(findings))
			fmt.Fprintln(os.Stderr, console.FormatErrorMessage("Security scan failed for file"))
			if isResource {
				fmt.Fprintln(os.Stderr, workflow.FormatResourceSecurityFindings(findings, resolved.Spec.WorkflowPath))
			} else {
				fmt.Fprintln(os.Stderr, workflow.FormatSecurityFindings(findings, resolved.Spec.WorkflowPath))
			}
			return fmt.Errorf("file '%s' failed security scan: %d issue(s) detected", resolved.Spec.WorkflowPath, len(findings))
		}
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Security scan passed"))
		}
	} else {
		addLog.Print("Security scanning disabled for this add")
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Security scanning disabled"))
		}
	}
	return nil
}

func resolveWorkflowTargetDir(opts AddOptions) (gitRoot, githubWorkflowsDir string, err error) {
	gitRoot, githubWorkflowsDir, targetRoot, err := resolveWorkflowTargetRoot(opts)
	if err != nil {
		return "", "", err
	}
	if err := targetRoot.Close(); err != nil {
		return "", "", fmt.Errorf("failed to close workflow directory: %w", err)
	}
	return gitRoot, githubWorkflowsDir, nil
}

func resolveWorkflowTargetRoot(opts AddOptions) (gitRoot, githubWorkflowsDir string, targetRoot *os.Root, err error) {
	gitRoot, err = gitutil.FindGitRoot()
	if err != nil {
		return "", "", nil, fmt.Errorf("add workflow requires being in a git repository: %w", err)
	}
	if opts.WorkflowDir != "" {
		if filepath.IsAbs(opts.WorkflowDir) {
			return "", "", nil, fmt.Errorf("workflow directory is absolute: %s. Expected a relative path from the repository root. Example: --dir .github/workflows", opts.WorkflowDir)
		}
		githubWorkflowsDir = filepath.Join(gitRoot, filepath.Clean(opts.WorkflowDir))
	} else {
		githubWorkflowsDir = filepath.Join(gitRoot, constants.GetWorkflowDir())
	}
	rel, err := filepath.Rel(gitRoot, githubWorkflowsDir)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", nil, fmt.Errorf("workflow directory %s must be within the repository", githubWorkflowsDir)
	}
	repositoryRoot, err := os.OpenRoot(gitRoot)
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to open repository %s: %w", gitRoot, err)
	}
	defer repositoryRoot.Close()
	if err := repositoryRoot.MkdirAll(rel, constants.DirPermPublic); err != nil {
		return "", "", nil, fmt.Errorf("failed to create workflow directory %s: %w", githubWorkflowsDir, err)
	}
	targetRoot, err = repositoryRoot.OpenRoot(rel)
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to open workflow directory %s within repository: %w", githubWorkflowsDir, err)
	}
	return gitRoot, githubWorkflowsDir, targetRoot, nil
}

func fetchWorkflowDependencies(ctx context.Context, workflowSpec *WorkflowSpec, sourceInfo *FetchedWorkflow, sourceContent []byte, githubWorkflowsDir string, tracker *FileTracker, opts AddOptions) error {
	root, err := os.OpenRoot(githubWorkflowsDir)
	if err != nil {
		return fmt.Errorf("failed to open workflow directory %s: %w", githubWorkflowsDir, err)
	}
	defer root.Close()
	return fetchWorkflowDependenciesAtRoot(ctx, workflowSpec, sourceInfo, sourceContent, githubWorkflowsDir, root, tracker, opts)
}

func fetchWorkflowDependenciesAtRoot(ctx context.Context, workflowSpec *WorkflowSpec, sourceInfo *FetchedWorkflow, sourceContent []byte, githubWorkflowsDir string, root *os.Root, tracker *FileTracker, opts AddOptions) error {
	// For remote workflows, fetch and save all dependencies (includes, imports, dispatch workflows, resources)
	if workflowSpec.RawURL != "" {
		// Generic URL imports carry no GitHub repo context; dependency fetching is skipped.
		addLog.Print("Skipping dependency fetch: raw URL workflow spec")
		return nil
	}
	if !isLocalWorkflowPath(workflowSpec.WorkflowPath) {
		addLog.Printf("Fetching remote dependencies for %s", workflowSpec.WorkflowPath)
		// Pin dependencies to the fetched workflow without changing its tracking ref.
		dependencySpec := *workflowSpec
		if sourceInfo != nil && sourceInfo.CommitSHA != "" {
			dependencySpec.Version = sourceInfo.CommitSHA
		}
		return fetchAllRemoteDependencies(ctx, string(sourceContent), &dependencySpec, githubWorkflowsDir, opts.Verbose, opts.Force, tracker)
	}
	if sourceInfo == nil || !sourceInfo.IsLocal {
		return nil
	}

	// For local workflows, collect and copy include dependencies from local paths
	// The source directory is derived from the workflow's path
	sourceDir := filepath.Dir(workflowSpec.WorkflowPath)
	includeDeps, err := collectLocalIncludeDependencies(string(sourceContent), sourceDir, opts.Verbose)
	if err != nil {
		return fmt.Errorf("failed to collect include dependencies: %w", err)
	}
	if err := copyIncludeDependenciesFromPackageWithForceAtRoot(includeDeps, githubWorkflowsDir, root, opts.Verbose, opts.Force, tracker); err != nil {
		return fmt.Errorf("failed to copy include dependencies: %w", err)
	}
	return nil
}

// When the fetch used a fallback path (e.g. .github/workflows/my-workflow.md instead
// of the short-form my-workflow.md), SourcePath holds the actual repo-root-relative
// path. Propagate it to workflowSpec so all downstream processing (source field,
// include/import resolution) uses the canonical path.
func resolvedWorkflowSpec(workflowSpec *WorkflowSpec, sourceInfo *FetchedWorkflow) *WorkflowSpec {
	if sourceInfo == nil || sourceInfo.IsLocal || sourceInfo.SourcePath == "" || sourceInfo.SourcePath == workflowSpec.WorkflowPath {
		return workflowSpec
	}
	specCopy := *workflowSpec
	specCopy.WorkflowPath = sourceInfo.SourcePath
	return &specCopy
}

func processWorkflowContentModifications(content string, workflowSpec *WorkflowSpec, sourceInfo *FetchedWorkflow, githubWorkflowsDir string, opts AddOptions) (string, error) {
	content, err := applyEngineAndPermissionModifications(content, opts)
	if err != nil {
		return content, err
	}
	content, err = applyLocalSkillRefRewriting(content, sourceInfo, opts)
	if err != nil {
		return content, err
	}
	content, err = applySourceAndIncludeModifications(content, workflowSpec, sourceInfo, githubWorkflowsDir, opts)
	if err != nil {
		return content, err
	}
	content, err = applyStopAfterModifications(content, opts)
	if err != nil {
		return content, err
	}
	if opts.AppendText != "" {
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += "\n" + opts.AppendText
	}
	return content, nil
}

func applyEngineAndPermissionModifications(content string, opts AddOptions) (string, error) {
	// Handle engine override - add/update the engine field in frontmatter before source so
	// the engine declaration appears above the source field in the final file.
	// The default engine is omitted to avoid unnecessary noise and prevent conflicts during
	// later workflow updates.
	if opts.EngineOverride != "" && opts.EngineOverride != string(constants.DefaultEngine) {
		updatedContent, err := addEngineToWorkflow(content, opts.EngineOverride)
		if err != nil {
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to set engine field: %v", err)))
			}
		} else {
			content = updatedContent
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Set engine field to: "+opts.EngineOverride))
			}
		}
	}

	// Inject permissions.copilot-requests: write when the user chose org-billing auth.
	// Only inject for Copilot workflows — guard against the flag being inadvertently set
	// when multiple workflows with different engines are processed in the same batch.
	if opts.AddCopilotRequestsPermission && isCopilotWorkflowContent(content) {
		updatedContent, err := addCopilotRequestsPermissionToContent(content)
		if err != nil {
			// Always warn: user explicitly chose copilot-requests auth; a silent failure
			// means the deployed workflow will lack the required permission.
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to add copilot-requests permission: %v", err)))
		} else {
			content = updatedContent
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Added permissions.copilot-requests: write to workflow"))
			}
		}
	}
	if opts.AddCopilotRequestsNonePermission && isCopilotWorkflowContent(content) {
		updatedContent, err := addCopilotRequestsNonePermissionToContent(content)
		if err != nil {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to disable copilot-requests permission: %v", err)))
		} else {
			content = updatedContent
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Added permissions.copilot-requests: none to workflow"))
			}
		}
	}
	return content, nil
}

func applySourceAndIncludeModifications(content string, workflowSpec *WorkflowSpec, sourceInfo *FetchedWorkflow, githubWorkflowsDir string, opts AddOptions) (string, error) {
	// Add source field to frontmatter
	commitSHA := ""
	if sourceInfo != nil {
		commitSHA = sourceInfo.CommitSHA
	}
	sourceString := buildSourceStringWithCommitSHA(workflowSpec, commitSHA)
	if sourceString != "" {
		updatedContent, err := addSourceToWorkflow(content, sourceString)
		if err != nil {
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to add source field: %v", err)))
			}
		} else {
			content = updatedContent
		}
		if IsCommitSHA(commitSHA) {
			content, err = UpdateFieldInFrontmatter(content, "source-sha", fmt.Sprintf("%q", commitSHA))
			if err != nil {
				return "", fmt.Errorf("failed to record installed source commit: %w", err)
			}
		}
	}

	// Note: frontmatter 'imports:' are intentionally kept as relative paths here.
	// fetchAndSaveRemoteFrontmatterImports already downloaded those files locally, so
	// the compiler can resolve them from disk without any GitHub API calls.

	// Process @include directives and replace with workflowspec.
	// For local workflows, use the workflow's directory as the package source path.
	// Pass githubWorkflowsDir as localWorkflowDir so that any body-level import
	// whose target already exists locally is preserved as a local reference rather
	// than being rewritten to a cross-repo workflowspec.
	if workflowSpec.RepoSlug == "" || workflowSpec.WorkflowPath == "" {
		return content, nil
	}
	includeSourceDir := ""
	if sourceInfo != nil && sourceInfo.IsLocal {
		includeSourceDir = filepath.Dir(workflowSpec.WorkflowPath)
	}
	processedContent, err := processIncludesWithWorkflowSpec(content, workflowSpec, commitSHA, includeSourceDir, githubWorkflowsDir, opts.Verbose)
	if err != nil {
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to process includes: %v", err)))
		}
		return content, nil
	}
	return processedContent, nil
}

func applyStopAfterModifications(content string, opts AddOptions) (string, error) {
	// Handle stop-after field modifications
	if opts.NoStopAfter {
		cleanedContent, err := RemoveFieldFromOnTrigger(content, "stop-after")
		if err != nil {
			if opts.Verbose {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to remove stop-after field: %v", err)))
			}
			return content, nil
		}
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Removed stop-after field from workflow"))
		}
		return cleanedContent, nil
	}
	if opts.StopAfter == "" {
		return content, nil
	}

	updatedContent, err := SetFieldInOnTrigger(content, "stop-after", opts.StopAfter)
	if err != nil {
		if opts.Verbose {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to set stop-after field: %v", err)))
		}
		return content, nil
	}
	if opts.Verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Set stop-after field to: "+opts.StopAfter))
	}
	return updatedContent, nil
}

func trackAndWriteWorkflowFileAtRoot(destFile, targetPath, content string, fileExists bool, root *os.Root, opts AddOptions, tracker *FileTracker) error {
	if tracker != nil {
		if fileExists {
			if err := tracker.TrackModifiedAtRoot(destFile, root, targetPath); err != nil {
				return fmt.Errorf("failed to track existing workflow file %s: %w", destFile, err)
			}
		} else {
			if err := tracker.TrackCreatedAtRoot(destFile, targetPath); err != nil {
				return fmt.Errorf("failed to track new workflow file %s: %w", destFile, err)
			}
		}
	}
	if err := root.WriteFile(targetPath, []byte(content), constants.FilePermSensitive); err != nil {
		return fmt.Errorf("failed to write destination file '%s': %w", destFile, err)
	}

	// Read back the just-written file to ensure downstream processing (including
	// frontmatter hash computation) uses the exact bytes on disk and avoids parity drift.
	writtenContent, err := root.ReadFile(targetPath)
	if err != nil {
		return fmt.Errorf("failed to read back destination file '%s': %w", destFile, err)
	}
	addLog.Printf("Wrote workflow file %s (%d bytes, existed=%t)", destFile, len(writtenContent), fileExists)
	if !opts.Quiet {
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Added workflow: "+filepath.Base(destFile)))
		if opts.Verbose {
			if description := ExtractWorkflowDescription(string(writtenContent)); description != "" {
				fmt.Fprintln(os.Stderr, "")
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage(description))
				fmt.Fprintln(os.Stderr, "")
			}
		}
	}
	return nil
}
