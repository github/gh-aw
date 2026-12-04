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
func (c *Compiler) generateCheckoutActionsFolder(data *WorkflowData) []string {
	compilerYamlStepGenerationLog.Printf("Generating checkout actions folder step: actionMode=%s, version=%s", c.actionMode, c.version)
	// Check if action-tag is specified - if so, we're using remote actions
	if data != nil && data.Features != nil {
		if actionTagVal, exists := data.Features["action-tag"]; exists {
			if actionTagStr, ok := actionTagVal.(string); ok && actionTagStr != "" {
				// action-tag is set, use remote actions - no checkout needed
				compilerYamlStepGenerationLog.Printf("Skipping checkout actions folder: action-tag=%s requests remote actions", actionTagStr)
				return nil
			}
		}
	}

	// Derive a clean git ref from the compiler's version string.
	// Required so that cross-repo callers checkout github/gh-aw at the correct
	// commit rather than the default branch, which may be missing JS modules
	// that were added after the latest tag.
	ref := versionToGitRef(c.version)

	// Script mode: check out the actions folder to an invocation-private path outside /tmp/gh-aw.
	if c.actionMode.IsScript() {
		return generateScriptModeActionsCheckout(ref)
	}

	// Dev mode: checkout actions folder from github/gh-aw so that cross-repo
	// callers (e.g. event-driven relays) can find the actions/ directory.
	// Without repository: the runner defaults to the caller's repo, which has
	// no actions/ directory, causing Setup Scripts to fail immediately.
	if c.actionMode.IsDev() {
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
func (c *Compiler) generateRestoreActionsSetupStep() string {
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

// generateSetupStep generates the setup step based on the action mode.
// In script mode, it runs the setup.sh script directly from the checked-out source.
// In other modes (dev/release), it uses the setup action.
//
// Parameters:
//   - setupActionRef: The action reference for setup action (e.g., "./actions/setup" or "github/gh-aw/actions/setup@sha")
//   - destination: The destination path where files should be copied (e.g., SetupActionDestination)
//   - enableArtifactClient: Whether to install @actions/artifact so upload_artifact.cjs can upload via REST API directly
//   - traceID: Optional OTLP trace ID expression for cross-job span correlation (e.g., "${{ needs.activation.outputs.setup-trace-id }}"). Empty string means a new trace ID is generated.
//   - parentSpanID: Optional OTLP parent span ID expression for setup-span nesting (e.g., setupParentSpanNeedsExpr(constants.ActivationJobName)). Empty string means setup span is emitted as root.
//
// Returns a slice of strings representing the YAML lines for the setup step.
func buildSetupWorkflowRefExpr(data *WorkflowData) string {
	if data == nil || data.WorkflowID == "" {
		return "${{ github.repository }}/.github/workflows/unknown.lock.yml@${{ github.ref }}"
	}
	return fmt.Sprintf("${{ github.repository }}/.github/workflows/%s.lock.yml@${{ github.ref }}", data.WorkflowID)
}

func setupParentSpanNeedsExpr(upstreamJob constants.JobName) string {
	return fmt.Sprintf("${{ needs.%s.outputs.setup-parent-span-id || needs.%s.outputs.setup-span-id }}", upstreamJob, upstreamJob)
}

const (
	// otlpOIDCMintStepID is the step ID of the GitHub OIDC token mint step used for OTLP export auth.
	otlpOIDCMintStepID = "mint-otlp-oidc-token"
	// otlpWIFExchangeStepID is the step ID of the Google workload identity token exchange step.
	otlpWIFExchangeStepID = "exchange-otlp-workload-identity-token"
)

func (c *Compiler) generateOTLPOIDCMintStep(data *WorkflowData) []string { //nolint:largefunc // Existing step assembly is intentionally centralized.
	if data == nil {
		return nil
	}

	if app := getOTLPGitHubAppTokenConfig(data.RawFrontmatter); app != nil {
		compilerYamlStepGenerationLog.Print("Generating OTLP GitHub App token mint step before setup")
		return c.buildGitHubAppTokenMintStepWithMeta(app, nil, "", "", "Mint OTLP GitHub App token", otlpOIDCMintStepID)
	}

	workloadIdentity := getOTLPWorkloadIdentity(data.ParsedFrontmatter, data.RawFrontmatter)
	githubApp := getOTLPGitHubApp(data.ParsedFrontmatter, data.RawFrontmatter)
	if workloadIdentity == nil && githubApp == nil {
		return nil
	}

	if workloadIdentity != nil && strings.EqualFold(strings.TrimSpace(workloadIdentity.Provider), "azure") {
		lines := []string{
			"      - name: Exchange OTLP workload identity token\n",
			fmt.Sprintf("        id: %s\n", otlpWIFExchangeStepID),
			fmt.Sprintf("        uses: %s\n", getCachedActionPin("actions/github-script", data)),
			"        env:\n",
		}
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_TENANT_ID", workloadIdentity.AzureTenantID))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_CLIENT_ID", workloadIdentity.AzureClientID))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_SCOPE", workloadIdentity.AzureScope))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_AZURE_CLOUD", workloadIdentity.AzureCloud))
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_AUDIENCE", workloadIdentity.Audience))
		lines = append(lines, "        with:\n", "          script: |\n")
		return append(lines, FormatJavaScriptForYAML(getExchangeOTLPAzureWorkloadIdentityScript())...)
	}

	compilerYamlStepGenerationLog.Print("Generating OTLP OIDC token mint step before setup")
	var audience string
	var stsAudience string
	if workloadIdentity != nil {
		audience, stsAudience = googleWIFAudiences(workloadIdentity.Audience)
	} else {
		audience = strings.TrimSpace(githubApp.Audience)
	}
	lines := []string{
		"      - name: Mint OTLP OIDC token\n",
		fmt.Sprintf("        id: %s\n", otlpOIDCMintStepID),
		fmt.Sprintf("        uses: %s\n", getCachedActionPin("actions/github-script", data)),
		"        with:\n",
		"          script: |\n",
		"            const audience = (process.env.GH_AW_OTLP_OIDC_AUDIENCE || '').trim();\n",
		"            const token = audience ? await core.getIDToken(audience) : await core.getIDToken();\n",
		"            core.setSecret(token);\n",
		"            core.setOutput('token', token);\n",
	}

	if audience != "" {
		lines = append(lines, "        env:\n")
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_OIDC_AUDIENCE", audience))
	}

	if workloadIdentity != nil {
		compilerYamlStepGenerationLog.Print("Generating Google OTLP workload identity token exchange step before setup")
		lines = append(lines,
			"      - name: Exchange OTLP workload identity token\n",
			fmt.Sprintf("        id: %s\n", otlpWIFExchangeStepID),
			fmt.Sprintf("        uses: %s\n", getCachedActionPin("actions/github-script", data)),
			"        env:\n",
			fmt.Sprintf("          GH_AW_OTLP_OIDC_TOKEN: ${{ steps.%s.outputs.token }}\n", otlpOIDCMintStepID),
		)
		lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_AUDIENCE", stsAudience))
		if serviceAccount := strings.TrimSpace(workloadIdentity.ServiceAccount); serviceAccount != "" {
			lines = append(lines, formatYAMLEnv("          ", "GH_AW_OTLP_WIF_SERVICE_ACCOUNT", serviceAccount))
		}
		lines = append(lines,
			"        with:\n",
			"          script: |\n",
		)
		lines = append(lines, FormatJavaScriptForYAML(getExchangeOTLPWorkloadIdentityScript())...)
	}

	return lines
}

func getOTLPAuthTokenStepID(data *WorkflowData) string {
	if data == nil {
		return otlpOIDCMintStepID
	}
	if getOTLPWorkloadIdentity(data.ParsedFrontmatter, data.RawFrontmatter) != nil {
		return otlpWIFExchangeStepID
	}
	return otlpOIDCMintStepID
}

func (c *Compiler) generateSetupStep(data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string) []string {
	return c.generateSetupStepWithArtifactClientCondition(data, setupActionRef, destination, enableArtifactClient, traceID, parentSpanID, "")
}

func (c *Compiler) generateSetupStepForJob(jobName string, data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string, artifactClientCondition string) []string {
	steps := c.generateSetupStepWithArtifactClientCondition(data, setupActionRef, destination, enableArtifactClient, traceID, parentSpanID, artifactClientCondition)
	if data != nil && strings.Contains(strings.Join(steps, ""), "id: "+otlpOIDCMintStepID+"\n") {
		c.recordGeneratedWildcardAppTokenStep(jobName, getOTLPGitHubAppTokenConfig(data.RawFrontmatter), otlpOIDCMintStepID)
	}
	return steps
}

func (c *Compiler) generateSetupStepWithArtifactClientCondition(data *WorkflowData, setupActionRef string, destination string, enableArtifactClient bool, traceID string, parentSpanID string, artifactClientCondition string) []string { //nolint:largefunc // Existing setup-step emission is intentionally centralized.
	lines := c.generateOTLPOIDCMintStep(data)
	hasOTLPOIDC := len(lines) > 0
	otlpAuthTokenStepID := getOTLPAuthTokenStepID(data)
	artifactClientCondition = strings.TrimSpace(artifactClientCondition)

	setupEngineID := ResolveEngineID(data)

	// Script mode: run the setup.sh script directly
	if c.actionMode.IsScript() {
		lines = append(lines,
			"      - name: Setup Node.js for gh-aw setup\n",
			"        if: runner.environment == 'self-hosted'\n",
			fmt.Sprintf("        uses: %s\n", getActionPin("actions/setup-node")),
			"        with:\n",
			fmt.Sprintf("          node-version: %s\n", constants.DefaultNodeVersion),
		)
		setupLines := []string{
			"      - name: Setup Scripts\n",
			"        id: setup\n",
			"        run: |\n",
			"          bash \"${GH_AW_ACTIONS_SOURCE_DIR}/actions/setup/setup.sh\"\n",
			"        env:\n",
			fmt.Sprintf("          GH_AW_ACTIONS_SOURCE_DIR: %s\n", scriptModeActionsSourcePath()),
			fmt.Sprintf("          INPUT_DESTINATION: %s\n", destination),
			"          INPUT_JOB_NAME: ${{ github.job }}\n",
		}
		if data != nil {
			setupLines = append(setupLines,
				fmt.Sprintf("          GH_AW_SETUP_WORKFLOW_NAME: %q\n", data.Name),
				fmt.Sprintf("          GH_AW_CURRENT_WORKFLOW_REF: %s\n", buildSetupWorkflowRefExpr(data)),
			)
			if v := getVersionForSetup(data, c.engineRegistry); v != "" {
				setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_VERSION: %q\n", v))
			}
			if v := getAWFVersionForSetup(data); v != "" {
				setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_AWF_VERSION: %q\n", v))
			}
			if data.Source != "" {
				setupLines = append(setupLines, "          GH_AW_INFO_BODY_MODIFIED: \"false\"\n")
			}
			if setupEngineID != "" {
				setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_ENGINE_ID: %q\n", setupEngineID))
			}
			if provider := resolveBYOKGenAIProviderName(data); provider != "" {
				setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_PROVIDER: %q\n", provider))
			}
			if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
				setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_ENDPOINT: %q\n", endpoint))
			}
			if hasWorkflowCallOrDispatchTrigger(data.On) {
				setupLines = append(setupLines, "          GH_AW_SETUP_AW_CONTEXT: ${{ inputs.aw_context }}\n")
			}
		}
		if traceID != "" {
			setupLines = append(setupLines, fmt.Sprintf("          INPUT_TRACE_ID: %s\n", traceID))
		}
		if parentSpanID != "" {
			setupLines = append(setupLines, fmt.Sprintf("          INPUT_PARENT_SPAN_ID: %s\n", parentSpanID))
		}
		if hasOTLPOIDC {
			setupLines = append(setupLines, fmt.Sprintf("          INPUT_OTLP_OIDC_TOKEN: ${{ steps.%s.outputs.token }}\n", otlpAuthTokenStepID))
		}
		if enableArtifactClient {
			if artifactClientCondition != "" {
				setupLines = append(setupLines, fmt.Sprintf("          INPUT_SAFE_OUTPUT_ARTIFACT_CLIENT: %s\n", artifactClientCondition))
			} else {
				setupLines = append(setupLines, "          INPUT_SAFE_OUTPUT_ARTIFACT_CLIENT: 'true'\n")
			}
		}
		lines = append(lines, setupLines...)
		return lines
	}

	// Dev/Release mode: use the setup action
	compilerYamlStepGenerationLog.Printf("Generating setup step: ref=%s, destination=%s, artifactClient=%t, traceID=%q, parentSpanID=%q", setupActionRef, destination, enableArtifactClient, traceID, parentSpanID)
	setupLines := []string{
		"      - name: Setup Scripts\n",
		"        id: setup\n",
		fmt.Sprintf("        uses: %s\n", setupActionRef),
		"        with:\n",
		fmt.Sprintf("          destination: %s\n", destination),
		"          job-name: ${{ github.job }}\n",
	}
	if traceID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          trace-id: %s\n", traceID))
	}
	if parentSpanID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          parent-span-id: %s\n", parentSpanID))
	}
	if hasOTLPOIDC {
		setupLines = append(setupLines, fmt.Sprintf("          otlp-oidc-token: ${{ steps.%s.outputs.token }}\n", otlpAuthTokenStepID))
	}
	if enableArtifactClient {
		if artifactClientCondition != "" {
			setupLines = append(setupLines, fmt.Sprintf("          safe-output-artifact-client: %s\n", artifactClientCondition))
		} else {
			setupLines = append(setupLines, "          safe-output-artifact-client: 'true'\n")
		}
	}
	setupLines = append(setupLines,
		"        env:\n",
		fmt.Sprintf("          GH_AW_SETUP_WORKFLOW_NAME: %q\n", data.Name),
		fmt.Sprintf("          GH_AW_CURRENT_WORKFLOW_REF: %s\n", buildSetupWorkflowRefExpr(data)),
	)
	if v := getVersionForSetup(data, c.engineRegistry); v != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_VERSION: %q\n", v))
	}
	if v := getAWFVersionForSetup(data); v != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_AWF_VERSION: %q\n", v))
	}
	if data.Source != "" {
		setupLines = append(setupLines, "          GH_AW_INFO_BODY_MODIFIED: \"false\"\n")
	}
	if setupEngineID != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_ENGINE_ID: %q\n", setupEngineID))
	}
	if provider := resolveBYOKGenAIProviderName(data); provider != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_PROVIDER: %q\n", provider))
	}
	if endpoint := resolveBYOKGenAIEndpoint(data); endpoint != "" {
		setupLines = append(setupLines, fmt.Sprintf("          GH_AW_INFO_GENAI_ENDPOINT: %q\n", endpoint))
	}
	if hasWorkflowCallOrDispatchTrigger(data.On) {
		setupLines = append(setupLines, "          GH_AW_SETUP_AW_CONTEXT: ${{ inputs.aw_context }}\n")
	}
	lines = append(lines, setupLines...)
	return lines
}

// generateSetRuntimePathsStep generates a step that sets RUNNER_TEMP-based env vars
// via $GITHUB_OUTPUT. These cannot be set in job-level env: because the runner context
// is not available there (only in step-level env: and run: blocks).
// The step ID "set-runtime-paths" is referenced by downstream steps that consume these outputs.
func (c *Compiler) generateSetRuntimePathsStep() []string {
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
// Only call this in script mode (c.actionMode.IsScript()).
func (c *Compiler) generateScriptModeCleanupStep(data *WorkflowData) string {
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
func (c *Compiler) generateScriptModeCleanupStepWithJobResult(data *WorkflowData) string {
	return c.generateScriptModeCleanupStep(data) + "          GH_AW_JOB_RESULT: ${{ job.status }}\n"
}
