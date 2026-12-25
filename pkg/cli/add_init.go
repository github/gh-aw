package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/gitutil"
)

var addFindGitRoot = gitutil.FindGitRoot
var addInitRepository = InitRepository
var addMissingInitMarkers = missingBootstrapInitMarkers
var addConfirmAuthoringSupport = func(ctx context.Context) (bool, error) {
	addAuthoringSupport := true
	form := console.NewConfirmForm(
		huh.NewConfirm().
			Title("Add prompts and skills for coding agents?").
			Description("These help coding agents author, debug, update, and audit agentic workflows in this repository.").
			Affirmative("Yes, add prompts and skills").
			Negative("No, add only the workflow").
			Value(&addAuthoringSupport),
	)
	if err := form.RunWithContext(ctx); err != nil {
		return false, fmt.Errorf("coding agent prompts and skills confirmation failed: %w", err)
	}
	return addAuthoringSupport, nil
}

type addRepositoryInitializationPlan struct {
	enabled bool
	files   []string
}

type addInitializedFile struct {
	path            string
	displayPath     string
	wasExisting     bool
	originalContent []byte
	originalMode    os.FileMode
}

func confirmAddRepositoryInitialization(ctx context.Context, engineOverride string, noGitattributes bool) (addRepositoryInitializationPlan, error) {
	addLog.Printf("Checking repository initialization state: engineOverride=%s, noGitattributes=%v", engineOverride, noGitattributes)
	gitRoot, err := addFindGitRoot()
	if err != nil {
		if errors.Is(err, gitutil.ErrNotGitRepository) {
			return addRepositoryInitializationPlan{}, nil
		}
		return addRepositoryInitializationPlan{}, fmt.Errorf("failed to determine repository root for automatic initialization: %w", err)
	}

	var missingMarkers []string
	if err := withWorkingDir(gitRoot, func() error {
		var inspectErr error
		missingMarkers, inspectErr = addMissingInitMarkers(ctx, ".", engineOverride)
		if inspectErr != nil {
			return inspectErr
		}
		if noGitattributes {
			missingMarkers = slices.DeleteFunc(missingMarkers, func(path string) bool { return path == ".gitattributes" })
		}
		return nil
	}); err != nil {
		return addRepositoryInitializationPlan{}, fmt.Errorf("failed to inspect repository initialization state: %w", err)
	}
	if len(missingMarkers) == 0 {
		return addRepositoryInitializationPlan{}, nil
	}
	addLog.Printf("Found %d missing repository init marker(s): %v", len(missingMarkers), missingMarkers)

	confirmed, err := addConfirmAuthoringSupport(ctx)
	addLog.Printf("Coding agent prompts and skills confirmation: confirmed=%t", confirmed)
	if err != nil || !confirmed {
		if err == nil {
			fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Coding agent prompts and skills: skipped"))
		}
		return addRepositoryInitializationPlan{}, err
	}
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Coding agent prompts and skills: enabled"))
	return addRepositoryInitializationPlan{enabled: true, files: missingMarkers}, nil
}

func applyAddRepositoryInitialization(ctx context.Context, plan addRepositoryInitializationPlan, engineOverride string, verbose bool, noGitattributes bool) ([]addInitializedFile, error) {
	if !plan.enabled {
		return nil, nil
	}
	return ensureAddRepositoryInitializedFromPlan(ctx, plan.files, engineOverride, verbose, noGitattributes)
}

func ensureAddRepositoryInitializedFromPlan(ctx context.Context, markers []string, engineOverride string, verbose bool, noGitattributes bool) ([]addInitializedFile, error) {
	gitRoot, err := addFindGitRoot()
	if err != nil {
		return nil, fmt.Errorf("failed to determine repository root for automatic initialization: %w", err)
	}
	root, err := os.OpenRoot(gitRoot)
	if err != nil {
		return nil, fmt.Errorf("failed to open repository for automatic initialization: %w", err)
	}
	defer root.Close()

	files := make([]addInitializedFile, 0, len(markers))
	err = withWorkingDir(gitRoot, func() error {
		for _, marker := range markers {
			var originalContent []byte
			var readErr error
			var originalMode os.FileMode
			if info, statErr := root.Lstat(filepath.FromSlash(marker)); statErr == nil {
				originalMode = info.Mode().Perm()
			} else if !errors.Is(statErr, os.ErrNotExist) {
				return fmt.Errorf("failed to inspect %s: %w", marker, statErr)
			}
			if isLegacyDispatcherAgentPath(marker) {
				info, err := root.Lstat(filepath.FromSlash(marker))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return fmt.Errorf("failed to inspect legacy agent %s: %w", marker, err)
				}
				if !info.Mode().IsRegular() {
					return fmt.Errorf("failed to snapshot legacy agent %s: not a regular file", marker)
				}
				originalContent, readErr = root.ReadFile(filepath.FromSlash(marker))
				if readErr != nil {
					return fmt.Errorf("failed to snapshot legacy agent %s: %w", marker, readErr)
				}
			} else {
				originalContent, readErr = os.ReadFile(marker)
				if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
					return fmt.Errorf("failed to snapshot %s: %w", marker, readErr)
				}
			}
			files = append(files, addInitializedFile{
				path: filepath.Join(gitRoot, filepath.FromSlash(marker)), displayPath: filepath.ToSlash(marker),
				wasExisting: readErr == nil, originalContent: originalContent, originalMode: originalMode,
			})
		}
		if err := addInitRepository(InitOptions{
			Ctx: ctx, Verbose: verbose, Quiet: true, Engine: engineOverride, NoGitattributes: noGitattributes,
			Skill: true, Agent: true, MCP: true,
		}); err != nil {
			return fmt.Errorf("failed to initialize repository for agentic workflows: %w", err)
		}
		return nil
	})
	return files, err
}

func ensureAddRepositoryInitialized(ctx context.Context, engineOverride string, verbose bool, noGitattributes bool) error {
	_, err := ensureAddRepositoryInitializedWithDetails(ctx, engineOverride, verbose, noGitattributes)
	return err
}

func addResolvedWorkflowsWithInitialization(ctx context.Context, sources []string, resolved *ResolvedWorkflows, opts AddOptions) error {
	if !opts.CreatePR {
		if err := ensureAddRepositoryInitialized(ctx, opts.EngineOverride, opts.Verbose, opts.NoGitattributes); err != nil {
			return err
		}
		_, err := AddResolvedWorkflows(ctx, sources, resolved, opts)
		return err
	}
	if err := PreflightCheckForCreatePR(opts.Verbose); err != nil {
		return err
	}
	originalBranch, err := getCurrentBranch()
	if err != nil {
		return err
	}
	gitRoot, err := addFindGitRoot()
	if err != nil {
		return err
	}
	markers, err := addMissingInitMarkers(ctx, gitRoot, opts.EngineOverride)
	if err != nil {
		return fmt.Errorf("failed to inspect repository initialization state: %w", err)
	}
	if opts.NoGitattributes {
		markers = slices.DeleteFunc(markers, func(path string) bool { return path == ".gitattributes" })
	}
	var initialized []addInitializedFile
	if len(markers) > 0 {
		if err := checkIgnoredAddInitFiles(ctx, gitRoot, markers, opts.EngineOverride); err != nil {
			return err
		}
		initialized, err = ensureAddRepositoryInitializedFromPlan(ctx, markers, opts.EngineOverride, opts.Verbose, opts.NoGitattributes)
	}
	extra, inspectErr := snapshotAdditionalInitChanges(ctx, gitRoot, initialized)
	initialized = append(initialized, extra...)
	err = errors.Join(err, inspectErr)
	changed := make([]addInitializedFile, 0, len(initialized))
	for _, file := range initialized {
		content, readErr := os.ReadFile(file.path)
		if readErr == nil && (!file.wasExisting || !bytes.Equal(content, file.originalContent)) ||
			errors.Is(readErr, os.ErrNotExist) && file.wasExisting {
			changed = append(changed, file)
		} else if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			changed = append(changed, file)
			err = errors.Join(err, fmt.Errorf("failed to inspect initialized file %s: %w", file.path, readErr))
		}
	}
	tracker := NewFileTracker()
	trackAddInitializedFiles(tracker, changed)
	if err != nil {
		return errors.Join(err, tracker.RollbackAllFiles(opts.Verbose))
	}
	opts.initializedFiles = changed
	result, err := AddResolvedWorkflows(ctx, sources, resolved, opts)
	if err != nil && (result == nil || result.PRURL == "") {
		branch, branchErr := getCurrentBranch()
		staged := exec.CommandContext(context.WithoutCancel(ctx), "git", "diff", "--cached", "--quiet")
		staged.Dir = gitRoot
		if branchErr == nil && branch == originalBranch && staged.Run() == nil {
			err = errors.Join(err, tracker.RollbackAllFiles(opts.Verbose))
		}
	}
	return err
}

func checkIgnoredAddInitFiles(ctx context.Context, gitRoot string, markers []string, engine string) error {
	paths := append(slices.Clone(markers),
		legacyDispatcherAgentPath, legacyDispatcherAgentVariantPath,
		".github/agents/setup-agentic-workflows.agent.md",
		".github/prompts/setup-agentic-workflows.prompt.md",
		".github/workflows/aw.json",
		filepath.Join(constants.GetWorkflowDir(), "agentics-maintenance.yml"),
	)
	if engine == "copilot" {
		paths = append(paths,
			".github/agents/create-agentic-workflow.agent.md",
			".github/agents/debug-agentic-workflow.agent.md",
			".github/agents/create-shared-agentic-workflow.agent.md",
			".github/agents/create-shared-agentic-workflow.md",
			".github/agents/create-agentic-workflow.md",
			".github/agents/setup-agentic-workflows.md",
			".github/agents/update-agentic-workflows.md",
			".github/agents/upgrade-agentic-workflows.md",
			".github/aw/upgrade-agentic-workflow.md",
			".github/skills/agentic-workflow-designer",
		)
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--"}, paths...)...)
	cmd.Dir = gitRoot
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to inspect ignored initialization files: %w", err)
	}
	if len(output) != 0 {
		return fmt.Errorf("cannot initialize for a pull request while ignored initialization files exist: %s; move or track them first", strings.ReplaceAll(strings.TrimSuffix(string(output), "\x00"), "\x00", ", "))
	}
	return nil
}

func snapshotAdditionalInitChanges(ctx context.Context, gitRoot string, initialized []addInitializedFile) ([]addInitializedFile, error) {
	ctx = context.WithoutCancel(ctx)
	known := make(map[string]struct{}, len(initialized))
	for _, file := range initialized {
		known[file.path] = struct{}{}
	}
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	cmd.Dir = gitRoot
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to inspect initialization changes: %w", err)
	}
	var files []addInitializedFile
	for entry := range strings.SplitSeq(string(output), "\x00") {
		if len(entry) < 4 {
			continue
		}
		relative := entry[3:]
		if !filepath.IsLocal(relative) {
			return files, fmt.Errorf("invalid initialization path %q", relative)
		}
		path := filepath.Join(gitRoot, relative)
		if _, exists := known[path]; exists {
			continue
		}
		file := addInitializedFile{path: path, displayPath: filepath.ToSlash(relative), wasExisting: entry[:2] != "??"}
		if file.wasExisting {
			mode := exec.CommandContext(ctx, "git", "ls-files", "--stage", "--", relative)
			mode.Dir = gitRoot
			modeOutput, modeErr := mode.Output()
			if modeErr != nil {
				return files, fmt.Errorf("failed to inspect initialized file %s: %w", relative, modeErr)
			}
			if strings.HasPrefix(string(modeOutput), "120000 ") {
				restore := exec.CommandContext(ctx, "git", "restore", "--worktree", "--", relative)
				restore.Dir = gitRoot
				return files, errors.Join(fmt.Errorf("cannot safely track initialized symlink %s", relative), restore.Run())
			}
			file.originalMode = 0o644
			if strings.HasPrefix(string(modeOutput), "100755 ") {
				file.originalMode = 0o755
			}
			show := exec.CommandContext(ctx, "git", "show", ":"+filepath.ToSlash(relative))
			show.Dir = gitRoot
			file.originalContent, err = show.Output()
			if err != nil {
				return files, fmt.Errorf("failed to snapshot initialized file %s: %w", relative, err)
			}
		}
		files = append(files, file)
	}
	return files, nil
}

func ensureAddRepositoryInitializedWithDetails(ctx context.Context, engineOverride string, verbose bool, noGitattributes bool) ([]string, error) {
	addLog.Printf("Ensuring repository initialization with details: engineOverride=%s", engineOverride)
	gitRoot, err := addFindGitRoot()
	if err != nil {
		if errors.Is(err, gitutil.ErrNotGitRepository) {
			addLog.Print("Skipping automatic repository initialization outside a git checkout")
			return nil, nil
		}
		return nil, fmt.Errorf("failed to determine repository root for automatic initialization: %w", err)
	}

	var initializedFiles []string
	err = withWorkingDir(gitRoot, func() error {
		missingMarkers, err := addMissingInitMarkers(ctx, ".", engineOverride)
		if err != nil {
			return fmt.Errorf("failed to inspect repository initialization state: %w", err)
		}
		initializedFiles, err = initializeAddRepositoryFiles(ctx, missingMarkers, engineOverride, verbose, noGitattributes)
		return err
	})
	if err != nil {
		return nil, err
	}

	return initializedFiles, nil
}

func initializeAddRepositoryFiles(ctx context.Context, markers []string, engineOverride string, verbose bool, noGitattributes bool) ([]string, error) {
	if len(markers) == 0 {
		return nil, nil
	}
	addLog.Printf("Repository missing init markers; running init: %v", markers)
	if err := addInitRepository(InitOptions{
		Ctx:              ctx,
		Verbose:          verbose,
		Quiet:            true,
		Engine:           engineOverride,
		NoGitattributes:  noGitattributes,
		Skill:            true,
		Agent:            true,
		MCP:              true,
		CodespaceRepos:   []string{},
		CodespaceEnabled: false,
		Completions:      false,
		CreatePR:         false,
	}); err != nil {
		return nil, fmt.Errorf("failed to initialize repository for agentic workflows: %w", err)
	}

	initializedFiles := make([]string, 0, len(markers))
	for _, marker := range markers {
		ok, statErr := isBootstrapInitMarkerSatisfied(ctx, ".", marker)
		if statErr != nil || !ok {
			continue
		}
		absPath, pathErr := filepath.Abs(marker)
		if pathErr != nil {
			return nil, fmt.Errorf("failed to resolve path for initialized file %s: %w", marker, pathErr)
		}
		initializedFiles = append(initializedFiles, absPath)
	}
	addLog.Printf("Repository initialization complete: %d of %d marker file(s) initialized", len(initializedFiles), len(markers))
	return initializedFiles, nil
}
