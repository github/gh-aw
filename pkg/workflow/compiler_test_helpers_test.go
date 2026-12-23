package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func stepBuildContext(frontmatter map[string]any, data *WorkflowData, imports *parser.ImportsResult) *workflowBuildContext {
	return &workflowBuildContext{
		frontmatter:  &parser.FrontmatterResult{Frontmatter: frontmatter},
		engineSetup:  &engineSetupResult{importsResult: imports},
		workflowData: data,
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
		telemetry: resolvedObservability(data),
	}, nil)
	if len(setup.stepSlots) == 0 {
		return setup.steps
	}
	return testRenderedList(jobsteps.LegacyText(setup.steps, &jobsteps.Legacy{Slots: setup.stepSlots}))
}

func (c *jobBuilder) buildConsolidatedSafeOutputsJob(data *WorkflowData, name, path string) (*Job, []string, error) {
	in := c.outputInputs(path)
	in.routes = c.bindConnectorRoutes(data)
	return c.assembleConsolidatedSafeOutputsJob(in, data, name)
}

func (c *compilation) buildHandlerManagerStep(data *WorkflowData) ([]string, error) {
	lines, err := c.buildBoundHandlerManagerStep(c.engines, data)
	return append(standaloneCheckoutMints(c.addAppTokenMintingSteps(new(appTokenOrigins), data)), lines...), err
}

func (c *compilation) addHandlerManagerConfigEnvVar(steps *[]string, data *WorkflowData) {
	c.addBoundHandlerManagerConfigEnvVar(c.engines, steps, data)
}

func (c *jobBuilder) buildWorkQueuePreparedAdapterJob(data *WorkflowData, name string, config []byte, detection bool) (*Job, error) {
	return c.assembleWorkQueuePreparedAdapterJob(c.outputInputs(c.settings.markdownPath), data, name, config, detection)
}

func (c *jobBuilder) buildConclusionJob(data *WorkflowData, name string, outputs []string) (*Job, error) {
	in := c.outputInputs(c.settings.markdownPath)
	in.routes = c.bindConnectorRoutes(data)
	return c.assembleConclusionJob(in, data, name, outputs)
}

func (c *compilation) buildDetectionJob(data *WorkflowData, prompt activationResult) (*Job, error) {
	var selected []detectionCheckout
	if needsDetectionCheckoutState(data) {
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
	lines := c.assembleDetectionSteps(&slots, c.engines, data, prompt, false, preceding...)
	for i := range slots {
		slots[i].Before -= len(preceding)
	}
	return testRenderedList(jobsteps.LegacyText(lines, &jobsteps.Legacy{Slots: slots}))
}

func (c *compilation) buildInstallDetectionEngineForExternalDetectorStep(data *WorkflowData) []string {
	return c.testDetectorInstall(c.engines, data, c.engines.getThreatDetectionEngineID(data))
}

func (c *compilation) buildExternalDetectorExecutionStep(data *WorkflowData) []string {
	var request jobsteps.Slot
	lines := c.executeDetectorEngine(&request, c.engines, data, c.engines.getThreatDetectionEngineID(data))
	return append(standaloneCheckoutMints(request.Steps), lines...)
}

func (c *compilation) builderInputs() jobInputs {
	return jobInputs{engineBinding: c.engines, markdownPath: c.settings.markdownPath}
}

func (c *compilation) buildActivationJob(data *WorkflowData, preActivation bool, safety, lock string) (*Job, []*ExpressionMapping, error) {
	return c.builderInputs().buildActivationJob(c, data, preActivation, safety, lock)
}

func (c *jobBuilder) buildMainJob(data *WorkflowData, activation activationResult) (*Job, *WorkflowData, error) {
	in := c.builderInputs()
	in.routes = c.bindConnectorRoutes(data)
	job, result, err := in.buildMainJob(c.compilation, c.stepOrderTracker, data, activation)
	if err != nil {
		return nil, nil, err
	}
	return job, result.data, nil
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
	return c.headerInputs(data).generateWorkflowHeader(yaml, data, frontmatterHash, bodyHash, inventory, repoConfig)
}

func (c *compilation) generateManifestHeader(yaml *strings.Builder, data *WorkflowData, inventory headerInventory) error {
	return generateManifestHeader(yaml, data, inventory, c.settings.effectiveUseSamples(data))
}

// Generation-only fixtures can omit host validation, unlike production callers.
func (c *Compiler) generateYAML(data *WorkflowData, markdownPath string) (string, []string, []string, error) {
	build, err := c.beginCompilation(data, c.inputsFor(markdownPath))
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
	return buildSinglePushRepoMemoryStep(c.references().generated, memory, useRequire, idMap, entry.ID)
}

func testRenderedList(list jobsteps.List) []string {
	if err := list.Lower("test", nil, &actions.Workflow{}, renderGeneratedStep); err != nil {
		panic(err)
	}
	return (&Job{steps: list}).stepFragments()
}
func (c *compilation) testDetectorInstall(engines engineBinding, data *WorkflowData, id string) []string {
	var mixed agentResult
	lines := c.installDetectorEngine(&mixed, engines, data, id)
	if len(mixed.insertions) == 0 {
		return lines
	}
	return testRenderedList(jobsteps.LegacyText(lines, &jobsteps.Legacy{Slots: mixed.generatedSlots(0)}))
}
func (c *compilation) generateOTLPOIDCMintStep(data *WorkflowData) []string {
	steps, _, _ := c.jobRefs().generateOTLPOIDCMintStepForJob(new(appTokenOrigins), "", resolvedObservability(data))
	return standaloneCheckoutMints(steps)
}
func (c *compilation) testRepoMemorySteps(tokens *appTokenOrigins, b *strings.Builder, data *WorkflowData, job string) {
	var mixed agentResult
	c.generateRepoMemorySteps(&mixed, tokens, b, data, job)
	if len(mixed.insertions) == 0 {
		return
	}
	fragments := testRenderedList(jobsteps.LegacyText([]string{b.String()}, &jobsteps.Legacy{Slots: mixed.generatedSlots(0)}))
	b.Reset()
	b.WriteString(strings.Join(fragments, ""))
}

func testSetupSteps(setup setupResult) []string {
	return testPrepared(preparedJobSteps{steps: setup.steps, stepSlots: setup.stepSlots})
}

func testPrepared(p preparedJobSteps) []string {
	return testRenderedList(jobsteps.LegacyText(p.steps, &jobsteps.Legacy{Slots: p.stepSlots}))
}
