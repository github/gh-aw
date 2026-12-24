package workflow

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/constants"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/goccy/go-yaml"
)

var workflowLog = logger.New("workflow:compiler")

const (
	// MaxLockFileSize is the maximum allowed size for generated lock workflow files (500KB)
	MaxLockFileSize = 512000 // 500KB in bytes

	// MaxExpressionSize is the maximum allowed size for GitHub Actions expression values (21KB)
	// This includes environment variable values, if conditions, and other expression contexts
	// See: https://docs.github.com/en/actions/learn-github-actions/usage-limits-billing-and-administration
	MaxExpressionSize = 21000 // 21KB in bytes

	// MaxPromptChunkSize is the maximum size for each chunk when splitting prompt text (20KB)
	// This limit ensures each heredoc block stays under GitHub Actions step size limits (21KB)
	MaxPromptChunkSize = 20000 // 20KB limit for each chunk

	// MaxPromptChunks is the maximum number of chunks allowed when splitting prompt text
	// This prevents excessive step generation for extremely large prompt texts
	MaxPromptChunks = 5 // Maximum number of chunks

	// missingPermissionsDefaultToolsetWarning explains why strict mode was downgraded to warning.
	missingPermissionsDefaultToolsetWarning = "Some of the GitHub tools will not be available until the missing permissions are granted."
)

//go:embed schemas/github-workflow.json
var githubWorkflowSchema string

// Resolve the mode on the file snapshot, before parsing decides whether to
// inline imports. Never carry an inherited mode to the next file in a batch.
func (c *Compiler) diskInputsFor(path string) fileInputs {
	file := c.inputsFor(path)
	if c.splitSet || c.split || c.stringInput || c.verifyAuthorization {
		return file
	}
	lock := stringutil.MarkdownToLockFile(path)
	if c.worker != nil {
		c.worker.reads.recordPath(lock)
	}
	if info, err := os.Lstat(lock); err == nil && info.Mode().IsRegular() {
		metadata, err := ReadLockMetadataFromHeader(lock)
		if err != nil {
			workflowLog.Printf("Cannot read prior lock metadata for %s: %v", lock, err)
		} else if metadata != nil && metadata.SplitMetadata != nil {
			file.split = metadata.CompilationMode == "split" && metadata.SplitRole == "callee"
		}
	}
	return file
}

// CompileWorkflow compiles a workflow markdown file into a GitHub Actions YAML file.
// It reads the file from disk, parses frontmatter and markdown sections, and generates
// the corresponding workflow YAML. Returns the compiled workflow data or an error.
//
// The compilation process includes:
//   - Reading and parsing the markdown file
//   - Extracting frontmatter configuration
//   - Validating workflow configuration
//   - Generating GitHub Actions YAML
//   - Writing the compiled workflow to a .lock.yml file
//
// This is the main entry point for compiling workflows from disk. For compiling
// pre-parsed workflow data, use CompileWorkflowData instead.
func (c *Compiler) CompileWorkflow(markdownPath string) error {
	// Parse the markdown file
	workflowLog.Printf("Parsing workflow file")
	file := c.diskInputsFor(markdownPath)
	workflowData, err := c.parseFile(file)
	if err != nil {
		// ParseWorkflowFile already returns formatted compiler errors; pass them through.
		if isFormattedCompilerError(err) {
			return err
		}

		// Fallback for any unformatted error that slipped through.
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	_, err = c.compileWorkflowData(workflowData, file, c.workflowOutput())
	return err
}

func (c *Compiler) beginCompilation(workflowData *WorkflowData, file fileInputs) (*compilation, error) {
	engines := c.newEngineBinding()
	maps.Copy(engines.engineCatalog.definitions, workflowData.EngineDefinitions.ByID)
	for _, def := range workflowData.EngineDefinitions.DeclaredRuntimes {
		if err := engines.engineRegistry.registerDeclaredRuntime(def); err != nil {
			c.workflowReads = workflowReadRecorder{} // Setup failed before any file reads.
			return nil, formatCompilerError(file.path, "error", err.Error(), err)
		}
	}
	c.ensureSharedActionCacheAndResolver()
	c.configureGHESCompatibility()
	if c.ghesArtifactCompat {
		actionPinsLog.Print("GHES compatibility mode enabled: artifact actions will use v3-compatible pins")
	}
	settings := c.bindBuildSettings(workflowData, file)
	build := c.newBuild(file, settings, engines)
	build.settings.stringInput = c.stringInput || (workflowData.Document.Source != nil && workflowData.Document.Source.IsVirtual())
	build.settings.importCache = c.getSharedImportCache().WithContext(file.ctx)
	c.activeImports = build.settings.importCache
	build.refs = build.settings.newActionReferences(build.compileState.pins)
	build.compileState.sandboxedSteps.count = workflowData.SandboxedAgentStepCount
	build.compileState.cache = &buildCache{}
	build.compileState.features.adaptive = c.bindAdaptiveRouting(workflowData)
	return build, nil
}

func (c *Compiler) newBuild(file fileInputs, settings buildSettings, engines engineBinding) *compilation {
	c.report.Totals()
	return &compilation{
		settings: operation{
			buildSettings: settings, compilerServices: c.compilerServices,
			ctx: file.ctx, markdownPath: file.path, workflowIdentifier: file.identifier, repositorySlug: file.repositorySlug,
			report: c.report, pinWarning: c.pinWarning, stringInput: c.stringInput, importCache: c.importCache,
		},
		engines: engines, worker: c.worker,
		allowedDomainsCache: make(map[string]allowedDomain),
		compileState:        compileState{pins: &pinEvidence{}},
	}
}

// Include observations go to the worker's recorder. Direct reads also count
// when validation fails, before there is a result to return.
func (c *Compiler) finishOperation(op *operation) {
	if c.engineReleaseCache == nil {
		c.engineReleaseCache = op.engineReleaseCache
	}
	c.activeImports = nil
	c.workflowReads = op.workflowReads
	c.collectWorkflowReads()
}

func (p *pinEvidence) recordActionResolutionFailure(failure pinFailure) {
	p.actionResolutionFailures = append(p.actionResolutionFailures, failure)
}

func (p *pinEvidence) recordDockerImages(images []string, pins []lockmanifest.Container) {
	p.dockerImages = mergeDockerImages(p.dockerImages, images)
	p.dockerImagePins = mergeDockerImagePins(p.dockerImagePins, pins)
}

// Combine source failures with this build's lookups (including safe outputs).
// Result and manifest sorting must not reorder the build's evidence.
func (p pinEvidence) allActionResolutionFailures(data *WorkflowData) []lockmanifest.ResolutionFailure {
	var out []lockmanifest.ResolutionFailure
	add := func(ref actionpins.ResolutionFailure) {
		out = append(out, lockmanifest.ResolutionFailure{Repo: ref.Repo, Ref: ref.Ref, ErrorType: string(ref.ErrorType)})
	}
	if data != nil {
		for _, ref := range data.Document.UnresolvedActions {
			add(ref)
		}
	}
	for _, failure := range p.actionResolutionFailures {
		add(failure.ResolutionFailure)
	}
	return out
}

func (c *compilation) buildCompileResult(data *WorkflowData) *CompileResult {
	failures := c.compileState.pins.allActionResolutionFailures(data)
	slices.SortFunc(failures, lockmanifest.CompareResolutionFailures)
	return &CompileResult{
		WorkQueue:                c.compileState.features.queue,
		DynamicSecretReferences:  slices.Clone(c.compileState.dynamicSecretReferences),
		ActionResolutionFailures: failures,
		CompiledVersion:          c.settings.emittedVersion(),
		RuntimeRequirements:      cloneRuntimeRequirements(c.compileState.cache.runtimeRequirements),
		FrontmatterHash:          data.Document.FrontmatterHash,
		BodyHash:                 data.Document.BodyHash,
	}
}

func (c *operation) configureGHESCompatibility() {
	if c.ghesCompatConfigured {
		return
	}
	c.ghesCompatConfigured = true
	repoConfig, err := c.loadRepoConfig()
	c.ghesArtifactCompat = c.ghesCompatFromCLI || (err == nil && repoConfig != nil && repoConfig.GHES)
}

// prepareWorkflow runs on the build's private copy, including for callers that
// supply or edit a parsed workflow. Repository lookups belong here, not in parsing.
func (c *compilation) prepareWorkflow(data *WorkflowData, path string) error {
	queue, err := c.prepareWorkQueuePolicy(data, path)
	if err != nil {
		return formatCompilerError(path, "error", err.Error(), err)
	}
	c.compileState.features.queue = queue
	if err := validateRequestContinuationRoute(data); err != nil {
		return formatCompilerError(path, "error", err.Error(), err)
	}
	if err := c.settings.resolveContinuationTarget(data.SafeOutputs, path); err != nil {
		return formatCompilerError(path, "error", err.Error(), err)
	}
	c.compileState.checkoutPathWarnings = deriveCrossRepoCheckoutPaths(data.Checkout.Entries, path)
	if mode := actionModeOverride(data.WorkflowPolicy.Features); mode != "" {
		c.settings.actionMode = mode
		c.refs.actionMode = mode
	}
	skills := c.resolveFrontmatterSkillRefs(data.Skills, path)
	plugins, err := c.resolveFrontmatterPluginRefs(data.Plugins, ResolveEngineID(data))
	if err != nil {
		return err
	}
	bindWorkflow(data, workflowBindings{refs: &pinnedReferences{skills: skills, plugins: plugins}})
	return nil
}

// validateWorkflowData orchestrates all validation of workflow configuration by
// delegating to focused validators. Each validator is independently testable
// and covers a distinct concern:
//
//   - validateExpressions: expression safety and runtime-import file checks
//   - validatePermissions: permissions parsing, MCP tool constraints, workflow_run security
//   - validateToolConfiguration: safe-outputs, GitHub tools, dispatches, and resources
func (c *compilation) validateWorkflowData(engines engineBinding, workflowData *WorkflowData, markdownPath string) error {
	if isCopilotSDKMode(workflowData) && workflowData.Engine.Driver == "" {
		if err := validateCopilotSDKEngineArgs(workflowData); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}
	if err := c.validateWebhookWorkflow(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	// Public callers can change the rendered trigger block after parsing. Never
	// apply a different workflow's target policy to the emitted events.
	triggers := &workflowData.Triggers
	if triggers.HasPullRequestTarget != (strings.Contains(triggers.YAML, "pull_request_target") && onSectionHasAnyTrigger(triggers.YAML, "pull_request_target")) {
		return formatCompilerError(markdownPath, "error", "pull_request_target changed after parsing; reparse the workflow before compiling", nil)
	}
	if err := checkout.ValidateRuntimeEntries(workflowData.Checkout.Entries); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := engines.validateEngineRuntimeRequirements(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateReservedWorkflowInputs(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := c.settings.validateWorkQueueTargets(workflowData, markdownPath); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	if err := validateRepoMemoryLedgerIsolation(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	if err := workflowData.Runner.Validate(); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	if err := validateArcDindRootless(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	if err := c.validateExpressions(workflowData, markdownPath); err != nil {
		return err
	}
	c.validatePromptTools(engines, workflowData, markdownPath)
	if err := c.validateActivationChecksForCompile(workflowData, markdownPath); err != nil {
		return err
	}
	if _, err := c.validateFeatureConfig(c.applyCompileTimeSamplesPolicy(workflowData), markdownPath); err != nil {
		return err
	}

	if err := c.validateCodexCompatibility(engines, workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	workflowPermissions, err := c.validatePermissions(workflowData, markdownPath)
	if err != nil {
		return err
	}

	return c.validateToolConfiguration(engines, workflowData, markdownPath, workflowPermissions)
}

// shouldDowngradeDefaultToolsetPermissionError returns true when strict-mode
// permission errors should be downgraded because the GitHub tool uses only the
// default toolset, either explicitly ([default]) or implicitly (no toolsets configured).
func shouldDowngradeDefaultToolsetPermissionError(githubTool *GitHubToolConfig) bool {
	if githubTool == nil {
		return false
	}

	if len(githubTool.Toolset) == 0 {
		return true
	}

	return slices.Equal(githubTool.Toolset, []GitHubToolset{"default"})
}

func (c *compilation) generateAndValidateYAML(workflowData *WorkflowData, in jobInputs, lockFile string, output workflowOutput) (string, []string, []string, error) {
	markdownPath := in.markdownPath
	if err := c.settings.runnerPolicyErr; err != nil {
		return "", nil, nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	requireSelfHostedRunners := c.settings.requireSelfHosted
	if repoConfig, err := c.settings.loadRepoConfig(); err != nil {
		return "", nil, nil, formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to load aw.json: %v", err), err)
	} else if repoConfig != nil {
		requireSelfHostedRunners = requireSelfHostedRunners || repoConfig.RequireSelfHostedRunners
	}

	doc, err := c.prepareWorkflowYAML(workflowData, in)
	if err != nil {
		return "", nil, nil, formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to generate YAML: %v", err), err)
	}
	content, secrets, actions, err := doc.finalize(markdownPath)
	// Safe updates use the same selectors as the manifest, even when the header is omitted.
	c.compileState.dynamicSecretReferences = doc.inventory.dynamicSecretReferences
	if err != nil {
		return "", nil, nil, err
	}
	// Schema, taint, lint and checkout provenance must see exactly the bytes returned.
	if err := c.validateFinalYAML(workflowData, markdownPath, lockFile, output, requireSelfHostedRunners, content, doc.appTokens); err != nil {
		return "", nil, nil, err
	}
	if c.settings.lint {
		refs := c.compilerGeneratedActionRefs(workflowData, doc.data.SafeOutputs)
		if err := c.lintFinalWorkflow(workflowData, content, markdownPath, lintOrigins{actions: refs, checkouts: doc.checkouts}); err != nil {
			return "", nil, nil, err
		}
	}
	return content, secrets, actions, nil
}

func (c *compilation) validateFinalYAML(workflowData *WorkflowData, markdownPath, lockFile string, output workflowOutput, requireSelfHostedRunners bool, yamlContent string, appSteps appTokenOrigins) error { //nolint:largefunc // Validators share the parsed final document.
	// Always validate expression sizes - this is a hard limit from GitHub Actions (21KB)
	// that cannot be bypassed, so we validate it unconditionally
	workflowLog.Print("Validating expression sizes")
	if err := c.validateExpressionSizes(yamlContent); err != nil {
		// Store error first so we can write invalid YAML before returning
		formattedErr := formatCompilerError(markdownPath, "error", fmt.Sprintf("expression size validation failed: %v", err), err)
		output.writeInvalid(lockFile, yamlContent, "Invalid workflow YAML written to: ")
		return formattedErr
	}

	// Template injection validation and GitHub Actions schema validation both require a
	// parsed representation of the compiled YAML.  Parse it once here and share the
	// result between the two validators to avoid redundant yaml.Unmarshal calls.
	//
	// Performance note: when schema validation is enabled (needsSchemaCheck=true) the
	// YAML is parsed regardless.  The text scan in validateTemplateInjection is only
	// used when schema validation is disabled (skipValidation=true), where targeted
	// fast-path checks avoid an unnecessary yaml.Unmarshal.
	needsSchemaCheck := !c.settings.skipValidation
	needsAppTokenCheck := strings.Contains(strings.ToLower(yamlContent), "actions/create-github-app-token@")
	needsBrokerRunnerCheck := strings.Contains(yamlContent, tokenBrokerURLEnv)
	needsWorkflowParse := needsSchemaCheck || requireSelfHostedRunners || needsAppTokenCheck || needsBrokerRunnerCheck

	var parsedWorkflow map[string]any
	if needsWorkflowParse {
		// Schema validation and runner policy checks require parsed YAML; share the
		// parsed representation with the template injection validator below.
		workflowLog.Print("Parsing compiled YAML for validation")
		if parseErr := yaml.Unmarshal([]byte(yamlContent), &parsedWorkflow); parseErr != nil {
			if requireSelfHostedRunners || needsAppTokenCheck {
				reason := "could not inspect compiled workflow"
				if requireSelfHostedRunners {
					reason = "self-hosted runner policy could not inspect compiled workflow"
				}
				return formatCompilerError(markdownPath, "error",
					fmt.Sprintf("%s: %v", reason, parseErr), parseErr)
			}
			// If parsing fails here the subsequent validators would also fail; keep going
			// so we surface the root error from the right validator.
			parsedWorkflow = nil
		}
	}

	if requireSelfHostedRunners {
		if err := validateSelfHostedRunners(parsedWorkflow); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	if needsBrokerRunnerCheck {
		if jobs := tokenBrokerSelfHostedJobs(parsedWorkflow); len(jobs) > 0 {
			c.settings.emitCountedWarning(console.FormatWarningMessageStderr(tokenBrokerSelfHostedWarning(jobs)))
		}
	}

	if needsAppTokenCheck {
		if err := c.validateAppTokenPermissions(parsedWorkflow, c.settings.workflowStrictMode, len(workflowData.Connectors.WebhookSubscriptions) > 0, appSteps); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	// Validate for template injection vulnerabilities (unsafe expression usage in run: commands).
	//
	// parsedWorkflow != nil means the YAML was already parsed for schema validation;
	// validateTemplateInjection reuses the pre-parsed tree (inspects only run: block values)
	// rather than re-scanning the full YAML string.  When parsedWorkflow is nil (schema
	// validation disabled), the validator uses targeted text scans to avoid an unnecessary
	// yaml.Unmarshal when all run-block expressions are in the compiler-owned allowed list.
	templateErr := validateAuthoredShellCodeEvaluation(workflowData)
	if templateErr != nil {
		diagnosticErr := &threatDetectionDiagnosticError{Rule: "CTR-006", Err: templateErr}
		templateErr = formatCompilerError(markdownPath, "error", diagnosticErr.Error(), diagnosticErr)
	} else {
		templateErr = validateTemplateInjection(yamlContent, markdownPath, parsedWorkflow)
		if templateErr != nil {
			output.writeInvalid(lockFile, yamlContent, "Workflow with template injection risks written to: ")
		}
	}
	if templateErr != nil {
		if !isThreatDetectionDiagnosticSuppressed(templateErr, workflowData.ThreatDetectionSuppressions, time.Now()) {
			return templateErr
		}
		templateInjectionValidationLog.Print("Skipping CTR-006 diagnostic due to active threat-detection-suppress entry")
	}

	// Validate against GitHub Actions schema (unless skipped)
	if needsSchemaCheck {
		workflowLog.Print("Validating workflow against GitHub Actions schema")
		var schemaErr error
		if parsedWorkflow != nil {
			schemaErr = c.validateGitHubActionsSchemaFromParsed(parsedWorkflow)
			if schemaErr == nil {
				schemaErr = actionslanguageservice.ValidateWorkflowWithCacheMode(lockFile, yamlContent)
			}
		} else {
			schemaErr = c.validateGitHubActionsSchema(yamlContent)
		}
		if schemaErr != nil {
			// Try to point at the exact line of the failing field in the source markdown.
			// extractSchemaErrorField unwraps the error chain to find the top-level field
			// name (e.g. "timeout-minutes"), which findFrontmatterFieldLine then locates in
			// the source frontmatter so the error is IDE-navigable.
			fieldLine := 1
			if fieldName := extractSchemaErrorField(schemaErr); fieldName != "" {
				frontmatterLines := strings.Split(strings.ReplaceAll(workflowData.Document.FrontmatterYAML, "\r\n", "\n"), "\n") //nolint:splitlinesonnewline // Normalize CRLF while preserving source line coordinates.
				if line := findFrontmatterFieldLine(frontmatterLines, 2, fieldName); line > 0 {
					fieldLine = line
				}
			}
			// Store error first so we can write invalid YAML before returning
			formattedErr := formatCompilerErrorWithPosition(markdownPath, fieldLine, 1, "error",
				fmt.Sprintf("invalid workflow: %v", schemaErr), schemaErr)
			output.writeInvalid(lockFile, yamlContent, "Invalid workflow YAML written to: ")
			return formattedErr
		}

		// Validate container images used in MCP configurations
		workflowLog.Print("Validating container images")
		if err := c.validateContainerImages(workflowData); err != nil {
			// Treat container image validation failures as warnings, not errors
			// This is because validation may fail due to auth issues locally (e.g., private registries)
			c.settings.emitCountedWarning(formatCompilerMessage(markdownPath, "warning", fmt.Sprintf("container image validation failed: %v", err)))
		}

		// Validate runtime packages (npx, uv)
		workflowLog.Print("Validating runtime packages")
		if err := c.validateRuntimePackages(workflowData); err != nil {
			return formatCompilerError(markdownPath, "error", fmt.Sprintf("runtime package validation failed: %v", err), err)
		}

		// Validate firewall configuration (log-level enum)
		workflowLog.Print("Validating firewall configuration")
		if err := c.validateFirewallConfig(workflowData); err != nil {
			return formatCompilerError(markdownPath, "error", fmt.Sprintf("firewall configuration validation failed: %v", err), err)
		}

		// Validate repository features (discussions, issues)
		workflowLog.Print("Validating repository features")
		if err := c.validateRepositoryFeatures(workflowData); err != nil {
			return formatCompilerError(markdownPath, "error", fmt.Sprintf("repository feature validation failed: %v", err), err)
		}
	} else if c.settings.verbose {
		c.settings.emitCountedWarning(console.FormatWarningMessageStderr("Schema validation available but skipped (use SetSkipValidation(false) to enable)"))
	}

	return nil
}

// A host selects one sink for both successful output and validation failures.
type workflowOutput interface {
	writeLock(lockFile, yamlContent, markdownPath string) (displaySize string, err error)
	writeInvalid(lockFile, yamlContent, message string)
}

type memoryWorkflowOutput struct{ yaml string }

func (out *memoryWorkflowOutput) writeLock(_, yamlContent, _ string) (string, error) {
	out.yaml = yamlContent
	return "", nil
}

func (*memoryWorkflowOutput) writeInvalid(_, _, _ string) {}

type fileWorkflowOutput struct {
	diagnosticSink
	changed bool
}

func wroteLock(output workflowOutput) bool {
	file, ok := output.(*fileWorkflowOutput)
	return ok && file.changed
}

func (out *fileWorkflowOutput) writeLock(lockFile, yamlContent, _ string) (string, error) {
	workflowLog.Printf("Writing output to: %s", lockFile)
	existing, err := os.ReadFile(lockFile)
	if err == nil && normalizeHeredocDelimiters(string(existing)) == normalizeHeredocDelimiters(yamlContent) {
		workflowLog.Print("Lock file content unchanged - skipping write to preserve timestamp")
	} else {
		if err := os.WriteFile(lockFile, []byte(yamlContent), constants.FilePermPublic); err != nil {
			return "", formatCompilerError(lockFile, "error", fmt.Sprintf("failed to write lock file: %v", err), err)
		}
		out.changed = true
		workflowLog.Print("Lock file written successfully")
	}

	info, err := os.Stat(lockFile)
	if err != nil {
		workflowLog.Printf("Could not determine lock file size: %v", err)
		return "", nil
	}
	size := console.FormatFileSize(info.Size())
	if info.Size() > MaxLockFileSize {
		warningMsg := fmt.Sprintf("Generated lock file size (%s) exceeds recommended maximum size (%s)", size, console.FormatFileSize(MaxLockFileSize))
		out.emitDiagnostic(console.FormatWarningMessageStderr(warningMsg))
	}
	return size, nil
}

func (out fileWorkflowOutput) writeInvalid(lockFile, yamlContent, message string) {
	invalidFile := strings.TrimSuffix(lockFile, ".lock.yml") + ".invalid.yml"
	if err := os.WriteFile(invalidFile, []byte(yamlContent), constants.FilePermPublic); err != nil {
		workflowLog.Printf("Failed to write invalid workflow YAML: %v", err)
		return
	}
	out.emitDiagnostic(console.FormatWarningMessageStderr(message + console.ToRelativePath(invalidFile)))
}

func (c *Compiler) workflowOutput() workflowOutput {
	if c.worker != nil {
		return c.worker
	}
	if c.noEmit {
		return &memoryWorkflowOutput{}
	}
	return &fileWorkflowOutput{diagnosticSink: c.sink()}
}

func (c *operation) writeWorkflowOutput(output workflowOutput, lockFile, yamlContent, markdownPath string) error {
	if err := c.requestContext().Err(); err != nil {
		return err
	}
	size, err := output.writeLock(lockFile, yamlContent, markdownPath)
	if _, deferred := output.(*deferredWorkflowOutput); err != nil || deferred {
		return err
	}
	if c.noEmit {
		workflowLog.Print("Validation completed - no lock file generated (--no-emit enabled)")
	}
	if !c.quiet {
		message := console.ToRelativePath(markdownPath)
		if size != "" {
			message += " (" + size + ")"
		}
		c.emitDiagnostic(console.FormatSuccessMessageStderr(message))
	}
	return nil
}

// validateTemplateInjection checks compiled YAML for template injection vulnerabilities
// (unsafe GitHub Actions expressions used directly in run: blocks).
//
// When parsedWorkflow is non-nil the YAML was already parsed for schema validation;
// this function reuses it directly by walking the run: block values in the pre-parsed
// tree, which is faster than re-scanning the full YAML string with a regex.
//
// When parsedWorkflow is nil (schema validation disabled via skipValidation), this
// function uses two targeted text scans instead of a broad any-expression check:
//
//  1. hasExpressionInRunContent(UnsafeContextPattern) — detects user-controlled
//     contexts (github.event.*, steps.*.outputs.*, inputs.*) that represent genuine
//     template-injection risks.
//
//  2. hasNonAllowedExpressionInRunContent — detects compiler-regression cases where
//     a ${{ ... }} expression that is NOT in the compiler-owned allow-list slipped
//     into a run: block.
//
// For well-formed compiled workflows (the common case) both scans return false, so
// no yaml.Unmarshal is needed at all.  A yaml.Unmarshal is only performed when at
// least one scan detects a potential issue.
func validateTemplateInjection(yamlContent, markdownPath string, parsedWorkflow map[string]any) error {
	var templateErr error

	if parsedWorkflow != nil {
		// Path A: YAML was already parsed for schema validation; reuse it.
		// Walking the pre-parsed tree (run: block values only) is faster than
		// scanning the full YAML string.
		workflowLog.Print("Validating for template injection vulnerabilities")
		templateErr = validateRunScriptTemplateInjection(parsedWorkflow, false)
		if templateErr == nil {
			templateErr = validateRunScriptExpressions(parsedWorkflow, false)
		}
	} else {
		// Path B: schema validation is disabled (parsedWorkflow is nil).
		//
		// Use two targeted text scans with a shared run-block walker so we can skip the
		// expensive yaml.Unmarshal when all run-block expressions are compiler-owned safe
		// references (e.g. ${{ runner.temp }}, ${{ env.FOO }}).
		//
		// needsUnsafeCheck:    true when user-controlled contexts appear in run: blocks
		//                      → triggers validateRunScriptTemplateInjection
		// needsDisallowedCheck: true when any expression outside the compiler allow-list
		//                      appears in run: blocks
		//                      → triggers validateRunScriptExpressions
		scan := scanRunContentExpressions(yamlContent)
		needsUnsafeCheck := scan.hasUnsafe
		needsDisallowedCheck := scan.hasDisallowed

		if needsUnsafeCheck || needsDisallowedCheck {
			workflowLog.Print("Validating for template injection vulnerabilities")
			var reparsed map[string]any
			if err := yaml.Unmarshal([]byte(yamlContent), &reparsed); err != nil {
				// Malformed YAML: skip validation (compilation would have surfaced this elsewhere).
				templateInjectionValidationLog.Printf("Failed to parse YAML for template injection check: %v", err)
				reparsed = nil
			}
			if reparsed != nil {
				// validateRunScriptTemplateInjection(…, false) only catches user-controlled contexts,
				// so it is intentionally skipped when the UnsafeContextPattern scan found none.
				if needsUnsafeCheck {
					templateErr = validateRunScriptTemplateInjection(reparsed, false)
				}
				if templateErr == nil && needsDisallowedCheck {
					templateErr = validateRunScriptExpressions(reparsed, false)
				}
			}
		}
	}

	if templateErr != nil {
		diagnosticErr := &threatDetectionDiagnosticError{Rule: "CTR-006", Err: templateErr}
		return formatCompilerError(markdownPath, "error", diagnosticErr.Error(), diagnosticErr)
	}
	return nil
}

// readLockFileFromHEAD reads a lock file from git HEAD using the compiler's cached
// git root directory, avoiding the overhead of spawning a subprocess to re-discover
// the repository root on every call.
func (c *compilation) readLockFileFromHEAD(lockFile string) (string, error) {
	if c.settings.gitRoot == "" {
		return "", errors.New("git root not available (not in a git repository or git not installed)")
	}
	return gitutil.ReadFileFromHEAD(lockFile, c.settings.gitRoot)
}

// Keep the first non-nil baseline, never a lock generated by this compiler.
// A worker contributes its new baseline only when its outcome is accepted.
func (c *Compiler) rememberPriorManifest(lockFile string, manifest *lockmanifest.Manifest) {
	if _, known := c.priorManifests[lockFile]; known || manifest == nil {
		return
	}
	c.priorManifests[lockFile] = manifest
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.rememberPriorManifest(lockFile, manifest)
		})
	}
}

// CompileWorkflowData compiles pre-parsed workflow content into GitHub Actions YAML.
// Unlike CompileWorkflow, this accepts already-parsed frontmatter and markdown content
// rather than reading from disk. This is useful for testing and programmatic workflow generation.
//
// The compilation process includes:
//   - Validating workflow configuration and features
//   - Checking permissions and tool configurations
//   - Generating GitHub Actions YAML structure
//   - Writing the compiled workflow to a .lock.yml file
//
// This function avoids re-parsing when workflow data has already been extracted,
// making it efficient for scenarios where the same workflow is compiled multiple times
// or when workflow data comes from a non-file source.
func (c *Compiler) CompileWorkflowData(workflowData *WorkflowData, markdownPath string) error {
	_, err := c.CompileWorkflowDataWithResult(workflowData, markdownPath)
	return err
}

// CompileWorkflowDataWithResult compiles pre-parsed workflow content into GitHub Actions YAML
// and returns the post-compile results needed by downstream callers (safe update,
// authorization verification, and SBOM export) without writing them onto workflowData.
func (c *Compiler) CompileWorkflowDataWithResult(workflowData *WorkflowData, markdownPath string) (*CompileResult, error) {
	file := c.inputsFor(markdownPath)
	if workflowData.Document.Source == nil {
		file = c.diskInputsFor(markdownPath)
	}
	return c.compileWorkflowData(workflowData, file, c.workflowOutput())
}

func (c *Compiler) compileWorkflowData(workflowData *WorkflowData, file fileInputs, output workflowOutput) (*CompileResult, error) {
	// Track compilation time for performance monitoring
	startTime := time.Now()
	defer func() {
		workflowLog.Printf("Compilation completed in %v", time.Since(startTime))
	}()

	workflowData = workflowForCompile(workflowData)
	build, err := c.beginCompilation(workflowData, file)
	if err != nil {
		return nil, err
	}
	defer c.finishOperation(&build.settings)
	lockFile := filepath.Clean(stringutil.MarkdownToLockFile(file.path))
	workflowLog.Printf("Starting compilation: %s -> %s", file.path, lockFile)

	// CompileWorkflowData is also a public entry point, so enforce the
	// strict-mode sandbox restriction here rather than relying on the
	// orchestrator path to validate it.
	baseline := safeUpdateBaseline{lockFile: lockFile, enabled: build.effectiveSafeUpdate(workflowData)}
	if baseline.enabled {
		cached, known := c.priorManifests[lockFile]
		baseline.manifest, baseline.hasPR, baseline.hasPRTarget = build.readBaseline(lockFile, cached, known)
		// Worker replay must retain this observation even if a later diagnostic fails.
		c.rememberPriorManifest(lockFile, baseline.manifest)
	}
	return build.compileFile(workflowData, output, baseline)
}

type safeUpdateBaseline struct {
	lockFile           string
	enabled            bool
	manifest           *lockmanifest.Manifest
	hasPR, hasPRTarget bool
}

func (c *compilation) readBaseline(lockFile string, cached *lockmanifest.Manifest, known bool) (*lockmanifest.Manifest, bool, bool) {
	var oldManifest *lockmanifest.Manifest
	var oldHasPR bool
	var oldHasPRTarget bool
	// Read the existing lock file to extract the previous gh-aw-manifest for safe update
	// enforcement.
	//
	// Priority (highest to lowest):
	//  1. Pre-cached manifest supplied by the caller (e.g. MCP server collected at startup
	//     before any agent interaction, making it tamper-proof without requiring git access).
	//  2. Content from the last git commit (HEAD) – prevents a local agent from modifying
	//     the .lock.yml file on disk to forge an approved manifest.
	//  3. Filesystem read – fallback for first-time compilations or non-git environments.
	if known {
		oldManifest = cached
		if committedContent, readErr := c.readLockFileFromHEAD(lockFile); readErr == nil {
			oldHasPR, oldHasPRTarget = extractPullRequestEventPresenceFromCompiledWorkflow(committedContent)
		}
		secretCount := 0
		if cached != nil {
			secretCount = len(cached.Secrets)
		}
		workflowLog.Printf("Using pre-cached gh-aw-manifest for %s: %d secret(s)", lockFile, secretCount)
	} else if committedContent, readErr := c.readLockFileFromHEAD(lockFile); readErr == nil {
		oldHasPR, oldHasPRTarget = extractPullRequestEventPresenceFromCompiledWorkflow(committedContent)
		if m, parseErr := lockmanifest.Extract(committedContent); parseErr == nil {
			oldManifest = m
			if oldManifest != nil {
				workflowLog.Printf("Loaded committed gh-aw-manifest from HEAD: %d secret(s)", len(oldManifest.Secrets))
			}
		} else {
			workflowLog.Printf("Failed to parse committed gh-aw-manifest: %v. Safe update enforcement will proceed without baseline comparison (all secrets will be considered new).", parseErr)
		}
	} else {
		workflowLog.Printf("Lock file %s not found in HEAD commit (%v); falling back to filesystem read.", lockFile, readErr)
		c.settings.workflowReads.recordPath(lockFile)
		if existingContent, fsErr := os.ReadFile(lockFile); fsErr == nil {
			oldHasPR, oldHasPRTarget = extractPullRequestEventPresenceFromCompiledWorkflow(string(existingContent))
			if m, parseErr := lockmanifest.Extract(string(existingContent)); parseErr == nil {
				oldManifest = m
				if oldManifest != nil {
					workflowLog.Printf("Loaded gh-aw-manifest from filesystem: %d secret(s)", len(oldManifest.Secrets))
				}
			} else {
				workflowLog.Printf("Failed to parse filesystem gh-aw-manifest: %v. Safe update enforcement will treat as empty manifest.", parseErr)
			}
		} else {
			// No lock file anywhere — this is a brand-new workflow.  Use an empty
			// (non-nil) manifest so EnforceSafeUpdate applies enforcement and flags
			// any newly introduced secrets or actions for review.
			workflowLog.Printf("Lock file %s not found (new workflow). Safe update enforcement will use an empty baseline.", lockFile)
			oldManifest = &lockmanifest.Manifest{Version: lockmanifest.Version}
		}
	}
	return oldManifest, oldHasPR, oldHasPRTarget
}

func (c *compilation) renderWorkflow(workflowData *WorkflowData, lockFile string, output workflowOutput) (string, []string, []string, error) {
	markdownPath := c.settings.markdownPath
	engines := c.engines
	if err := c.settings.validateStrictFirewall(c.settings.workflowStrictMode, "", nil, &workflowData.Sandbox); err != nil {
		return "", nil, nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	err := c.prepareWorkflow(workflowData, markdownPath)
	if err == nil {
		err = c.validateWorkflowData(engines, workflowData, markdownPath)
	}
	if err != nil {
		if isFormattedCompilerError(err) {
			return "", nil, nil, err
		}
		return "", nil, nil, formatCompilerError(markdownPath, "error", "workflow validation: "+err.Error(), err)
	}
	workflowLog.Printf("Workflow: %s, Tools: %d", workflowData.DisplayName, len(workflowData.Tools.GetToolNames()))
	if err := c.populateWorkflowHashes(workflowData, markdownPath); err != nil {
		return "", nil, nil, formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to generate YAML: %v", err), err)
	}

	// Generate and validate YAML (also embeds the new gh-aw-manifest in the header).
	// Returns the collected body secrets and action refs to avoid duplicate scans for
	// safe update enforcement.
	yamlContent, bodySecrets, bodyActions, err := c.generateAndValidateYAML(workflowData, jobInputs{engineBinding: engines, markdownPath: markdownPath}, lockFile, output)
	if err != nil && !isFormattedCompilerError(err) {
		err = formatCompilerError(markdownPath, "error", "YAML generation: "+err.Error(), err)
	}
	return yamlContent, bodySecrets, bodyActions, err
}

func (c *compilation) compileFile(workflowData *WorkflowData, output workflowOutput, baseline safeUpdateBaseline) (*CompileResult, error) {
	markdownPath, lockFile := c.settings.markdownPath, baseline.lockFile
	yamlContent, bodySecrets, bodyActions, err := c.renderWorkflow(workflowData, lockFile, output)
	if err != nil {
		return nil, err
	}
	compileResult := c.buildCompileResult(workflowData)
	report := postLintReport{markdownPath: markdownPath}
	if isModelRoutingImplicit(workflowData) {
		report.implicitEngine = new(workflowData.Engine.ID)
	}
	if outcome := workflowData.ModelPolicy.AutoRouting; outcome != nil {
		report.autoRouting = new(*outcome)
	}

	// Enforce safe update mode: emit a warning prompt (not a hard error) when unapproved
	// secrets or action changes are detected.  body* vars contain data collected from the
	// workflow body only (not the header) to avoid matching the gh-aw-manifest JSON comment.
	//
	// Emitting a warning instead of failing allows compilation to succeed so that the lock
	// file is written and the agent receives the actionable guidance embedded in the warning.
	if baseline.enabled {
		prTransition := PullRequestEventTransition{
			OldHasPullRequest:           baseline.hasPR,
			OldHasPullRequestTarget:     baseline.hasPRTarget,
			CurrentHasPullRequest:       workflowData.Triggers.HasPullRequest,
			CurrentHasPullRequestTarget: workflowData.Triggers.HasPullRequestTarget,
		}
		if err := EnforceSafeUpdate(SafeUpdateOptions{
			Manifest:                baseline.manifest,
			SecretNames:             bodySecrets,
			DynamicSecretReferences: compileResult.DynamicSecretReferences,
			ActionRefs:              bodyActions,
			CurrentRedirect:         workflowData.Redirect,
			PullRequestTransition:   prTransition,
			MemoryValidationScripts: collectMemoryValidationScripts(workflowData),
		}); err != nil {
			report.safeUpdateViolation = err.Error()
		}
	}

	if c.worker != nil {
		c.worker.postLint = &report
	} else {
		report.publish(&c.settings)
	}

	// Write output
	if err := c.settings.writeWorkflowOutput(output, lockFile, yamlContent, markdownPath); err != nil {
		return nil, err
	}
	compileResult.LockFileChanged = wroteLock(output)
	return compileResult, nil
}

// postLintReport owns the resolved routing decisions and violation text, not
// the caller's workflow. Only after lint reporting succeeds does the accepting
// compiler apply quiet/batch policy, count warnings and mark generated actions.
type postLintReport struct {
	markdownPath        string
	implicitEngine      *string
	autoRouting         *AutoModelRoutingOutcome
	safeUpdateViolation string
}

func (r postLintReport) publish(c *operation) {
	if r.implicitEngine != nil {
		c.reportDefaultModelRouting(*r.implicitEngine, r.markdownPath)
	}
	c.reportAutoModelRouting(r.autoRouting, r.markdownPath)
	if r.safeUpdateViolation != "" {
		c.report.AddSafeUpdateWarning(buildSafeUpdateWarningPrompt(r.safeUpdateViolation))
		c.emitCountedWarning(formatCompilerMessage(r.markdownPath, "warning", r.safeUpdateViolation))
	}

	// Hardcoded generator actions aren't necessarily resolved from Markdown.
	if resolver := c.actionResolver; resolver != nil {
		markCompilerGeneratedActionsAsUsed(resolver)
	}
}

func workflowForCompile(data *WorkflowData) *WorkflowData {
	// Source hashes and direct-caller runner metadata belong to this attempt.
	// Parsed workflows already distinguish explicit runners from defaults.
	working := *data
	// Build preparation derives missing paths before later checks can fail.
	working.Checkout.Entries = slices.Clone(data.Checkout.Entries)
	for i, entry := range working.Checkout.Entries {
		if entry != nil {
			local := *entry
			working.Checkout.Entries[i] = &local
		}
	}
	if working.Document.Source == nil {
		working.AgentImageRunner = formatAgentImageRunnerIdentifier(parseRunsOnSnippetValue(working.RunsOn))
	}
	return &working
}
