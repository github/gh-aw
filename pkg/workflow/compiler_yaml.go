package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

// Installation can select a default version that earlier steps must not see.
func withInstalledEngineVersion(data *WorkflowData, version string) *WorkflowData {
	if version == "" || data.Engine == nil || data.Engine.Version == version {
		return data
	}
	copied, cfg := *data, *data.Engine
	cfg.Version = version
	copied.Engine = &cfg
	return &copied
}

// buildJobsAndValidate builds all workflow jobs and validates their dependencies.
func (c *Compiler) buildJobsAndValidate(data *WorkflowData, markdownPath string) error {
	compilerYamlLog.Printf("Building and validating jobs for workflow: %s", data.DisplayName)

	if err := c.buildJobs(data, markdownPath); err != nil {
		compilerYamlLog.Printf("Failed to build jobs: %v", err)
		return fmt.Errorf("job generation could not complete; check that each configured job has valid step fields such as run, uses, and with: %w", err)
	}
	data = withInstalledEngineVersion(data, c.compileState.installedEngineVersion)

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
	c.generateWorkflowPreamble(yaml, data, data.Triggers.YAML)
	c.generateWorkflowJobsBody(yaml, data)
}

func (c *Compiler) generateWorkflowPreamble(yaml *strings.Builder, data *WorkflowData, onYAML string) {
	// Write basic workflow structure
	fmt.Fprintf(yaml, "name: %q\n", data.DisplayName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

	// Inject on.workflow_call.outputs when workflow_call is configured and safe-outputs are present
	onSection := onYAML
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
	onSection = injectNetworkAllowedIntoOnYAML(onSection, data.Network)
	onSection = UnquoteYAMLTopLevelKey(onSection, "on")
	yaml.WriteString(onSection)
	yaml.WriteString("\n\n")

	// Note: GitHub Actions doesn't support workflow-level if conditions
	// The workflow_run safety check is added to individual jobs instead

	// Always write empty permissions at the top level
	// Agent permissions are applied only to the agent job
	yaml.WriteString("# Jobs receive only their explicitly declared permissions.\n")
	yaml.WriteString("permissions: {}\n\n")

	if c.dryRunEffects().ReadOnlyCacheMode && !c.ghesArtifactCompat {
		yaml.WriteString("cache-mode: read\n\n")
	}

	yaml.WriteString(data.Concurrency)
	yaml.WriteString("\n\n")
	yaml.WriteString(data.RunName)
	yaml.WriteString("\n\n")
}

func (c *Compiler) generateWorkflowJobsBody(yaml *strings.Builder, data *WorkflowData) {
	c.compileState.jobBodyRenderCount++
	// Add env section if present
	if data.Env.YAML != "" {
		yaml.WriteString(data.Env.YAML)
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

type workflowHashes struct {
	frontmatter        string
	routingFrontmatter string
	body               string
}

// computeWorkflowHashes computes the workflow's source fingerprints without mutating data.
func (c *Compiler) computeWorkflowHashes(data *WorkflowData, markdownPath string) (workflowHashes, error) {
	var hashes workflowHashes
	adaptiveActive := !c.activePolicy(data).DryRun && c.adaptiveRoutingActive(data)
	if markdownPath != "" {
		baseDir := filepath.Dir(markdownPath)
		cache := c.getSharedImportCache()

		frontmatter, body := data.Document.FrontmatterYAML, data.Document.RawMarkdown
		if doc := data.Document.Source; doc != nil {
			location := doc.Location()
			if location.FrontmatterStart > 0 {
				frontmatter = strings.Join(location.FrontmatterLines, "\n")
				body = strings.TrimSpace(doc.Markdown())
			}
		}
		// The parser's map-based hash APIs need only the resolved inline policy.
		hashSettings := map[string]any{"inlined-imports": data.Prompt.InlinedImports}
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
			return workflowHashes{}, fmt.Errorf("workflow YAML generation requires a stable frontmatter hash for %q; ensure the workflow file is readable and frontmatter parses correctly: %w", markdownPath, err)
		}
		hashes.frontmatter = hash
		compilerYamlLog.Printf("Computed frontmatter hash: %s", hash)

		if adaptiveActive {
			routingFrontmatter, routingBody := frontmatter, body
			if body == "" {
				content, err := parser.DefaultFileReader(markdownPath)
				if err != nil {
					return workflowHashes{}, fmt.Errorf("reading workflow %q for routing generation hash: %w", markdownPath, err)
				}
				source, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(baseDir, cache))
				if err != nil {
					return workflowHashes{}, fmt.Errorf("reading workflow frontmatter %q for routing generation hash: %w", markdownPath, err)
				}
				routingFrontmatter, routingBody = strings.Join(source.FrontmatterLines, "\n"), source.Markdown
			}
			rHash, rErr := parser.ComputeRoutingFrontmatterHash(
				routingFrontmatter,
				routingBody,
				hashSettings,
				data.Document.ImportedFiles,
				data.Document.RoutingHashImports,
				baseDir,
				cache,
				c.workflowReads.readHashFile,
			)
			if rErr != nil {
				return workflowHashes{}, fmt.Errorf("workflow YAML generation requires a stable routing generation hash for %q; ensure the workflow file is readable and frontmatter parses correctly: %w", markdownPath, rErr)
			}
			hashes.routingFrontmatter = rHash
			compilerYamlLog.Printf("Computed routing frontmatter hash: %s", hashes.routingFrontmatter)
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
				return workflowHashes{}, fmt.Errorf("computing workflow body hash %q for routing generation: %w", markdownPath, bErr)
			}
			compilerYamlLog.Printf("Warning: could not compute body hash for %q: %v", markdownPath, bErr)
			// Non-fatal: continue without body hash
		} else {
			hashes.body = bHash
			compilerYamlLog.Printf("Computed body hash: %s", hashes.body)
		}
	}
	return hashes, nil
}

// populateWorkflowHashes computes and attaches source fingerprints before YAML rendering
// so emission itself never writes back to WorkflowData.
func (c *Compiler) populateWorkflowHashes(data *WorkflowData, markdownPath string) error {
	hashes, err := c.computeWorkflowHashes(data, markdownPath)
	if err != nil {
		return err
	}
	data.Document.FrontmatterHash = hashes.frontmatter
	data.Document.RoutingFrontmatterHash = hashes.routingFrontmatter
	data.Document.BodyHash = hashes.body
	c.compileState.hashes = &hashes
	return nil
}

// cloneRenderSafeOutputs isolates render-time action, dispatch-workflow, and call-workflow
// resolution fields on a shallow copy so emission never mutates the caller's WorkflowData.
func cloneRenderSafeOutputs(data *WorkflowData, approvalReads bool) *WorkflowData {
	outputs := data.SafeOutputs
	if outputs == nil {
		return data
	}
	if len(outputs.Actions) == 0 && outputs.DispatchWorkflow == nil && outputs.CallWorkflow == nil {
		return data
	}
	renderData := *data
	working := *outputs
	if len(outputs.Actions) > 0 {
		working.Actions = make(map[string]*SafeOutputActionConfig, len(outputs.Actions))
		for name, action := range outputs.Actions {
			if action == nil {
				working.Actions[name] = nil
				continue
			}
			copied := *action
			working.Actions[name] = &copied
		}
	}
	if outputs.DispatchWorkflow != nil {
		working.WorkQueueApprovalReads = approvalReads
		dispatch := *outputs.DispatchWorkflow
		dispatch.WorkflowFiles = maps.Clone(dispatch.WorkflowFiles)
		dispatch.AwContextWorkflows = slices.Clone(dispatch.AwContextWorkflows)
		dispatch.WorkQueueWorkflows = slices.Clone(dispatch.WorkQueueWorkflows)
		working.DispatchWorkflow = &dispatch
	}
	if outputs.CallWorkflow != nil {
		call := *outputs.CallWorkflow
		call.WorkflowFiles = maps.Clone(call.WorkflowFiles)
		working.CallWorkflow = &call
	}
	renderData.SafeOutputs = &working
	return &renderData
}

func (c *Compiler) prepareWorkflowYAML(data *WorkflowData, markdownPath string) (*yamlFinalization, error) {
	compilerYamlLog.Printf("Generating YAML for workflow: %s", data.DisplayName)
	frontmatterYAML := data.Document.FrontmatterYAML
	if data.Document.ResolvedFrontmatterYAML != "" {
		frontmatterYAML = data.Document.ResolvedFrontmatterYAML
	}
	dynamicSecretReferences, err := collectDynamicSecretReferencesFromFrontmatter(frontmatterYAML)
	if err != nil {
		return nil, fmt.Errorf("collect dynamic secret references from frontmatter: %w", err)
	}
	c.compileState.dynamicSecretReferences = dynamicSecretReferences
	if len(c.compileState.dynamicSecretReferences) > 0 && hasWorkflowCallTrigger(data.Triggers.YAML) && len(workflowCallSecretNames(data.Triggers.YAML)) == 0 {
		return nil, errors.New("computed secret selection in a workflow_call requires explicitly declared on.workflow_call.secrets names to bound the secret inventory")
	}

	repoConfig, err := c.loadRepoConfig()
	if err != nil {
		return nil, err
	}

	renderData, err := c.bindRenderFeatures(data, markdownPath)
	if err != nil {
		return nil, err
	}
	if c.compileState.hashes == nil {
		hashes, err := c.computeWorkflowHashes(data, markdownPath)
		if err != nil {
			return nil, err
		}
		copied := *renderData
		copied.Document.FrontmatterHash = hashes.frontmatter
		copied.Document.RoutingFrontmatterHash = hashes.routingFrontmatter
		copied.Document.BodyHash = hashes.body
		renderData = &copied
	}
	adaptiveActive := !c.activePolicy(renderData).DryRun && c.adaptiveRoutingActive(renderData)
	if adaptiveActive && routingGenerationHash(renderData) == "" {
		return nil, errors.New("model-routing.adaptive requires the workflow's frontmatter and body hashes, which identify its definition")
	}
	renderData = workflowDataWithArtifactRetention(renderData, repoConfig)
	if err := c.validateDryRunEffects(renderData); err != nil {
		return nil, fmt.Errorf("workflow compilation requires valid jobs and dependencies; check job definitions and needs references: %w", err)
	}
	renderData = c.applyCompileTimeSamplesPolicy(renderData)
	renderData, err = c.prepareDryRunWorkflowData(renderData)
	if err != nil {
		return nil, err
	}
	c.compileState.dryRunNarrowed = c.activePolicy(renderData).DryRun
	renderData = cloneRenderSafeOutputs(renderData, c.compileState.features.queue.ApprovalReads)

	// Build all jobs and validate dependencies
	if err := c.buildJobsAndValidate(renderData, markdownPath); err != nil {
		return nil, fmt.Errorf("workflow compilation requires valid jobs and dependencies; check job definitions and needs references: %w", err)
	}
	renderData = withInstalledEngineVersion(renderData, c.compileState.installedEngineVersion)
	if renderData.SafeOutputs != nil && len(renderData.SafeOutputs.Actions) > 0 {
		c.compileState.resolvedSafeOutputActions = renderData.SafeOutputs.Actions
	}
	fullMetadata, workflowMetadata := c.collectMarkdownMetadataCatalogs(renderData)
	c.compileState.compiledMarkdownMetadata = fullMetadata
	if err := c.embedActivationMarkdownMetadata(workflowMetadata); err != nil {
		return nil, err
	}
	if c.lint {
		for _, name := range c.jobManager.jobOrder {
			if err := c.jobManager.jobs[name].indexCheckoutOrigins(); err != nil {
				return nil, err
			}
		}
	}
	repoConfig, err = resolvedArtifactRetentionConfigWithPins(repoConfig, renderData, c.pinServices())
	if err != nil {
		return nil, err
	}

	var jobsBody strings.Builder
	jobsBody.Grow(96 * 1024)
	c.generateWorkflowJobsBody(&jobsBody, renderData)
	return &yamlFinalization{
		compiler: c, data: renderData, repoConfig: repoConfig,
		frontmatter: frontmatterYAML, content: jobsBody.String(),
	}, nil
}

// yamlFinalization owns the single rendered body, including workflow-level env.
// The header and safe-update checks share its pre-header inventories.
type yamlFinalization struct {
	compiler    *Compiler
	data        *WorkflowData
	repoConfig  *RepoConfig
	frontmatter string
	content     string
	envPrefix   string
	secrets     []string
	actions     []string
}

func (doc *yamlFinalization) finalize(markdownPath string, validate func(string) error) (string, []string, []string, error) {
	for _, pass := range []func() error{
		// Inventory the transformed body, never the manifest that describes it.
		doc.applyRetention,
		doc.stripDryRunTelemetry,
		doc.collectSecretsAndAssembleTriggers,
		doc.mapPinsAndCollectActions,

		// From the header onward, rewrites cover the entire document.
		doc.prependHeader,
		doc.adjustTrialMode,
		doc.rewriteRunnerTemp,
		doc.documentPermissions,
		doc.normalizeWhitespace,
	} {
		if err := pass(); err != nil {
			return "", nil, nil, formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to generate YAML: %v", err), err)
		}
	}

	// Schema, taint, lint and checkout provenance must see exactly the bytes returned.
	finished := doc.content
	if err := validate(finished); err != nil {
		return "", nil, nil, err
	}
	return finished, doc.secrets, doc.actions, nil
}

func (doc *yamlFinalization) applyRetention() error {
	var err error
	doc.content, err = applyArtifactRetention(doc.content, doc.repoConfig, doc.compiler.structuralSnapshotUploadStep(doc.data))
	return err
}

func (doc *yamlFinalization) stripDryRunTelemetry() error {
	if !doc.compiler.dryRunEffects().StripTelemetry {
		return nil
	}
	var err error
	doc.envPrefix, doc.content, err = rewriteDryRunTelemetryEnvWithPrefix(doc.content, dryRunTelemetryOptOuts)
	return err
}

func (doc *yamlFinalization) collectSecretsAndAssembleTriggers() error {
	c, renderData := doc.compiler, doc.data
	var preamble strings.Builder
	c.generateWorkflowPreamble(&preamble, renderData, renderData.Triggers.YAML)
	bodyContent := preamble.String() + doc.content

	secrets := CollectSecretReferences(bodyContent)
	c.compileState.dynamicSecretReferences = append(c.compileState.dynamicSecretReferences, CollectDynamicSecretReferences(bodyContent)...)
	slices.Sort(c.compileState.dynamicSecretReferences)
	c.compileState.dynamicSecretReferences = slices.Compact(c.compileState.dynamicSecretReferences)
	if len(c.compileState.dynamicSecretReferences) > 0 && hasWorkflowCallTrigger(renderData.Triggers.YAML) && len(workflowCallSecretNames(renderData.Triggers.YAML)) == 0 {
		return errors.New("computed secret selection in a workflow_call requires explicitly declared on.workflow_call.secrets names to bound the secret inventory")
	}
	if hasWorkflowCallTrigger(renderData.Triggers.YAML) {
		secrets = append(secrets, workflowCallSecretNames(renderData.Triggers.YAML)...)
		slices.Sort(secrets)
		secrets = slices.Compact(secrets)
	}

	// If this workflow has a workflow_call trigger, inject on.workflow_call.secrets:
	// declarations into a local trigger override so callers can map secrets explicitly
	// without mutating WorkflowData or regenerating the job body.
	if hasWorkflowCallTrigger(renderData.Triggers.YAML) && len(secrets) > 0 {
		updatedOn := injectWorkflowCallSecretsSection(renderData.Triggers.YAML, secrets)
		if updatedOn != renderData.Triggers.YAML {
			preamble.Reset()
			c.generateWorkflowPreamble(&preamble, renderData, updatedOn)
			bodyContent = preamble.String() + doc.content
			compilerYamlLog.Printf("Assembled workflow triggers with on.workflow_call.secrets declarations")
		}
	}
	doc.secrets = secrets
	doc.content = doc.envPrefix + bodyContent
	return nil
}

func (doc *yamlFinalization) mapPinsAndCollectActions() error {
	pins := doc.compiler.pinServices()
	pinCtx := &actionpins.PinContext{
		Ctx:      pins.ctx,
		Mappings: pins.actions, PrefixMappings: pins.prefixes,
		Warnings: pins.warnings, EmitWarning: pins.emitWarning,
	}
	if pins.resolver != nil {
		pinCtx.Resolver = pins.resolver
	}
	bodyContent, err := mapPinnedUsesWithContext(doc.content, pinCtx)
	if err != nil {
		return err
	}
	doc.content = bodyContent
	doc.actions = CollectActionReferences(bodyContent)
	return nil
}

func (doc *yamlFinalization) prependHeader() error {
	var yaml strings.Builder
	yaml.Grow(96 * 1024)
	data := doc.data
	if err := doc.compiler.generateWorkflowHeader(&yaml, data, data.Document.FrontmatterHash, data.Document.BodyHash, doc.secrets, doc.actions, doc.repoConfig); err != nil {
		return fmt.Errorf("workflow header rendering could not complete; ensure lockfile metadata inputs are valid: %w", err)
	}
	yaml.WriteString(doc.content)
	doc.content = yaml.String()
	return nil
}

func (doc *yamlFinalization) adjustTrialMode() error {
	c := doc.compiler
	if c.trialMode && c.hasIssueTrigger(doc.data.Triggers.YAML) {
		compilerYamlLog.Print("Trial mode enabled, replacing issue number references")
		doc.content = c.replaceIssueNumberReferences(doc.content)
	}
	return nil
}

func (doc *yamlFinalization) rewriteRunnerTemp() error {
	content, err := finalizeRunnerTempSafety(doc.content)
	if err != nil {
		return fmt.Errorf("runner temp safety rewriting could not complete; ensure generated run/script steps are valid shell or JavaScript commands: %w", err)
	}
	doc.content = content
	return nil
}

func (doc *yamlFinalization) documentPermissions() error {
	documentedYAML, err := documentPermissionComments(doc.content, doc.frontmatter)
	if err != nil {
		compilerYamlLog.Printf("Could not document permission comments for workflow %s: %v", doc.data.DisplayName, err)
	} else {
		doc.content = documentedYAML
	}
	return nil
}

func (doc *yamlFinalization) normalizeWhitespace() error {
	doc.content = normalizeBlankLines(doc.content)
	return nil
}
