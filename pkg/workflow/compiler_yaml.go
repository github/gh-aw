package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var compilerYamlLog = logger.New("workflow:compiler_yaml")

const maxActivationMetadataBytes = 4 * 1024 * 1024
const activationMetadataChunkSize = 16000
const activationMetadataFile = "${{ runner.temp }}/gh-aw-markdown-metadata.json"
const activationRunInfoSlot = "activation-run-info"

// Embed after job construction so rewritten prompt sources are included. Only
// the step generating run info reads the catalog, and it needs no callee
// repository token. Repository agent records are omitted: activation recovers
// them from the checkout's lock headers after checking out .github.
func (c *Compiler) embedActivationMarkdownMetadata(metadata *GHAWMarkdownMetadata) error {
	metadata = nonEmptyMarkdownMetadata(metadata)
	if len(metadata.Records) == 0 {
		return nil
	}
	activation, ok := c.jobManager.GetJob(string(constants.ActivationJobName))
	if !ok {
		return errors.New("activation job missing: cannot embed Markdown metadata")
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("cannot embed activation Markdown metadata: %w", err)
	}
	// The runtime bounds the escaped payload it reads, not the raw JSON.
	payload := inertJSON(encoded)
	if len(payload) > maxActivationMetadataBytes {
		return fmt.Errorf("activation Markdown metadata exceeds the %d-byte limit; reduce the workflow's agent metadata", maxActivationMetadataBytes)
	}
	runInfo := activation.stepSlot(activationRunInfoSlot)
	if runInfo == nil || runInfo.before < 0 || runInfo.before >= len(activation.Steps) {
		return errors.New("activation run info step missing: cannot embed Markdown metadata")
	}
	step := activation.Steps[runInfo.before]
	if runInfo.envStart <= 0 || runInfo.envStart > len(step) {
		return errors.New("activation run info environment missing: cannot embed Markdown metadata")
	}
	var env string
	if len(payload) <= activationMetadataChunkSize {
		env = "          GH_AW_INFO_MARKDOWN_METADATA: '" + payload + "'\n"
	} else {
		// Keep both run strings and environment entries below runner limits.
		env = "          GH_AW_INFO_MARKDOWN_METADATA_FILE: " + activationMetadataFile + "\n"
		// Chunks precede even setup, with shell before run in existing locks.
		chunks := jobStepSlot{name: "activation-metadata-chunks", fieldOrder: []string{"name", "shell", "run"}}
		for offset := 0; offset < len(payload); offset += activationMetadataChunkSize {
			chunk := payload[offset:min(offset+activationMetadataChunkSize, len(payload))]
			redirect := ">>"
			if offset == 0 {
				redirect = ">"
			}
			chunks.steps = append(chunks.steps, actions.RunStep{
				StepOptions: actions.StepOptions{Name: fmt.Sprintf("Write activation metadata chunk %d", offset/activationMetadataChunkSize+1)},
				Shell:       "bash",
				Run:         fmt.Sprintf("printf '%%s' '%s' %s \"$RUNNER_TEMP/gh-aw-markdown-metadata.json\"\n", chunk, redirect),
			})
		}
		// These literal writes have no references. Keep them outside the job
		// graph and duplicate-name checks as in the original activation job.
		if err := activation.lowerStepSlot(chunks, nil); err != nil {
			return fmt.Errorf("lowering activation metadata: %w", err)
		}
	}
	activation.Steps[runInfo.before] = step[:runInfo.envStart] + env + step[runInfo.envStart:]
	return nil
}

// inertJSON takes compact JSON from json.Marshal and escapes dollar signs,
// apostrophes, and non-printable or non-ASCII characters. Printable ASCII
// keeps the YAML valid and lets shell chunks split at any byte boundary.
func inertJSON(encoded []byte) string {
	var out strings.Builder
	for _, r := range string(encoded) {
		switch {
		case r == '$' || r == '\'' || r < ' ' || r == '\x7f':
			fmt.Fprintf(&out, `\u%04x`, r) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		case r <= '~':
			out.WriteRune(r)
		default:
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&out, `\u%04x`, unit) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			}
		}
	}
	return out.String()
}

// The runtime reads a missing record as empty metadata, matching the lock
// header's agent_metadata, so empty error-free records are redundant.
func nonEmptyMarkdownMetadata(metadata *GHAWMarkdownMetadata) *GHAWMarkdownMetadata {
	result := &GHAWMarkdownMetadata{Version: metadata.Version, Records: make([]GHAWMarkdownMetadataRecord, 0, len(metadata.Records))}
	for _, record := range metadata.Records {
		if record.Error == "" && len(record.References) == 0 {
			switch string(bytes.TrimSpace(record.Value)) {
			case "{}", "null", "":
				continue
			}
		}
		result.Records = append(result.Records, record)
	}
	return result
}

// buildJobsAndValidate builds all workflow jobs and validates their dependencies.
// It resets the job manager, builds jobs from the workflow data, and performs
// dependency and duplicate step validation.
func (c *Compiler) buildJobsAndValidate(data *WorkflowData, markdownPath string) error {
	compilerYamlLog.Printf("Building and validating jobs for workflow: %s", data.Name)

	// Reset job manager and emit scratch for this compilation while keeping
	// per-compile caches populated during validation available to job builders.
	c.jobManager = NewJobManager()
	c.resetJobBuildCompileState()

	// Build all jobs
	if err := c.validateDryRunEffects(data); err != nil {
		return err
	}
	data, err := c.prepareDryRunWorkflowData(data)
	if err != nil {
		return err
	}
	if err := c.buildJobs(data, markdownPath); err != nil {
		compilerYamlLog.Printf("Failed to build jobs: %v", err)
		return fmt.Errorf("job generation could not complete; check that each configured job has valid step fields such as run, uses, and with: %w", err)
	}

	compilerYamlLog.Printf("Built %d jobs successfully", len(c.jobManager.GetAllJobs()))

	c.disableDryRunPushJobs()
	c.disableDryRunCustomJobs(data)

	if err := c.applyEnvironmentOverride(); err != nil {
		return err
	}

	// Validate job dependencies
	if err := c.jobManager.ValidateDependencies(); err != nil {
		return fmt.Errorf("job dependency validation expected each needs entry to reference an existing job id (for example, needs: build): %w", err)
	}

	if err := c.jobManager.resolveActions(); err != nil {
		return fmt.Errorf("resolving GitHub Actions workflow: %w", err)
	}
	if err := c.wireCreateTokenJobs(data); err != nil {
		return err
	}
	if err := c.guardCustomJobDetection(data); err != nil {
		return err
	}

	if err := c.guardGatewayProvenanceJobs(data); err != nil {
		return err
	}
	if err := c.guardWorkQueueScheduleJobs(data); err != nil {
		return err
	}

	if err := c.resolveJobRunnerTimeouts(data); err != nil {
		return err
	}

	c.finalizeAdaptiveRoutingMaxRunTime(data)

	// Validate no duplicate steps within jobs (compiler bug detection)
	if err := c.jobManager.ValidateDuplicateSteps(); err != nil {
		return fmt.Errorf("duplicate step validation found repeated step names within a job; ensure each step name is unique per job: %w", err)
	}

	return nil
}

// generateWorkflowBody generates the main workflow structure including name, triggers,
// permissions, concurrency, run-name, environment variables, cache comments, and jobs.
func (c *Compiler) generateWorkflowBody(yaml *strings.Builder, data *WorkflowData) {
	// Write basic workflow structure
	fmt.Fprintf(yaml, "name: %q\n", data.Name) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

	// Inject on.workflow_call.outputs when workflow_call is configured and safe-outputs are present
	onSection := data.Triggers.YAML
	if data.SafeOutputs != nil {
		onSection = c.injectWorkflowCallOutputs(onSection, data.SafeOutputs)
	}
	// Inject aw_context input into workflow_dispatch triggers so dispatched workflows
	// can receive caller metadata (repo, run_id, actor, etc.) from dispatch_workflow.
	// String-based injection preserves existing YAML comments and formatting.
	onSection = injectAwContextIntoOnYAML(onSection)
	if isWorkQueueEnabled(data) && isWorkQueueWorker(data) {
		onSection = injectWorkQueueClaimIntoOnYAML(onSection)
	}
	onSection = injectNetworkAllowedIntoOnYAML(onSection, data.Slices.Network)
	onSection = UnquoteYAMLTopLevelKey(onSection, "on")
	yaml.WriteString(onSection)
	yaml.WriteString("\n\n")

	// Note: GitHub Actions doesn't support workflow-level if conditions
	// The workflow_run safety check is added to individual jobs instead

	// Always write empty permissions at the top level
	// Agent permissions are applied only to the agent job
	yaml.WriteString("# Jobs receive only their explicitly declared permissions.\n")
	yaml.WriteString("permissions: {}\n\n")

	if data.DryRun && !data.GHES {
		yaml.WriteString("cache-mode: read\n\n")
	}

	yaml.WriteString(data.Concurrency)
	yaml.WriteString("\n\n")
	yaml.WriteString(data.RunName)
	yaml.WriteString("\n\n")

	// Add env section if present
	if data.Env != "" {
		yaml.WriteString(data.Env)
		yaml.WriteString("\n\n")
	}

	// Add cache comment if cache configuration was provided
	if data.Cache != "" {
		yaml.WriteString("# Cache configuration from frontmatter was processed and added to the main job steps\n\n")
	}

	// Generate jobs section using JobManager — write directly to avoid an
	// intermediate string allocation.
	c.jobManager.WriteJobsYAML(yaml)
}

func (c *Compiler) generateYAML(data *WorkflowData, markdownPath string) (string, []string, []string, error) { //nolint:largefunc // Existing workflow YAML assembly keeps generation steps in order.
	wasActive := c.compileState.active
	c.compileState.active = true
	if c.compileState.compiledVersion == "" {
		c.compileState.compiledVersion = GetCompiledVersionForEmission(c.version)
	}
	// Clear emit-time scratch on return so direct generateYAML callers cannot leak
	// state into later helper calls; generatedActionRefs and compile-result fields
	// stay until generateAndValidateYAML finishes and calls clearCompileState.
	defer func() {
		c.compileState.clearEmitScratch()
		c.compileState.allowedDomainsData = nil
		c.compileState.allowedDomains = ""
		if !wasActive {
			c.clearCompileState()
		}
	}()
	compilerYamlLog.Printf("Generating YAML for workflow: %s", data.Name)
	frontmatterYAML := data.FrontmatterYAML
	if data.ResolvedFrontmatterYAML != "" {
		frontmatterYAML = data.ResolvedFrontmatterYAML
	}
	dynamicSecretReferences, err := collectDynamicSecretReferencesFromFrontmatter(frontmatterYAML)
	if err != nil {
		return "", nil, nil, fmt.Errorf("collect dynamic secret references from frontmatter: %w", err)
	}
	c.compileState.dynamicSecretReferences = dynamicSecretReferences
	if len(c.compileState.dynamicSecretReferences) > 0 && hasWorkflowCallTrigger(data.Triggers.YAML) && len(workflowCallSecretNames(data.Triggers.YAML)) == 0 {
		return "", nil, nil, errors.New("computed secret selection in a workflow_call requires explicitly declared on.workflow_call.secrets names to bound the secret inventory")
	}

	repoConfig, err := c.loadRepoConfig()
	if err != nil {
		return "", nil, nil, err
	}
	if repoConfig != nil {
		data.RepoProtectedFilesExclude = repoConfig.ProtectedFiles.Exclude
	}
	// Compute frontmatter hash BEFORE building jobs so that the stable hash is
	// available to heredoc-delimiter generation throughout job construction.
	// Using the hex-encoded SHA-256 frontmatter hash string as an HMAC key keeps
	// the compiled lock file identical across repeated compilations of the same workflow.
	var frontmatterHash string
	var routingFrontmatterHash string
	var bodyHash string
	adaptiveActive := !c.dryRun && adaptiveRoutingActive(data)
	if markdownPath != "" {
		baseDir := filepath.Dir(markdownPath)
		cache := c.getSharedImportCache()

		frontmatter, body := data.FrontmatterYAML, data.RawMarkdown
		if doc := data.SourceDocument; doc != nil && doc.Location.FrontmatterStart > 0 {
			frontmatter = strings.Join(doc.Location.FrontmatterLines, "\n")
			body = strings.TrimSpace(doc.Markdown)
		}
		// The parser's map-based hash APIs need only the resolved inline policy.
		hashSettings := map[string]any{"inlined-imports": data.Slices.WorkflowPolicy.InlinedImports}
		// Direct callers may supply frontmatter without the Markdown body.
		computeWorkflowHash := func(
			fromParsed func() (string, error),
			fromFile func() (string, error),
		) (string, error) {
			if body != "" {
				return fromParsed()
			}
			compilerYamlLog.Printf("RawMarkdown not set; falling back to reading file from disk: %s", markdownPath)
			return fromFile()
		}

		hash, err := computeWorkflowHash(
			func() (string, error) {
				return parser.ComputeFrontmatterHashFromParsedContent(frontmatter, body, hashSettings, baseDir, cache, c.workflowReads.readHashFile)
			},
			func() (string, error) {
				return parser.ComputeFrontmatterHashFromFileWithParsedFrontmatter(markdownPath, hashSettings, cache, c.workflowReads.readHashFile)
			},
		)
		if err != nil {
			return "", nil, nil, fmt.Errorf("workflow YAML generation requires a stable frontmatter hash for %q; ensure the workflow file is readable and frontmatter parses correctly: %w", markdownPath, err)
		}
		frontmatterHash = hash
		compilerYamlLog.Printf("Computed frontmatter hash: %s", hash)

		if adaptiveActive {
			routingFrontmatter, routingBody := frontmatter, body
			if body == "" {
				content, err := parser.DefaultFileReader(markdownPath)
				if err != nil {
					return "", nil, nil, fmt.Errorf("reading workflow %q for routing generation hash: %w", markdownPath, err)
				}
				source, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(baseDir, cache))
				if err != nil {
					return "", nil, nil, fmt.Errorf("reading workflow frontmatter %q for routing generation hash: %w", markdownPath, err)
				}
				routingFrontmatter, routingBody = strings.Join(source.FrontmatterLines, "\n"), source.Markdown
			}
			rHash, rErr := parser.ComputeRoutingFrontmatterHash(
				routingFrontmatter,
				routingBody,
				hashSettings,
				data.ImportedFiles,
				data.routingHashImports,
				baseDir,
				cache,
				c.workflowReads.readHashFile,
			)
			if rErr != nil {
				return "", nil, nil, fmt.Errorf("workflow YAML generation requires a stable routing generation hash for %q; ensure the workflow file is readable and frontmatter parses correctly: %w", markdownPath, rErr)
			}
			routingFrontmatterHash = rHash
			compilerYamlLog.Printf("Computed routing frontmatter hash: %s", routingFrontmatterHash)
		}

		// Compute body hash to cover changes to the markdown body that are not captured
		// by the frontmatter hash. This enables stale-check: full detection.
		bHash, bErr := computeWorkflowHash(
			func() (string, error) {
				return parser.ComputeBodyHashFromParsedContent(body, frontmatter, baseDir, c.workflowReads.readHashFile)
			},
			func() (string, error) {
				return parser.ComputeBodyHashFromFile(markdownPath)
			},
		)
		if bErr != nil {
			if adaptiveActive {
				return "", nil, nil, fmt.Errorf("computing workflow body hash %q for routing generation: %w", markdownPath, bErr)
			}
			compilerYamlLog.Printf("Warning: could not compute body hash for %q: %v", markdownPath, bErr)
			// Non-fatal: continue without body hash
		} else {
			bodyHash = bHash
			compilerYamlLog.Printf("Computed body hash: %s", bodyHash)
		}
	}
	// Store hash on WorkflowData so job-building helpers (MCP renderers, prompt
	// step generators, etc.) can derive stable heredoc delimiters from it.
	data.FrontmatterHash = frontmatterHash
	data.RoutingFrontmatterHash = routingFrontmatterHash
	data.BodyHash = bodyHash
	if adaptiveActive && routingGenerationHash(data) == "" {
		return "", nil, nil, errors.New("model-routing.adaptive requires the workflow's frontmatter and body hashes, which identify its definition")
	}
	data = workflowDataWithArtifactRetention(data, repoConfig)
	data, err = c.prepareDryRunWorkflowData(data)
	if err != nil {
		return "", nil, nil, err
	}

	// Build all jobs and validate dependencies
	if err := c.buildJobsAndValidate(data, markdownPath); err != nil {
		return "", nil, nil, fmt.Errorf("workflow compilation requires valid jobs and dependencies; check job definitions and needs references: %w", err)
	}
	fullMetadata, workflowMetadata := c.collectMarkdownMetadataCatalogs(data)
	c.compileState.compiledMarkdownMetadata = fullMetadata
	if err := c.embedActivationMarkdownMetadata(workflowMetadata); err != nil {
		return "", nil, nil, err
	}
	if c.lint {
		for _, name := range c.jobManager.jobOrder {
			if err := c.jobManager.jobs[name].indexCheckoutOrigins(); err != nil {
				return "", nil, nil, err
			}
		}
	}
	repoConfig, err = resolvedArtifactRetentionConfigWithPins(repoConfig, data, c.pinServices())
	if err != nil {
		return "", nil, nil, err
	}

	// Pre-allocate builder capacity based on estimated workflow size.
	// Copilot/Claude workflows with safe-outputs typically compile to ~70–90 KB.
	// 96 KB avoids the first reallocation for the common case. The performance
	// benefit of this function comes from eliminating the intermediate copies
	// that RenderToYAML + WriteString used to incur, not from capacity reduction.
	const initialBuilderCapacity = 96 * 1024
	var yaml strings.Builder
	yaml.Grow(initialBuilderCapacity)

	// Generate workflow body first so we can collect secrets and custom actions
	// for inclusion in the header comment.
	var body strings.Builder
	body.Grow(initialBuilderCapacity)
	c.generateWorkflowBody(&body, data)
	bodyContent, err := applyArtifactRetention(body.String(), repoConfig, c.structuralSnapshotUploadStep(data))
	if err != nil {
		return "", nil, nil, err
	}
	if c.dryRun {
		bodyContent, err = disableDryRunTelemetryEnv(bodyContent)
		if err != nil {
			return "", nil, nil, err
		}
	}

	// Collect secrets and external action references from the generated body.
	// These are returned to the caller so they can be used for safe update enforcement
	// without requiring a second scan of the full YAML content.
	secrets := CollectSecretReferences(bodyContent)
	c.compileState.dynamicSecretReferences = append(c.compileState.dynamicSecretReferences, CollectDynamicSecretReferences(bodyContent)...)
	slices.Sort(c.compileState.dynamicSecretReferences)
	c.compileState.dynamicSecretReferences = slices.Compact(c.compileState.dynamicSecretReferences)
	if len(c.compileState.dynamicSecretReferences) > 0 && hasWorkflowCallTrigger(data.Triggers.YAML) && len(workflowCallSecretNames(data.Triggers.YAML)) == 0 {
		return "", nil, nil, errors.New("computed secret selection in a workflow_call requires explicitly declared on.workflow_call.secrets names to bound the secret inventory")
	}
	if hasWorkflowCallTrigger(data.Triggers.YAML) {
		secrets = append(secrets, workflowCallSecretNames(data.Triggers.YAML)...)
		slices.Sort(secrets)
		secrets = slices.Compact(secrets)
	}

	// If this workflow has a workflow_call trigger, inject on.workflow_call.secrets:
	// declarations so callers can map secrets explicitly instead of using secrets: inherit.
	// We update data.Triggers.YAML and regenerate the body so the compiled output includes the
	// declarations. The set of secrets does not change between the two passes (the
	// injected declarations do not add new ${{ secrets.* }} references).
	if hasWorkflowCallTrigger(data.Triggers.YAML) && len(secrets) > 0 {
		updatedOn := injectWorkflowCallSecretsSection(data.Triggers.YAML, secrets)
		if updatedOn != data.Triggers.YAML {
			data.Triggers.YAML = updatedOn
			body.Reset()
			body.Grow(initialBuilderCapacity)
			c.generateWorkflowBody(&body, data)
			bodyContent, err = applyArtifactRetention(body.String(), repoConfig, c.structuralSnapshotUploadStep(data))
			if err != nil {
				return "", nil, nil, err
			}
			if c.dryRun {
				bodyContent, err = disableDryRunTelemetryEnv(bodyContent)
				if err != nil {
					return "", nil, nil, err
				}
			}
			compilerYamlLog.Printf("Regenerated workflow body with on.workflow_call.secrets declarations")
		}
	}

	pins := c.pinServices()
	pinCtx := &actionpins.PinContext{
		Mappings: data.ActionPinMappings, PrefixMappings: data.ActionPinPrefixes,
		Warnings: pins.warnings, EmitWarning: pins.emitWarning,
	}
	if pins.resolver != nil {
		pinCtx.Resolver = pins.resolver
	}
	bodyContent, err = mapPinnedUsesWithContext(bodyContent, pinCtx)
	if err != nil {
		return "", nil, nil, err
	}
	actions := CollectActionReferences(bodyContent)

	// Generate workflow header comments (including metadata as first line, plus secrets/actions lists)
	if err := c.generateWorkflowHeader(&yaml, data, frontmatterHash, bodyHash, secrets, actions, repoConfig); err != nil {
		return "", nil, nil, fmt.Errorf("workflow header rendering could not complete; ensure lockfile metadata inputs are valid: %w", err)
	}

	// Append the workflow body
	yaml.WriteString(bodyContent)

	yamlContent := yaml.String()

	// If we're in non-cloning trial mode and this workflow has issue triggers,
	// replace github.event.issue.number with inputs.issue_number
	if c.trialMode && c.hasIssueTrigger(data.Triggers.YAML) {
		compilerYamlLog.Print("Trial mode enabled, replacing issue number references")
		yamlContent = c.replaceIssueNumberReferences(yamlContent)
	}

	yamlContent, err = finalizeRunnerTempSafety(yamlContent)
	if err != nil {
		return "", nil, nil, fmt.Errorf("runner temp safety rewriting could not complete; ensure generated run/script steps are valid shell or JavaScript commands: %w", err)
	}
	documentedYAML, err := documentPermissionComments(yamlContent, frontmatterYAML)
	if err != nil {
		compilerYamlLog.Printf("Could not document permission comments for workflow %s: %v", data.Name, err)
	} else {
		yamlContent = documentedYAML
	}

	// Normalize assembled YAML whitespace. This clears indentation-only blank lines
	// everywhere, trims trailing whitespace on structural YAML lines, preserves
	// block-scalar payload content, caps over-long structural blank runs, and
	// ensures the file ends with exactly one trailing newline.
	yamlContent = normalizeBlankLines(yamlContent)

	compilerYamlLog.Printf("Successfully generated YAML for workflow: %s (%d bytes)", data.Name, len(yamlContent))
	return yamlContent, secrets, actions, nil
}
