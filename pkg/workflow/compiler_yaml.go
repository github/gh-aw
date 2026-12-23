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
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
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
func (jm *JobManager) embedActivationMarkdownMetadata(metadata *lockmanifest.MarkdownMetadata) error {
	metadata = nonEmptyMarkdownMetadata(metadata)
	if len(metadata.Records) == 0 {
		return nil
	}
	activation, ok := jm.GetJob(string(constants.ActivationJobName))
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
	var chunks jobsteps.Slot
	var env jobsteps.EnvEntry
	if len(payload) <= activationMetadataChunkSize {
		env = jobsteps.EnvEntry{Key: "GH_AW_INFO_MARKDOWN_METADATA", Value: payload, LegacyValue: "'" + payload + "'"}
	} else {
		// Keep both run strings and environment entries below runner limits.
		env = jobsteps.EnvEntry{Key: "GH_AW_INFO_MARKDOWN_METADATA_FILE", Value: activationMetadataFile}
		// Chunks precede even setup, with shell before run in existing locks.
		chunks = jobsteps.Slot{Name: "activation-metadata-chunks"}
		for offset := 0; offset < len(payload); offset += activationMetadataChunkSize {
			chunk := payload[offset:min(offset+activationMetadataChunkSize, len(payload))]
			redirect := ">>"
			if offset == 0 {
				redirect = ">"
			}
			chunks.Steps = append(chunks.Steps, actions.RunStep{
				StepOptions: actions.StepOptions{Name: fmt.Sprintf("Write activation metadata chunk %d", offset/activationMetadataChunkSize+1)},
				Shell:       "bash",
				Run:         fmt.Sprintf("printf '%%s' '%s' %s \"$RUNNER_TEMP/gh-aw-markdown-metadata.json\"\n", chunk, redirect),
			})
		}
	}
	env.StepID = "generate_aw_info"
	if err := activation.steps.FillEnv(activationRunInfoSlot, env,
		errors.New("activation run info step missing: cannot embed Markdown metadata"),
		errors.New("activation run info environment missing: cannot embed Markdown metadata")); err != nil {
		return err
	}
	// Literal metadata writes have no references. Keep them outside the graph and duplicate-name checks.
	if len(chunks.Steps) > 0 {
		if err := activation.steps.LowerSlot(activation.Name, chunks, nil, renderGeneratedStep); err != nil {
			return fmt.Errorf("lowering activation metadata: %w", err)
		}
	}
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
func nonEmptyMarkdownMetadata(metadata *lockmanifest.MarkdownMetadata) *lockmanifest.MarkdownMetadata {
	result := &lockmanifest.MarkdownMetadata{Version: metadata.Version, Records: make([]lockmanifest.MarkdownMetadataRecord, 0, len(metadata.Records))}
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
func (c *compilation) buildJobsAndValidate(jobs *JobManager, data *WorkflowData, in jobInputs) (*WorkflowData, error) {
	compilerYamlLog.Printf("Building and validating jobs for workflow: %s", data.DisplayName)

	data, err := c.buildJobs(jobs, data, in)
	if err != nil {
		compilerYamlLog.Printf("Failed to build jobs: %v", err)
		return nil, fmt.Errorf("job generation could not complete; check that each configured job has valid step fields such as run, uses, and with: %w", err)
	}

	compilerYamlLog.Printf("Built %d jobs successfully", len(jobs.GetAllJobs()))

	c.disableDryRunPushJobs(jobs)
	c.disableDryRunCustomJobs(jobs, data)

	if err := jobs.applyEnvironmentOverride(c.settings.environmentOverride); err != nil {
		return nil, err
	}

	// Validate job dependencies
	if err := jobs.ValidateDependencies(); err != nil {
		return nil, fmt.Errorf("job dependency validation expected each needs entry to reference an existing job id (for example, needs: build): %w", err)
	}

	if err := jobs.resolveActions(); err != nil {
		return nil, fmt.Errorf("resolving GitHub Actions workflow: %w", err)
	}
	if err := jobs.wireCreateTokenJobs(data, c.federatedAppTokenPin()); err != nil {
		return nil, err
	}
	if err := jobs.guardCustomJobDetection(data); err != nil {
		return nil, err
	}

	if err := jobs.guardGatewayProvenanceJobs(data); err != nil {
		return nil, err
	}
	if err := jobs.guardWorkQueueScheduleJobs(data); err != nil {
		return nil, err
	}

	if err := jobs.resolveJobRunnerTimeouts(data); err != nil {
		return nil, err
	}

	if err := c.finalizeAdaptiveRoutingMaxRunTime(jobs, data); err != nil {
		return nil, err
	}

	if err := jobs.validateWindowsStepEnvironments(); err != nil {
		return nil, err
	}

	// Validate no duplicate steps within jobs (compiler bug detection)
	if err := jobs.ValidateDuplicateSteps(); err != nil {
		return nil, fmt.Errorf("duplicate step validation found repeated step names within a job; ensure each step name is unique per job: %w", err)
	}

	return data, nil
}

func generateWorkflowPreamble(yaml *strings.Builder, data *WorkflowData, onYAML string, readOnlyCache bool) {
	// Write basic workflow structure
	fmt.Fprintf(yaml, "name: %q\n", data.DisplayName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.

	// Inject on.workflow_call.outputs when workflow_call is configured and safe-outputs are present
	onSection := injectWorkflowCallOutputs(onYAML, data.SafeOutputs)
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

	if readOnlyCache {
		yaml.WriteString("cache-mode: read\n\n")
	}

	yaml.WriteString(data.Concurrency)
	yaml.WriteString("\n\n")
	yaml.WriteString(data.RunName)
	yaml.WriteString("\n\n")
}

func (c *compilation) generateWorkflowJobsBody(yaml *strings.Builder, data *WorkflowData, jobs *JobManager) (checkoutPositions, error) {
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
	return jobs.writeJobsYAML(yaml)
}

type workflowHashes struct {
	frontmatter        string
	routingFrontmatter string
	body               string
}

// computeWorkflowHashes computes the workflow's source fingerprints without mutating data.
func (c *compilation) computeWorkflowHashes(data *WorkflowData, markdownPath string) (workflowHashes, error) {
	var hashes workflowHashes
	adaptiveActive := c.needsRoutingHash()
	if markdownPath != "" {
		baseDir := filepath.Dir(markdownPath)
		cache := c.settings.getSharedImportCache()

		frontmatter, body := data.Document.FrontmatterYAML, data.Document.RawMarkdown
		if doc := data.Document.Source; doc != nil {
			location := doc.Location()
			if location.FrontmatterStart > 0 {
				frontmatter = strings.Join(location.FrontmatterLines, "\n")
				body = strings.TrimSpace(doc.Markdown())
			}
		}
		// The parser's map-based hash APIs need only the resolved inline policy.
		hashSettings := map[string]any{"inlined-imports": data.Prompt.InlinedImports && !data.Prompt.InlinedImportsForced}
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
				return parser.ComputeFrontmatterHashFromParsedContent(frontmatter, body, hashSettings, baseDir, cache, c.settings.workflowReads.readHashFile)
			},
			func() (string, error) {
				return parser.ComputeFrontmatterHashFromFileWithParsedFrontmatter(markdownPath, hashSettings, cache, c.settings.workflowReads.readHashFile)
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
				c.settings.workflowReads.readHashFile,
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
				return parser.ComputeBodyHashFromParsedContent(body, frontmatter, baseDir, c.settings.workflowReads.readHashFile)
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
func (c *compilation) populateWorkflowHashes(data *WorkflowData, markdownPath string) error {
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

func (c *compilation) prepareWorkflowYAML(data *WorkflowData, in jobInputs) (*yamlFinalization, error) {
	markdownPath := in.markdownPath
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

	repoConfig, err := c.settings.loadRepoConfig()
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
	if c.needsRoutingHash() && routingGenerationHash(renderData) == "" {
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
	renderData = cloneRenderSafeOutputs(renderData, c.compileState.features.queue.ApprovalReads)

	// Build all jobs and validate dependencies
	if c.settings.split {
		if c.settings.ghesArtifactCompat {
			return nil, errors.New("split compilation requires job.workflow_ref and job.workflow_sha, unavailable in GitHub Enterprise Server compatibility mode (--ghes); remove split: true from the workflow frontmatter")
		}
		renderData, err = prepareSplitWorkflow(renderData)
		if err != nil {
			return nil, err
		}
		c.settings.warnSplitPortability(renderData, markdownPath)
	}
	jobs := NewJobManager()
	renderData, err = c.buildJobsAndValidate(jobs, renderData, in)
	if err != nil {
		return nil, fmt.Errorf("workflow compilation requires valid jobs and dependencies; check job definitions and needs references: %w", err)
	}
	fullMetadata, workflowMetadata := c.collectMarkdownMetadataCatalogs(renderData)
	if err := jobs.embedActivationMarkdownMetadata(workflowMetadata); err != nil {
		return nil, err
	}
	repoConfig, err = resolvedArtifactRetentionConfigWithPins(repoConfig, renderData, c.pinServices())
	if err != nil {
		return nil, err
	}

	var split *splitPlan
	if c.settings.split {
		split, err = planSplitJobs(jobs)
		if err != nil {
			return nil, err
		}
	}
	var jobsBody strings.Builder
	jobsBody.Grow(96 * 1024)
	checkouts, err := c.generateWorkflowJobsBody(&jobsBody, renderData, jobs)
	if err != nil {
		return nil, err
	}
	effects := c.settings.dryRunEffects()
	return &yamlFinalization{
		split: split,
		data:  renderData, repoConfig: repoConfig,
		frontmatter: frontmatterYAML, content: jobsBody.String(),
		checkouts:      checkouts,
		appTokens:      jobs.appTokenOrigins(),
		inventory:      c.compileState.headerInventory(renderData, *fullMetadata),
		header:         c.headerInputs(renderData),
		snapshotUpload: c.structuralSnapshotUploadStep(renderData),
		stripTelemetry: effects.StripTelemetry,
		readOnlyCache:  effects.ReadOnlyCacheMode && !c.settings.ghesArtifactCompat,
		trial:          c.settings.trialMode,
		pins:           c.finalPinContext(),
	}, nil
}

func (s *compileState) headerInventory(data *WorkflowData, markdown lockmanifest.MarkdownMetadata) headerInventory {
	pins := s.pinInventory()
	return headerInventory{
		markdown:                markdown,
		dockerImages:            pins.dockerImages,
		dockerImagePins:         pins.dockerImagePins,
		resolutionFailures:      pins.allActionResolutionFailures(data),
		admission:               s.features.admission,
		dynamicSecretReferences: s.dynamicSecretReferences,
	}
}

// yamlFinalization owns the single rendered body, including workflow-level env.
// The header and safe-update checks share its pre-header inventories.
type yamlFinalization struct {
	split          *splitPlan
	data           *WorkflowData
	repoConfig     *RepoConfig
	frontmatter    string
	content        string
	envPrefix      string
	inventory      headerInventory
	header         headerInputs
	snapshotUpload string
	stripTelemetry bool
	readOnlyCache  bool
	trial          bool
	pins           *actionpins.PinContext
	checkouts      checkoutPositions
	appTokens      appTokenOrigins
}

func (doc *yamlFinalization) finalize(markdownPath string) (string, []string, []string, error) {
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
		doc.formatWorkflow,
		doc.normalizeWhitespace,
	} {
		if err := pass(); err != nil {
			return "", nil, nil, formatCompilerError(markdownPath, "error", fmt.Sprintf("failed to generate YAML: %v", err), err)
		}
	}

	if doc.split != nil {
		if _, err := verifyPublishedSplit([]byte(doc.content), doc.header.split, nil); err != nil {
			return "", nil, nil, fmt.Errorf("invalid split workflow: %w", err)
		}
	}
	return doc.content, doc.inventory.secrets, doc.inventory.actions, nil
}

func (doc *yamlFinalization) applyRetention() error {
	var err error
	doc.content, err = applyArtifactRetention(doc.content, doc.repoConfig, doc.snapshotUpload)
	return err
}

func (doc *yamlFinalization) stripDryRunTelemetry() error {
	if !doc.stripTelemetry {
		return nil
	}
	var err error
	doc.envPrefix, doc.content, err = rewriteDryRunTelemetryEnvWithPrefix(doc.content, dryRunTelemetryOptOuts)
	return err
}

func (doc *yamlFinalization) collectSecretsAndAssembleTriggers() error {
	renderData := doc.data
	var preamble strings.Builder
	generateWorkflowPreamble(&preamble, renderData, renderData.Triggers.YAML, doc.readOnlyCache)
	bodyContent := preamble.String() + doc.content

	secrets := CollectSecretReferences(bodyContent)
	if doc.split != nil {
		// Plain prose mentioning secrets.NAME is not a forwarding request.
		secrets = slices.Sorted(maps.Keys(ExtractSecretsFromValue(bodyContent)))
	}
	dynamic := slices.Concat(doc.inventory.dynamicSecretReferences, CollectDynamicSecretReferences(bodyContent))
	slices.Sort(dynamic)
	doc.inventory.dynamicSecretReferences = slices.Compact(dynamic)
	if len(doc.inventory.dynamicSecretReferences) > 0 && hasWorkflowCallTrigger(renderData.Triggers.YAML) && len(workflowCallSecretNames(renderData.Triggers.YAML)) == 0 {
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
			generateWorkflowPreamble(&preamble, renderData, updatedOn, doc.readOnlyCache)
			bodyContent = preamble.String() + doc.content
			compilerYamlLog.Printf("Assembled workflow triggers with on.workflow_call.secrets declarations")
		}
	}
	doc.inventory.secrets = secrets
	if doc.split != nil {
		return doc.assembleSplit(preamble.String())
	}
	doc.content = doc.envPrefix + bodyContent
	return nil
}

func (c *compilation) finalPinContext() *actionpins.PinContext {
	pins := c.pinServices()
	pinCtx := &actionpins.PinContext{
		Ctx:      pins.ctx,
		Mappings: pins.actions, PrefixMappings: pins.prefixes,
		Warnings: pins.warnings, EmitWarning: pins.emitWarning,
	}
	if pins.resolver != nil {
		pinCtx.Resolver = pins.resolver
	}
	return pinCtx
}

func (doc *yamlFinalization) mapPinsAndCollectActions() error {
	bodyContent, err := mapPinnedUsesWithContext(doc.content, doc.pins)
	if err != nil {
		return err
	}
	doc.content = bodyContent
	doc.inventory.actions = CollectActionReferences(bodyContent)
	return nil
}

func (doc *yamlFinalization) prependHeader() error {
	var yaml strings.Builder
	yaml.Grow(96 * 1024)
	data := doc.data
	if err := doc.header.generateWorkflowHeader(&yaml, data, data.Document.FrontmatterHash, data.Document.BodyHash, doc.inventory, doc.repoConfig); err != nil {
		return fmt.Errorf("workflow header rendering could not complete; ensure lockfile metadata inputs are valid: %w", err)
	}
	yaml.WriteString(doc.content)
	doc.content = yaml.String()
	return nil
}

func (doc *yamlFinalization) adjustTrialMode() error {
	if doc.trial && hasIssueTrigger(doc.data.Triggers.YAML) {
		compilerYamlLog.Print("Trial mode enabled, replacing issue number references")
		doc.content = replaceIssueNumberReferences(doc.content)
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

func (doc *yamlFinalization) formatWorkflow() error {
	documentedYAML, err := formatWorkflow(doc.content, doc.frontmatter)
	if err != nil {
		// As before, permission annotation is best-effort. Do not make step
		// formatting depend on parsing unrelated triggers or job settings.
		compilerYamlLog.Printf("Could not document permission comments for workflow %s: %v", doc.data.DisplayName, err)
		documentedYAML, err = actions.FormatStepSections(doc.content)
		if err != nil {
			return err
		}
	}
	doc.content = documentedYAML
	return nil
}

func (doc *yamlFinalization) normalizeWhitespace() error {
	doc.content = normalizeBlankLines(doc.content)
	return nil
}
