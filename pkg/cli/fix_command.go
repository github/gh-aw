package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/spf13/cobra"
)

var fixLog = logger.New("cli:fix_command")

// FixConfig contains configuration for the fix command
type FixConfig struct {
	// Ctx cancels network operations (e.g. fetching the .github/aw file list); nil means context.Background().
	Ctx                        context.Context
	WorkflowIDs                []string
	Write                      bool
	Verbose                    bool
	WorkflowDir                string   // Custom workflow directory
	DisabledCodemodIDs         []string // Codemod IDs to skip
	SkipInstructionFileUpdates bool
	// OnApplied receives fixes only after the workflow migration completes successfully.
	OnApplied func(file string, fixes []string)
}

// RunFix runs the fix command with the given configuration
func RunFix(config FixConfig) error {
	return runFixCommandWithResults(ctxutil.OrBackground(config.Ctx), config.WorkflowIDs, config.Write, config.Verbose, config.WorkflowDir, config.DisabledCodemodIDs, config.SkipInstructionFileUpdates, config.OnApplied)
}

// NewFixCommand creates the fix command
func NewFixCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fix [workflow]...",
		Short: "Auto-fix deprecated agentic workflow fields using codemods (dry-run by default)",
		Long: `Apply automatic codemod-style fixes to agentic workflow files.

This command applies a registry of codemods that automatically update deprecated fields
and migrate to new syntax. Codemods preserve formatting and comments as much as possible.

Use --list-codemods to see all available codemods and their descriptions.

If no workflows are specified, all Markdown files in .github/workflows will be processed.

The command will:
  1. Scan workflow files for deprecated fields.
  2. Apply relevant codemods to fix issues.
  3. Report what was changed in each file.

Without --write (dry-run mode), no files are modified. --dry-run also prevents writes
when combined with --write. With --write and without --dry-run, the command performs
all steps and additionally:
  4. Writes updated files back to disk.
  5. Delete deprecated .github/aw/schemas/agentic-workflow.json file if it exists.
  6. Delete old template files from previous versions if present.
  7. Delete legacy files under .github/agents/ and .github/aw/upgrade-agentic-workflow.md.
     Remove .github/agents/agentic-workflows.md and .github/agents/agentic-workflows.agent.md
     even when the repository has no workflows, unless a workflow still references the agent.
  8. Refresh the dispatcher skill at .github/skills/agentic-workflows/SKILL.md
     when it differs from the bundled template;
     both refresh and legacy cleanup are skipped when instruction-file updates are disabled.

Unlike fix, gh aw format writes by default; use format --dry-run to preview.

` + WorkflowIDExplanation,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` fix                     # Check all workflows (dry-run)
  ` + string(constants.CLIExtensionPrefix) + ` fix --write             # Fix all workflows
  ` + string(constants.CLIExtensionPrefix) + ` fix my-workflow         # Check specific workflow
  ` + string(constants.CLIExtensionPrefix) + ` fix my-workflow --write # Fix specific workflow
  ` + string(constants.CLIExtensionPrefix) + ` fix --dir custom/workflows # Check workflows in custom directory
  ` + string(constants.CLIExtensionPrefix) + ` fix --list-codemods     # List available codemods`,
		RunE: func(cmd *cobra.Command, args []string) error {
			listCodemods, _ := cmd.Flags().GetBool("list-codemods")
			write, _ := cmd.Flags().GetBool("write")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			verbose, _ := cmd.Flags().GetBool("verbose")
			dir, _ := cmd.Flags().GetString("dir")
			disabledCodemods, _ := cmd.Flags().GetStringSlice("disable-codemod")

			if listCodemods {
				return listAvailableCodemods()
			}

			return runFixCommand(cmd.Context(), args, write && !dryRun, verbose, dir, disabledCodemods, false)
		},
	}

	cmd.Flags().Bool("write", false, "Write changes to files (without this flag, no changes are made)")
	cmd.Flags().Bool("dry-run", false, "Preview changes without writing files (overrides --write)")
	cmd.Flags().Bool("list-codemods", false, "List all available codemods and exit")
	cmd.Flags().StringP("dir", "d", "", "Workflow directory (default: $GH_AW_WORKFLOWS_DIR or .github/workflows)")
	cmd.Flags().StringSlice("disable-codemod", nil, "Disable specific codemod IDs during the fix step (repeatable)")

	// Register completions
	cmd.ValidArgsFunction = CompleteWorkflowNames
	RegisterDirFlagCompletion(cmd, "dir")

	return cmd
}

// listAvailableCodemods lists all available codemods
func listAvailableCodemods() error {
	codemods := GetAllCodemods()

	fmt.Fprintln(os.Stderr, console.FormatSectionHeader("Available Codemods:"))
	fmt.Fprintln(os.Stderr, "")

	for _, codemod := range codemods {
		fmt.Fprintf(os.Stderr, "  %s\n", console.FormatInfoMessage(codemod.Name))
		fmt.Fprintf(os.Stderr, "    ID: %s\n", codemod.ID)
		if codemod.IntroducedIn != "" {
			fmt.Fprintf(os.Stderr, "    Introduced in: %s\n", codemod.IntroducedIn)
		}
		fmt.Fprintf(os.Stderr, "    %s\n", codemod.Description)
		fmt.Fprintln(os.Stderr, "")
	}

	return nil
}

// runFixCommand runs the fix command on specified or all workflows
func runFixCommand(ctx context.Context, workflowIDs []string, write bool, verbose bool, workflowDir string, disabledCodemodIDs []string, skipInstructionFileUpdates bool) error {
	return runFixCommandWithResults(ctx, workflowIDs, write, verbose, workflowDir, disabledCodemodIDs, skipInstructionFileUpdates, nil)
}

func runFixCommandWithResults(ctx context.Context, workflowIDs []string, write bool, verbose bool, workflowDir string, disabledCodemodIDs []string, skipInstructionFileUpdates bool, onApplied func(string, []string)) error { //nolint:largefunc // Existing command orchestration remains centralized.
	fixLog.Printf("Running fix command: workflowIDs=%v, write=%v, verbose=%v, workflowDir=%s, disabledCodemodIDs=%v", workflowIDs, write, verbose, workflowDir, disabledCodemodIDs)

	cleanLegacyAgent := write && !skipInstructionFileUpdates
	useDefaultDir := workflowDir == ""

	// Set up workflow directory (using default if not specified)
	if useDefaultDir {
		workflowDir = constants.GetWorkflowDir()
		fixLog.Printf("Using default workflow directory: %s", workflowDir)
	} else {
		workflowDir = filepath.Clean(workflowDir)
		fixLog.Printf("Using custom workflow directory: %s", workflowDir)
	}

	// Get workflow files to process
	var files []string
	var err error

	if len(workflowIDs) > 0 {
		// Process specific workflows
		for _, workflowID := range workflowIDs {
			file, err := resolveWorkflowFileInDir(workflowID, verbose, workflowDir)
			if err != nil {
				return err
			}
			files = append(files, file)
		}
	} else {
		// Process all workflows in the workflow directory
		files, err = getMarkdownWorkflowFilesRecursively(workflowDir)
		if err != nil {
			if !cleanLegacyAgent || !useDefaultDir {
				return err
			}
			if _, statErr := os.Stat(workflowDir); !errors.Is(statErr, os.ErrNotExist) {
				return err
			}
		}
	}

	if len(files) == 0 {
		if cleanLegacyAgent {
			if err := deleteLegacyDispatcherAgents(verbose, workflowDir); err != nil && !errors.Is(err, gitutil.ErrNotGitRepository) {
				return fmt.Errorf("failed to delete legacy agent files: %w", err)
			}
		}
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No workflow files found."))
		return nil
	}

	// Load all codemods
	codemods, err := GetCodemods(disabledCodemodIDs)
	if err != nil {
		return err
	}
	fixLog.Printf("Loaded %d codemods", len(codemods))

	// Process each file
	var totalFixed int
	var totalFiles int
	var totalGuidedErrors int
	var totalProcessingErrors int
	var workflowsNeedingFixes []workflowFixInfo

	for _, file := range files {
		fixLog.Printf("Processing file: %s", file)

		fixed, appliedFixes, err := processWorkflowFileWithInfo(file, codemods, write, verbose)
		if err != nil {
			fmt.Fprintln(os.Stderr, console.FormatErrorMessage(fmt.Sprintf("Error processing %s: %v", filepath.Base(file), err)))
			var guidedErr *GuidedError
			if errors.As(err, &guidedErr) {
				totalGuidedErrors++
				totalFiles++
			} else {
				totalProcessingErrors++
			}
			continue
		}

		if write && fixed && onApplied != nil {
			onApplied(file, appliedFixes)
		}
		totalFiles++
		if fixed {
			totalFixed++
			if !write {
				relativePath, relErr := filepath.Rel(workflowDir, file)
				if relErr != nil {
					relativePath = filepath.Base(file)
				}
				workflowsNeedingFixes = append(workflowsNeedingFixes, workflowFixInfo{
					File:  relativePath,
					Fixes: appliedFixes,
				})
			}
		}
	}

	if !skipInstructionFileUpdates {
		// Update prompt and skill files (similar to init command)
		// This ensures the latest templates are always used
		fixLog.Print("Updating prompt and skill files")

		if err := ensureAgenticWorkflowsDispatcher(ctx, verbose, false, write); err != nil {
			fixLog.Printf("Failed to update dispatcher skill: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to update dispatcher skill: %v", err)))
		}
	}

	// Delete old template files from pkg/cli/templates/ (only with --write)
	if write {
		fixLog.Print("Cleaning up old template files")
		if err := deleteOldTemplateFiles(verbose); err != nil {
			fixLog.Printf("Failed to delete old template files: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to delete old template files: %v", err)))
		}
	}

	// Delete old agent files if write flag is set
	if cleanLegacyAgent {
		fixLog.Print("Deleting old agent files")
		if err := deleteLegacyAgentFiles(verbose, workflowDir); err != nil {
			fixLog.Printf("Failed to delete old agent files: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to delete old agent files: %v", err)))
		}
	}

	// Delete deprecated schema file if it exists
	schemaPath := filepath.Join(".github", "aw", "schemas", "agentic-workflow.json")
	if fileutil.FileExists(schemaPath) {
		fixLog.Printf("Found deprecated schema file at %s", schemaPath)
		if write {
			if err := os.Remove(schemaPath); err != nil {
				fixLog.Printf("Failed to delete schema file: %v", err)
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to delete deprecated schema file: %v", err)))
			} else {
				fixLog.Print("Deleted deprecated schema file")
				if verbose {
					fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Deleted deprecated .github/aw/schemas/agentic-workflow.json"))
				}
			}
		} else {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Would delete deprecated .github/aw/schemas/agentic-workflow.json"))
		}
	}

	// Print summary
	fmt.Fprintln(os.Stderr, "")
	if write {
		if totalFixed > 0 {
			fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf("Applied fixes to %d of %d workflow files", totalFixed, totalFiles)))
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Run gh aw compile --strict to check for remaining errors."))
		} else if totalGuidedErrors == 0 && totalProcessingErrors == 0 {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No fixes needed"))
		}
	} else {
		if totalFixed > 0 {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("Would fix %d of %d workflow files", totalFixed, totalFiles)))
			fmt.Fprintln(os.Stderr, "")

			// Output as agent prompt
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("To fix these issues, run:"))
			fmt.Fprintln(os.Stderr, "")
			fmt.Fprintln(os.Stderr, "  gh aw fix --write")
			fmt.Fprintln(os.Stderr, "")
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Or fix them individually:"))
			fmt.Fprintln(os.Stderr, "")
			for _, wf := range workflowsNeedingFixes {
				fmt.Fprintf(os.Stderr, "  gh aw fix %s --write\n", strings.TrimSuffix(filepath.ToSlash(wf.File), ".md"))
			}
		} else if totalGuidedErrors == 0 && totalProcessingErrors == 0 {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No workflow fixes needed"))
		}
	}

	if totalGuidedErrors > 0 {
		pluralSuffix := "file needs"
		if totalGuidedErrors > 1 {
			pluralSuffix = "files need"
		}
		fmt.Fprintln(os.Stderr, console.FormatErrorMessage(fmt.Sprintf("%d %s a manual fix", totalGuidedErrors, pluralSuffix)))
		return &ExitCodeError{Code: 2}
	}

	if totalProcessingErrors > 0 {
		return &ExitCodeError{Code: 1}
	}

	return nil
}

// workflowFixInfo tracks workflow files that need fixes
type workflowFixInfo struct {
	File  string
	Fixes []string
}

// processWorkflowFileWithInfo processes a single workflow file and returns detailed fix information
func processWorkflowFileWithInfo(filePath string, codemods []Codemod, write bool, verbose bool) (bool, []string, error) {
	fixLog.Printf("Processing workflow file: %s", filePath)

	// Read the file
	content, err := os.ReadFile(filePath)
	if err != nil {
		return false, nil, fmt.Errorf("failed to read file: %w", err)
	}

	currentContent, appliedCodemods, err := applyCodemodsUntilStable(string(content), filePath, codemods)
	if err != nil {
		return false, nil, err
	}

	if err := reportCodemodAdvice(currentContent, filepath.Base(filePath), codemods); err != nil {
		return false, nil, err
	}

	// If no changes, report and return
	if len(appliedCodemods) == 0 {
		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage(fmt.Sprintf("  %s - no fixes needed", filepath.Base(filePath))))
		}
		return false, nil, nil
	}

	// Report changes
	fileName := filepath.Base(filePath)
	if write {
		// Write the file with owner-only read/write permissions (0600) for security best practices
		if err := os.WriteFile(filePath, []byte(currentContent), constants.FilePermSensitive); err != nil {
			return false, nil, fmt.Errorf("failed to write file: %w", err)
		}

		if err := scaffoldSerenaSharedWorkflowIfNeeded(filePath, appliedCodemods, currentContent, verbose); err != nil {
			return false, nil, fmt.Errorf("failed to scaffold shared Serena workflow: %w", err)
		}

		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fileName))
		for _, codemodName := range appliedCodemods {
			fmt.Fprintln(os.Stderr, "  "+console.FormatListItem(codemodName))
		}
	} else {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(""+fileName))
		for _, codemodName := range appliedCodemods {
			fmt.Fprintln(os.Stderr, "  "+console.FormatListItem(codemodName))
		}
	}

	return true, appliedCodemods, nil
}

func reportCodemodAdvice(content, fileName string, codemods []Codemod) error {
	var document *aw.Document
	for _, codemod := range codemods {
		if codemod.Advise == nil {
			continue
		}
		if document == nil {
			var err error
			document, err = aw.Parse(content)
			if err != nil {
				return fmt.Errorf("parsing AW document for codemod recommendations: %w", err)
			}
		}
		if advice := codemod.Advise(document.Frontmatter); advice != "" {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("%s: %s", fileName, advice)))
		}
	}
	return nil
}

const maxCodemodPasses = 3

func applyCodemodsUntilStable(content, filePath string, codemods []Codemod) (string, []string, error) {
	currentContent := content
	var appliedCodemods []string
	// Repeat the registry because a later codemod can enable an earlier one.
	// Repeated content or reaching the pass limit indicates a non-converging registry.
	seen := make(map[string]struct{})
	for pass := range maxCodemodPasses {
		if _, exists := seen[currentContent]; exists {
			return "", nil, fmt.Errorf("codemods did not converge for %s", filepath.Base(filePath))
		}
		seen[currentContent] = struct{}{}
		passStart := currentContent
		for _, codemod := range codemods {
			if isAdvisoryOnly(codemod) {
				continue
			}
			fixLog.Printf("Attempting codemod: %s", codemod.ID)

			// Re-parse frontmatter for each codemod to get fresh state
			currentResult, err := aw.Parse(currentContent)
			if err != nil {
				fixLog.Printf("Failed to parse frontmatter for codemod %s: %v", codemod.ID, err)
				return "", nil, fmt.Errorf("parsing AW document for codemod %s: %w", codemod.ID, err)
			}

			newContent, applied, err := func() (string, bool, error) {
				if codemod.ApplyWithContext != nil {
					return codemod.ApplyWithContext(currentContent, currentResult.Frontmatter, filePath)
				}
				if codemod.Apply == nil && codemod.ApplyWithContextAndOptions != nil {
					return codemod.ApplyWithContextAndOptions(currentContent, currentResult.Frontmatter, filePath, false)
				}
				return codemod.Apply(currentContent, currentResult.Frontmatter)
			}()
			if err != nil {
				fixLog.Printf("Codemod %s failed: %v", codemod.ID, err)
				wrappedErr := fmt.Errorf("codemod %s failed: %w", codemod.ID, err)
				if codemod.Guided {
					return "", nil, &GuidedError{Cause: wrappedErr}
				}
				return "", nil, wrappedErr
			}

			if applied && newContent != currentContent {
				currentContent = newContent
				appliedCodemods = append(appliedCodemods, codemod.Name)
				fixLog.Printf("Applied codemod: %s", codemod.ID)
			}
		}
		if currentContent == passStart {
			break
		}
		if pass == maxCodemodPasses-1 {
			return "", nil, fmt.Errorf("codemods did not converge for %s", filepath.Base(filePath))
		}
	}
	return currentContent, appliedCodemods, nil
}

const scaffoldedSerenaSharedWorkflow = `---
import-schema:
  languages:
    type: array
    items:
      type: string
    required: true
    description: >
      List of programming language identifiers to enable for Serena LSP analysis.
      Supported values include: go, typescript, javascript, python, rust, java,
      ruby, csharp, cpp, c, kotlin, scala, swift, php, and more.

imports:
  - uses: github/gh-aw/.github/workflows/shared/mcp/serena.md@main
    with:
      languages: ${{ github.aw.import-inputs.languages }}
---
`

func scaffoldSerenaSharedWorkflowIfNeeded(filePath string, appliedCodemods []string, content string, verbose bool) error {
	serenaPath, err := serenaSharedWorkflowPathIfNeeded(filePath, appliedCodemods, content)
	if err != nil || serenaPath == "" {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(serenaPath), constants.DirPermPublic); err != nil {
		return err
	}

	if err := os.WriteFile(serenaPath, []byte(scaffoldedSerenaSharedWorkflow), constants.FilePermSensitive); err != nil {
		return err
	}

	if verbose {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Scaffolded "+serenaPath))
	}

	return nil
}

func serenaSharedWorkflowPathIfNeeded(filePath string, appliedCodemods []string, content string) (string, error) {
	if !wasAnyCodemodApplied(
		appliedCodemods,
		"Migrate tools.serena to shared Serena import",
		"Migrate tools.serena or engine.tools.serena to shared Serena import",
	) {
		return "", nil
	}
	if !strings.Contains(content, "shared/mcp/serena.md") {
		return "", nil
	}

	workflowRoot := resolveWorkflowRoot(filePath)
	serenaPath := filepath.Join(workflowRoot, "shared", "mcp", "serena.md")
	if _, err := os.Stat(serenaPath); err == nil {
		return "", nil
	} else if !os.IsNotExist(err) {
		return "", err
	}

	return serenaPath, nil
}

func wasCodemodApplied(appliedCodemods []string, codemodName string) bool {
	return slices.Contains(appliedCodemods, codemodName)
}

func wasAnyCodemodApplied(appliedCodemods []string, codemodNames ...string) bool {
	for _, codemodName := range codemodNames {
		if wasCodemodApplied(appliedCodemods, codemodName) {
			return true
		}
	}
	return false
}

func resolveWorkflowRoot(filePath string) string {
	clean := filepath.Clean(filePath)
	needle := filepath.Join(".github", "workflows")
	needleWithSep := needle + string(filepath.Separator)
	if idx := strings.Index(clean, needleWithSep); idx >= 0 {
		return clean[:idx+len(needle)]
	}
	return filepath.Dir(clean)
}
