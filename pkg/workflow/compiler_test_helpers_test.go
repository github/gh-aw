package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func ensureDefaultMCPGatewayConfig(data *WorkflowData) {
	if data != nil {
		data.Sandbox = resolvedMCPGatewaySandbox(data)
	}
}

func (c *Compiler) injectOTLPConfig(data *WorkflowData) {
	data.Env, data.Network = resolveOTLPConfig(data)
}

func (c *compilation) testActivationPrompt(in jobInputs, steps *[]string, data *WorkflowData, pre bool, jobs []string, outputs map[string]string) ([]*ExpressionMapping, error) {
	var slots []jobsteps.Slot
	bindings, err := c.generatePromptInActivationJob(in, steps, &slots, data, pre, jobs, outputs)
	if err == nil {
		*steps = (&Job{steps: jobsteps.LegacyText(*steps, &jobsteps.Legacy{Slots: slots})}).stepFragments()
	}
	return bindings, err
}

func (c *compilation) testPrompt(in jobInputs, out *strings.Builder, data *WorkflowData, pre bool, jobs []string) ([]*ExpressionMapping, error) {
	var steps []string
	bindings, err := c.testActivationPrompt(in, &steps, data, pre, jobs, map[string]string{})
	out.WriteString(strings.Join(steps, ""))
	return bindings, err
}

func writePromptTestStep(out *strings.Builder, step WorkflowStep) {
	text, err := marshalYAMLWithOptions([]WorkflowStep{step}, DefaultMarshalOptions...)
	if err != nil {
		panic(err)
	}
	for line := range strings.SplitSeq(strings.TrimRight(string(text), "\n"), "\n") {
		out.WriteString("      " + line + "\n")
	}
}

func (c *compilation) testInterpolationStep(engines engineBinding, out *strings.Builder, mappings []*ExpressionMapping, data *WorkflowData, imports bool) {
	if step := c.generateInterpolationAndTemplateStep(engines, mappings, data, imports); step != nil {
		writePromptTestStep(out, *step)
	}
}

func generatePlaceholderSubstitutionStep(out *strings.Builder, mappings []*ExpressionMapping, _ string, document *WorkflowDocument) {
	if len(mappings) != 0 {
		writePromptTestStep(out, placeholderStep(getCachedActionPin("actions/github-script", document), mappings))
	}
}

func (c *compilation) generateDeferredPromptSubstitutionStep(engines engineBinding, out *strings.Builder, data *WorkflowData, bindings []*ExpressionMapping) {
	if len(bindings) != 0 {
		id := ""
		if data.Engine != nil {
			id = data.Engine.ID
		}
		out.WriteString(renderedSharedStep(deferredPromptStep(engines, id, c.getCachedActionPin("actions/github-script"), bindings)))
	}
}

func stepBuildContext(frontmatter map[string]any, imports *parser.ImportsResult) *workflowBuildContext {
	return &workflowBuildContext{
		frontmatter: &parser.FrontmatterResult{Frontmatter: frontmatter},
		engineSetup: &engineSetupResult{importsResult: imports},
	}
}

func lockJobs(t *testing.T, lock string) map[string]map[string]any {
	t.Helper()
	var workflow struct {
		Jobs map[string]map[string]any `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	return workflow.Jobs
}

func renderedJobSteps(t *testing.T, fragments []string) map[string]any {
	t.Helper()
	var job map[string]any
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(fragments, "")), &job))
	return job
}

func lockStep(t *testing.T, job map[string]any, field, value string) map[string]any {
	t.Helper()
	for _, step := range job["steps"].([]any) {
		if step := step.(map[string]any); step[field] == value {
			return step
		}
	}
	t.Fatalf("step with %s %q not found", field, value)
	return nil
}

func stepEnv(t *testing.T, job map[string]any, id string) map[string]any {
	t.Helper()
	return lockStep(t, job, "id", id)["env"].(map[string]any)
}

func routeEnv(t *testing.T, lock string) map[string]any {
	t.Helper()
	return lockStep(t, lockJobs(t, lock)["route"], "name", "Route slash command")["env"].(map[string]any)
}

func agentStepEnvValue(t *testing.T, lock, key string) string {
	t.Helper()
	value := findCompiledEnvValue(t, lockJobs(t, lock)["agent"]["steps"], key)
	require.IsType(t, "", value, key)
	return value.(string)
}

// Standalone builders share a fixture graph, never a graph on the host.
type jobBuilder struct {
	*compilation
	jobManager       *JobManager
	stepOrderTracker *StepOrderTracker
}

func newJobBuilderCompiler(opts ...CompilerOption) *jobBuilder {
	return withTestJobs(NewCompiler(opts...))
}

func withTestJobs(c *Compiler) *jobBuilder {
	return &jobBuilder{compilation: c.standaloneSteps(), jobManager: NewJobManager(), stepOrderTracker: NewStepOrderTracker()}
}

// Standalone output fixtures supply the graph and adapters they configured.
func (c *jobBuilder) outputInputs(path string) outputJobInputs {
	return outputJobInputs{jobs: c.jobManager, order: c.stepOrderTracker, engines: c.engines, markdownPath: path}
}

func (c *jobBuilder) buildCustomJobs(data *WorkflowData, hasActivation bool) error {
	return c.assembleCustomJobs(c.outputInputs(c.settings.markdownPath), data, hasActivation)
}

func (c *jobBuilder) buildPushRepoMemoryJob(data *WorkflowData, detection bool) (*Job, error) {
	return c.assemblePushRepoMemoryJob(c.jobManager, data, detection)
}

func (c *compilation) generateSetupStep(data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string) []string {
	setup := c.prepareSetup(setupStep{
		ref: setupActionRef, destination: destination, env: c.engines.setupJobEnv(data, c.settings.split),
		enableArtifactClient: enableArtifactClient, traceID: traceID, parentSpanID: parentSpanID,
		telemetry: data.Observability,
	}, nil)
	return strings.SplitAfter(strings.Join(setup.fragments(), ""), "\n")
}

func (setup setupResult) fragments() []string {
	job := &Job{}
	job.addSetup(setup)
	return job.stepFragments()
}

func (c *jobBuilder) buildConsolidatedSafeOutputsJob(data *WorkflowData, name, path string) (*Job, []string, error) {
	in := c.outputInputs(path)
	in.routes = c.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)
	return c.assembleConsolidatedSafeOutputsJob(in, data, name)
}

func (c *compilation) buildHandlerManagerStep(data *WorkflowData) ([]string, error) {
	step, err := c.buildBoundHandlerManagerStep(c.engines, data)
	if err != nil {
		return nil, err
	}
	return standaloneCheckoutMints(append(c.addAppTokenMintingSteps(new(appTokenOrigins), data), step)), nil
}

func (c *compilation) addHandlerManagerConfigEnvVar(steps *[]string, data *WorkflowData) {
	if config := c.addBoundHandlerManagerConfigEnvVar(c.engines, data); config != "" {
		*steps = append(*steps, formatYAMLEnv("          ", "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG", config))
	}
}

func (c *jobBuilder) buildWorkQueuePreparedAdapterJob(data *WorkflowData, name string, config []byte, detection bool) (*Job, error) {
	return c.assembleWorkQueuePreparedAdapterJob(c.outputInputs(c.settings.markdownPath), data, name, config, detection)
}

func (c *jobBuilder) buildConclusionJob(data *WorkflowData, name string, outputs []string) (*Job, error) {
	in := c.outputInputs(c.settings.markdownPath)
	in.routes = c.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)
	return c.assembleConclusionJob(in, data, name, outputs)
}

func (c *compilation) buildDetectionJob(data *WorkflowData, prompt activationResult) (*Job, error) {
	var selected []detectionCheckout
	if needsDetectionCheckoutState(data.SafeOutputs) {
		var err error
		selected, err = c.testWorkspaceCheckouts(data)
		if err != nil {
			return nil, err
		}
	}
	return c.assembleDetectionJob(c.engines, data, prompt, selected)
}

func (c *compilation) buildDetectionJobSteps(data *WorkflowData, prompt activationResult, preceding ...string) []string {
	var slots []jobsteps.Slot
	lines, custom := c.assembleDetectionSteps(&slots, c.engines, data, c.testDetector(data), prompt, false, preceding...)
	for i := range slots {
		slots[i].Before -= len(preceding)
	}
	list := jobsteps.LegacyText(lines, &jobsteps.Legacy{Slots: slots})
	if err := custom.fill(&list); err != nil {
		panic(err)
	}
	return testRenderedList(list)
}

func (c *compilation) buildInstallDetectionEngineForExternalDetectorStep(data *WorkflowData) []string {
	return c.testDetectorInstall(c.engines, data, c.engines.getThreatDetectionEngineID(data))
}

func (c *compilation) buildExternalDetectorExecutionStep(data *WorkflowData) []string {
	return testRenderedList(generatedSteps(c.executeDetectorEngine(c.engines, data, c.engines.getThreatDetectionEngineID(data), c.testDetector(data).execution)))
}

func (c *compilation) builderInputs() jobInputs {
	return jobInputs{engineBinding: c.engines, markdownPath: c.settings.markdownPath}
}

func (c *compilation) buildActivationJob(data *WorkflowData, preActivation bool, safety, lock string) (*Job, []*ExpressionMapping, error) {
	return c.builderInputs().buildActivationJob(c, data, preActivation, safety, lock)
}

func (c *jobBuilder) buildMainJob(data *WorkflowData, activation activationResult) (*Job, string, error) {
	in := c.builderInputs()
	in.routes = c.settings.bindConnectorRoutes(data.Connectors.Resolved, data.SafeOutputs)
	job, result, err := in.buildMainJob(c.compilation, c.stepOrderTracker, data, activation)
	if err != nil {
		return nil, "", err
	}
	return job, result.installedVersion, nil
}

func (c *compilation) collectPromptSections(data *WorkflowData) []PromptSection {
	return c.collectBoundPromptSections(c.engines.engineCatalog, data)
}

func (c *Compiler) testBuild(t *testing.T, data *WorkflowData, file fileInputs) *compilation {
	t.Helper()
	build, err := c.beginCompilation(data, file)
	require.NoError(t, err)
	return build
}

// Direct lint fixtures have no rendered safe outputs.
func (c *compilation) lintCompiledWorkflow(data *WorkflowData, content, sourcePath string) error {
	if !c.settings.lint {
		return nil
	}
	return c.lintFinalWorkflow(data, content, sourcePath, lintOrigins{actions: c.compilerGeneratedActionRefs(data, nil)})
}

// Standalone header fixtures bypass document preparation.
func (c *compilation) generateWorkflowHeader(yaml *strings.Builder, data *WorkflowData, frontmatterHash, bodyHash string, inventory headerInventory, repoConfig *RepoConfig) error {
	return c.settings.headerInputs(c.engines, c.settings.workflowStrict(data.WorkflowPolicy), c.settings.effectiveUseSamples(data)).generateWorkflowHeader(yaml, data, frontmatterHash, bodyHash, inventory, repoConfig)
}

func (c *compilation) generateManifestHeader(yaml *strings.Builder, data *WorkflowData, inventory headerInventory) error {
	return generateManifestHeader(yaml, data, inventory, c.settings.effectiveUseSamples(data))
}

// Generation-only fixtures can omit host validation, unlike production callers.
func (c *Compiler) generateYAML(data *WorkflowData, markdownPath string) (string, []string, []string, error) {
	build, err := c.beginCompilation(data, c.inputsFor(c.split, markdownPath))
	if err != nil {
		return "", nil, nil, err
	}
	defer c.finishOperation(&build.settings)
	doc, err := build.prepareWorkflowYAML(data, jobInputs{engineBinding: build.engines, markdownPath: markdownPath})
	if err != nil {
		return "", nil, nil, err
	}
	return doc.finalize(markdownPath)
}

func containsInNonCommentLines(content, search string) bool {
	lines := strings.SplitSeq(content, "\n")
	for line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		// Skip comment lines
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(line, search) {
			return true
		}
	}
	return false
}

// indexInNonCommentLines returns the index (relative to the original content) of the first
// occurrence of search that appears in a non-comment line. This is used for order comparisons
// where we need to verify step ordering while ignoring matches in comment lines (such as
// frontmatter embedded as comments). Returns -1 if not found.
func indexInNonCommentLines(content, search string) int {
	lines := strings.Split(content, "\n")
	offset := 0
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		// Skip comment lines
		if strings.HasPrefix(trimmed, "#") {
			offset += len(line) + 1 // +1 for newline
			continue
		}
		if idx := strings.Index(line, search); idx != -1 {
			return offset + idx
		}
		offset += len(line) + 1 // +1 for newline
	}
	return -1
}

func extractJobSection(yamlContent, jobName string) string {
	lines := strings.Split(yamlContent, "\n")
	var jobLines []string
	inJob := false
	jobPrefix := "  " + jobName + ":"

	for i, line := range lines {
		if strings.HasPrefix(line, jobPrefix) {
			inJob = true
			jobLines = append(jobLines, line)
			continue
		}

		if inJob {
			// If we hit another job at the same level (starts with "  " and ends with ":"), stop
			if strings.HasPrefix(line, "  ") && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "    ") {
				break
			}
			// If we hit the end of jobs section, stop
			if strings.HasPrefix(line, "jobs:") && i > 0 {
				break
			}
			jobLines = append(jobLines, line)
		}
	}

	return strings.Join(jobLines, "\n")
}

// TestExtractJobSection exercises the job-boundary parsing helper used throughout the
// test suite to isolate a single job's YAML from a full compiled lock file.
func TestExtractJobSection(t *testing.T) {
	t.Run("job at end of file", func(t *testing.T) {
		yamlContent := "jobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n"
		got := extractJobSection(yamlContent, "build")
		assert.Equal(t, "  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n", got)
	})

	t.Run("job followed by another job", func(t *testing.T) {
		yamlContent := "jobs:\n  activation:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo activation\n  agent:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "activation")
		assert.Equal(t, "  activation:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo activation", got)
		assert.NotContains(t, got, "agent:")
	})

	t.Run("job with nested multi-level indentation", func(t *testing.T) {
		yamlContent := "jobs:\n  activation:\n    steps:\n      - name: Check\n        with:\n          nested:\n            deeply: true\n  agent:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "activation")
		assert.Contains(t, got, "deeply: true")
		assert.NotContains(t, got, "agent:")
	})

	t.Run("job not present returns empty string", func(t *testing.T) {
		yamlContent := "jobs:\n  build:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "missing")
		assert.Empty(t, got)
	})
}

func (c *compilation) buildSinglePushRepoMemoryStep(data *WorkflowData, memory RepoMemoryEntry, useRequire, idMap bool) string {
	entry, _ := dailyAICRepoMemoryEntry(data)
	return renderedSharedStep(buildSinglePushRepoMemoryStep(c.references().generated, memory, useRequire, idMap, entry.ID))
}

func testRenderedList(list jobsteps.List) []string {
	if err := list.Lower("test", nil, &actions.Workflow{}, renderGeneratedStep); err != nil {
		panic(err)
	}
	return (&Job{steps: list}).stepFragments()
}
func generateMCPGatewaySetup(out *strings.Builder, tools map[string]any, mcpTools []string, engine CodingAgentEngine, data *WorkflowData, hasWorkflows bool, inputs map[string]string) error {
	var mixed agentResult
	var text strings.Builder
	if err := generateMCPGatewaySetupWithPins(&mixed, &text, tools, mcpTools, engine, data, hasWorkflows, inputs, actionPinServices{}); err != nil {
		return err
	}
	list := jobsteps.LegacyText([]string{text.String()}, &jobsteps.Legacy{Slots: mixed.stepSlots(0)})
	if err := mixed.fillSteps(&list); err != nil {
		return err
	}
	out.WriteString(strings.Join(testRenderedList(list), ""))
	return nil
}

func (c *compilation) generateEngineExecutionSteps(data *WorkflowData, engines engineBinding, out *strings.Builder, agent *preparedAgent, logFile string) {
	var mixed agentResult
	var text strings.Builder
	emitEngineExecutionSteps(data, &mixed, c.pinServicesFor(engines), &text, agent, logFile, c.settings.effectiveUseSamples(data))
	list := jobsteps.LegacyText([]string{text.String()}, &jobsteps.Legacy{Slots: mixed.stepSlots(0)})
	if err := mixed.fillSteps(&list); err != nil {
		panic(err)
	}
	out.WriteString(strings.Join(testRenderedList(list), ""))
}

func (c *compilation) testDetectorInstall(engines engineBinding, data *WorkflowData, id string) []string {
	var mixed agentResult
	lines := c.installDetectorEngine(&mixed, engines, data, id, engines.externalDetectorSetupData(data, id, c.pinServicesFor(engines)))
	if len(mixed.insertions) == 0 {
		return lines
	}
	return testRenderedList(jobsteps.LegacyText(lines, &jobsteps.Legacy{Slots: mixed.generatedSlots(0)}))
}
func (c *compilation) generateOTLPOIDCMintStep(data *WorkflowData) []string {
	steps, _, _ := c.jobRefs().generateOTLPOIDCMintStepForJob(new(appTokenOrigins), "", data.Observability)
	return standaloneCheckoutMints(steps)
}
func (c *compilation) testRepoMemorySteps(tokens *appTokenOrigins, b *strings.Builder, data *WorkflowData, job string) {
	b.WriteString(renderedSharedSteps(repoMemorySteps(data.EffectiveTools().Memory.Repo, tokens, job, c.federatedAppTokenPin)))
}

func testMemoryUploads(b *strings.Builder, data *WorkflowData, pin func(string) string) memoryUploads {
	return memoryUploads{prefix: artifactPrefixExprForDownstreamJob(data.Triggers.YAML), redaction: secretRedactionSuccessCondition(data), pin: pin,
		add: func(step actions.Step) { b.WriteString(renderedSharedStep(step)) },
		recovery: func(id, target, dir string) {
			b.WriteString(renderedSharedStep(generateRecoveryEnvelopeValidationStep(id, target, data, pin, dir)))
		}}
}

func generateRepoMemoryArtifactUpload(b *strings.Builder, data *WorkflowData, pin func(string) string) {
	testMemoryUploads(b, data, pin).repo(data.EffectiveTools().Memory.Repo)
}

func generateCacheMemoryArtifactUpload(b *strings.Builder, data *WorkflowData, pin func(string) string) {
	testMemoryUploads(b, data, pin).cache(data.EffectiveTools().Memory.Cache, IsDetectionJobEnabled(data.SafeOutputs))
}

func (c *compilation) generateCacheMemorySteps(b *strings.Builder, data *WorkflowData) {
	tools := data.EffectiveTools()
	b.WriteString(renderedSharedSteps(cacheMemorySteps(tools.Memory.Cache, tools.GitHub, c.getActionPin, IsDetectionJobEnabled(data.SafeOutputs), false)))
}

func generateCacheMemoryGitCommitSteps(b *strings.Builder, data *WorkflowData) {
	b.WriteString(renderedSharedSteps(cacheCommitSteps(data.EffectiveTools().Memory.Cache)))
}

func testSetupSteps(setup setupResult) []string {
	return setup.fragments()
}

type preparedJobSteps struct {
	steps     []string
	stepSlots []jobsteps.Slot
}

func testPrepared(p preparedJobSteps) []string {
	return testRenderedList(jobsteps.LegacyText(p.steps, &jobsteps.Legacy{Slots: p.stepSlots}))
}

func renderedStepEnvByID(t *testing.T, text, id string) map[string]string {
	t.Helper()
	var steps []struct {
		ID  string            `yaml:"id"`
		Env map[string]string `yaml:"env"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(text), &steps))
	var matches []map[string]string
	for _, step := range steps {
		if step.ID == id {
			matches = append(matches, step.Env)
		}
	}
	require.Len(t, matches, 1, "expected exactly one step with id %q", id)
	return matches[0]
}

func renderedSharedSteps(steps []actions.Step) string {
	var out strings.Builder
	for _, step := range steps {
		out.WriteString(renderedSharedStep(step))
	}
	return out.String()
}

func (env scriptEnv) rendered() string {
	step := actions.RunStep{Run: "true"}
	for _, entry := range env {
		step.SetEnv(entry.key, actions.Literal(entry.value))
	}
	step.Name = "Test environment"
	_, fields, _ := strings.Cut(renderedSharedStep(step), "        env:\n")
	fields, _, _ = strings.Cut(fields, "        run:")
	return fields
}

func (env scriptEnv) lines() []string {
	return strings.SplitAfter(env.rendered(), "\n")[:len(env)]
}

func renderedSharedStep(step actions.Step) string {
	fields, err := actions.LowerStep(step, "", &actions.Workflow{})
	if err != nil {
		panic(err)
	}
	text, err := actions.RenderStep(step, fields)
	if err != nil {
		panic(err)
	}
	return text
}

func (c *compilation) generateCredentialsCleanerStep(env map[string]struct{}) []string {
	return strings.SplitAfter(renderedSharedStep(credentialsCleanerStep(env)), "\n")
}

func (c *compilation) generateUnifiedArtifactUpload(order *StepOrderTracker, out *strings.Builder, paths []string, prefix string, data *WorkflowData, protected bool) {
	if len(paths) == 0 {
		return
	}
	upload := agentUpload{order, c.getActionPin("actions/upload-artifact"), prefix, agentUploadCondition(secretRedactionSuccessCondition(data), protected)}
	out.WriteString(renderedSharedStep(upload.step("Upload agent artifacts", "agent", paths)))
}

func (c *compilation) generateAgentOutputFallbackUpload(order *StepOrderTracker, out *strings.Builder, data *WorkflowData, prefix string, protected bool) {
	if (data.SafeOutputs == nil || data.SafeOutputs.AutoInjectedCreateIssue) && !c.adaptiveRoutingActive(data) {
		return
	}
	upload := agentUpload{order, c.getActionPin("actions/upload-artifact"), prefix, agentUploadCondition(secretRedactionSuccessCondition(data), protected)}
	out.WriteString(renderedSharedStep(upload.fallback(workflowFirewallEnabled(data), data.Runner.IsArcDind())))
}

func (c *compilation) checkoutActionsFolder(tag string, _ []string) []string {
	var lines []string
	for _, step := range checkoutActionsFolder(c.settings.GetActionMode(), c.settings.version, tag, c.getActionPin, actions.StepOptions{}) {
		lines = append(lines, renderedSharedStep(step))
	}
	return lines
}

// buildUsageArtifactUploadSteps creates steps that collect and upload a compact usage artifact.
// The artifact includes aw_info.json, aw-info.jsonl, agent_usage.json, agent_usage.jsonl, detection_usage.jsonl,
// evals.jsonl, evals token usage, execution evidence and not-evaluated marker, A/B experiment state and assignments,
// grader results, threat-detection outcome/verdict, and agent/detection token usage and
// model-routing JSONL files
// (when present), so the audit command can mine these results from the usage artifact alone.
// It also downloads the safe-outputs-items artifact so that generate_usage_activity_summary.cjs
// can include safe-output item counts in the activity summary without requiring a separate artifact download.
func buildUsageArtifactUploadSteps(prefix string, hasEvals bool, experimentArtifactName string, hasDetection bool, pinAction func(string) string) []string {
	var steps []string
	for _, step := range buildUsageArtifactInputDownloadSteps(prefix, hasEvals, experimentArtifactName, pinAction) {
		steps = append(steps, renderedSharedStep(step))
	}
	env := append(buildUsageDetectionEnv(hasDetection), buildUsageRuntimeInvocationEnv("agent"))
	return append(steps, renderedSharedStep(buildUsageArtifactCollectionStep("agent")),
		renderedSharedStep(buildUsageActivityGenerationStep(pinAction, usageActivity{daily: true, env: env})),
		renderedSharedSteps(buildUsageArtifactUploadStepsForRun(prefix, false, pinAction)))
}

func (c *compilation) generateGitConfigurationStepsForData(data *WorkflowData) []string {
	if data == nil {
		data = &WorkflowData{}
	}
	return []string{renderedSharedStep(gitConfigurationStep(c.settings.effectiveTrial(), data.Checkout))}
}

func prepareWorkQueueConfiguration(data *WorkflowData) error {
	_, err := bindWorkflow(NewCompiler().standaloneSteps(), data, "", queueDeclaration)
	return err
}

func configureWorkQueueMemory(data *WorkflowData) error {
	outputs, err := workQueueMemoryOutputs(data.EffectiveTools().WorkQueue, data.SafeOutputs)
	if err == nil {
		data.SafeOutputs = outputs
	}
	return err
}

func (c *compilation) prepareDryRunWorkflowData(data *WorkflowData) (*WorkflowData, error) {
	if !c.settings.dryRun {
		return data, nil
	}
	return bindWorkflow(c, data, "", policyBinding)
}

func (c *compilation) dryRunWorkflowData(data *WorkflowData) *WorkflowData {
	result, err := c.prepareDryRunWorkflowData(data)
	if err != nil {
		panic(err)
	}
	return result
}

func detectorEnv(t *testing.T, content string) map[string]any {
	t.Helper()
	for _, step := range detectionReviewSteps(t, content) {
		if step["id"] == "detection_agentic_execution" {
			return step["env"].(map[string]any)
		}
	}
	t.Fatal("missing detector execution step")
	return nil
}

func detectionTestSteps(steps ...actions.Step) []string {
	return testRenderedList(generatedSteps(steps))
}

func (c *compilation) generateUnifiedPromptCreationStep(yaml *strings.Builder, builtinSections []PromptSection, userPromptChunks []string, expressionMappings []*ExpressionMapping, data *WorkflowData) []*ExpressionMapping {
	mappings, _ := c.generateUnifiedPromptCreationStepWithContent(c.engines.engineCatalog, yaml, builtinSections, assembledPrompt{chunks: userPromptChunks}, expressionMappings, data)
	return mappings
}

func (c *compilation) processPromptImportEntries(path string, data *WorkflowData) ([]string, []*ExpressionMapping, error) {
	return processPromptImportEntries(diagnosticSink(c.settings.report.Sink), path, data)
}
func (c *compilation) processOrderedPromptImports(path string, data *WorkflowData) ([]string, []*ExpressionMapping, error) {
	return processOrderedPromptImports(diagnosticSink(c.settings.report.Sink), path, data)
}
func (c *compilation) processLegacyPromptImports(path string, data *WorkflowData) ([]string, []*ExpressionMapping, error) {
	return processLegacyPromptImports(diagnosticSink(c.settings.report.Sink), path, data)
}

func (c *compilation) generateUnifiedPromptCreationStepWithContent(catalog *EngineCatalog, yaml *strings.Builder, builtinSections []PromptSection, prompt assembledPrompt, expressionMappings []*ExpressionMapping, data *WorkflowData, activationNeeds ...string) ([]*ExpressionMapping, map[string]string) {
	step, mappings := c.promptCreation(catalog, builtinSections, prompt, expressionMappings, data, activationNeeds...)
	prepared, err := credentialFreePromptSteps([]WorkflowStep{step}, nil, func(value string) string { return value })
	if err != nil {
		panic(err)
	}
	yaml.WriteString(renderedSharedSteps(prepared))
	content := map[string]string{}
	for key, value := range step.Env {
		if strings.HasPrefix(key, "GH_AW_PROMPT_CONTENT_") {
			content[key] = value
		}
	}
	return mappings, content
}
func (c *compilation) buildMainWorkflowPromptChunks(path string, data *WorkflowData, chunks []string, mappings []*ExpressionMapping) (assembledPrompt, []*ExpressionMapping, error) {
	return buildMainWorkflowPromptChunks(diagnosticSink(c.settings.report.Sink), usesInlinePrompt(c.settings.inlinePrompt, c.settings.stringInput), path, data.Prompt, chunks, mappings)
}
func (c *compilation) collectRuntimeImportMarkdownForCompilerAnalysis(path string, data *WorkflowData) string {
	return collectRuntimePrompt(&c.settings.workflowReads, path, data.Prompt)
}

func (c *compilation) buildJobLevelSafeOutputEnvVars(data *WorkflowData, markdownPath string) map[string]string {
	return c.settings.buildJobLevelSafeOutputEnvVars(c.settings.gitRoot, &c.settings.report, c.settings.effectiveTrial(), c.engines.installedVersion, data, markdownPath)
}

func newDetectionBase(data *WorkflowData, id string, pins actionPinServices) *EngineRun {
	return agentrun.NewDetection(data, detectionBaseOptions(data, id, pins))
}

// Installation and provider validation need the detector's setup settings,
// without execution-only mounts or runtime model fallback expressions.
func bundledDetectorSetup(data *WorkflowData, engineID string) *EngineRun {
	return bundledDetectorSetupWithPins(data, engineID, actionPinServices{})
}

func bundledDetectorSetupWithPins(data *WorkflowData, engineID string, pins actionPinServices) *EngineRun {
	return agentrun.NewDetection(data, bundledDetectorOptions(data, engineID, pins))
}

func (c engineBinding) externalDetectorSetupData(data *WorkflowData, engineID string, pins actionPinServices) *EngineRun {
	opts := bundledDetectorOptions(data, engineID, pins)
	c.resolveDetectorVersion(data, opts.EngineConfig)
	return agentrun.NewDetection(data, opts)
}

func (c *compilation) testDetector(data *WorkflowData) preparedDetector {
	if data.SafeOutputs == nil || data.SafeOutputs.ThreatDetection == nil || data.SafeOutputs.ThreatDetection.EngineDisabled {
		return preparedDetector{}
	}
	engine, err := c.engines.getAgenticEngine(c.engines.getThreatDetectionEngineID(data))
	if err != nil {
		panic(err)
	}
	return c.engines.newDetectionEngineRun(data, engine, c.pinServicesFor(c.engines))
}

func (c *compilation) testLogParsing(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine, result *agentResult) {
	if step := c.generateLogParsing(yaml, data, engine, result); step != nil {
		yaml.WriteString(renderedSharedStep(step))
	}
}

func (c *compilation) testTokenUsageSummary(yaml *strings.Builder, data *WorkflowData) {
	if step := c.generateTokenUsageSummary(data); step != nil {
		yaml.WriteString(renderedSharedStep(step))
	}
}

func (c *compilation) generateAWFReflectSummary(yaml *strings.Builder) {
	if step := c.awfReflectSummaryStep(); step != nil {
		yaml.WriteString(renderedSharedStep(step))
	}
}

func (c *compilation) testDetectAgentErrorsStep(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine) {
	if step := c.generateDetectAgentErrorsStep(data, engine); step != nil {
		yaml.WriteString(renderedSharedStep(step))
	}
}

func (c *compilation) testOutputCollectionStep(out *strings.Builder, data *WorkflowData, protected bool) error {
	step, err := c.generateOutputCollectionStep(data, protected)
	if err == nil {
		out.WriteString(renderedSharedStep(step))
	}
	return err
}

func (c *compilation) testLockdown(out *strings.Builder, data *WorkflowData) error {
	var result agentResult
	if err := c.generateGitHubMCPLockdownDetectionStep(&result, out, data); err != nil {
		return err
	}
	for _, in := range result.insertions {
		out.WriteString(strings.Join(testRenderedList(in.steps), ""))
	}
	return nil
}
func (c *compilation) generateTrackedSecretRedactionStep(order *StepOrderTracker, out *strings.Builder, source string, data *WorkflowData, plan *DurableExecutionPlan) {
	out.WriteString(strings.Join(testRenderedList(c.writeTrackedSecretRedactionStep(order, jobsteps.ScanSecrets(source), data, plan)), ""))
}
func (c *compilation) generateSecretRedactionStep(order *StepOrderTracker, out *strings.Builder, source string, data *WorkflowData, plan *DurableExecutionPlan) {
	out.WriteString(strings.Join(testRenderedList(c.writeSecretRedactionStep(order, jobsteps.ScanSecrets(source), data, plan)), ""))
}
func testPRCheckout(out *strings.Builder, data *WorkflowData, useRequire bool, pins actionPinServices) {
	if step := generatePRReadyForReviewCheckout(data, useRequire, pins); step != nil {
		out.WriteString(renderedSharedStep(step))
	}
}
func testPRCheckoutAction(out *strings.Builder, data *WorkflowData, useRequire bool, pins ...actionPinServices) {
	var active actionPinServices
	if len(pins) > 0 {
		active = pins[0]
	}
	out.WriteString(renderedSharedStep(writePRReadyForReviewCheckoutAction(data, useRequire, active)))
}

func renderAgentSteps(t *testing.T, built *agentResult, text string) string {
	t.Helper()
	fragments := []string{text}
	mixed := jobsteps.LegacyText(fragments, &jobsteps.Legacy{Slots: built.stepSlots(0)})
	require.NoError(t, built.fillSteps(&mixed))
	require.NoError(t, mixed.Lower("agent", nil, &actions.Workflow{}, renderGeneratedStep))
	var out strings.Builder
	require.NoError(t, mixed.WriteYAML(&out))
	return out.String()
}
