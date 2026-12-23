package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

var compilerYamlStepGenerationLog = logger.New("workflow:compiler_yaml_step_generation")

const scriptModeActionsSourcePathTemplate = "${{ runner.temp }}/gh-aw-actions-source-${{ github.run_id }}-${{ github.run_attempt }}-${{ github.job }}-${{ strategy.job-index }}"

// checkoutActionsFolder emits the actions-folder checkout.
func (c *compilation) checkoutActionsFolder(actionTagStr string, env []string) []string {
	compilerYamlStepGenerationLog.Printf("Generating checkout actions folder step: actionMode=%s, version=%s", c.settings.GetActionMode(), c.settings.version)
	// Check if action-tag is specified - if so, we're using remote actions
	if actionTagStr != "" {
		// action-tag is set, use remote actions - no checkout needed
		compilerYamlStepGenerationLog.Printf("Skipping checkout actions folder: action-tag=%s requests remote actions", actionTagStr)
		return nil
	}

	mode := c.settings.GetActionMode()
	if !mode.IsScript() && !mode.IsDev() {
		return nil
	}
	lines := appendStepEnv([]string{"      - name: Checkout actions folder\n"}, env)
	lines = append(lines,
		fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/checkout")),
		"        with:\n",
		"          repository: github/gh-aw\n",
	)
	if !mode.IsScript() {
		return append(lines,
			"          sparse-checkout: |\n",
			"            actions\n",
			"          fetch-depth: 1\n",
			"          clean: false\n",
			"          persist-credentials: false\n",
		)
	}
	ref := versionToGitRef(c.settings.version)
	if ref != "" {
		lines = append(lines, fmt.Sprintf("          ref: %s\n", ref))
	}
	return append(lines,
		"          sparse-checkout: |\n",
		"            actions\n",
		fmt.Sprintf("          path: %s\n", scriptModeActionsSourcePath()),
		"          fetch-depth: 1\n",
		"          clean: false\n",
		"          persist-credentials: false\n",
	)
}

func scriptModeActionsSourcePath() string {
	return scriptModeActionsSourcePathTemplate
}

// generateRestoreActionsSetupStep generates a single "Restore actions folder" step that
// re-checks out only the actions/setup subfolder from github/gh-aw. This is used in dev mode
// after a job step has checked out a different repository (or a different git branch) and
// replaced the workspace content, removing the actions/setup directory. Without restoring it,
// the GitHub Actions runner's post-step for "Setup Scripts" would fail with
// "Can't find 'action.yml', 'action.yaml' or 'Dockerfile' under .../actions/setup".
//
// The step is guarded by `if: always()` so it runs even if prior steps fail, ensuring
// the post-step cleanup can always complete.
//
// Returns the YAML for the step as a single string (for inclusion in a []string steps slice).
func (c *compilation) generateRestoreActionsSetupStep() string {
	return restoreActionsSetupStep(c.getActionPin("actions/checkout"))
}

func restoreActionsSetupStep(checkout string) string {
	compilerYamlStepGenerationLog.Print("Generating restore actions setup step")
	var step strings.Builder
	step.WriteString("      - name: Restore actions folder\n")
	step.WriteString("        if: always()\n")
	step.WriteString("        uses: " + checkout + "\n")
	step.WriteString("        with:\n")
	step.WriteString("          repository: github/gh-aw\n")
	step.WriteString("          sparse-checkout: |\n")
	step.WriteString("            actions/setup\n")
	step.WriteString("          sparse-checkout-cone-mode: true\n")
	step.WriteString("          fetch-depth: 1\n")
	step.WriteString("          clean: false\n")
	step.WriteString("          persist-credentials: false\n")
	return step.String()
}

func setupWorkflowEnv(name, workflowID string, split bool) []string {
	if workflowID == "" {
		workflowID = "unknown"
	}
	ref := fmt.Sprintf("${{ github.repository }}/.github/workflows/%s.lock.yml@${{ github.ref }}", workflowID)
	if split {
		ref = "${{ job.workflow_ref }}"
	}
	return []string{
		fmt.Sprintf("          GH_AW_SETUP_WORKFLOW_NAME: %q\n", name),
		"          GH_AW_CURRENT_WORKFLOW_REF: " + quoteYAMLValueContainingColonSpace(ref) + "\n",
	}
}

func setupParentSpanNeedsExpr(upstreamJob constants.JobName) string {
	return fmt.Sprintf("${{ needs.%s.outputs.setup-parent-span-id || needs.%s.outputs.setup-span-id }}", upstreamJob, upstreamJob)
}

type setupRequirements struct {
	appTokens       appTokenOrigins
	actionsCheckout bool
	telemetryOIDC   bool // Direct OTLP mint or exchange only. App federation has its own grant.
}

type preparedJobSteps struct {
	steps     []string
	setup     setupRequirements
	stepSlots []jobsteps.Slot
}

type setupResult struct {
	stepSlots    []jobsteps.Slot
	steps        []string
	requirements setupRequirements
}

const builtinPreStepsSlot = "builtin-pre-steps"

// These builders emit setup as the first group, before masks or downloads.
func (setup setupResult) preStepSlots() []jobsteps.Slot {
	if len(setup.steps) == 0 {
		return nil
	}
	return append(preStepsAt(len(setup.steps)), setup.stepSlots...)
}

func (setup setupResult) slotsAt(start int) []jobsteps.Slot {
	slots := slices.Clone(setup.stepSlots)
	for i := range slots {
		slots[i].Before += start
	}
	return slots
}

func preStepsAt(before int) []jobsteps.Slot {
	return []jobsteps.Slot{{Name: builtinPreStepsSlot, Before: before}}
}

func (job *Job) addSetup(setup setupResult) {
	if len(setup.steps) == 0 {
		return
	}
	job.steps.Append(jobsteps.LegacyText(setup.steps, &jobsteps.Legacy{Slots: setup.stepSlots}))
	job.setup = setup.requirements
}

type setupSource struct {
	ref, tag string
}

func (c *compilation) setupSource(data *WorkflowData) setupSource {
	return setupSource{ref: c.resolveActionReference("./actions/setup", data), tag: getActionTagFromFeatures(data)}
}

type jobSetup struct {
	jobName                 string
	traceFrom               constants.JobName
	enableArtifactClient    bool
	artifactClientCondition string
}

// Isolated jobs supply only their identity, never workflow credentials or engine metadata.
func (c *compilation) identitySetup(source setupSource, name, id string, stepEnv []string) setupResult {
	return c.prepareSetup(setupStep{
		ref: source.ref, destination: SetupActionDestination,
		env: setupWorkflowEnv(name, id, c.settings.split), stepEnv: stepEnv,
	}, c.checkoutActionsFolder(source.tag, stepEnv))
}

func (c *compilation) workflowSetup(engines engineBinding, data *WorkflowData, request jobSetup) setupResult {
	source := c.setupSource(data)
	setup := setupStep{
		ref: source.ref, destination: SetupActionDestination, env: engines.setupJobEnv(data, c.settings.split),
		jobName: request.jobName, telemetry: resolvedObservability(data),
		enableArtifactClient: request.enableArtifactClient, artifactClientCondition: request.artifactClientCondition,
	}
	if request.traceFrom != "" {
		setup.traceID = fmt.Sprintf("${{ needs.%s.outputs.setup-trace-id }}", request.traceFrom)
		setup.parentSpanID = setupParentSpanNeedsExpr(request.traceFrom)
	}
	return c.prepareSetup(setup, c.checkoutActionsFolder(source.tag, nil))
}

func (c *compilation) prepareSetup(setup setupStep, checkout []string) setupResult {
	var appTokens appTokenOrigins
	mint, otlpAuthTokenStepID, telemetryOIDC := c.jobRefs().generateOTLPOIDCMintStepForJob(&appTokens, setup.jobName, setup.telemetry)
	var slots []jobsteps.Slot
	if len(mint) > 0 {
		slots = append(slots, jobsteps.Slot{Before: len(checkout), Steps: mint})
		setup.otlpAuthTokenStepID = otlpAuthTokenStepID
	}
	return setupResult{
		stepSlots: slots, steps: append(checkout, c.renderSetupStep(setup)...),
		requirements: setupRequirements{
			appTokens:       appTokens,
			actionsCheckout: len(checkout) > 0,
			telemetryOIDC:   telemetryOIDC,
		},
	}
}

func appendStepEnv(lines, env []string) []string {
	if len(env) == 0 {
		return lines
	}
	return append(append(lines, "        env:\n"), env...)
}

type setupStep struct {
	jobName                                    string
	telemetry                                  observability.Resolved
	stepEnv                                    []string
	ref, destination                           string
	env                                        []string
	traceID, parentSpanID, otlpAuthTokenStepID string
	enableArtifactClient                       bool
	artifactClientCondition                    string
}

func (c *compilation) renderSetupStep(setup setupStep) []string {
	// Script mode: run the setup.sh script directly
	if c.settings.GetActionMode().IsScript() {
		lines := appendStepEnv([]string{"      - name: Setup Node.js for gh-aw setup\n"}, setup.stepEnv)
		lines = append(lines,
			"        if: runner.environment == 'self-hosted'\n",
			fmt.Sprintf("        uses: %s\n", c.getActionPin("actions/setup-node")),
			"        with:\n",
			fmt.Sprintf("          node-version: %s\n", constants.DefaultNodeVersion),

			"      - name: Setup Scripts\n",
			"        id: setup\n",
			"        run: |\n",
			"          bash \"${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/setup.sh\"\n",
			"        env:\n",
		)
		lines = append(lines, setup.stepEnv...)
		lines = append(lines,
			fmt.Sprintf("          GH_AW_ACTIONS_SOURCE_DIR: %s\n", scriptModeActionsSourcePath()),
			fmt.Sprintf("          INPUT_DESTINATION: %s\n", setup.destination),
			"          INPUT_JOB_NAME: ${{ github.job }}\n",
		)
		lines = append(lines, setup.env...)
		if setup.traceID != "" {
			lines = append(lines, fmt.Sprintf("          INPUT_TRACE_ID: %s\n", setup.traceID))
		}
		if setup.parentSpanID != "" {
			lines = append(lines, fmt.Sprintf("          INPUT_PARENT_SPAN_ID: %s\n", setup.parentSpanID))
		}
		if setup.otlpAuthTokenStepID != "" {
			lines = append(lines, fmt.Sprintf("          INPUT_OTLP_OIDC_TOKEN: ${{ steps.%s.outputs.token }}\n", setup.otlpAuthTokenStepID))
		}
		if setup.enableArtifactClient {
			if setup.artifactClientCondition != "" {
				lines = append(lines, fmt.Sprintf("          INPUT_SAFE_OUTPUT_ARTIFACT_CLIENT: %s\n", setup.artifactClientCondition))
			} else {
				lines = append(lines, "          INPUT_SAFE_OUTPUT_ARTIFACT_CLIENT: 'true'\n")
			}
		}
		return lines
	}

	// Dev/Release mode: use the setup action
	compilerYamlStepGenerationLog.Printf("Generating setup step: ref=%s, destination=%s, artifactClient=%t, traceID=%q, parentSpanID=%q", setup.ref, setup.destination, setup.enableArtifactClient, setup.traceID, setup.parentSpanID)
	setupLines := []string{
		"      - name: Setup Scripts\n",
		"        id: setup\n",
		fmt.Sprintf("        uses: %s\n", setup.ref),
		"        with:\n",
		fmt.Sprintf("          destination: %s\n", setup.destination),
		"          job-name: ${{ github.job }}\n",
	}
	if setup.traceID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          trace-id: %s\n", setup.traceID))
	}
	if setup.parentSpanID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          parent-span-id: %s\n", setup.parentSpanID))
	}
	if setup.otlpAuthTokenStepID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          otlp-oidc-token: ${{ steps.%s.outputs.token }}\n", setup.otlpAuthTokenStepID))
	}
	if setup.enableArtifactClient {
		if setup.artifactClientCondition != "" {
			setupLines = append(setupLines, fmt.Sprintf("          safe-output-artifact-client: %s\n", setup.artifactClientCondition))
		} else {
			setupLines = append(setupLines, "          safe-output-artifact-client: 'true'\n")
		}
	}
	setupLines = append(setupLines, "        env:\n")
	setupLines = append(setupLines, setup.stepEnv...)
	return append(setupLines, setup.env...)
}

func (c engineBinding) setupJobEnv(data *WorkflowData, split bool) []string {
	if data == nil {
		return nil
	}
	setupLines := setupWorkflowEnv(data.DisplayName, data.WorkflowID, split)
	if v := getVersionForSetup(data, c.engineRegistry); v != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_VERSION: %q\n", v))
	}
	if v := getAWFVersionForSetup(data); v != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_AWF_VERSION: %q\n", v))
	}
	if data.Source != "" {
		setupLines = append(setupLines, "          GH_AW_INFO_BODY_MODIFIED: \"false\"\n")
	}
	if setupEngineID := ResolveEngineID(data); setupEngineID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_ENGINE_ID: %q\n", setupEngineID))
	}
	if provider := resolveBYOKGenAIProviderName(data); provider != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_PROVIDER: %q\n", provider))
	}
	if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_ENDPOINT: %q\n", endpoint))
	}
	if data.Triggers.AcceptsAwContext() {
		setupLines = append(setupLines, "          GH_AW_SETUP_AW_CONTEXT: ${{ inputs.aw_context }}\n")
	}
	return setupLines
}

// generateSetRuntimePathsStep generates a step that sets RUNNER_TEMP-based env vars
// via $GITHUB_OUTPUT. These cannot be set in job-level env: because the runner context
// is not available there (only in step-level env: and run: blocks).
// The step ID "set-runtime-paths" is referenced by downstream steps that consume these outputs.
func (c *compilation) generateSetRuntimePathsStep() []string {
	compilerYamlStepGenerationLog.Print("Generating set-runtime-paths step")
	return []string{
		"      - name: Set runtime paths\n",
		"        id: set-runtime-paths\n",
		"        env:\n",
		"          GH_AW_RUNNER_TOOL_CACHE: ${{ runner.tool_cache }}\n",
		"        run: | # zizmor: ignore[github-env] - runner.tool_cache is set by GitHub Actions, not user input.\n",
		"          if [ -z \"${RUNNER_TOOL_CACHE:-}\" ]; then\n",
		"            echo \"RUNNER_TOOL_CACHE=${GH_AW_RUNNER_TOOL_CACHE}\" >> \"$GITHUB_ENV\"\n",
		"          fi\n",
		"          {\n",
		"            echo \"GH_AW_SAFE_OUTPUTS=${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl\"\n",
		"            echo \"GH_AW_SAFE_OUTPUTS_CONFIG_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/config.json\"\n",
		"            echo \"GH_AW_SAFE_OUTPUTS_TOOLS_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/tools.json\"\n",
		"          } >> \"$GITHUB_OUTPUT\"\n",
	}
}

// generateScriptModeCleanupStep generates a cleanup step for script mode that sends an OTLP
// conclusion span and removes /tmp/gh-aw/. This mirrors the post.js post step that runs
// automatically when using a `uses:` action in dev/release/action mode.
//
// The step is guarded by `if: always()` so it runs even if prior steps fail, ensuring
// trace spans are exported and temporary files are cleaned up in all cases.
//
// Unlike the action-mode post step, this separate step does not inherit the setup step env,
// so engine and GenAI provider attribution must be passed explicitly for jobs without aw_info.json.
//
// Only call this in script mode (c.settings.GetActionMode().IsScript()).
func (c *compilation) generateScriptModeCleanupStep(data *WorkflowData) string {
	compilerYamlStepGenerationLog.Print("Generating script-mode cleanup step")
	var step strings.Builder
	step.WriteString("      - name: Clean Scripts\n")
	step.WriteString("        if: always()\n")
	step.WriteString("        run: |\n")
	step.WriteString("          bash \"${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/clean.sh\"\n")
	step.WriteString("        env:\n")
	step.WriteString("          GH_AW_ACTIONS_SOURCE_DIR: " + scriptModeActionsSourcePath() + "\n")
	step.WriteString("          INPUT_DESTINATION: " + SetupActionDestination + "\n")
	step.WriteString("          INPUT_JOB_NAME: ${{ github.job }}\n")
	if engineID := ResolveEngineID(data); engineID != "" {
		writeFormattedYAML(&step, "          GH_AW_INFO_ENGINE_ID: %q\n", engineID)
	}
	if provider := resolveBYOKGenAIProviderName(data); provider != "" {
		writeFormattedYAML(&step, "          GH_AW_INFO_GENAI_PROVIDER: %q\n", provider)
	}
	if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
		writeFormattedYAML(&step, "          GH_AW_INFO_GENAI_ENDPOINT: %q\n", endpoint)
	}
	return step.String()
}

// generateScriptModeCleanupStepWithJobResult appends GH_AW_JOB_RESULT to the
// script-mode cleanup step so jobs that report their own failure status in OTLP
// receive the final Actions job.status without changing other script-mode jobs.
func (c *compilation) generateScriptModeCleanupStepWithJobResult(data *WorkflowData) string {
	return c.generateScriptModeCleanupStep(data) + "          GH_AW_JOB_RESULT: ${{ job.status }}\n"
}
