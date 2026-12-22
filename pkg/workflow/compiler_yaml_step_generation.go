package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var compilerYamlStepGenerationLog = logger.New("workflow:compiler_yaml_step_generation")

const scriptModeActionsSourcePathTemplate = "${{ runner.temp }}/gh-aw-actions-source-${{ github.run_id }}-${{ github.run_attempt }}-${{ github.job }}-${{ strategy.job-index }}"

// generateCheckoutActionsFolder generates the checkout step for the actions folder
// when running in dev mode and not using the action-tag feature. This is used to
// checkout the local actions before running the setup action.
//
// Returns a slice of strings that can be appended to a steps array, where each
// string represents a line of YAML for the checkout step. Returns nil if:
// - Not in dev or script mode
// - action-tag feature is specified (uses remote actions instead)
func (c *compilerInputs) generateCheckoutActionsFolder(data *WorkflowData) []string {
	return c.checkoutActionsFolder(getActionTagFromFeatures(data))
}

// checkoutActionsFolder emits the actions-folder checkout.
func (c *compilerInputs) checkoutActionsFolder(actionTagStr string) []string {
	compilerYamlStepGenerationLog.Printf("Generating checkout actions folder step: actionMode=%s, version=%s", c.GetActionMode(), c.version)
	// Check if action-tag is specified - if so, we're using remote actions
	if actionTagStr != "" {
		// action-tag is set, use remote actions - no checkout needed
		compilerYamlStepGenerationLog.Printf("Skipping checkout actions folder: action-tag=%s requests remote actions", actionTagStr)
		return nil
	}

	// Derive a clean git ref from the compiler's version string.
	// Required so that cross-repo callers checkout github/gh-aw at the correct
	// commit rather than the default branch, which may be missing JS modules
	// that were added after the latest tag.
	ref := versionToGitRef(c.version)

	// Script mode: check out the actions folder to an invocation-private path outside /tmp/gh-aw.
	if c.GetActionMode().IsScript() {
		return generateScriptModeActionsCheckout(ref)
	}

	// Dev mode: checkout actions folder from github/gh-aw so that cross-repo
	// callers (e.g. event-driven relays) can find the actions/ directory.
	// Without repository: the runner defaults to the caller's repo, which has
	// no actions/ directory, causing Setup Scripts to fail immediately.
	if c.GetActionMode().IsDev() {
		lines := []string{
			"      - name: Checkout actions folder\n",
			fmt.Sprintf("        uses: %s\n", getActionPin("actions/checkout")),
			"        with:\n",
			"          repository: github/gh-aw\n",
			"          sparse-checkout: |\n",
			"            actions\n",
			"          fetch-depth: 1\n",
			"          clean: false\n",
			"          persist-credentials: false\n",
		}
		return lines
	}

	// Release mode or other modes: no checkout needed
	return nil
}

func generateScriptModeActionsCheckout(ref string) []string {
	lines := []string{
		"      - name: Checkout actions folder\n",
		fmt.Sprintf("        uses: %s\n", getActionPin("actions/checkout")),
		"        with:\n",
		"          repository: github/gh-aw\n",
	}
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
func (c *compilerInputs) generateRestoreActionsSetupStep() string {
	compilerYamlStepGenerationLog.Print("Generating restore actions setup step")
	var step strings.Builder
	step.WriteString("      - name: Restore actions folder\n")
	step.WriteString("        if: always()\n")
	step.WriteString("        uses: " + getActionPin("actions/checkout") + "\n")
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
		"          GH_AW_CURRENT_WORKFLOW_REF: " + ref + "\n",
	}
}

func setupParentSpanNeedsExpr(upstreamJob constants.JobName) string {
	return fmt.Sprintf("${{ needs.%s.outputs.setup-parent-span-id || needs.%s.outputs.setup-span-id }}", upstreamJob, upstreamJob)
}

type setupRequirements struct {
	actionsCheckout bool
	telemetryOIDC   bool // Direct OTLP mint or exchange only. App federation has its own grant.
}

type preparedJobSteps struct {
	steps     []string
	setup     setupRequirements
	stepSlots []jobStepSlot
}

type setupResult struct {
	steps        []string
	requirements setupRequirements
}

const builtinPreStepsSlot = "builtin-pre-steps"

// These builders emit setup as the first group, before masks or downloads.
func (setup setupResult) preStepSlots() []jobStepSlot {
	if len(setup.steps) == 0 {
		return nil
	}
	return []jobStepSlot{{name: builtinPreStepsSlot, before: len(setup.steps)}}
}

func (job *Job) addSetup(setup setupResult) {
	if len(setup.steps) == 0 {
		return
	}
	job.Steps = append(job.Steps, setup.steps...)
	job.setup = setup.requirements
}

func (c *compilation) generateSetupStepForJob(checkout []string, jobName string, data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string, artifactClientCondition string) setupResult {
	return c.generateBoundSetupStep(c.engineBinding, checkout, jobName, data, setupActionRef, destination, enableArtifactClient, traceID, parentSpanID, artifactClientCondition)
}

func (c *compilation) generateBoundSetupStep(engines engineBinding, checkout []string, jobName string, data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string, artifactClientCondition string) setupResult {
	lines, otlpAuthTokenStepID, telemetryOIDC := c.generateOTLPOIDCMintStepForJob(jobName, data)
	setup := setupStep{
		ref: setupActionRef, destination: destination, env: engines.setupJobEnv(data, c.split),
		traceID: traceID, parentSpanID: parentSpanID,
		enableArtifactClient: enableArtifactClient, artifactClientCondition: strings.TrimSpace(artifactClientCondition),
	}
	if len(lines) > 0 {
		setup.otlpAuthTokenStepID = otlpAuthTokenStepID
	}
	return setupResult{
		steps: append(append(checkout, lines...), c.renderSetupStep(setup)...),
		requirements: setupRequirements{
			actionsCheckout: len(checkout) > 0,
			telemetryOIDC:   telemetryOIDC,
		},
	}
}

type setupStep struct {
	ref, destination                           string
	env                                        []string
	traceID, parentSpanID, otlpAuthTokenStepID string
	enableArtifactClient                       bool
	artifactClientCondition                    string
}

func (c *compilerInputs) renderSetupStep(setup setupStep) []string {
	// Script mode: run the setup.sh script directly
	if c.GetActionMode().IsScript() {
		lines := []string{
			"      - name: Setup Node.js for gh-aw setup\n",
			"        if: runner.environment == 'self-hosted'\n",
			fmt.Sprintf("        uses: %s\n", getActionPin("actions/setup-node")),
			"        with:\n",
			fmt.Sprintf("          node-version: %s\n", constants.DefaultNodeVersion),

			"      - name: Setup Scripts\n",
			"        id: setup\n",
			"        run: |\n",
			"          bash \"${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/setup.sh\"\n",
			"        env:\n",
			fmt.Sprintf("          GH_AW_ACTIONS_SOURCE_DIR: %s\n", scriptModeActionsSourcePath()),
			fmt.Sprintf("          INPUT_DESTINATION: %s\n", setup.destination),
			"          INPUT_JOB_NAME: ${{ github.job }}\n",
		}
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
func (c *compilerInputs) generateSetRuntimePathsStep() []string {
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
// Only call this in script mode (c.GetActionMode().IsScript()).
func (c *compilerInputs) generateScriptModeCleanupStep(data *WorkflowData) string {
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
func (c *compilerInputs) generateScriptModeCleanupStepWithJobResult(data *WorkflowData) string {
	return c.generateScriptModeCleanupStep(data) + "          GH_AW_JOB_RESULT: ${{ job.status }}\n"
}
