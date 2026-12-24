package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/goccy/go-yaml"
)

// generateRuntimeAndWorkspaceSetupSteps emits runtime setup steps, the gh-aw temp directory
// creation step, GitHub Enterprise CLI configuration, DIFC proxy start, activation artifact
// download, comment-memory file preparation, cache-memory steps, repo-memory steps, the user's
// custom steps, and cache steps.
// Memory restore steps (comment-memory, cache-memory, repo-memory) intentionally run before
// custom steps so that deterministic steps: code can read prior state without requiring an LLM
// turn.
// It deduplicates runtime setup steps locally without mutating data.Steps,
// returning the effective custom steps and whether they contain a checkout action
// (used by the caller to compute needsGitConfig).
func (c *compilation) generateRuntimeAndWorkspaceSetupSteps(result *agentResult, appTokens *appTokenOrigins, in jobInputs, yaml *strings.Builder, data *WorkflowData, customSteps stepList, checkouts agentCheckouts, bindings []*ExpressionMapping) (stepList, bool, PermissionLevel, error) {
	layout, effectiveCustomSteps, customStepsContainCheckout, err := c.prepareRuntimeSetupAndCheckoutInfo(in.engineBinding, data, customSteps, checkouts)
	if err != nil {
		return nil, false, "", err
	}

	compilerYamlLog.Printf("Custom steps contain checkout: %t (len(customSteps)=%d)", customStepsContainCheckout, len(effectiveCustomSteps))

	c.emitRuntimeSetupPrelude(result, yaml, data, checkouts.defaultEmitted, customStepsContainCheckout, layout.runtimeSteps)

	// Create /tmp/gh-aw/ base directory for all temporary files
	// This must be created before custom steps so they can use the temp directory
	yaml.WriteString("      - name: Create gh-aw temp directory\n        run: bash \"${RUNNER_TEMP}/gh-aw/actions/create_gh_aw_tmp_dir.sh\"\n" + buildWebhookEventStagingStep(data))

	// Configure gh CLI for GitHub Enterprise hosts (*.ghe.com / GHES).
	// This step runs configure_gh_for_ghe.sh which:
	//   1. Detects the GitHub host from GITHUB_SERVER_URL
	//   2. For github.com: exits immediately (no-op)
	//   3. For GHE/GHES: authenticates gh CLI with the enterprise host and sets
	//      GH_HOST=<host> in GITHUB_ENV so every subsequent step in this job
	//      picks up the correct host without manual per-step configuration.
	// Run after setup so its script is available, before custom steps that invoke gh CLI commands.
	yaml.WriteString("      - name: Configure gh CLI for GitHub Enterprise\n")
	yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/configure_gh_for_ghe.sh\"\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_TOKEN: ${{ github.token }}\n")

	// Start DIFC proxy for pre-agent gh CLI calls (only when guard policies are configured
	// and pre-agent steps with GH_TOKEN are present). The proxy routes gh CLI calls through
	// integrity filtering before the agent runs. Must start before custom steps.
	c.generateStartDIFCProxyStep(yaml, data, effectiveCustomSteps)

	// Download the activation artifact and prepare comment-memory files BEFORE user steps
	// so that deterministic steps: blocks can read prior comment-memory state without an LLM
	// turn. Unlike cache-memory/repo-memory (pure restores), comment-memory fetches comment
	// content via the GitHub API, which is available at this point in the job.
	c.generateActivationArtifactAndCommentMemorySteps(result, in.engineBinding, yaml, data, bindings)

	// Add cache-memory steps before custom steps so that user steps: code can read
	// /tmp/gh-aw/cache-memory/<key>/ without an LLM turn.
	compilerYamlLog.Printf("Generating cache-memory steps for workflow")
	tools := data.EffectiveTools()
	detection := IsDetectionJobEnabled(data.SafeOutputs)
	result.addGenerated(yaml, cacheMemorySteps(tools.Memory.Cache, tools.GitHub, c.getActionPin, detection, false))

	// Mount experimental drive-memory stores before custom steps.
	compilerYamlLog.Printf("Generating drive-memory steps for workflow")
	var driveAccess PermissionLevel
	if drives := driveEntries(data.EffectiveTools().Memory.Drive); len(drives) > 0 {
		driveAccess = PermissionRead
		var github *GitHubToolConfig
		if data.Tools != nil {
			github = data.Tools.GitHub
		}
		result.addGenerated(yaml, driveMemorySteps(drives, driveSetup{
			pin: c.getActionPin, integrity: cacheIntegrityLevel(github), detection: IsDetectionJobEnabled(data.SafeOutputs),
			prefix: artifactPrefixExprForDownstreamJob(data),
		}))
	}

	// Add repo-memory clone steps before custom steps so that user steps: code can read
	// /tmp/gh-aw/repo-memory/<name>/ without an LLM turn.
	compilerYamlLog.Printf("Generating repo-memory steps for workflow")
	result.addGenerated(yaml, repoMemorySteps(tools.Memory.Repo, appTokens, string(constants.AgentJobName), c.federatedAppTokenPin))
	result.addGenerated(yaml, repoMemoryBaselines(tools.Memory.Repo, c.getActionPin))

	if err := c.emitCustomSteps(result, yaml, effectiveCustomSteps, customStepsContainCheckout, layout); err != nil {
		return nil, false, driveAccess, err
	}

	// Add cache steps if cache configuration is present. Keep workspace caches after user
	// steps so a user-provided checkout step cannot wipe restored repository paths.
	compilerYamlLog.Printf("Generating cache steps for workflow")
	result.addGenerated(yaml, cacheSteps(c.settings.sink(), data.Cache, c.getActionPin, c.settings.verbose, c.settings.dryRunEffects().ReadOnlyCacheMode, detection))

	if err := validateConnectorContextInputs(data.Connectors.Resolved); err != nil {
		return effectiveCustomSteps, customStepsContainCheckout, driveAccess, err
	}
	timeout := ""
	if len(in.routes["agent"].brokers) > 0 {
		timeout = resolveAgentJobTimeoutValue(data, c.settings.effectiveUseSamples(data))
	}
	result.addGenerated(yaml, c.connectorSteps(data.Connectors.Resolved, data.Engine, "agent", in.routes, timeout))
	return effectiveCustomSteps, customStepsContainCheckout, driveAccess, nil
}

func (c *compilation) prepareRuntimeSetupAndCheckoutInfo(engines engineBinding, data *WorkflowData, customSteps stepList, checkouts agentCheckouts) (customStepLayout, stepList, bool, error) {
	// Add automatic runtime setup steps if needed
	// This detects runtimes from custom steps and MCP configs
	runtimeRequirements := c.detectRuntimeRequirementsCached(data)

	// Deduplicate runtime setup steps from custom steps
	// This removes any runtime setup action steps (like actions/setup-go) from custom steps
	// since we're adding them. It also preserves user-customized setup actions and
	// filters those runtimes from requirements so we don't generate duplicates.
	originalRequirements := len(runtimeRequirements)
	customSteps, runtimeRequirements = deduplicateRuntimeSteps(customSteps, runtimeRequirements)

	if err := c.validateCustomSetupUVCache(customSteps); err != nil {
		return customStepLayout{}, nil, false, err
	}

	// Prefer the repository's Go version unless the workflow specifies one.
	customStepsContainCheckout := ContainsCheckout(customSteps)
	if customStepsContainCheckout && !checkouts.defaultEmitted {
		checkouts.rootHasGoMod = customCheckoutHasRootGoMod(customSteps)
	}
	for i := range runtimeRequirements {
		req := &runtimeRequirements[i]
		if req.Runtime.ID == "go" && req.Version == "" && req.GoModFile == "" && c.settings.gitRoot != "" && checkouts.rootHasGoMod {
			if info, err := os.Stat(filepath.Join(c.settings.gitRoot, "go.mod")); err == nil && info.Mode().IsRegular() {
				req.GoModFile = "go.mod"
			}
		}
	}

	// Generate runtime setup steps (after filtering out user-customized ones)
	runtimeSetupSteps := runtimeInstallation(runtimeRequirements, data, c.pinServicesFor(engines), "")
	compilerYamlLog.Printf("Detected runtime requirements: %d runtimes, %d setup steps", len(runtimeRequirements), len(runtimeSetupSteps))

	layout := customStepLayout{
		data: data, runtimeSteps: runtimeSetupSteps, arc: isArcDindTopology(data),
		// Preserving a customized setup used to reserialize the installer even when no step was removed.
		filteredRuntime: len(runtimeRequirements) != originalRequirements,
	}
	return layout, customSteps, customStepsContainCheckout, nil
}

func (c *compilation) validateCustomSetupUVCache(customSteps stepList) error {
	warnings := customSetupUVCacheWarnings(customSteps)
	if len(warnings) == 0 {
		return nil
	}

	if c.settings.effectiveStrictMode() {
		return errors.New("strict mode: " + strings.Join(warnings, "; "))
	}

	for _, warning := range warnings {
		c.settings.emitCountedWarning(console.FormatWarningMessage(warning))
	}
	return nil
}

func (c *compilation) emitRuntimeSetupPrelude(result *agentResult, yaml *strings.Builder, data *WorkflowData, needsCheckout bool, customStepsContainCheckout bool, runtimeSetupSteps installation) {
	// Redirect tool cache for ARC/DinD runners BEFORE runtime setup steps.
	// On ARC, the standard RUNNER_TOOL_CACHE=/opt/hostedtoolcache is invisible to the DinD
	// daemon's filesystem. Redirecting to ${RUNNER_TEMP}/gh-aw/tool-cache ensures the cache
	// lives on the daemon-visible shared workspace volume.
	// ensures setup-* actions install to a path visible to both runner and DinD containers.
	// This step must run before any runtime setup steps (setup-go, setup-node, etc.) so that
	// those actions pick up the redirected path when they write into RUNNER_TOOL_CACHE.
	if isArcDindTopology(data) {
		c.generateArcDindToolCacheRedirectStep(yaml, "")
	}

	runtimeStepsEmittedEarly := needsCheckout || !customStepsContainCheckout
	if runtimeStepsEmittedEarly {
		// Case 1 or 3: Add runtime steps before custom steps
		// This ensures checkout -> runtime -> custom steps order
		compilerYamlLog.Printf("Adding %d runtime steps before custom steps (needsCheckout=%t, !customStepsContainCheckout=%t)", len(runtimeSetupSteps), needsCheckout, !customStepsContainCheckout)
		c.emitRuntimeSetupSteps(result, yaml, runtimeSetupSteps, isArcDindTopology(data))
	}
}

func (c *compilation) generateArcDindToolCacheRedirectStep(yaml *strings.Builder, condition string) {
	yaml.WriteString("      - name: Redirect tool cache and install paths for ARC/DinD\n")
	if condition != "" {
		yaml.WriteString("        if: " + condition + "\n")
	}
	yaml.WriteString("        run: |\n")
	yaml.WriteString("          mkdir -p \"${RUNNER_TEMP}/gh-aw/tool-cache\"\n")
	yaml.WriteString("          echo \"RUNNER_TOOL_CACHE=${RUNNER_TEMP}/gh-aw/tool-cache\" >> \"$GITHUB_ENV\"\n")
	yaml.WriteString("          echo \"DOTNET_INSTALL_DIR=${RUNNER_TEMP}/gh-aw/tool-cache/dotnet\" >> \"$GITHUB_ENV\"\n")
	yaml.WriteString("          echo \"GOPATH=${RUNNER_TEMP}/gh-aw/tool-cache/go\" >> \"$GITHUB_ENV\"\n")
}

func (c *compilation) generateArcDindNodePathStep(yaml *strings.Builder, ifCondition string) {
	yaml.WriteString("      - name: Ensure Node.js is at daemon-visible path\n")
	if ifCondition != "" {
		fmt.Fprintf(yaml, "        if: %s\n", ifCondition) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	yaml.WriteString("        run: |\n")
	yaml.WriteString("          NODE_BIN=\"$(command -v node)\"\n")
	yaml.WriteString("          NODE_PREFIX=\"$(dirname \"$(dirname \"$NODE_BIN\")\")\"\n")
	yaml.WriteString("          TOOL_DEST=\"${RUNNER_TEMP}/gh-aw/tool-cache/node\"\n")
	yaml.WriteString("          if [[ \"$NODE_PREFIX\" != \"${RUNNER_TEMP}\"/* ]]; then\n")
	yaml.WriteString("            echo \"Node at $NODE_PREFIX is not under RUNNER_TEMP, copying to $TOOL_DEST\"\n")
	yaml.WriteString("            mkdir -p \"$TOOL_DEST\"\n")
	yaml.WriteString("            cp -a \"$NODE_PREFIX\"/. \"$TOOL_DEST\"/\n")
	yaml.WriteString("            echo \"${TOOL_DEST}/bin\" >> \"$GITHUB_PATH\"\n")
	yaml.WriteString("            echo \"GH_AW_NODE_BIN=${TOOL_DEST}/bin/node\" >> \"$GITHUB_ENV\"\n")
	yaml.WriteString("          fi\n")
}

func (c *compilation) emitRuntimeSetupSteps(result *agentResult, yaml *strings.Builder, runtimeSetupSteps installation, ensureArcDindNodePath bool) {
	nodePathStepEmitted := false
	for _, step := range runtimeSetupSteps {
		if step.typed != nil {
			result.addGenerated(yaml, []actions.Step{step.typed})
		}
		for _, line := range step.lines {
			yaml.WriteString(line)
			yaml.WriteByte('\n')
		}
		if ensureArcDindNodePath && !nodePathStepEmitted && step.kind == installNode {
			c.generateArcDindNodePathStep(yaml, step.condition)
			nodePathStepEmitted = true
		}
	}
}

func (c *compilation) emitCustomSteps(result *agentResult, yaml *strings.Builder, customSteps stepList, customStepsContainCheckout bool, layout customStepLayout) error {
	if len(customSteps) == 0 {
		return nil
	}
	if hasDIFCGuardsConfigured(layout.data) && hasOpaqueStepEnvironment(customSteps) {
		return errors.New("whole-expression step env is not supported with integrity guards; use an environment mapping so GH_TOKEN can be routed through the integrity proxy")
	}
	if !customStepsContainCheckout {
		layout.runtimeSteps = nil
	} else if restore := restoreAmbientFoldersSteps(layout.data); len(restore) > 0 {
		layout.postLast = append(layout.postLast, restore)
	}
	layout.proxy = hasDIFCProxyNeeded(layout.data, customSteps)
	if layout.proxy {
		for i, step := range customSteps {
			if err := validateSequentialStep(step); err != nil {
				return fmt.Errorf("steps[%d] with integrity proxy routing: %w", i, err)
			}
		}
		if hasOpaqueStepEnvironment(customSteps) {
			return errors.New("step env must be a mapping to receive integrity proxy routing variables")
		}
	}
	return c.writeCustomSteps(result, yaml, customSteps, layout)
}

// generateActivationArtifactAndCommentMemorySteps emits the activation artifact download and,
// when comment-memory is configured, the minimal config write and comment-memory file preparation
// steps. These steps are placed BEFORE the user's custom steps: block so that deterministic
// steps can read prior comment-memory state without an LLM turn.
//
// The activation artifact (aw-prompts/prompt.txt, base/ snapshot, etc.) is downloaded here so
// the comment-memory setup can inject prompt guidance into prompt.txt. The rest of the agent
// setup (git config, engine install, MCP) still runs in generateEngineInstallAndPreAgentSteps.
func (c *compilation) generateActivationArtifactAndCommentMemorySteps(result *agentResult, engines engineBinding, yaml *strings.Builder, data *WorkflowData, bindings []*ExpressionMapping) {
	// Download activation artifact from activation job (contains aw_info.json, prompt.txt,
	// base/ snapshot and engine-specific sub-agent/skill dirs).
	// In workflow_call context, apply the per-invocation prefix to avoid name clashes.
	// Must happen before comment-memory preparation (needs prompt.txt for injection) and
	// before the base-branch restore in generateEngineInstallAndPreAgentSteps.
	compilerYamlLog.Print("Adding activation artifact download step")
	activationArtifactName := artifactPrefixExprForDownstreamJob(data) + constants.ActivationArtifactName.String()
	yaml.WriteString("      - name: Download activation artifact\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getActionPin("actions/download-artifact")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	fmt.Fprintf(yaml, "          name: %s\n", activationArtifactName) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("          path: /tmp/gh-aw\n")
	generateRestoreAmbientFoldersStep(yaml, data)
	// Resolve staged instructions before their later workspace restore, and split prompts
	// before comment-memory appends guidance only to the combined prompt.
	if len(bindings) > 0 {
		engineID := ""
		if data.Engine != nil {
			engineID = data.Engine.ID
		}
		result.insert(yaml, "deferred-prompt", deferredPromptStep(engines, engineID, c.getCachedActionPin("actions/github-script"), bindings))
	}

	// Materialize tools.comment-memory state as editable markdown files BEFORE user steps.
	// This prepares /tmp/gh-aw/comment-memory/*.md from prior comment history and injects
	// prompt guidance so the agent can update files directly and persist them via the
	// comment_memory safe output.
	if data.EffectiveTools().Memory.Comment == nil {
		return
	}

	// Write a minimal comment-memory config so setup_comment_memory_files.cjs can locate the
	// comment_memory section. The full safeoutputs config (generated in MCP setup) is written
	// later; comment-backed ledger projections already wrote this shared config.
	if !data.EffectiveTools().Memory.Ledger.HasCommentStorage() && !c.generateCommentMemoryEarlyConfigStep(yaml, data) {
		return
	}

	yaml.WriteString("      - name: Prepare comment memory files\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if systemPromptMode(data) != "" {
		yaml.WriteString("        env:\n")
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MODE", systemPromptAgentMode)
	}
	yaml.WriteString("        with:\n")
	fmt.Fprintf(yaml, "          github-token: %s\n", commentMemoryGitHubToken(data, commentMemoryAgentAppTokenStepID)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/setup_comment_memory_files.cjs');\n")
	yaml.WriteString("            await main();\n")
}

// generateCommentMemoryEarlyConfigStep emits a step that writes a minimal comment-memory
// configuration to ${RUNNER_TEMP}/gh-aw/safeoutputs/config.json so that the
// "Prepare comment memory files" step can read the comment_memory handler config before the
// full "Generate Safe Outputs Config" step runs later in MCP setup.
// The full safeoutputs config written by MCP setup will overwrite this file.
// Returns true if the step was emitted, false if the step was skipped (e.g. handler missing).
func (c *compilation) generateCommentMemoryEarlyConfigStep(yaml *strings.Builder, data *WorkflowData) bool {
	lines, ok := c.generateCommentMemoryEarlyConfigLines(data)
	if !ok {
		return false
	}
	for _, line := range lines {
		yaml.WriteString(line)
	}
	return true
}

// generateCommentMemoryEarlyConfigLines returns the formatted YAML lines for the
// early comment-memory config write step. This is shared by the agent job, custom
// jobs, and pre-activation memory restore so all deterministic paths can prepare
// comment-memory files before the full safe-outputs config exists.
func (c *compilation) generateCommentMemoryEarlyConfigLines(data *WorkflowData) ([]string, bool) {
	var globalFooter *bool
	var globalBodyFooter string
	if data.SafeOutputs != nil {
		globalFooter = data.SafeOutputs.Footer
		globalBodyFooter = data.SafeOutputs.BodyFooter
	}
	cfg := buildCommentMemoryHandlerConfig(data.EffectiveTools().Memory.Comment, globalFooter, globalBodyFooter)
	if cfg == nil {
		return nil, false
	}
	// INTENTIONALLY MINIMAL: this config contains only the comment_memory section and
	// deliberately omits workspace-path injections and checkout mappings, which are not
	// needed by setup_comment_memory_files.cjs. The full safeoutputs config (generated by
	// generateSafeOutputsConfig later in MCP setup) will overwrite this file. Do not add
	// handler-registry-wide iterations here.
	// github-token is stripped from the early config: the github-script step supplies the
	// token directly via its `github-token:` input, so embedding it here would be redundant
	// and could embed a secret or context expression into the YAML shell script body.
	delete(cfg, "github-token")
	configMap := map[string]any{safeoutputs.CommentMemoryHandlerKey: cfg}
	jsonBytes, err := json.Marshal(configMap)
	if err != nil {
		compilerYamlLog.Printf("Warning: failed to marshal comment-memory config: %v", err)
		return nil, false
	}
	configJSON := string(jsonBytes)
	var lines []string
	lines = append(lines, "      - name: Write comment-memory configuration\n")
	lines = append(lines, "        env:\n")
	lines = append(lines, fmt.Sprintf("          GH_AW_EARLY_COMMENT_MEMORY_CONFIG: %q\n", configJSON))
	lines = append(lines, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	lines = append(lines, "        with:\n")
	lines = append(lines, "          script: |\n")
	lines = append(lines, "            const { renderFiles } = require('${{ runner.temp }}/gh-aw/actions/create_files.cjs');\n")
	lines = append(lines, "            renderFiles({ files: [{ path: \"gh-aw/safeoutputs/config.json\", content_env: \"GH_AW_EARLY_COMMENT_MEMORY_CONFIG\" }] }, process.env, process.env.RUNNER_TEMP);\n")
	return lines, true
}

func renderCustomSteps(steps stepList, proxy, sanitized bool) (string, error) {
	// Sanitization historically ran last and used standard field order even for proxy steps.
	if sanitized {
		out, err := marshalYAMLWithOptions(map[string]any{"steps": steps}, DefaultMarshalOptions...)
		if err != nil {
			return "", fmt.Errorf("writing sanitized steps: %w", err)
		}
		return unquoteUsesWithComments(string(out)), nil
	}
	if !proxy || len(steps) == 0 {
		return renderStepSection("steps", steps)
	}
	ordered := make([]yaml.MapSlice, len(steps))
	for i, step := range steps {
		ordered[i] = OrderMapFields(step, constants.PriorityStepFields)
	}
	out, err := yaml.MarshalWithOptions(map[string]any{"steps": ordered}, yaml.Indent(2), yaml.UseLiteralStyleIfMultiline(true))
	if err != nil {
		return "", fmt.Errorf("writing proxy steps: %w", err)
	}
	return unquoteUsesWithComments(strings.TrimRight(string(out), "\n")), nil
}

type customStepLayout struct {
	data            *WorkflowData
	runtimeSteps    installation
	postLast        []GitHubActionStep
	arc, proxy      bool
	filteredRuntime bool
}

// Split at checkout boundaries before encoding, so a multiline script cannot
// be mistaken for a step. Only the final chunk carries the trailing blank line.
func (c *compilation) writeCustomSteps(result *agentResult, out *strings.Builder, steps stepList, layout customStepLayout) error {
	steps, warnings := sanitizeCustomSteps(steps)
	for _, warning := range warnings {
		c.settings.emitCountedWarning(console.FormatWarningMessage(warning))
	}
	if layout.data != nil {
		rewritten := layout.filteredRuntime || layout.proxy || len(warnings) > 0
		steps = withSandboxedInstall(out, layout.data, "steps", steps, rewritten)
	}
	if layout.proxy {
		steps = injectProxyEnvIntoCustomSteps(steps)
	}
	first, found := findFirstCheckoutStepIndex(steps)
	last, _ := findLastCheckoutStepIndex(steps)
	start := 0
	for i := range steps {
		insertRuntime := found && i == first && len(layout.runtimeSteps) > 0
		insertPost := found && i == last && len(layout.postLast) > 0
		final := i == len(steps)-1
		if !insertRuntime && !insertPost && !final {
			continue
		}
		text, err := renderCustomSteps(steps[start:i+1], layout.proxy, len(warnings) > 0)
		if err != nil {
			return err
		}
		if !final {
			text = strings.TrimSuffix(text, "\n")
		}
		var state yamlBlockScalarState
		for _, line := range customStepsLines(text)[1:] {
			appendYAMLLine(out, "      ", line, state.update(line))
		}
		if insertRuntime {
			c.emitRuntimeSetupSteps(result, out, layout.runtimeSteps, layout.arc)
		}
		if insertPost {
			agentSteps(layout.postLast).writeTo(out)
		}
		start = i + 1
	}
	return nil
}

// customStepsLines splits custom steps YAML into lines with any trailing carriage
// return removed. Like strings.Split, a trailing newline yields a final empty line,
// which the writers emit as a blank line.
func customStepsLines(customSteps string) []string {
	var lines []string
	for {
		line, rest, found := strings.Cut(customSteps, "\n")
		lines = append(lines, strings.TrimSuffix(line, "\r"))
		if !found {
			return lines
		}
		customSteps = rest
	}
}
