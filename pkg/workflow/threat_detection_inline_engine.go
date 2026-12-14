// Package workflow - inline (non-external) engine execution step for threat detection.
package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// buildDetectionEngineExecutionStep creates the engine execution step for inline threat detection.
// It uses the same agentic engine already installed in the agent job, but runs it through
// sandbox.agent (AWF) with a detection-specific allowlist and no MCP configured.
//
//nolint:largefunc // Existing inline detection step assembly is intentionally kept together.
func (c *Compiler) buildDetectionEngineExecutionStep(data *WorkflowData) []string {
	// Check if threat detection has engine explicitly disabled
	if data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil {
		if data.SafeOutputs.ThreatDetection.EngineDisabled {
			// Engine explicitly disabled with engine: false
			threatLog.Print("Threat detection engine explicitly disabled via engine: false")
			return []string{
				"      # AI engine disabled for threat detection (engine: false)\n",
			}
		}
	}

	// Determine which engine to use: threat detection engine from frontmatter,
	// otherwise main engine.
	engineSetting := c.getThreatDetectionEngineID(data)

	// Get the engine instance
	engine, err := c.getAgenticEngine(engineSetting)
	if err != nil {
		threatLog.Printf("Detection engine %q not found, skipping execution: %v", engineSetting, err)
		return []string{"      # Engine not found, skipping execution\n"}
	}

	pins := c.pinServices()
	threatDetectionData := c.newDetectionEngineRun(data, engine, inlineDetection)

	var steps []string

	// Install the engine in the detection job. The detection job runs on a separate fresh
	// runner where the agent's installed tools are not available, so we must install them here.
	installSteps := applyNodeSetupOverridesWithPins(bundledDetectorInstallSteps(engine, threatDetectionData, data, pins), data, pins)

	// Ensure node is on PATH when the engine's execution wraps the CLI with a harness
	// script (see engineRequiresNodeHarness). The detection job does not go through
	// DetectRuntimeRequirements, so the setup must be emitted here explicitly. Guard
	// against engines whose install steps already bundle Setup Node.js (Claude/Codex
	// via BuildStandardNpmEngineInstallSteps) — a duplicate would trip
	// JobManager.ValidateDuplicateSteps and hard-fail the compile.
	if engineRequiresNodeHarness(engine) && !installStepsContainNodeSetup(installSteps) {
		threatLog.Print("Injecting Node.js setup step for detection engine harness")
		for _, line := range generateNodeJsSetupStepForWorkflowWithPins(data, pins) {
			steps = append(steps, line+"\n")
		}
	}

	for _, step := range installSteps {
		for _, line := range step {
			steps = append(steps, line+"\n")
		}
	}

	// Codex detection runs with no MCP tools, but still needs MCP gateway/config bootstrap
	// so config.toml includes the OpenAI proxy provider used by AWF API proxy mode.
	if codex, ok := engine.(*CodexEngine); ok {
		var mcpSetup strings.Builder
		if err := c.generateDetectorCodexSetup(&mcpSetup, codex, threatDetectionData, data); err == nil {
			for line := range strings.SplitSeq(mcpSetup.String(), "\n") {
				if line != "" {
					steps = append(steps, line+"\n")
				}

			}
		} else {
			threatLog.Printf("Failed to generate MCP setup for Codex detection; OpenAI proxy configuration may be incomplete: %v", err)
		}
	}

	steps = append(steps, c.buildTokenBrokerRequestStep(threatDetectionData, detectionExecutionCondition)...)
	logFile := constants.ThreatDetectionLogPath
	executionSteps := getEngineExecutionStepsWithPins(engine, threatDetectionData, logFile, pins)
	for _, step := range executionSteps {
		// Determine whether this is the AWF engine execution step so we can inject the
		// GITHUB_STEP_SUMMARY env override. The override is needed because the AWF
		// entrypoint reads $GITHUB_STEP_SUMMARY from the host environment before the
		// chroot sandbox env is applied. Without the override it still points to the real
		// runner file-commands path, which is not accessible inside the chroot and causes
		// "config_error exit=2" (THREAT_DETECTION_STATUS: reason=config_error).
		isAWFExecutionStep := false
		for _, line := range step {
			if strings.Contains(line, "id: agentic_execution") {
				isAWFExecutionStep = true
				step = injectComponentExecutionStarted(step, "detection", detectionExecutionEvidencePath)
				step = enforceEngineExecutionStepName(step, engine)
				break
			}
		}

		// Pre-scan: determine whether this step already has a step-level env: block.
		// The Copilot engine (and some others) emit env: AFTER run:, so we cannot rely
		// on encountering env: before run: in the forward pass.
		hasStepLevelEnv := false
		if isAWFExecutionStep {
			for _, l := range step {
				if strings.TrimSpace(l) == "env:" {
					hasStepLevelEnv = true
					break
				}
			}
		}

		stepSummaryEnvInjected := false
		skippedAlwaysIf := false
		firstLineIsName := false
		if len(step) > 0 {
			firstLineIsName = strings.HasPrefix(strings.TrimSpace(step[0]), "- name:")
		}
		for i, line := range step {
			// Prefix step IDs with "detection_" to avoid conflicts with agent job steps
			// (e.g., "agentic_execution" is already used by the main engine execution step).
			// Also rewrite any "steps.agentic_execution." expression references (e.g. from a
			// later step in the same engine, like the Codex render-logs step) to the
			// renamed ID so they keep resolving correctly within this job.
			prefixed := strings.Replace(line, "id: agentic_execution", "id: detection_agentic_execution", 1)
			prefixed = strings.ReplaceAll(prefixed, "steps.agentic_execution.", "steps.detection_agentic_execution.")
			// Inject the if condition and continue-on-error after the first line (- name:).
			// continue-on-error: true ensures that infrastructure failures (e.g. unhealthy
			// AWF container, Claude API errors) do not mark the detection job as failed.
			// The "Parse and conclude" step always runs (if: always()) and handles the
			// missing/incomplete detection log as parse_error in warn mode (exit 0).
			if i == 0 {
				steps = append(steps, prefixed+"\n")
				steps = append(steps, fmt.Sprintf("        if: %s\n", detectionExecutionCondition))
				steps = append(steps, "        continue-on-error: true\n")
				continue
			}
			// If the step already had an "if: always()" field right after its "- name:" line
			// (e.g. behavior-defined engine log-parser write steps emit "if: always()" to
			// ensure file materialization), skip it to avoid a duplicate YAML mapping key.
			// The detection condition injected above supersedes it. We check specifically
			// for "if: always()" to avoid silently dropping a legitimate custom condition
			// from unrelated steps. Uses a flag rather than a hard-coded index so it still
			// works if a step ever has fields interleaved before "if:".
			if i == 1 && firstLineIsName && strings.TrimSpace(line) == "if: always()" {
				skippedAlwaysIf = true
				continue
			}
			// A step whose own "if: always()" was just skipped (above) may also define its
			// own "continue-on-error: true" immediately after (e.g. our render-logs step).
			// Skip it too so it isn't duplicated alongside the continue-on-error injected at
			// i == 0 above, which would otherwise produce a duplicate YAML mapping key.
			if skippedAlwaysIf && strings.TrimSpace(line) == "continue-on-error: true" {
				skippedAlwaysIf = false
				continue
			}
			// For the AWF execution step, inject/replace GITHUB_STEP_SUMMARY in the
			// step-level env to the detection-specific writable path.
			// This overrides the value at the GitHub Actions step level so the AWF
			// entrypoint (and the chroot) inherits the writable path instead of the
			// real runner file-commands path (which is not accessible inside the chroot
			// and causes "config_error exit=2").
			//
			// Two cases determined by the pre-scan above:
			//   a) The step already has an env: block (hasStepLevelEnv == true):
			//      emit the env: key then inject our entry as the first item; skip any
			//      subsequent GITHUB_STEP_SUMMARY entry to avoid a duplicate key.
			//   b) No env: block exists: inject a new env: block immediately before run:.
			if isAWFExecutionStep && !stepSummaryEnvInjected {
				trimmed := strings.TrimSpace(line)
				if hasStepLevelEnv && trimmed == "env:" {
					// Case (a): merge into existing env block.
					steps = append(steps, prefixed+"\n")
					steps = append(steps, fmt.Sprintf("          GITHUB_STEP_SUMMARY: %s\n", constants.ThreatDetectionStepSummaryPath))
					stepSummaryEnvInjected = true
					continue
				}
				if !hasStepLevelEnv && strings.HasPrefix(trimmed, "run:") {
					// Case (b): no env block — inject one before run:.
					steps = append(steps, "        env:\n")
					steps = append(steps, fmt.Sprintf("          GITHUB_STEP_SUMMARY: %s\n", constants.ThreatDetectionStepSummaryPath))
					stepSummaryEnvInjected = true
				}
			}
			// After injecting our GITHUB_STEP_SUMMARY, skip any GITHUB_STEP_SUMMARY
			// entry that the engine may have already placed in its env block so we
			// don't produce a duplicate mapping key.
			if isAWFExecutionStep && stepSummaryEnvInjected &&
				strings.HasPrefix(strings.TrimSpace(line), "GITHUB_STEP_SUMMARY:") {
				continue
			}
			steps = append(steps, prefixed+"\n")
		}
	}

	return steps
}

// Inline Codex needs the proxy bootstrap, but never any agent MCP servers.
func (c *Compiler) generateDetectorCodexSetup(yaml *strings.Builder, codex *CodexEngine, run *EngineRun, inventory *WorkflowData) error {
	pins := c.pinServices()
	run.Slices.Sandbox = sandboxWithGatewayDefaults(run)
	images := collectRunDockerImages(nil, run, inventory, c.actionMode, pins)
	generateDownloadDockerImagesStep(yaml, images, string(run.Slices.WorkflowPolicy.DockerImagePullPolicy))
	step, err := codex.renderConfigurationStep(run, nil, false)
	if err != nil {
		return err
	}
	for _, line := range step {
		yaml.WriteString(line + "\n")
	}
	env := map[string]string{"CODEX_HOME": codexHome(run)}
	applyOptionalEngineToolTimeouts(env, run)
	if err := writeGatewayBootstrap(yaml, run, nil, codex, nil, nil, env, nil, pins); err != nil {
		return err
	}
	return renderCodexGatewayConfig(yaml, nil, nil, nil, gatewayRuntimeConfig(run, nil), pins)
}
