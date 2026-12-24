package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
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

	emitRuntimeSetupPrelude(result, yaml, layout, checkouts.defaultEmitted, customStepsContainCheckout)

	// Create /tmp/gh-aw/ base directory for all temporary files
	// This must be created before custom steps so they can use the temp directory
	temp := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/create_gh_aw_tmp_dir.sh"`}
	temp.Name = "Create gh-aw temp directory"
	result.addGenerated(yaml, []actions.Step{temp})
	if len(data.Connectors.WebhookSubscriptions) > 0 {
		result.addGenerated(yaml, []actions.Step{buildWebhookEventStagingStep(webhookTriggerExpression(data.WorkflowID))})
	}

	// Set GH_HOST for enterprise hosts before custom steps invoke gh.
	enterprise := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/configure_gh_for_ghe.sh"`}
	enterprise.Name = "Configure gh CLI for GitHub Enterprise"
	enterprise.SetEnv("GH_TOKEN", actions.Literal("${{ github.token }}"))
	result.addGenerated(yaml, []actions.Step{enterprise})

	// Start DIFC proxy for pre-agent gh CLI calls (only when guard policies are configured
	// and pre-agent steps with GH_TOKEN are present). The proxy routes gh CLI calls through
	// integrity filtering before the agent runs. Must start before custom steps.
	result.addGenerated(yaml, startDIFCProxySteps(c.pinServices(), c.pinServices().settings(data), effectiveCustomSteps))

	// Download the activation artifact and prepare comment-memory files BEFORE user steps
	// so that deterministic steps: blocks can read prior comment-memory state without an LLM
	// turn. Unlike cache-memory/repo-memory (pure restores), comment-memory fetches comment
	// content via the GitHub API, which is available at this point in the job.
	prefix := artifactPrefixExprForDownstreamJob(data.Triggers.YAML)
	compilerYamlLog.Print("Adding activation artifact download step")
	result.addGenerated(yaml, buildArtifactDownloadSteps(ArtifactDownloadConfig{
		StepName:        "Download activation artifact",
		ArtifactName:    prefix + constants.ActivationArtifactName.String(),
		DownloadPath:    "/tmp/gh-aw",
		ContinueOnError: new(false),
	}, c.getActionPin))
	result.addGenerated(yaml, restoreAmbientFoldersStep(data.AmbientFolders.Folders))
	// Split prompts before comment-memory appends guidance to the combined prompt.
	if len(bindings) > 0 {
		engineID := ""
		if data.Engine != nil {
			engineID = data.Engine.ID
		}
		result.insert(yaml, "deferred-prompt", deferredPromptStep(in.engineBinding, engineID, c.getCachedActionPin("actions/github-script"), bindings))
	}
	tools := data.EffectiveTools()
	if tools.Memory.Comment != nil {
		result.addGenerated(yaml, agentCommentMemorySteps(tools.Memory.Comment, data.SafeOutputs, c.getCachedActionPin,
			tools.Memory.Ledger.HasCommentStorage(), commentMemoryGitHubToken(data, commentMemoryAgentAppTokenStepID), systemPromptMode(data.WorkflowPolicy.Features) != ""))
	}

	// Add cache-memory steps before custom steps so that user steps: code can read
	// /tmp/gh-aw/cache-memory/<key>/ without an LLM turn.
	compilerYamlLog.Printf("Generating cache-memory steps for workflow")
	detection := IsDetectionJobEnabled(data.SafeOutputs)
	result.addGenerated(yaml, cacheMemorySteps(tools.Memory.Cache, tools.GitHub, c.getActionPin, detection, false))

	// Mount experimental drive-memory stores before custom steps.
	compilerYamlLog.Printf("Generating drive-memory steps for workflow")
	var driveAccess PermissionLevel
	if drives := driveEntries(tools.Memory.Drive); len(drives) > 0 {
		driveAccess = PermissionRead
		var github *GitHubToolConfig
		if data.Tools != nil {
			github = data.Tools.GitHub
		}
		result.addGenerated(yaml, driveMemorySteps(drives, driveSetup{
			pin: c.getActionPin, integrity: cacheIntegrityLevel(github), detection: detection,
			prefix: prefix,
		}))
	}

	// Add repo-memory clone steps before custom steps so that user steps: code can read
	// /tmp/gh-aw/repo-memory/<name>/ without an LLM turn.
	compilerYamlLog.Printf("Generating repo-memory steps for workflow")
	result.addGenerated(yaml, repoMemorySteps(tools.Memory.Repo, appTokens, string(constants.AgentJobName), c.federatedAppTokenPin))
	result.addGenerated(yaml, repoMemoryBaselines(tools.Memory.Repo, c.getActionPin))

	if err := emitCustomSteps(result, yaml, effectiveCustomSteps, customStepsContainCheckout, layout, c.settings.report.Warning); err != nil {
		return nil, false, driveAccess, err
	}

	// Add cache steps if cache configuration is present. Keep workspace caches after user
	// steps so a user-provided checkout step cannot wipe restored repository paths.
	compilerYamlLog.Printf("Generating cache steps for workflow")
	result.addGenerated(yaml, cacheSteps(diagnosticSink(c.settings.report.Sink), data.Cache, c.getActionPin, c.settings.verbose, c.settings.dryRunEffects().ReadOnlyCacheMode, detection))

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
	customSteps, runtimeRequirements = deduplicateRuntimeSteps(customSteps, runtimeRequirements)

	if err := validateCustomSetupUVCache(customSteps, c.settings.effectiveStrictMode(), c.settings.report.Warning); err != nil {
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
	pins := c.pinServicesFor(engines)
	runtimeSetupSteps := runtimeInstallation(runtimeRequirements, pins.pinContext(&data.Document), pins, "")
	compilerYamlLog.Printf("Detected runtime requirements: %d runtimes, %d setup steps", len(runtimeRequirements), len(runtimeSetupSteps))

	layout := customStepLayout{
		runtimeSteps: runtimeSetupSteps, arc: data.Runner.IsArcDind(),
		guarded: hasDIFCGuardsConfigured(data.EffectiveTools().GitHub), proxy: hasDIFCProxyNeeded(data.EffectiveTools().GitHub, customSteps),
	}
	if customStepsContainCheckout {
		layout.postLast = restoreAmbientFoldersStep(data.AmbientFolders.Folders)
	}
	if data.SandboxedInstallSection == "steps" {
		install := sandboxedRunAWFInstallStep(data)
		layout.sandboxedInstall = &install
	}
	return layout, customSteps, customStepsContainCheckout, nil
}

func validateCustomSetupUVCache(customSteps stepList, strict bool, warn func(string)) error {
	warnings := customSetupUVCacheWarnings(customSteps)
	if len(warnings) == 0 {
		return nil
	}

	if strict {
		return errors.New("strict mode: " + strings.Join(warnings, "; "))
	}

	for _, warning := range warnings {
		warn(console.FormatWarningMessage(warning))
	}
	return nil
}

func emitRuntimeSetupPrelude(result *agentResult, yaml *strings.Builder, layout customStepLayout, needsCheckout, customStepsContainCheckout bool) {
	// The DinD daemon cannot see /opt/hostedtoolcache. Redirect it to the
	// shared workspace before any setup-* actions install runtimes.
	if layout.arc {
		result.addGenerated(yaml, []actions.Step{arcDindToolCacheRedirectStep("")})
	}

	runtimeStepsEmittedEarly := needsCheckout || !customStepsContainCheckout
	if runtimeStepsEmittedEarly {
		// Case 1 or 3: Add runtime steps before custom steps
		// This ensures checkout -> runtime -> custom steps order
		compilerYamlLog.Printf("Adding %d runtime steps before custom steps (needsCheckout=%t, !customStepsContainCheckout=%t)", len(layout.runtimeSteps), needsCheckout, !customStepsContainCheckout)
		emitRuntimeSetupSteps(result, yaml, layout.runtimeSteps, layout.arc)
	}
}

func arcDindToolCacheRedirectStep(condition string) actions.RunStep {
	return actions.RunStep{
		StepOptions: installHeader("Redirect tool cache and install paths for ARC/DinD", condition),
		Run: `mkdir -p "${RUNNER_TEMP}/gh-aw/tool-cache"
echo "RUNNER_TOOL_CACHE=${RUNNER_TEMP}/gh-aw/tool-cache" >> "$GITHUB_ENV"
echo "DOTNET_INSTALL_DIR=${RUNNER_TEMP}/gh-aw/tool-cache/dotnet" >> "$GITHUB_ENV"
echo "GOPATH=${RUNNER_TEMP}/gh-aw/tool-cache/go" >> "$GITHUB_ENV"
`,
	}
}

func arcDindNodePathStep(condition string) actions.RunStep {
	return actions.RunStep{
		StepOptions: installHeader("Ensure Node.js is at daemon-visible path", condition),
		Run: `NODE_BIN="$(command -v node)"
NODE_PREFIX="$(dirname "$(dirname "$NODE_BIN")")"
TOOL_DEST="${RUNNER_TEMP}/gh-aw/tool-cache/node"
if [[ "$NODE_PREFIX" != "${RUNNER_TEMP}"/* ]]; then
  echo "Node at $NODE_PREFIX is not under RUNNER_TEMP, copying to $TOOL_DEST"
  mkdir -p "$TOOL_DEST"
  cp -a "$NODE_PREFIX"/. "$TOOL_DEST"/
  echo "${TOOL_DEST}/bin" >> "$GITHUB_PATH"
  echo "GH_AW_NODE_BIN=${TOOL_DEST}/bin/node" >> "$GITHUB_ENV"
fi
`,
	}
}

func emitRuntimeSetupSteps(result *agentResult, yaml *strings.Builder, runtimeSetupSteps installation, ensureArcDindNodePath bool) {
	nodePathStepEmitted := false
	for _, step := range runtimeSetupSteps {
		installation{step}.emit(result, yaml)
		if ensureArcDindNodePath && !nodePathStepEmitted && step.kind == installNode {
			result.addGenerated(yaml, []actions.Step{arcDindNodePathStep(step.condition)})
			nodePathStepEmitted = true
		}
	}
}

func emitCustomSteps(result *agentResult, yaml *strings.Builder, customSteps stepList, customStepsContainCheckout bool, layout customStepLayout, warn func(string)) error {
	if len(customSteps) == 0 {
		return nil
	}
	if layout.guarded && hasOpaqueStepEnvironment(customSteps) {
		return errors.New("whole-expression step env is not supported with integrity guards; use an environment mapping so GH_TOKEN can be routed through the integrity proxy")
	}
	if !customStepsContainCheckout {
		layout.runtimeSteps = nil
	}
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
	return writeCustomSteps(result, yaml, customSteps, layout, warn)
}

func agentCommentMemorySteps(comment *CommentMemoryConfig, outputs *SafeOutputsConfig, pin func(string) string, configWritten bool, token string, systemPrompt bool) []actions.Step {
	var steps []actions.Step
	// Comment-backed ledger projections already wrote this shared config.
	if !configWritten {
		steps = commentMemoryEarlyConfigSteps(comment, outputs, pin)
		if len(steps) == 0 {
			return nil
		}
	}
	step := prepareCommentMemoryStep(pin("actions/github-script"), token)
	if systemPrompt {
		step.SetEnv("GH_AW_SYSTEM_PROMPT_MODE", actions.Literal(systemPromptAgentMode))
	}
	return append(steps, step)
}

func prepareCommentMemoryStep(ref, token string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.Name = "Prepare comment memory files"
	step.SetWith("github-token", actions.Literal(token))
	script := workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('${{ runner.temp }}/gh-aw/actions/setup_comment_memory_files.cjs');\nawait main();\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}

// Comment memory is restored before MCP setup writes the full safe-outputs config.
func commentMemoryEarlyConfigSteps(comment *CommentMemoryConfig, outputs *SafeOutputsConfig, pin func(string) string) []actions.Step {
	var globalFooter *bool
	var globalBodyFooter string
	if outputs != nil {
		globalFooter = outputs.Footer
		globalBodyFooter = outputs.BodyFooter
	}
	cfg := buildCommentMemoryHandlerConfig(comment, globalFooter, globalBodyFooter)
	if cfg == nil {
		return nil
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
		return nil
	}
	step := runnerTempScriptStep(pin("actions/github-script"), `const { renderFiles } = require('${{ runner.temp }}/gh-aw/actions/create_files.cjs');
renderFiles({ files: [{ path: "gh-aw/safeoutputs/config.json", content_env: "GH_AW_EARLY_COMMENT_MEMORY_CONFIG" }] }, process.env, process.env.RUNNER_TEMP);
`)
	step.Name = "Write comment-memory configuration"
	step.SetEnv("GH_AW_EARLY_COMMENT_MEMORY_CONFIG", actions.Literal(jsonBytes))
	return []actions.Step{step}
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
	sandboxedInstall    *actions.RunStep
	runtimeSteps        installation
	postLast            []actions.Step
	arc, guarded, proxy bool
}

// Split at checkout boundaries before encoding, so a multiline script cannot
// be mistaken for a step. Only the final chunk carries the trailing blank line.
func writeCustomSteps(result *agentResult, out *strings.Builder, steps stepList, layout customStepLayout, warn func(string)) error {
	steps, warnings := sanitizeCustomSteps(steps)
	for _, warning := range warnings {
		warn(console.FormatWarningMessage(warning))
	}
	if layout.sandboxedInstall != nil {
		install := *layout.sandboxedInstall
		if layout.proxy {
			for key, value := range proxyEnvVars() {
				install.Env[key] = actions.Literal(value)
			}
		}
		result.insert(out, "sandboxed-run-install", install)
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
			emitRuntimeSetupSteps(result, out, layout.runtimeSteps, layout.arc)
		}
		if insertPost {
			result.addGenerated(out, layout.postLast)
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
