package workflow

import (
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

var compilerYamlStepGenerationLog = logger.New("workflow:compiler_yaml_step_generation")

const scriptModeActionsSourcePathTemplate = "${{ runner.temp }}/gh-aw-actions-source-${{ github.run_id }}-${{ github.run_attempt }}-${{ github.job }}-${{ strategy.job-index }}"

func checkoutActionsFolder(mode ActionMode, version, tag string, pin func(string) string, env actions.StepOptions) []actions.Step {
	if tag != "" || (!mode.IsScript() && !mode.IsDev()) {
		return nil
	}
	step := actions.ActionStep{StepOptions: env, Uses: pin("actions/checkout")}
	step.Name = "Checkout actions folder"
	step.SetWith("repository", actions.Literal("github/gh-aw"))
	if mode.IsScript() {
		if ref := versionToGitRef(version); ref != "" {
			step.SetWith("ref", actions.Literal(ref))
		}
	}
	step.SetWith("sparse-checkout", actions.Literal("actions\n"))
	if mode.IsScript() {
		step.SetWith("path", actions.Literal(scriptModeActionsSourcePath()))
	}
	step.SetWith("fetch-depth", actions.Number(1))
	step.SetWith("clean", actions.Boolean(false))
	step.SetWith("persist-credentials", actions.Boolean(false))
	return []actions.Step{step}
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

func setupWorkflowEnv(name, workflowID string, split bool) actions.StepOptions {
	if workflowID == "" {
		workflowID = "unknown"
	}
	ref := fmt.Sprintf("${{ github.repository }}/.github/workflows/%s.lock.yml@${{ github.ref }}", workflowID)
	if split {
		ref = "${{ job.workflow_ref }}"
	}
	var opts actions.StepOptions
	opts.SetEnv("GH_AW_SETUP_WORKFLOW_NAME", actions.Literal(name))
	opts.SetEnv("GH_AW_CURRENT_WORKFLOW_REF", actions.Literal(ref))
	return opts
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
	if len(setup.steps) == 0 && len(setup.stepSlots) == 0 {
		return nil
	}
	return append(setup.stepSlots, preStepsAt(len(setup.steps))...)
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
	if len(setup.steps) == 0 && len(setup.stepSlots) == 0 {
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
	var extra actions.StepOptions
	for _, key := range stepEnv {
		extra.SetEnv(key, actions.Literal("${{ runner.temp }}"))
	}
	return c.prepareSetup(setupStep{
		ref: source.ref, destination: SetupActionDestination,
		env: setupWorkflowEnv(name, id, c.settings.split), stepEnv: extra,
	}, checkoutActionsFolder(c.settings.GetActionMode(), c.settings.version, source.tag, c.getActionPin, extra))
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
	return c.prepareSetup(setup, checkoutActionsFolder(c.settings.GetActionMode(), c.settings.version, source.tag, c.getActionPin, actions.StepOptions{}))
}

func (c *compilation) prepareSetup(setup setupStep, checkout []actions.Step) setupResult {
	var appTokens appTokenOrigins
	lines, otlpAuthTokenStepID, telemetryOIDC := c.generateOTLPOIDCMintStepForJob(&appTokens, setup.jobName, setup.telemetry)
	if len(lines) > 0 {
		setup.otlpAuthTokenStepID = otlpAuthTokenStepID
	}
	var slots []jobsteps.Slot
	if len(checkout) > 0 {
		slots = append(slots, jobsteps.Slot{Steps: checkout})
	}
	slots = append(slots, jobsteps.Slot{Before: len(lines), Steps: setup.generated(c.settings.GetActionMode(), c.getActionPin)})
	return setupResult{
		steps: lines, stepSlots: slots,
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
	stepEnv                                    actions.StepOptions
	ref, destination                           string
	env                                        actions.StepOptions
	traceID, parentSpanID, otlpAuthTokenStepID string
	enableArtifactClient                       bool
	artifactClientCondition                    string
}

func (setup setupStep) generated(mode ActionMode, pin func(string) string) []actions.Step {
	opts := actions.StepOptions{Name: "Setup Scripts", ID: "setup"}
	for _, key := range []string{"HOME", "TMPDIR", "TMP", "TEMP"} {
		if v, ok := setup.stepEnv.Env[key]; ok {
			opts.SetEnv(key, v)
		}
	}
	if mode.IsScript() {
		opts.SetEnv("GH_AW_ACTIONS_SOURCE_DIR", actions.Literal(scriptModeActionsSourcePath()))
		opts.SetEnv("INPUT_DESTINATION", actions.Literal(setup.destination))
		opts.SetEnv("INPUT_JOB_NAME", actions.Literal("${{ github.job }}"))
	}
	for _, key := range []string{"GH_AW_SETUP_WORKFLOW_NAME", "GH_AW_CURRENT_WORKFLOW_REF", "GH_AW_INFO_VERSION", "GH_AW_INFO_AWF_VERSION", "GH_AW_INFO_BODY_MODIFIED", "GH_AW_INFO_ENGINE_ID", "GH_AW_INFO_GENAI_PROVIDER", "GH_AW_INFO_GENAI_ENDPOINT", "GH_AW_SETUP_AW_CONTEXT"} {
		if v, ok := setup.env.Env[key]; ok {
			opts.SetEnv(key, v)
		}
	}
	step := actions.ActionStep{StepOptions: opts, Uses: setup.ref}
	step.SetWith("destination", actions.Literal(setup.destination))
	step.SetWith("job-name", actions.Literal("${{ github.job }}"))
	setInput := func(key, value string) {
		if value == "" {
			return
		}
		if mode.IsScript() {
			opts.SetEnv("INPUT_"+strings.ToUpper(strings.ReplaceAll(key, "-", "_")), actions.Literal(value))
		} else {
			step.SetWith(key, actions.Literal(value))
		}
	}
	setInput("trace-id", setup.traceID)
	setInput("parent-span-id", setup.parentSpanID)
	if setup.otlpAuthTokenStepID != "" {
		setInput("otlp-oidc-token", "${{ steps."+setup.otlpAuthTokenStepID+".outputs.token }}")
	}
	if setup.enableArtifactClient {
		value := setup.artifactClientCondition
		if value == "" {
			value = "true"
		}
		setInput("safe-output-artifact-client", value)
	}
	if !mode.IsScript() {
		return []actions.Step{step}
	}
	node := actions.ActionStep{StepOptions: setup.stepEnv, Uses: pin("actions/setup-node")}
	node.Name = "Setup Node.js for gh-aw setup"
	node.If = actions.Context("runner.environment == 'self-hosted'")
	node.SetWith("node-version", actions.Literal(constants.DefaultNodeVersion))
	return []actions.Step{node, actions.RunStep{StepOptions: opts, Run: "bash \"${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/setup.sh\"\n"}}
}

func (c engineBinding) setupJobEnv(data *WorkflowData, split bool) actions.StepOptions {
	if data == nil {
		return actions.StepOptions{}
	}
	opts := setupWorkflowEnv(data.DisplayName, data.WorkflowID, split)
	if v := getVersionForSetup(data, c.engineRegistry); v != "" {
		opts.SetEnv("GH_AW_INFO_VERSION", actions.Literal(v))
	}
	if v := getAWFVersionForSetup(data); v != "" {
		opts.SetEnv("GH_AW_INFO_AWF_VERSION", actions.Literal(v))
	}
	if data.Source != "" {
		opts.SetEnv("GH_AW_INFO_BODY_MODIFIED", actions.Literal("false"))
	}
	if v := ResolveEngineID(data); v != "" {
		opts.SetEnv("GH_AW_INFO_ENGINE_ID", actions.Literal(v))
	}
	if v := resolveBYOKGenAIProviderName(data); v != "" {
		opts.SetEnv("GH_AW_INFO_GENAI_PROVIDER", actions.Literal(v))
	}
	if v := resolveBYOKGenAIEndpoint(data); v != "" {
		opts.SetEnv("GH_AW_INFO_GENAI_ENDPOINT", actions.Literal(v))
	}
	if data.Triggers.AcceptsAwContext() {
		opts.SetEnv("GH_AW_SETUP_AW_CONTEXT", actions.Literal("${{ inputs.aw_context }}"))
	}
	return opts
}

func runtimePathsStep() actions.RunStep {
	step := actions.RunStep{
		StepOptions: actions.StepOptions{Name: "Set runtime paths", ID: "set-runtime-paths"},
		RunComment:  "zizmor: ignore[github-env] - runner.tool_cache is set by GitHub Actions, not user input.",
		Run: `if [ -z "${RUNNER_TOOL_CACHE:-}" ]; then
  echo "RUNNER_TOOL_CACHE=${GH_AW_RUNNER_TOOL_CACHE}" >> "$GITHUB_ENV"
fi
{
  echo "GH_AW_SAFE_OUTPUTS=${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl"
  echo "GH_AW_SAFE_OUTPUTS_CONFIG_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/config.json"
  echo "GH_AW_SAFE_OUTPUTS_TOOLS_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/tools.json"
} >> "$GITHUB_OUTPUT"
`,
	}
	step.SetEnv("GH_AW_RUNNER_TOOL_CACHE", actions.Literal("${{ runner.tool_cache }}"))
	return step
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
