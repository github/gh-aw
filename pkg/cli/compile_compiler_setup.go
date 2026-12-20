package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
)

var compileCompilerSetupLog = logger.New("cli:compile_compiler_setup")

// resetActionPinsFile resets the action_pins.json file to an empty state
func resetActionPinsFile() error {
	compileCompilerSetupLog.Print("Resetting action_pins.json to empty state")

	// Get the path to action_pins.json relative to the repository root
	// This assumes the command is run from the repository root
	actionPinsPath := filepath.Join("pkg", "workflow", "data", "action_pins.json")

	// Check if file exists
	if _, err := os.Stat(actionPinsPath); os.IsNotExist(err) {
		compileCompilerSetupLog.Printf("action_pins.json does not exist at %s, skipping reset", actionPinsPath)
		return nil
	}

	// Create empty structure matching the schema
	emptyData := map[string]any{
		"entries": map[string]any{},
	}

	// Marshal with pretty printing
	data, err := json.MarshalIndent(emptyData, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal empty action pins: %w", err)
	}

	// Add trailing newline for prettier compliance
	data = append(data, '\n')

	// Write the file
	if err := os.WriteFile(actionPinsPath, data, constants.FilePermPublic); err != nil {
		return fmt.Errorf("failed to write action_pins.json: %w", err)
	}

	compileCompilerSetupLog.Printf("Successfully reset %s to empty state", actionPinsPath)
	return nil
}

// createAndConfigureCompiler creates a new compiler instance and configures it
// based on the provided configuration
func createAndConfigureCompiler(config CompileConfig, count int) *workflow.Compiler {
	compileCompilerSetupLog.Printf("Creating compiler with config: verbose=%v, validate=%v, strict=%v, trialMode=%v",
		config.Verbose, config.Validate, config.Strict, config.TrialMode)

	// Handle force refresh action pins - reset the source action_pins.json file
	if config.ForceRefreshActionPins {
		if err := resetActionPinsFile(); err != nil {
			compileCompilerSetupLog.Printf("Warning: failed to reset action_pins.json: %v", err)
		}
	}

	batch := !config.Verbose && count > 1
	_, splitSet := config.ExplicitBoolFlags["split"]
	o := workflow.CompilerOptions{
		Verbose: config.Verbose, BatchMode: batch, Quiet: batch, EngineOverride: config.EngineOverride,
		Validate: config.Validate, Lint: !config.SkipLint, FailFast: config.FailFast, ReadOnly: config.ReadOnly,
		NoEmit: config.NoEmit || config.ReadOnly, StrictMode: config.Strict, AllowActionRefs: config.AllowActionRefs,
		ForceStaged: config.Staged, DryRun: config.DryRun, EnvironmentOverride: config.EnvironmentOverride,
		RequireSelfHostedRunners: config.RequireSelfHostedRunners, NoLogo: config.NoLogo, Split: config.Split, SplitSet: splitSet,
		TrialMode: config.TrialMode, UseSamples: config.UseSamples, RefreshStopTime: config.RefreshStopTime,
		ForceRefreshActionPins: config.ForceRefreshActionPins, Approve: config.Approve,
		RequireDocker: config.ValidateImages, GHESCompat: config.GHESCompat,
		ActionMode: compileActionMode(config.ActionMode, config.ActionTag), ActionTag: config.ActionTag, ActionsRepo: config.ActionsRepo,
		DefaultGHHost: &config.defaultGHHost,
	}
	if config.TrialMode {
		o.TrialLogicalRepoSlug = config.TrialLogicalRepoSlug
	}
	if config.Validate {
		o.ActionAdvisoryChecker = actioncache.NewActionAdvisoryChecker(nil)
	}
	if config.activeModels != nil || config.DryRun {
		o.ConfiguredModelValidator = func(data *workflow.WorkflowData) []string {
			return configuredModelValidationMessages(data, config.activeModels, config.DryRun)
		}
	}
	if config.PriorManifestFile != "" {
		if err := loadPriorManifestFile(&o, config.PriorManifestFile); err != nil {
			compileCompilerSetupLog.Printf("Failed to load prior manifest file %s: %v (safe update will fall back to git HEAD / filesystem)", config.PriorManifestFile, err)
		}
	}
	setupRepositoryContext(&o, config)
	return workflow.NewFileCompiler(o)
}

func compileActionMode(mode, tag string) workflow.ActionMode {
	if tag != "" && mode != string(workflow.ActionModeAction) {
		return workflow.ActionModeRelease
	}
	if workflow.ActionMode(mode).IsValid() {
		return workflow.ActionMode(mode)
	}
	return workflow.DetectActionMode(GetVersion())
}

// setupRepositoryContext sets the repository slug for schedule scattering
func setupRepositoryContext(options *workflow.CompilerOptions, config CompileConfig) {
	compileCompilerSetupLog.Print("Setting up repository context")

	// If a schedule seed is explicitly provided, use it directly
	if config.ScheduleSeed != "" {
		// Validate owner/repo format: must contain exactly one '/' with non-empty parts
		parts := strings.SplitN(config.ScheduleSeed, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			compileCompilerSetupLog.Printf("Invalid --schedule-seed value %q: expected 'owner/repo' format", config.ScheduleSeed)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(
				fmt.Sprintf("--schedule-seed %q is not in 'owner/repo' format; ignoring and falling back to git remote detection", config.ScheduleSeed),
			))
		} else {
			options.RepositorySlug = config.ScheduleSeed
			options.RepositorySlugLocked = true
			compileCompilerSetupLog.Printf("Repository slug overridden via --schedule-seed: %s", config.ScheduleSeed)
			return
		}
	}

	// Set repository slug for schedule scattering
	repoSlug := getRepositorySlugFromRemotePreferringUpstream()
	if repoSlug != "" {
		options.RepositorySlug = repoSlug
		compileCompilerSetupLog.Printf("Repository slug set: %s", repoSlug)
	} else {
		compileCompilerSetupLog.Print("No repository slug found")
	}
}

// loadPriorManifestFile reads a JSON file containing pre-cached manifests and
// registers each entry with the compiler.  The file must contain a JSON object
// mapping lock-file paths to serialised lockmanifest.Manifest objects, as written by
// writePriorManifestFile in the MCP server startup path.
func loadPriorManifestFile(options *workflow.CompilerOptions, filePath string) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read prior manifest file: %w", err)
	}

	var raw map[string]*json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("unmarshal prior manifest file: %w", err)
	}

	manifests := make(map[string]*lockmanifest.Manifest, len(raw))
	for lockFile, msg := range raw {
		if msg == nil {
			// nil entry means "treat as empty manifest" (new workflow with no prior lock file)
			manifests[lockFile] = nil
			continue
		}
		var m lockmanifest.Manifest
		if err := json.Unmarshal(*msg, &m); err != nil {
			compileCompilerSetupLog.Printf("Skipping malformed manifest for %s: %v", lockFile, err)
			continue
		}
		manifests[lockFile] = &m
	}

	options.PriorManifests = manifests
	compileCompilerSetupLog.Printf("Loaded %d pre-cached manifest(s) from %s", len(manifests), filePath)
	return nil
}
