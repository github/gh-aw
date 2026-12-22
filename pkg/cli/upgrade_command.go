package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var upgradeLog = logger.New("cli:upgrade_command")

// UpgradeConfig contains configuration for the upgrade command
type UpgradeConfig struct {
	Verbose            bool
	WorkflowDir        string
	NoFix              bool
	NoCompile          bool
	CreatePR           bool
	NoActions          bool
	Audit              bool
	JSON               bool
	DisabledCodemodIDs []string
}

// NewUpgradeCommand creates the upgrade command
//
//nolint:largefunc // Cobra requires the command's complete discoverable flag surface to be registered together.
func NewUpgradeCommand(validateEngine func(string) error) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade repository setup and workflows (codemods, action updates, and compilation)",
		Long: `Upgrade the repository to the latest version of agentic workflows.

This command:
  1. Updates the dispatcher skill and applicable Copilot files to the latest templates (like 'init' command)
  2. Applies automatic codemods to fix deprecated fields in all workflows (like 'fix --write')
  3. Updates GitHub Actions versions in .github/aw/actions-lock.json (unless --no-actions is set)
  4. Compiles all workflows to generate lock files (like 'compile' command)

Flag behavior:
- Upgrade runs codemods, action version updates, and workflow compilation by default; use --no-fix to skip all three steps
- --no-actions and --no-compile are only applied when --no-fix is not set
- Copilot setup steps are created only when workflows use Copilot (including the default engine), or updated when they already exist
- --no-mcp and --no-skill skip updating Copilot setup steps and the dispatcher skill, respectively

DEPENDENCY HEALTH AUDIT:
Use --audit to check dependency health without performing upgrades. This includes:
- Outdated Go dependencies with available updates
- Security advisories from GitHub Security Advisory API
- Dependency maturity analysis (v0.x vs stable versions)
- Comprehensive dependency health report

The --audit flag skips the normal upgrade process.

This command upgrades all Markdown files in the workflow directory (default .github/workflows).`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` upgrade                              # Upgrade all workflows
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --no-fix                    # Refresh repository setup (skip codemods, actions, and compilation)
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --no-actions                # Skip updating GitHub Actions versions
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --no-compile                # Skip recompiling workflows (do not modify lock files)
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --create-pull-request       # Upgrade and open a pull request
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --create-pull-request --auto-merge           # Open a pull request and enable auto-merge
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --create-pull-request --auto-merge --yes  # Enable auto-merge for org upgrade pull requests
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --dir custom/workflows      # Upgrade workflows in custom directory
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --engine claude             # Override AI engine for compilation
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --repo owner/repo           # Upgrade workflows in another repository
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --repo owner/repo --repo 'org/service-*' --create-pull-request --yes
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org                # Preview upgrade pull requests across an organization
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --interactive --create-pull-request  # Select repositories and watch PR creation
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --enterprise my-enterprise --dry-run  # Preview accessible enterprise organizations
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --repos '*-service'  # Limit org mode to matching repositories
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --create-pull-request  # Open upgrade pull requests in org repositories
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --create-pull-request --yes  # Auto-accept per-repo confirmations for PR creation (required in CI)
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --create-issue  # Open issues in org repos with agentic workflows
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --org my-org --create-issue --yes  # Auto-accept per-repo confirmations (required in CI)
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --audit                     # Check dependency health without upgrading
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --audit --json              # Output audit results in JSON format
  ` + string(constants.CLIExtensionPrefix) + ` upgrade --pre-releases              # Include pre-release versions when upgrading the extension (stable releases are the default)`,
		Args: cobra.NoArgs,
		//nolint:largefunc // Interdependent flag validation must run before dispatch so no caller bypasses it.
		RunE: func(cmd *cobra.Command, args []string) error {
			verbose, _ := cmd.Flags().GetBool("verbose")
			dir, _ := cmd.Flags().GetString("dir")
			noFix, _ := cmd.Flags().GetBool("no-fix")
			createPRFlag, _ := cmd.Flags().GetBool("create-pull-request")
			prFlagAlias, _ := cmd.Flags().GetBool("pr")
			createPR := createPRFlag || prFlagAlias
			autoMerge, _ := cmd.Flags().GetBool("auto-merge")
			prMessage, _ := cmd.Flags().GetString("pr-message")
			createIssue, _ := cmd.Flags().GetBool("create-issue")
			yes, _ := cmd.Flags().GetBool("yes")
			noActions, _ := cmd.Flags().GetBool("no-actions")
			noCompile, _ := cmd.Flags().GetBool("no-compile")
			noAgent, _ := cmd.Flags().GetBool("no-agent")
			noMCP, _ := cmd.Flags().GetBool("no-mcp")
			noSkill, _ := cmd.Flags().GetBool("no-skill")
			auditFlag, _ := cmd.Flags().GetBool("audit")
			jsonOutput, _ := cmd.Flags().GetBool("json")
			disabledCodemods, _ := cmd.Flags().GetStringSlice("disable-codemod")
			skipExtensionUpgrade, _ := cmd.Flags().GetBool("skip-extension-upgrade")
			approveUpgrade, _ := cmd.Flags().GetBool("approve")
			preReleases, _ := cmd.Flags().GetBool("pre-releases")
			engineOverride, _ := cmd.Flags().GetString("engine")
			targetRepos, _ := cmd.Flags().GetStringArray("repo")
			batch := len(targetRepos) > 1 || (len(targetRepos) == 1 && isUpgradeRepoGlob(targetRepos[0]))
			targetRepo := ""
			if len(targetRepos) > 0 {
				targetRepo = targetRepos[0]
				if strings.TrimSpace(targetRepo) == "" {
					return errors.New("--repo cannot be empty")
				}
			}
			targetOrg, _ := cmd.Flags().GetString("org")
			repoGlobs, _ := cmd.Flags().GetStringSlice("repos")

			var rolloutErr error
			targetOrg, rolloutErr = configureOrgRollout(cmd, targetOrg, targetRepo, createPR, createIssue)
			if rolloutErr != nil {
				return rolloutErr
			}

			if err := requireAutoMergePR(autoMerge, createPR); err != nil {
				return err
			}

			if err := validateEngine(engineOverride); err != nil {
				return err
			}

			if targetRepo != "" && targetOrg != "" {
				return errors.New("cannot specify both --repo and --org flags; use --repo for a single repository or --org for organization-wide upgrades. Example: gh aw upgrade --repo owner/repo")
			}

			if len(repoGlobs) > 0 && targetOrg == "" {
				return errors.New("--repos requires --org or --enterprise to be specified")
			}

			if createIssue && targetOrg == "" {
				return errors.New("--create-issue requires --org to be specified")
			}

			if createPR && createIssue {
				return errors.New("cannot specify both --create-pull-request and --create-issue. Example: gh aw upgrade --org my-org --create-pull-request")
			}

			// Handle audit mode
			if auditFlag {
				enterprise, _ := cmd.Flags().GetString("enterprise")
				if targetRepo != "" || targetOrg != "" || enterprise != "" {
					return errors.New("--audit does not support --repo, --org, or --enterprise; run gh aw upgrade --audit in the target repository")
				}
				return runDependencyAudit(cmd.Context(), verbose, jsonOutput)
			}

			opts := upgradeOptions{
				ctx:                  cmd.Context(),
				relaunchFlags:        cmd.Flags(),
				verbose:              verbose,
				workflowDir:          dir,
				noFix:                noFix,
				noCompile:            noCompile,
				noActions:            noActions,
				noAgent:              noAgent,
				noMCP:                noMCP,
				noSkill:              noSkill,
				disabledCodemodIDs:   disabledCodemods,
				skipExtensionUpgrade: skipExtensionUpgrade,
				keepProjectVersion:   targetRepo == "" && targetOrg == "" && cmd.Flags().Changed("update-gh-aw-version"),
				approve:              approveUpgrade,
				preReleases:          preReleases,
				yes:                  yes,
				engineOverride:       engineOverride,
				autoMerge:            autoMerge,
				prMessage:            prMessage,
			}

			rollout := orgRolloutFromContext(cmd.Context())
			if batch {
				if rollout != nil && rollout.worker {
					return errors.New("--rollout-worker requires one concrete --repo")
				}
				return runUpgradeForRepos(cmd.Context(), targetRepos, opts, createPR, listUpgradeWildcardRepos, runUpgradeForTargetRepoFn)
			}
			if targetRepo != "" && (rollout == nil || !rollout.worker) {
				if err := ensureUpgradeExtension(opts); err != nil {
					return err
				}
				// Never relaunch from a target checkout: the original --repo
				// arguments would clone that target recursively inside itself.
				opts.skipExtensionUpgrade = true
			}
			if targetRepo != "" {
				return runUpgradeForTargetRepoFn(cmd.Context(), targetRepo, opts, createPR, verbose)
			}

			if targetOrg != "" {
				return runUpgradeForOrg(cmd.Context(), targetOrg, repoGlobs, opts, createPR, createIssue, verbose)
			}

			if createPR {
				if err := PreflightCheckForCreatePR(verbose); err != nil {
					return err
				}
				var err error
				opts.summary, err = newUpdatePRSummary(cmd.Context(), opts.workflowDir)
				if err != nil {
					return err
				}
			}

			if err := runUpgradeCommand(opts); err != nil {
				return err
			}

			if createPR {
				prBody, err := opts.summary.body(cmd.Context(), "upgrade")
				if err != nil {
					return err
				}
				prBody = appendUpdatePRReleaseHighlights(cmd.Context(), prBody, opts.prMessage, "")
				_, err = createPRWithChanges(cmd.Context(), "upgrade-agentic-workflows", "chore: upgrade agentic workflows",
					updatePRTitle("Upgrade agentic workflows"), prBody, verbose, opts.autoMerge)
				return err
			}
			return nil
		},
	}

	addEngineFlag(cmd)
	cmd.Flags().StringArrayP("repo", "r", nil, "Target repository ([HOST/]owner/repo format); repeatable, supports owner/repo* patterns. Defaults to current repository")
	cmd.Flags().StringP("dir", "d", "", "Workflow directory (default: $GH_AW_WORKFLOWS_DIR or .github/workflows)")
	cmd.Flags().Bool("no-fix", false, "Skip codemods, action version updates, and workflow compilation (refresh repository setup only)")
	cmd.Flags().Bool("no-actions", false, "Skip updating GitHub Actions versions (ignored when --no-fix is set)")
	cmd.Flags().Bool("no-compile", false, "Skip recompiling workflows (do not modify lock files; ignored when --no-fix is set)")
	cmd.Flags().Bool("no-agent", false, "Deprecated compatibility flag; skip legacy agent cleanup")
	_ = cmd.Flags().MarkHidden("no-agent")
	cmd.Flags().Bool("no-mcp", false, "Skip updating GitHub Copilot Agent MCP server setup steps")
	cmd.Flags().Bool("no-skill", false, "Skip updating the agentic-workflows dispatcher skill")
	cmd.Flags().StringSlice("disable-codemod", nil, "Disable specific codemod IDs during the fix step (repeatable)")
	cmd.Flags().Bool("create-pull-request", false, "Create a pull request with the upgrade changes")
	cmd.Flags().Bool("pr", false, "Alias for --create-pull-request")
	cmd.Flags().Bool("auto-merge", false, "Enable auto-merge on the created pull request (requires --create-pull-request)")
	addPRMessageFlag(cmd)
	_ = cmd.Flags().MarkHidden("pr") // Hide the short alias from help output
	cmd.Flags().Bool("create-issue", false, "Open a GitHub issue in each org repository with agentic workflows (requires --org)")
	cmd.Flags().BoolP("yes", "y", false, "Auto-accept upgrade confirmations (required in CI for org mode)")
	cmd.Flags().Bool("audit", false, "Check dependency health without performing upgrades")
	cmd.Flags().Bool("pre-releases", false, "Include pre-release versions when checking for extension upgrades; pre-releases are installed by exact tag")
	cmd.Flags().Bool("approve", false, "Approve all safe update changes. When strict mode is active (the default), the compiler emits warnings for new restricted secrets or unapproved action additions/removals not present in the existing gh-aw-manifest. Use this flag to approve and skip safe update enforcement")
	cmd.Flags().Bool("skip-extension-upgrade", false, "Skip automatic extension upgrade (used internally to prevent recursion after upgrade)")
	_ = cmd.Flags().MarkHidden("skip-extension-upgrade")
	cmd.Flags().String("org", "", "Preview or create upgrade pull requests across an organization")
	addOrgRolloutFlags(cmd)
	cmd.Flags().StringSlice("repos", nil, "Limit --org or --enterprise to repositories matching one or more glob patterns")
	addJSONFlag(cmd)

	// Register completions
	RegisterEngineFlagCompletion(cmd)
	RegisterDirFlagCompletion(cmd, "dir")
	addUpdateJSONLFlag(cmd)

	return cmd
}

// runDependencyAudit performs a dependency health audit
func runDependencyAudit(ctx context.Context, verbose bool, jsonOutput bool) error {
	upgradeLog.Print("Running dependency health audit")

	// Generate comprehensive report
	report, err := GenerateDependencyReport(ctx, verbose)
	if err != nil {
		return fmt.Errorf("failed to generate dependency report: %w", err)
	}

	// Display the report
	if jsonOutput {
		return DisplayDependencyReportJSON(report)
	}
	DisplayDependencyReport(report)

	return nil
}

// upgradeOptions holds parameters for runUpgradeCommand.
type upgradeOptions struct {
	ctx                  context.Context
	relaunchFlags        *pflag.FlagSet
	verbose              bool
	workflowDir          string
	noFix                bool
	noCompile            bool
	noActions            bool
	noAgent              bool
	noMCP                bool
	noSkill              bool
	disabledCodemodIDs   []string
	skipExtensionUpgrade bool
	keepProjectVersion   bool
	approve              bool
	preReleases          bool
	yes                  bool
	engineOverride       string
	autoMerge            bool
	prMessage            string
	summary              *updatePRSummary
	batchResult          *orgRolloutResult
}

// runUpgradeCommand executes the upgrade process
//
//nolint:largefunc // Upgrade side effects require ordered progress reporting and independent failure handling.
func runUpgradeCommand(opts upgradeOptions) (runErr error) {
	opts.ctx = ctxutil.OrBackground(opts.ctx)
	if err := opts.ctx.Err(); err != nil {
		return err
	}
	upgradeLog.Printf("Running upgrade command: verbose=%v, workflowDir=%s, noFix=%v, noCompile=%v, noActions=%v, disabledCodemodIDs=%v, skipExtensionUpgrade=%v",
		opts.verbose, opts.workflowDir, opts.noFix, opts.noCompile, opts.noActions, opts.disabledCodemodIDs, opts.skipExtensionUpgrade)

	if err := ensureUpgradeExtension(opts); err != nil {
		return err
	}

	workflowDir, err := resolveUpgradeWorkflowDir(opts.workflowDir)
	if err != nil {
		return err
	}
	info, err := os.Stat(workflowDir)
	workflowDirExists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to inspect workflow directory: %w", err)
	}
	if workflowDirExists && !info.IsDir() {
		return fmt.Errorf("workflow directory %s is not a directory", workflowDir)
	}
	upgradeSources := workflowDirExists && !onlySplitCallers(workflowDir, nil)
	finish, err := observeUpdateChanges(opts.ctx, workflowDir)
	if err != nil {
		return err
	}
	defer func() {
		runErr = errors.Join(runErr, finish())
		if runErr == nil {
			fmt.Fprintln(os.Stderr, "")
			fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Upgrade complete"))
		}
	}()

	if !opts.keepProjectVersion {
		if err := updateUpgradeProjectVersion(GetVersion()); err != nil {
			return err
		}
	}

	// Step 1: Update dispatcher skill and related Copilot artifacts (like init command)
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Updating dispatcher skill..."))
	upgradeLog.Print("Updating dispatcher skill")

	if err := updateCopilotArtifacts(opts, workflowDir); err != nil {
		upgradeLog.Printf("Failed to update dispatcher skill: %v", err)
		return fmt.Errorf("failed to update dispatcher skill: %w", err)
	}
	if err := opts.ctx.Err(); err != nil {
		return err
	}

	if opts.verbose {
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Updated dispatcher skill"))
	}

	// Step 2: Apply codemods to all workflows (unless --no-fix is specified)
	if !opts.noFix && upgradeSources {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Applying codemods to all workflows..."))
		upgradeLog.Print("Applying codemods to all workflows")

		fixConfig := FixConfig{
			Ctx:                        opts.ctx,
			WorkflowIDs:                nil, // nil means all workflows
			Write:                      true,
			Verbose:                    opts.verbose,
			WorkflowDir:                workflowDir,
			DisabledCodemodIDs:         opts.disabledCodemodIDs,
			SkipInstructionFileUpdates: true,
		}
		fixConfig.OnApplied = func(file string, fixes []string) {
			if opts.summary != nil {
				opts.summary.recordFix(file, fixes)
			}
			if reporter := updateReporter(opts.ctx); reporter != nil {
				reporter.recordError(emitUpdateEvent(opts.ctx, updateJSONLEvent{Event: "codemod", Path: updateJSONLRelativePath(file), Codemods: fixes}))
			}
		}

		if err := RunFix(fixConfig); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("failed to apply codemods: %w", err))
			reportUpdateWarning(opts.ctx, "codemods", err)
			upgradeLog.Printf("Failed to apply codemods: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to apply codemods: %v", err)))
		}
	} else if !workflowDirExists && !opts.noFix {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No workflow directory found; skipping workflow-dependent phases."))
	} else if opts.noFix {
		upgradeLog.Print("Skipping codemods (--no-fix specified)")
		if opts.verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping codemods (--no-fix specified)"))
		}
	}
	if err := opts.ctx.Err(); err != nil {
		return errors.Join(runErr, err)
	}

	// Step 3: Update GitHub Actions versions (unless --no-fix or --no-actions is specified)
	if !opts.noFix && !opts.noActions {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Updating GitHub Actions versions..."))
		upgradeLog.Print("Updating GitHub Actions versions")

		if err := UpdateActions(opts.ctx, false, opts.verbose, false, 0); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("failed to update actions: %w", err))
			reportUpdateWarning(opts.ctx, "actions", err)
			upgradeLog.Printf("Failed to update actions: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to update actions: %v", err)))
		} else {
			if opts.verbose {
				fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Updated GitHub Actions versions"))
			}

			// Only update "uses:" references in source .md files when actions-lock.json
			// was successfully updated, so both files stay in sync. Compilation is
			// deferred to Step 4.
			if upgradeSources {
				upgradeLog.Print("Updating action references in workflow .md files")
				if err := UpdateActionsInWorkflowFiles(opts.ctx, workflowDir, opts.engineOverride, opts.verbose, false, true, 0, false); err != nil {
					runErr = errors.Join(runErr, fmt.Errorf("failed to update action references: %w", err))
					reportUpdateWarning(opts.ctx, "workflow_actions", err)
					msg := fmt.Sprintf("Failed to update action references in workflow files: %v", err)
					upgradeLog.Print(msg)
					fmt.Fprintln(os.Stderr, console.FormatWarningMessage(""+msg))
				}
			}
		}
	} else {
		if opts.noFix {
			upgradeLog.Print("Skipping action updates (--no-fix specified)")
			if opts.verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping action updates (--no-fix specified)"))
			}
		} else if opts.noActions {
			upgradeLog.Print("Skipping action updates (--no-actions specified)")
			if opts.verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping action updates (--no-actions specified)"))
			}
		}
	}
	if err := opts.ctx.Err(); err != nil {
		return errors.Join(runErr, err)
	}

	// Step 4: Compile all workflows (unless --no-fix or --no-compile is specified)
	if !opts.noFix && !opts.noCompile && upgradeSources {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Compiling all workflows..."))
		upgradeLog.Print("Compiling all workflows")

		// Use the shared directory compile pipeline so post-processing, including
		// maintenance workflow generation and implicit expiry reconciliation, runs.
		if compileErr := compileWorkflowsForUpdate(opts.ctx, nil, opts.workflowDir, opts.engineOverride, opts.verbose, opts.approve); compileErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("failed to compile workflows: %w", compileErr))
			reportUpdateWarning(opts.ctx, "compilation", compileErr)
			upgradeLog.Printf("Failed to compile workflows: %v", compileErr)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to compile workflows: %v", compileErr)))
		}
		if err := opts.ctx.Err(); err != nil {
			return errors.Join(runErr, err)
		}
	} else {
		if opts.noFix {
			upgradeLog.Print("Skipping compilation (--no-fix specified)")
			if opts.verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping compilation (--no-fix specified)"))
			}
		} else if opts.noCompile {
			upgradeLog.Print("Skipping compilation (--no-compile specified)")
			if opts.verbose {
				fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Skipping compilation (--no-compile specified)"))
			}
		}
	}

	// Step 4b: Update container image digest pins (unless --no-fix or --no-actions is specified)
	// Container pins are stored alongside action pins in .github/aw/actions-lock.json.
	// This runs AFTER compilation so that the compiled lock files already reflect the
	// current AWF version; stale pins from superseded versions are pruned and new
	// versions are resolved in a single pass.  When --no-compile is set, the existing
	// lock files are used as-is — pins are still pruned and refreshed against whatever
	// lock files are currently on disk.
	if !opts.noFix && !opts.noActions && workflowDirExists {
		upgradeLog.Print("Updating container image digest pins")
		newPins, err := UpdateContainerPins(opts.ctx, workflowDir, opts.verbose)
		if err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("failed to update container pins: %w", err))
			reportUpdateWarning(opts.ctx, "containers", err)
			upgradeLog.Printf("Failed to update container pins: %v", err)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to update container pins: %v", err)))
		} else if opts.verbose {
			fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Updated container image pins"))
		}
		if err := opts.ctx.Err(); err != nil {
			return errors.Join(runErr, err)
		}
		if newPins && !opts.noCompile && upgradeSources {
			upgradeLog.Print("Recompiling workflows to embed new container digest pins")
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Recompiling workflows to embed container digest pins..."))
			if recompileErr := recompileAllWorkflows(opts.ctx, opts.workflowDir, opts.engineOverride, opts.verbose, opts.approve); recompileErr != nil {
				runErr = errors.Join(runErr, fmt.Errorf("failed to recompile after container pin update: %w", recompileErr))
				reportUpdateWarning(opts.ctx, "compilation", recompileErr)
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to recompile after container pin update: %v", recompileErr)))
			}
		}
	}

	runErr = errors.Join(runErr, opts.ctx.Err())
	if runErr != nil {
		return runErr
	}

	return nil
}

// Check the extension before changing into any remote checkout. A successful
// self-upgrade relaunches the original CLI invocation, preserving its targets.
func ensureUpgradeExtension(opts upgradeOptions) error {
	if opts.skipExtensionUpgrade {
		return nil
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Checking gh-aw extension version..."))
	upgraded, installPath, err := upgradeExtensionIfOutdated(opts.ctx, opts.verbose, opts.preReleases)
	if err != nil {
		return err
	}
	if !upgraded {
		return nil
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Continuing upgrade with newly installed version..."))
	// The captured install path remains valid after the running binary is renamed.
	if err := relaunchUpgradeWithContext(opts.ctx, "--skip-extension-upgrade", installPath, opts.relaunchFlags); err != nil {
		return err
	}
	return &ExitCodeError{Code: 0}
}

// updateCopilotArtifacts updates the dispatcher skill and related Copilot setup artifacts.
func updateCopilotArtifacts(opts upgradeOptions, workflowDir string) (runErr error) {
	// Update dispatcher skill
	if err := ensureAgenticWorkflowsDispatcher(ctxutil.OrBackground(opts.ctx), opts.verbose, opts.noSkill, true); err != nil {
		upgradeLog.Printf("Failed to update dispatcher skill: %v", err)
		return fmt.Errorf("failed to update dispatcher skill: %w", err)
	}

	usesCopilot := upgradeUsesCopilot(opts, workflowDir)
	if !opts.noAgent {
		gitRoot, err := gitutil.FindGitRoot()
		if err != nil {
			return err
		}
		agentPath := filepath.Join(gitRoot, ".github", "agents", "agentic-workflows.md")
		if _, err := os.Stat(agentPath); usesCopilot || err == nil {
			if err := deleteLegacyAgentFiles(opts.verbose); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("failed to delete legacy agent files: %w", err))
				upgradeLog.Printf("Failed to delete legacy agent files: %v", err)
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to delete legacy agent files: %v", err)))
			}
		}
	}

	// Upgrade copilot-setup-steps.yml version
	if !opts.noMCP {
		setupPath := filepath.Join(workflowDir, "copilot-setup-steps.yml")
		_, setupErr := os.Stat(setupPath)
		if _, dirErr := os.Stat(workflowDir); dirErr == nil && (usesCopilot || setupErr == nil) {
			actionMode := workflow.DetectActionMode(GetVersion())
			if err := upgradeCopilotSetupStepsInDir(opts.ctx, opts.verbose, actionMode, GetVersion(), workflowDir); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("failed to upgrade copilot-setup-steps.yml: %w", err))
				upgradeLog.Printf("Failed to upgrade copilot-setup-steps.yml: %v", err)
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Failed to upgrade copilot-setup-steps.yml: %v", err)))
			}
		}
	}

	return runErr
}

func resolveUpgradeWorkflowDir(workflowDir string) (string, error) {
	gitRoot, err := gitutil.FindGitRoot()
	if err != nil {
		return "", err
	}
	if workflowDir == "" {
		workflowDir = constants.GetWorkflowDir()
	}
	if !filepath.IsAbs(workflowDir) {
		workflowDir = filepath.Join(gitRoot, workflowDir)
	}
	return filepath.Clean(workflowDir), nil
}

func upgradeUsesCopilot(opts upgradeOptions, workflowDir string) bool {
	if opts.engineOverride != "" {
		return strings.EqualFold(opts.engineOverride, "copilot")
	}
	mdFiles, err := getMarkdownWorkflowFiles(workflowDir)
	if err != nil {
		upgradeLog.Printf("Could not scan workflow engines: %v", err)
		return false
	}
	mdFiles, err = filterMarkdownFilesWithFrontmatter(mdFiles)
	if err != nil {
		upgradeLog.Printf("Could not filter workflow engines: %v", err)
		return false
	}
	for _, file := range mdFiles {
		content, err := os.ReadFile(file)
		if err != nil {
			upgradeLog.Printf("Could not read workflow engine from %s: %v", file, err)
			continue
		}
		engineID, err := workflow.NewCompiler().ResolveEffectiveEngineID(string(content), file)
		if err != nil {
			upgradeLog.Printf("Could not resolve workflow engine from %s: %v", file, err)
			continue
		}
		if strings.EqualFold(engineID, "copilot") {
			return true
		}
	}
	return false
}

// relaunchUpgradeWithContext re-executes the current binary with the original command-line
// arguments plus the provided extraFlag. stdin/stdout/stderr are forwarded to the child
// process. The function blocks until the child exits and returns its error.
// It is used after a successful extension upgrade so that the freshly-installed binary
// (which carries the new version string) handles all subsequent work.
//
// exeOverride, when non-empty, is used directly as the executable path instead of
// calling os.Executable(). On Linux the caller should pass the pre-rename install
// path because os.Executable() returns a "(deleted)"-suffixed path after the binary
// has been renamed out of the way during the upgrade.
func relaunchUpgradeWithContext(ctx context.Context, extraFlag string, exeOverride string, flagSets ...*pflag.FlagSet) error {
	allowedExtraFlags := map[string]struct{}{
		"--skip-extension-upgrade": {},
	}
	if _, ok := allowedExtraFlags[extraFlag]; !ok {
		return fmt.Errorf("invalid relaunch flag %q: expected --skip-extension-upgrade", extraFlag)
	}

	exe, err := resolveUpgradeRelaunchExecutable(exeOverride)
	if err != nil {
		return err
	}

	// Explicitly copy os.Args[1:] so appending the extra flag does not modify
	// the original slice backing array.
	extraArgs := []string{extraFlag}
	if updateReporter(ctx) != nil {
		extraArgs = append(extraArgs, "--jsonl-continuation")
	}
	var flags *pflag.FlagSet
	for _, flagSet := range flagSets {
		flags = flagSet
		break
	}
	newArgs := upgradeRelaunchArgs(os.Args[1:], extraArgs, flags)
	if !validUpgradeRelaunchArgs(newArgs) {
		return errors.New("invalid relaunch arguments: argument contains invalid control characters. Example: compile .github/workflows/example.md")
	}
	upgradeLog.Printf("Re-launching with new binary: %s (argument count: %d)", exe, len(newArgs))

	// #nosec G204 -- exe is validated as an absolute path above and originates from
	// os.Executable() or the known install path. newArgs forwards os.Args[1:] (user-controlled)
	// plus a hardcoded flag; exec.Command passes arguments directly to execve(2) without
	// invoking a shell, so shell-injection (CWE-78) is not possible regardless of argv content.
	cmd := exec.CommandContext(ctx, exe, newArgs...)
	configureUpgradeRelaunchCancellation(cmd)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	var forwarder *updateJSONLForwarder
	if updateReporter(ctx) != nil {
		forwarder = &updateJSONLForwarder{ctx: ctx}
		cmd.Stdout = forwarder
	}

	runErr := cmd.Run()
	runErr = errors.Join(runErr, ctx.Err())
	if forwarder != nil {
		if err := forwarder.finish(); err != nil {
			runErr = errors.Join(runErr, err)
		}
	}
	if ctx.Err() != nil {
		return runErr
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			// Preserve the child's exit code so the entry-point can propagate it.
			return errors.Join(&ExitCodeError{Code: exitErr.ExitCode()}, runErr)
		}
		return runErr
	}
	return nil
}

func upgradeRelaunchArgs(args, extra []string, flags *pflag.FlagSet) []string {
	insert := len(args)
	skipValue := false
	for i, arg := range args {
		if flags == nil {
			break
		}
		if skipValue {
			skipValue = false
			continue
		}
		if arg == "--" {
			insert = i
			break
		}
		if name, ok := strings.CutPrefix(arg, "--"); ok {
			if strings.Contains(name, "=") {
				continue
			}
			if flag := flags.Lookup(name); flag != nil && flag.NoOptDefVal == "" {
				skipValue = true
			}
		} else if strings.HasPrefix(arg, "-") {
			for j := 1; j < len(arg); j++ {
				flag := flags.ShorthandLookup(arg[j : j+1])
				if flag == nil {
					break
				}
				if flag.NoOptDefVal == "" {
					if j == len(arg)-1 {
						skipValue = true
					}
					break
				}
			}
		}
	}
	result := make([]string, 0, len(args)+len(extra))
	result = append(result, args[:insert]...)
	result = append(result, extra...)
	return append(result, args[insert:]...)
}

func configureUpgradeRelaunchCancellation(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			killErr := cmd.Process.Kill()
			if killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
				return errors.Join(err, killErr)
			}
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
}

func resolveUpgradeRelaunchExecutable(exeOverride string) (string, error) {
	exe := exeOverride
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("failed to determine executable path: %w", err)
		}
		// Resolve symlinks to ensure we exec the real binary, not a wrapper.
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		} else {
			upgradeLog.Printf("Failed to resolve symlink for executable %s (using as-is): %v", exe, err)
		}
	}
	// Both sources are trusted OS paths; validate before starting the process.
	validated, err := fileutil.ValidateExecutablePath(exe)
	if err != nil {
		return "", fmt.Errorf("invalid executable path %q: %w", exe, err)
	}
	return validated, nil
}

func validUpgradeRelaunchArgs(args []string) bool {
	var messageValue, flagsEnded bool
	whitespace := strings.NewReplacer("\n", "", "\r", "", "\t", "")
	for _, arg := range args {
		isMessage := messageValue
		messageValue = false
		if !isMessage && !flagsEnded {
			if value, ok := strings.CutPrefix(arg, "--pr-message="); ok {
				arg = value
				isMessage = true
			} else {
				switch arg {
				case "--":
					flagsEnded = true
				case "--pr-message":
					messageValue = true
				}
			}
		}
		if isMessage {
			arg = whitespace.Replace(arg)
		}
		if containsControlCharacters(arg) {
			return false
		}
	}
	return true
}
