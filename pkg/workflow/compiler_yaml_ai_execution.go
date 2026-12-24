package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const (
	agentExecutionEvidencePath     = constants.TmpGhAwDirSlash + "agent_execution.json"
	detectionExecutionEvidencePath = constants.ThreatDetectionDir + "/execution.json"
	evalsExecutionEvidencePath     = constants.TmpGhAwDirSlash + "evals/execution.json"
)

func generateComponentExecutionEvidenceStep(component, state, filePath, condition string) []string {
	stepName := "Initialize " + component + " execution evidence"
	if state == "started" {
		stepName = "Mark " + component + " execution started"
	}
	lines := []string{
		"      - name: " + stepName + "\n",
	}
	if condition != "" {
		lines = append(lines, "        if: "+condition+"\n")
	}
	lines = append(lines,
		"        run: |\n",
		fmt.Sprintf("          mkdir -p %q\n", path.Dir(filePath)),
		fmt.Sprintf("          evidence_tmp=%q\n", filePath+".tmp"),
		fmt.Sprintf("          printf '{\"version\":1,\"component\":\"%s\",\"run_id\":%%s,\"run_attempt\":%%s,\"state\":\"%s\"}\\n' \"$GITHUB_RUN_ID\" \"$GITHUB_RUN_ATTEMPT\" > \"$evidence_tmp\"\n", component, state),
		fmt.Sprintf("          mv \"$evidence_tmp\" %q\n", filePath),
	)
	return lines
}

func componentExecutionEvidenceShellLines(component, state, filePath string) []string {
	lines := []string{
		fmt.Sprintf("mkdir -p %q", path.Dir(filePath)),
		fmt.Sprintf("evidence_tmp=%q", filePath+".tmp"),
		fmt.Sprintf("printf '{\"version\":1,\"component\":\"%s\",\"run_id\":%%s,\"run_attempt\":%%s,\"state\":\"%s\"}\\n' \"$GITHUB_RUN_ID\" \"$GITHUB_RUN_ATTEMPT\" > \"$evidence_tmp\"", component, state),
		fmt.Sprintf("mv \"$evidence_tmp\" %q", filePath),
	}
	if state == "started" {
		// run_awf_with_startup_retries.sh downgrades this evidence back to
		// "not_started" when AWF fails before the engine harness starts.
		lines = append(lines,
			fmt.Sprintf("export GH_AW_AWF_EXECUTION_COMPONENT=%q", component),
			fmt.Sprintf("export GH_AW_AWF_EXECUTION_EVIDENCE_FILE=%q", filePath),
		)
	}
	return lines
}

func injectComponentExecutionStartedInShellScript(command, component, filePath string) string {
	var started strings.Builder
	for _, line := range componentExecutionEvidenceShellLines(component, "started", filePath) {
		started.WriteString(line)
		started.WriteByte('\n')
	}

	if awfInvocation := strings.Index(command, "GH_AW_AWF_ENGINE_NAME="); awfInvocation >= 0 {
		return command[:awfInvocation] + started.String() + command[awfInvocation:]
	}
	return started.String() + command
}

func emitEngineExecutionSteps(result *agentResult, pins actionPinServices, yaml *strings.Builder, agent *preparedAgent, logFile string, useSamples bool) {
	data, engine := agent.data, agent.engine
	// --use-samples (hidden) replaces the agent step with a deterministic driver
	// that replays the workflow's safe-outputs `samples` frontmatter entries
	// through the safe-outputs MCP server. The engine is never invoked.
	if useSamples {
		compilerYamlLog.Printf("Replacing engine execution with samples replay driver: engine=%s", engine.GetID())
		generateSamplesReplayStep(yaml, data, logFile, agent.safeOutputInputs)
		return
	}

	var steps []GitHubActionStep
	if agent.durablePlan != nil {
		agent.durablePlan.setup.emit(result, yaml)
		steps = agent.durablePlan.ExecutionSteps
		if _, prepared := engine.(actionPinDurableEngine); !prepared {
			steps = newMainLaunch(data).legacySteps(steps)
		}
	} else {
		pins.installedVersion = agent.installedVersion
		pins.inlineRouting = agent.inlineRouting
		run := newMainEngineRun(data, pins, agent.safeOutputInputs)
		main := newMainLaunch(data)
		if p, ok := engine.(actionPinExecEngine); ok {
			generated, deferred := p.prepareExecution(run, logFile, pins).prepared(main)
			generated.emit(result, yaml)
			steps = deferred
		} else {
			steps = main.legacySteps(engine.GetExecutionSteps(run, logFile))
		}
	}
	agentSteps(steps).writeTo(yaml)
	if agent.durablePlan != nil {
		result.addGenerated(yaml, agent.durablePlan.capture)
	}
}

// generateLogParsing generates a step that parses the agent's logs and adds them to the step summary
func (c *compilation) generateLogParsing(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine, result *agentResult) {
	parserScriptName := engine.GetLogParserScriptId()
	if parserScriptName == "" {
		// Skip log parsing if engine doesn't provide a parser
		compilerYamlLog.Printf("Skipping log parsing: engine %s has no parser script", engine.GetID())
		return
	}

	// Behavior-defined engines write their log-parser script at runtime via
	// GetExecutionSteps. In samples mode GetExecutionSteps is skipped, so the
	// script is never materialized; suppress the parse step to avoid
	// MODULE_NOT_FOUND failures.
	if c.settings.effectiveUseSamples(data) {
		if _, ok := engine.(*BehaviorDefinedEngine); ok {
			compilerYamlLog.Printf("Skipping log parsing for behavior-defined engine %s in samples mode (script not materialized)", engine.GetID())
			return
		}
	}

	compilerYamlLog.Printf("Generating log parsing step for engine: %s (parser=%s)", engine.GetID(), parserScriptName)

	logParserScript := GetLogParserScript(parserScriptName)
	if logParserScript == "" {
		// Skip if parser script not found
		compilerYamlLog.Printf("Warning: parser script %s not found, skipping log parsing", parserScriptName)
		return
	}

	// Get the log file path for parsing (may be different from stdout/stderr log)
	logFileForParsing := engine.GetLogFileForParsing()
	if isArcDindTopology(data) && workflowFirewallEnabled(data) && engine.GetID() == string(constants.PiEngine) {
		logFileForParsing = strings.ReplaceAll(logFileForParsing, constants.TmpGhAwDir, constants.GhAwRootDir)
	}
	yaml.WriteString("      - name: Parse agent logs for step summary\n")
	fmt.Fprintf(yaml, "        if: %s\n", logParsingCondition(engine)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString(protectedSessionCaptureParserID(engine))
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        env:\n")
	fmt.Fprintf(yaml, "          GH_AW_AGENT_OUTPUT: %s\n", logFileForParsing) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if behaviorEngine, ok := engine.(*BehaviorDefinedEngine); ok && behaviorEngine.protectedSessionCaptureEnabled() {
		generateProtectedSessionCaptureEnv(yaml, data, result)
	}
	// GH_AW_SAFE_OUTPUTS lets the log parser detect safe-output entries written by the agent
	// so it can downgrade a "no structured log entries" failure to a warning when the agent
	// demonstrably completed (e.g. emitted a noop). Without this, runs where the container
	// debug log overwrites the JSON stream in agent-stdio.log are permanently red even though
	// the agent ran to completion.
	if data.SafeOutputs != nil {
		yaml.WriteString("          GH_AW_SAFE_OUTPUTS: ${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}\n")
	}
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")

	// Use the setup_globals helper to store GitHub Actions objects in global scope
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	// Load log parser script from external file using require()
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/" + parserScriptName + ".cjs');\n")
	yaml.WriteString("            await main();\n")
}

func generateProtectedSessionCaptureEnv(yaml *strings.Builder, data *WorkflowData, result *agentResult) {
	secretReferences := result.secrets(data.Env.YAML + yaml.String()).Static
	yaml.WriteString("          GH_AW_PROTECTED_SESSION_CAPTURE: 1\n")
	if len(secretReferences) > 0 {
		yaml.WriteString("          GH_AW_SECRET_NAMES: '" + strings.Join(secretReferences, ",") + "'\n")
		for _, name := range secretReferences {
			yaml.WriteString("          SECRET_" + name + ": ${{ secrets." + name + " }}\n")
		}
	}
}

func protectedSessionCaptureParserID(engine CodingAgentEngine) string {
	behaviorEngine, ok := engine.(*BehaviorDefinedEngine)
	if !ok || !behaviorEngine.protectedSessionCaptureEnabled() {
		return ""
	}
	return "        id: parse_agent_logs\n"
}

func logParsingCondition(engine CodingAgentEngine) string {
	if protectedSessionCaptureParserID(engine) != "" {
		return "always() && steps.agentic_execution.outcome != 'skipped'"
	}
	return "always()"
}

// generateMCPGatewayLogParsing generates a step that parses MCP gateway logs and adds them to the step summary
func (c *compilation) generateMCPGatewayLogParsing(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating MCP gateway log parsing step")

	yaml.WriteString("      - name: Parse MCP Gateway logs for step summary\n")
	yaml.WriteString("        if: always()\n")
	fmt.Fprintf(yaml, "        id: %s\n", constants.ParseMCPGatewayStepID)                 //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")

	// Use the setup_globals helper to store GitHub Actions objects in global scope
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	// Load MCP gateway log parser script from external file using require()
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/parse_mcp_gateway_log.cjs');\n")
	yaml.WriteString("            await main();\n")
}

// generateObservabilitySummary generates a step that synthesizes a compact
// observability section for the GitHub Actions step summary from existing runtime files.
// The step is emitted when local telemetry is enabled, including remote OTLP export.
func (c *compilation) generateObservabilitySummary(yaml *strings.Builder, data *WorkflowData) {
	if !isOTLPLocalTelemetryEnabled(data) {
		return
	}

	compilerYamlLog.Print("Generating observability step summary")

	yaml.WriteString("      - name: Generate observability summary\n")
	yaml.WriteString("        if: always()\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/generate_observability_summary.cjs');\n")
	yaml.WriteString("            await main(core);\n")
}

// generateStopMCPGateway generates a step that stops the MCP gateway process using its PID from step output
// It passes the gateway port and agent ID to enable graceful shutdown via /close endpoint
func (c *compilation) generateStopMCPGateway(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating MCP gateway stop step")

	yaml.WriteString("      - name: Stop MCP Gateway\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        continue-on-error: true\n")

	// Add environment variables for graceful shutdown via /close endpoint
	// These values normally come from Start MCP Gateway step outputs. Enclave workflows
	// inherit the masked agent ID from the compiler-owned GITHUB_ENV handoff instead.
	// Security: Pass all step outputs through environment variables to prevent template injection
	yaml.WriteString("        env:\n")
	yaml.WriteString("          MCP_GATEWAY_PORT: ${{ steps.start-mcp-gateway.outputs.gateway-port }}\n")
	if !enclavesEnabled(data) {
		yaml.WriteString("          MCP_GATEWAY_AGENT_ID: ${{ steps.start-mcp-gateway.outputs.gateway-agent-id }}\n")
	}
	yaml.WriteString("          GATEWAY_PID: ${{ steps.start-mcp-gateway.outputs.gateway-pid }}\n")

	yaml.WriteString("        run: |\n")
	yaml.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/stop_mcp_gateway.sh\" \"$GATEWAY_PID\"\n")
}

// generateAgentOutputPlaceholderStep generates a step that writes a minimal {"items":[]}
// placeholder to agent_output.json when the engine exits before producing any safe outputs.
// This prevents downstream safe_outputs and conclusion jobs from receiving an ENOENT error
// when loading the agent output file, making it easier to surface the real engine failure
// reason (e.g. quota exceeded) instead of an unhelpful file-not-found message.
func (c *compilation) generateAgentOutputPlaceholderStep(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating agent output placeholder step")

	outputPath := constants.TmpGhAwDir + "/agent_output.json"
	yaml.WriteString("      - name: Write agent output placeholder if missing\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        run: |\n")
	yaml.WriteString("          if [[ \"${RUNNER_ENVIRONMENT:-}\" == \"self-hosted\" ]] && ! \"${GH_AW_NODE:-node}\" \"${RUNNER_TEMP}/gh-aw/actions/docker_lease.cjs\" assert; then\n")
	yaml.WriteString("            echo \"Skipping shared agent output finalization without a validated Docker lease.\"\n")
	yaml.WriteString("            exit 0\n")
	yaml.WriteString("          fi\n")
	yaml.WriteString("          if [ ! -f " + outputPath + " ]; then\n")
	yaml.WriteString("            echo '{\"items\":[]}' > " + outputPath + "\n")
	yaml.WriteString("          fi\n")
}

// generateAgentStepSummaryAppend generates a step that appends the agent's GITHUB_STEP_SUMMARY
// file to the real $GITHUB_STEP_SUMMARY. This runs after secret redaction so the content
// is already sanitised before being published to the workflow step summary.
// The step is a no-op when the file is empty (agent wrote nothing).
func (c *compilation) generateAgentStepSummaryAppend(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating agent step summary append step")

	yaml.WriteString("      - name: Append agent step summary\n")
	yaml.WriteString("        if: always() && " + secretMaskingSuccessCondition(data) + "\n")
	if isArcDindTopology(data) {
		yaml.WriteString("        env:\n")
		yaml.WriteString("          GH_AW_TMP_DIR: ${{ runner.temp }}/gh-aw\n")
	}
	yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/append_agent_step_summary.sh\"\n")
}

// generateTokenUsageSummary generates a step that parses the firewall proxy's
// token-usage.jsonl and appends a markdown table to $GITHUB_STEP_SUMMARY.
// The step also writes aggregated token totals to gh-aw/agent_usage.json
// so they are bundled in the agent artifact for third-party tools.
func (c *compilation) generateTokenUsageSummary(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating token usage summary step")

	yaml.WriteString("      - name: Parse token usage for step summary\n")
	yaml.WriteString("        if: always()\n")
	fmt.Fprintf(yaml, "        id: %s\n", constants.ParseTokenUsageStepID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        continue-on-error: true\n")
	if isArcDindTopology(data) || isModelRoutingEnabled(data) {
		yaml.WriteString("        env:\n")
	}
	if isArcDindTopology(data) {
		yaml.WriteString("          GH_AW_TMP_DIR: ${{ runner.temp }}/gh-aw\n")
	}
	if isModelRoutingEnabled(data) {
		if isModelRoutingRuntimeGuarded(data) {
			yaml.WriteString("          GH_AW_MODEL_ROUTING_ENABLED: ${{ " + modelRoutingActiveDownstream + " && 'true' || 'false' }}\n")
		} else {
			yaml.WriteString("          GH_AW_MODEL_ROUTING_ENABLED: \"true\"\n")
		}
		if data.Engine != nil {
			fmt.Fprintf(yaml, "          GH_AW_ENGINE_ID: %q\n", data.Engine.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		}
	}
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/parse_token_usage.cjs');\n")
	yaml.WriteString("            await main();\n")
}

// generateAWFReflectSummary generates a step that reads the AWF /reflect payload
// persisted by copilot_harness.cjs and appends a provider/model table to $GITHUB_STEP_SUMMARY.
//
// The /reflect endpoint (served by the AWF api-proxy sidecar on port 10000) returns the
// list of configured LLM providers together with their available model lists. The harness
// fetches this data from inside the AWF container and writes it to /tmp/gh-aw/agent/awf-reflect.json
// so this step can include it in the summary after the agent has completed.
func (c *compilation) generateAWFReflectSummary(yaml *strings.Builder, data *WorkflowData) {
	compilerYamlLog.Print("Generating AWF reflect summary step")

	yaml.WriteString("      - name: Print AWF reflect summary\n")
	yaml.WriteString("        id: awf_reflect_summary\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        continue-on-error: true\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('" + SetupActionDestination + "/awf_reflect_summary.cjs');\n")
	yaml.WriteString("            await main();\n")
}

// generateDetectAgentErrorsStep emits a host-runner step that runs the engine's error detection
// script after the AWF container exits. This step must run on the host runner (not inside the
// container) because GITHUB_OUTPUT is not mounted into the AWF sandbox.
// The step is only emitted when the engine provides a detection script via GetErrorDetectionScriptId.
func (c *compilation) generateDetectAgentErrorsStep(yaml *strings.Builder, data *WorkflowData, engine CodingAgentEngine) {
	scriptId := engine.GetErrorDetectionScriptId()
	if scriptId == "" {
		compilerYamlLog.Printf("Skipping error detection step: engine %s has no detection script", engine.GetID())
		return
	}

	compilerYamlLog.Printf("Generating error detection step for engine: %s (script=%s)", engine.GetID(), scriptId)

	yaml.WriteString("      - name: Detect agent errors\n")
	yaml.WriteString("        if: always()\n")
	fmt.Fprintf(yaml, "        id: %s\n", constants.DetectAgentErrorsStepID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        continue-on-error: true\n")
	// The engine step outcome and its timeout-minutes budget allow the detection script to
	// recognize a GitHub Actions step-level timeout ("The action '...' has timed out after N
	// minutes."), which kills the engine without leaving a timeout signature in the agent log.
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_AGENTIC_EXECUTION_OUTCOME: ${{ steps.agentic_execution.outcome }}\n")
	fmt.Fprintf(yaml, "          GH_AW_ENGINE_STEP_TIMEOUT_MINUTES: %s\n", resolveStepTimeoutValue(data)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	// Engines that write their own internal tracing/diagnostic logs to files (rather than
	// stdout/stderr) can surface a directory here; the detection script tails the most recently
	// modified log file under it into the step log when the execution step failed, so a bare
	// non-zero exit with no console output still has diagnosable content.
	if internalLogsDir := engine.GetInternalLogsDir(); internalLogsDir != "" {
		fmt.Fprintf(yaml, "          GH_AW_ENGINE_INTERNAL_LOGS_DIR: %s\n", internalLogsDir) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	fmt.Fprintf(yaml, "            const { main } = require('%s/%s.cjs');\n", SetupActionDestination, scriptId) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("            await main();\n")
}

// generateEngineInstallAndPreAgentSteps emits git credential configuration, the PR-ready-for-review
// checkout, engine installation steps, GitHub MCP app token minting, MCP lockdown detection, guard
// variable parsing, DIFC proxy stop, base-.github-folder restore, pre-agent steps, MCP gateway
// setup, and MCP CLI mount.
// The activation artifact download and comment-memory file preparation are emitted earlier (in
// generateActivationArtifactAndCommentMemorySteps) so that user steps: can access prior
// comment-memory state.
// It returns the prepared agent with the settings in effect after installation.
func (c *compilation) generateEngineInstallAndPreAgentSteps(result *agentResult, appTokens *appTokenOrigins, in jobInputs, yaml *strings.Builder, data *WorkflowData, customSteps, preAgentSteps stepList, needsGitConfig bool, agentJobNeeds []string) (*preparedAgent, error) { //nolint:largefunc // Existing workflow step orchestration preserves generated step order.
	// Configure git credentials for agentic workflows.
	// Git credential configuration requires a .git directory in the workspace, which is only
	// present when the repository was checked out. Skip these steps when checkout is disabled
	// and no custom steps perform a checkout, since git remote set-url origin would fail
	// with "fatal: not a git repository" otherwise.
	compilerYamlLog.Printf("Git credential configuration needed: %t", needsGitConfig)
	if needsGitConfig {
		result.insert(yaml, "git-before-agent", gitConfigurationStep(c.settings.effectiveTrial(), data.Checkout))
	}
	// Add step to checkout PR branch if the event is pull_request
	generatePRReadyForReviewCheckout(yaml, data, c.setupSource(data).ref != "", c.pinServices())

	// Add Node.js setup if the engine requires it and it's not already set up in custom steps
	engine, err := in.getAgenticEngine(ResolveEngineID(data))
	if err != nil {
		return nil, fmt.Errorf("agentic engine could not be resolved from the 'engine' field, expected a supported engine id such as 'copilot' or 'claude': %w", err)
	}

	// Add engine-specific installation steps (includes Node.js setup and secret validation for npm-based engines)
	pins := c.pinServicesFor(in.engineBinding)
	installRun := pins.settings(data)
	if HasMCPServers(data) {
		installRun = installRun.WithGatewaySandbox(resolvedMCPGatewaySandbox(data))
	}
	if _, gemini := engine.(*GeminiEngine); gemini {
		installRun = geminiInstallRun(installRun)
	}
	installSteps := getEngineInstallationStepsWithPins(engine, installRun, pins)
	if cfg := installRun.EngineConfig(); cfg != nil {
		in.installedVersion = cfg.Version
		pins.installedVersion = cfg.Version
	}
	callback := in.callbackWorkflow(engine, data)
	if guard := generateMicroVMRunnerGuard(data); guard != nil {
		result.insert(yaml, "microvm-guard", guard)
	}
	routing := bindInlineRouting(engineSettings(data), engine.GetID(), pins.effectiveCache())
	var plan *preparedDurablePlan
	if data.Engine != nil && data.Engine.Durable != nil {
		// The durable plan historically precedes MCP setup, so its cached execution
		// steps do not inherit safe-output input variables. Preserve those lock bytes.
		durableDomains, domainErr := computeAgentFirewallDomainBase(data)
		if domainErr != nil {
			return nil, domainErr
		}
		durablePins := pins
		durablePins.inlineRouting = &routing
		durablePins.allowedDomains = &durableDomains
		plan, err = validatedDurablePlan(engine, callback, durablePins)
		if err != nil {
			return nil, err
		}
		installSteps = append(installSteps, plan.installation...)
	}
	compilerYamlLog.Printf("Adding %d engine installation steps for %s", len(installSteps), engine.GetID())
	emitRuntimeSetupSteps(result, yaml, installSteps, false)
	if plan != nil {
		agentSteps(plan.InstallationSteps).writeTo(yaml)
	}

	for i, step := range buildLSPAgentSteps(data.EffectiveTools().LSP, lspInstallOptions{
		windows:           isWindowsWSLRunner(data.RunsOn),
		runInstallScripts: data.Runtimes.RunInstallScripts,
		disableCooldown:   !resolveRuntimeCooldown(data, "node"),
	}) {
		result.insert(yaml, fmt.Sprintf("lsp-install-%d", i), step)
	}
	if installer, ok := engine.(PluginInstallationProvider); ok {
		result.addGenerated(yaml, c.jobRefs().generatePluginAuthTokenSteps(appTokens, data.Plugins))
		if builtin, ok := engine.(actionPinPluginEngine); ok {
			emitRuntimeSetupSteps(result, yaml, builtin.getPluginInstallationSteps(pins.settings(data), pins), false)
		} else {
			agentSteps(installer.GetPluginInstallationSteps(callback)).writeTo(yaml)
		}
	}
	// A custom engine command skips the engine's own Node.js setup.
	result.addGenerated(yaml, buildPlaywrightAgentSteps(data.EffectiveTools().Playwright, playwrightInstallOptions{
		needsNodeSetup:  data.Engine != nil && data.Engine.Command != "",
		cooldownEnabled: resolveRuntimeCooldown(data, "node"),
	}))

	// GH_AW_SAFE_OUTPUTS is now set at job level, no setup step needed

	// Mint the GitHub MCP App token directly in the agent job.
	// The token cannot be passed via job outputs from the activation job because
	// actions/create-github-app-token calls ::add-mask:: on the token, and the
	// GitHub Actions runner silently drops masked values in job outputs (runner v2.308+).
	// By minting the token here, the app-id / private-key secrets are accessed only
	// within this job and the minted token is available as steps.github-mcp-app-token.outputs.token.
	result.addGenerated(yaml, c.generateGitHubMCPAppTokenMintingSteps(appTokens, data))

	// Add GitHub MCP lockdown detection step if needed
	lockdown, err := githubMCPLockdownSteps(pins, data)
	if err != nil {
		return nil, err
	}
	result.addGenerated(yaml, lockdown)

	// Add step to parse blocked-users and approval-labels guard variables into JSON arrays
	result.addGenerated(yaml, parseGuardVarsSteps(data.EffectiveTools().GitHub))

	// Stop DIFC proxy before starting the MCP gateway. The proxy must be stopped first
	// to avoid double-filtering: the gateway uses the same guard policy for the agent phase.
	if hasDIFCProxyNeeded(data, customSteps) {
		result.insert(yaml, "stop-difc-proxy", stopProxyStep("DIFC"))
	}

	// Stop-time safety checks are now handled by a dedicated job (stop_time_check)
	// No longer generated in the main job steps

	// Restore agent config folders from the base branch snapshot in the activation artifact.
	// The activation job saved these before the PR checkout ran, so this step overwrites any
	// PR-branch-injected files (e.g. forked skill/instruction files) with trusted base content.
	// The .mcp.json file is also removed since it may come from the PR branch.
	// The folder and file lists match those used in the save step (derived from engine registry).
	//
	// IMPORTANT: This must run BEFORE pre-agent-steps (below) so that APM-restored skills
	// placed in .github/skills/ by pre-agent-steps are not clobbered by this restore.
	hasPRCheckout := ShouldGeneratePRCheckoutStep(data)
	if shouldRestoreAgentConfigFolders(data, engine) {
		folders, files := resolveAgentManifestPaths(in.engineRegistry, data)
		result.insert(yaml, "restore-base-folders", restoreBaseGitHubFoldersStep(folders, files, hasPRCheckout))
		result.addGenerated(yaml, restoreAmbientFoldersStep(ambientFolders(data)))
	}

	// Restore inline sub-agents written during the activation job.
	// This step runs AFTER the base-branch restore so the engine-specific agent directory
	// is not clobbered. Inline sub-agents are enabled by default.
	if isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) {
		result.insert(yaml, "restore-sub-agents", generateRestoreInlineSubAgentsStep(in.engineBinding, ResolveEngineID(data), routing))
	}
	// Restore the engine-specific skills directory when inline skills are enabled or when
	// explicit frontmatter skills were installed during activation.
	if isFeatureEnabled(constants.FeatureFlag("inline-agents"), data) || data.Skills.Enabled() {
		result.insert(yaml, "restore-skills", in.generateRestoreInlineSkillsStep(ResolveEngineID(data)))
	}

	// Add pre-agent-steps (if any) after base-branch restore but before MCP setup.
	// Running after base restore ensures APM-restored skills (.github/skills/) are not
	// overwritten by the restore step above in PR context.
	// Running before MCP setup ensures pre-agent-steps can install/configure MCP
	// dependencies that the gateway may reference when it starts.
	if err := result.writeAgentSection(yaml, data, "pre-agent-steps", preAgentSteps); err != nil {
		return nil, err
	}

	var nvx agentStepSlots
	if isNVXRuntime(data) {
		nvx = buildNVXAgentSteps(getAgentConfig(data).NVX, getAWFVersionForSetup(data), c.settings.effectiveUseSamples(data))
		result.insert(yaml, "nvx-setup", nvx.beforeMCPSetup)
	}

	inputs, err := c.generateMCPSetup(result, in, yaml, engine, data, agentJobNeeds)
	if err != nil {
		return nil, fmt.Errorf("MCP setup could not be generated, expected valid tool configuration in the 'tools' section: %w", err)
	}

	if codex, ok := engine.(*CodexEngine); ok {
		emitRuntimeSetupSteps(result, yaml, codex.postConfigPluginInstallation(pins.settings(data)), false)
	} else if installer, ok := engine.(PostConfigPluginInstallationProvider); ok {
		agentSteps(installer.GetPostConfigPluginInstallationSteps(callback)).writeTo(yaml)
	}

	// Mount MCP servers as CLI tools (runs after gateway is started)
	result.addGenerated(yaml, mcpCLIMountSteps(data, c.getActionPin))

	return &preparedAgent{
		data: data, installedVersion: in.installedVersion, engine: engine, durablePlan: plan, safeOutputInputs: inputs,
		inlineRouting: &routing,
		afterAgent:    nvx.afterAgent,
	}, nil
}

// generateAgentRunSteps emits the git credentials cleaner, engine config steps, CLI proxy start,
// AI execution, CLI proxy stop, Copilot error detection, agent-execution-complete marker,
// post-agent git credential regeneration, firewall log collection, engine pre-bundle steps,
// MCP gateway stop, secret redaction, agent step summary append, and output collection.
// It returns the initial set of artifact paths (to be extended by the caller) and the
// agent stdio log path constant.
func (c *compilation) generateAgentRunSteps(engines engineBinding, order *StepOrderTracker, yaml *strings.Builder, agent *preparedAgent, needsGitConfig bool, result *agentResult) ([]string, string, error) { //nolint:largefunc // Existing workflow step orchestration preserves generated step order.
	data, engine := agent.data, agent.engine
	// Collect artifact paths for unified upload at the end
	var artifactPaths []string
	artifactPaths = append(artifactPaths, constants.AwPromptsFile)

	logFileFull := constants.AgentStdioLogPath
	if plan := agent.durablePlan; plan != nil {
		result.insert(yaml, "durable-restore", plan.restoreStep(c.getActionPin("actions/github-script"), durableWorkflowID(data), data.Engine.ID))
		result.storage.durableRestore = true
	}

	// Clean credentials before executing the agentic engine.
	// This removes git credentials from .git/config and, when known credential-leaking
	// actions were detected, also removes cloud-provider / registry credentials.
	steps, err := data.BeforeAgentSteps()
	if err != nil {
		return nil, "", err
	}
	cleanup, err := DetectKnownCredentialLeakingActions(steps, c.pinServices().pinContext(data))
	if err != nil {
		return nil, "", err
	}
	result.insert(yaml, "clean-credentials", credentialsCleanerStep(cleanup))

	// Emit an audit step after credentials have been cleaned but before the agent begins
	// execution. This captures a file listing of agent-related directories so the final
	// pre-agent state (including any config written by MCP setup and engine config steps)
	// is visible in the agent artifact without exposing raw credentials.
	c.generatePreAgentAuditStep(yaml)

	// Emit engine config steps (from RenderConfig) before the AI execution step.
	// These steps write runtime config files to disk (e.g. provider/model config files).
	// Most engines return no steps here; only engines that require config files use this.
	engines.installedVersion = agent.installedVersion
	callback := engines.callbackWorkflow(engine, data)
	configSteps, err := engine.RenderConfig(&ResolvedEngineTarget{Definition: data.SelectedEngine(), Config: engines.installedConfig(data.Engine), Runtime: engine})
	if err != nil {
		return nil, "", fmt.Errorf("engine %s RenderConfig failed: %w", engine.GetID(), err)
	}
	for _, step := range configSteps {
		stepYAML, err := ConvertStepToYAML(step)
		if err != nil {
			return nil, "", fmt.Errorf("engine config step could not be rendered to YAML, expected a step with valid fields: %w", err)
		}
		yaml.WriteString(stepYAML)
	}

	if isModelRoutingEnabled(data) {
		result.insert(yaml, "routing-conversation", generateModelRoutingConversationStep(isModelRoutingRuntimeGuarded(data)))
	}
	result.routingStart = yaml.Len()
	c.generatePrepareAdaptiveRoutingStep(yaml, data)
	result.routingEnd = yaml.Len()

	// Start CLI proxy on the host before AWF execution. When tools.github.mode is gh-proxy,
	// the compiler starts a difc-proxy container on the host that AWF's cli-proxy sidecar
	// connects to via host.docker.internal:18443.
	cliProxy := isCliProxyNeeded(data)
	if cliProxy {
		result.insert(yaml, "start-cli-proxy", startProxyStep(c.pinServices(), data, "CLI", isGitHubAppTokenForCLIProxy(data)))
	}

	rateLimits := c.buildAgentRateLimitSteps(data)
	if rateLimits.before != nil {
		result.insert(yaml, "rate-limit-before", rateLimits.before)
	}

	if err := validateEnclaveDiagnostics(data); err != nil {
		return nil, "", err
	}

	if enclaveDiagnosticsEnabled(data) {
		result.insert(yaml, "prepare-diagnostics", generateEnclaveDiagnosticsPrepare())
	}

	// Add AI execution step using the agentic engine
	if err := c.generateStructuralSnapshotStep(yaml, data, "before"); err != nil {
		return nil, "", err
	}
	compilerYamlLog.Printf("Generating engine execution steps for %s", engine.GetID())
	useSamples := c.settings.effectiveUseSamples(data)
	var install, cleanupSkills actions.RunStep
	if systemPromptMode(data) != "" && lazySystemPromptSupported(data, useSamples) {
		install, cleanupSkills = buildSystemPromptSkillSteps(data.Engine.ID, systemPromptIsolation(data, useSamples))
		result.insert(yaml, "install-system-prompt-skills", install)
	}
	emitEngineExecutionSteps(result, c.pinServicesFor(engines), yaml, agent, logFileFull, useSamples)
	if cleanupSkills.Run != "" {
		result.insert(yaml, "cleanup-system-prompt-skills", cleanupSkills)
	}
	if rateLimits.after != nil {
		result.insert(yaml, "rate-limit-after", rateLimits.after)
	}

	for _, step := range agent.afterAgent {
		result.insert(yaml, step.Name, step)
	}

	if err := c.generateStructuralSnapshotStep(yaml, data, "after"); err != nil {
		return nil, "", err
	}

	// Stop CLI proxy after AWF execution (always runs to ensure cleanup)
	if cliProxy {
		result.insert(yaml, "stop-cli-proxy", stopProxyStep("CLI"))
	}

	// Detect agent errors on the host runner immediately after the AWF container exits.
	// GITHUB_OUTPUT is not accessible inside the AWF sandbox, so this step must run here
	// (on the host runner) rather than from within the container. Engines that provide a
	// detection script via GetErrorDetectionScriptId will emit this step.
	c.generateDetectAgentErrorsStep(yaml, data, engine)

	// Mark that we've completed agent execution - step order validation starts from here
	compilerYamlLog.Print("Marking agent execution as complete for step order tracking")
	order.MarkAgentExecutionComplete()

	// Regenerate git credentials after agent execution
	// This allows safe-outputs operations (like create_pull_request) to work properly
	// We regenerate the credentials rather than restoring from backup.
	// Only emit these steps when a checkout was performed (requires a .git directory).
	// When current: true targets a subdirectory, target that path so the step succeeds
	// even if a pre-agent step removed the workspace-root git repository.
	if needsGitConfig {
		step := gitConfigurationStep(c.settings.effectiveTrial(), data.Checkout)
		step.Name = "Configure Git credentials after agent execution"
		result.insert(yaml, "git-after-agent", step)
	}

	// Collect firewall logs BEFORE secret redaction so secrets in logs can be redacted
	if _, ok := engine.(*CopilotEngine); ok {
		result.addGenerated(yaml, copilotSessionSteps(data.Engine))
	} else {
		agentSteps(engine.GetFirewallLogsCollectionStep(callback)).writeTo(yaml)
	}

	// Run engine pre-bundle steps to relocate files before secret redaction.
	// This ensures all artifact paths share a common ancestor under /tmp/gh-aw/.
	if _, ok := engine.(*GeminiEngine); ok {
		result.insert(yaml, "gemini-pre-bundle", geminiPreBundleStep())
	} else {
		agentSteps(engine.GetPreBundleSteps(callback)).writeTo(yaml)
	}

	// Stop MCP gateway after agent execution and before secret redaction
	// This ensures the gateway process is properly cleaned up
	// The MCP gateway is always enabled, even when agent sandbox is disabled
	c.generateStopMCPGateway(yaml, data)
	if data.EffectiveTools().LSP.MCPEnabled() {
		result.insert(yaml, "lsp-cleanup", removeLSPSnapshotStep())
	}
	if usesArcDindSafeOutputsExchange(data) {
		result.insert(yaml, "arc-handoff", arcDindSafeOutputsHandoff())
	}

	protectedSessionCapture := protectedSessionCaptureParserID(engine) != ""
	if protectedSessionCapture {
		// Verify and replace shared session evidence before any consumer can read it.
		c.generateLogParsing(yaml, data, engine, result)
	}

	if isWorkQueueEnabled(data) {
		result.insert(yaml, "work-queue-intents", workQueueStep{
			Name: "Collect work queue intents", If: "always()", Uses: c.getCachedActionPin("actions/github-script"),
			Token: workQueueDefaultToken, Step: "collect-intents",
		}.Action())
	}

	// Add secret redaction step BEFORE any artifact uploads
	// This ensures all artifacts are scanned for secrets before being uploaded
	generateFirewallLogOwnershipRecovery(yaml, data, "Prepare firewall logs for redaction")
	var staged *DurableExecutionPlan
	if plan := agent.durablePlan; plan != nil {
		staged = plan.DurableExecutionPlan
		result.insert(yaml, "durable-stage", plan.stageStep(c.getActionPin("actions/github-script"), data.Engine.ID))
	}
	redactionSources := yaml.String()
	if data.EffectiveTools().LSP.StructuralDiffs {
		redactionSources += data.Env.YAML
	}
	fields := c.writeTrackedSecretRedactionStep(order, yaml, result.secrets(redactionSources), data, staged)
	c.compileState.agentTokenFields = append(c.compileState.agentTokenFields, fields...)
	c.generateStructuralSnapshotUpload(order, yaml, data)
	if plan := agent.durablePlan; plan != nil {
		result.insert(yaml, "durable-validate", plan.validateStep(c.getActionPin("actions/github-script"), data.Engine.ID, secretRedactionSuccessCondition(data)))
		upload := durableUploadStep(c.getActionPin("actions/upload-artifact"), data.Engine.Durable.RetentionDays)
		order.RecordArtifactUpload(upload.Name, []string{durableBundle})
		result.insert(yaml, "durable-upload", upload)
	}

	// Append the agent step summary to the real $GITHUB_STEP_SUMMARY after secrets are redacted.
	// The agent writes its GITHUB_STEP_SUMMARY content to AgentStepSummaryPath (a file inside
	// /tmp/gh-aw/ that is reachable in both AWF sandbox and non-sandbox modes).
	// Publication requires successful redaction and a symlink-safe regular-file read.
	c.generateAgentStepSummaryAppend(yaml, data)

	// Add output collection step only if safe-outputs feature is used (GH_AW_SAFE_OUTPUTS functionality)
	if data.SafeOutputs != nil {
		// Merge redacted ledger audit entries before the safe-output file is copied and ingested.
		result.addGenerated(yaml, ledgerAuditMergeSteps(data.EffectiveTools().Memory.Repo, c.getCachedActionPin))
		domains, err := c.computeActivationSanitizationDomains(data)
		if err != nil {
			return nil, "", err
		}
		collection, err := outputCollectionSteps(outputCollectionInput{
			pin: c.getCachedActionPin("actions/github-script"), domains: domains, safeOutputs: data.SafeOutputs,
			commands: data.Triggers.Commands, workQueue: isWorkQueueEnabled(data), protectedSessionCapture: protectedSessionCapture,
		})
		if err != nil {
			return nil, "", err
		}
		result.addGenerated(yaml, collection)
	}

	return artifactPaths, logFileFull, nil
}
