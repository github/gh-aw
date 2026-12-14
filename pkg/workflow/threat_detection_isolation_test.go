//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
)

func TestThreatDetectionSplitEngineProviderIsolation(t *testing.T) {
	for _, mainEngine := range []string{"claude", "codex"} {
		for _, externalDetector := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/external=%t", mainEngine, externalDetector), func(t *testing.T) {
				baseURL, apiKey := "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY"
				if mainEngine == "codex" {
					baseURL, apiKey = "OPENAI_BASE_URL", "OPENAI_API_KEY"
				}
				tmpDir := testutil.TempDir(t, "split-engine-provider-*")
				workflowPath := filepath.Join(tmpDir, "split-engine.md")
				content := fmt.Sprintf(`---
on: push
engine:
  id: %s
  env:
    %s: https://openrouter.ai/api
    %s: ${{ secrets.OPENROUTER_API_KEY }}
network:
  allowed: [defaults, openrouter.ai]
safe-outputs:
  create-issue:
  threat-detection:
    engine:
      id: copilot
      model: sonnet
features:
  gh-aw-detection: %t
---
Review documentation.
`, mainEngine, baseURL, apiKey, externalDetector)
				if err := os.WriteFile(workflowPath, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				if err := NewCompiler().CompileWorkflow(workflowPath); err != nil {
					t.Fatal(err)
				}
				result, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				if err != nil {
					t.Fatal(err)
				}
				compiled := string(result)
				agent := extractJobSection(compiled, "agent")
				if !strings.Contains(agent, "openrouter.ai") || !strings.Contains(agent, "secrets.OPENROUTER_API_KEY") {
					t.Fatal("main agent provider settings must remain intact")
				}
				detection := extractJobSection(compiled, "detection")
				if detection == "" {
					t.Fatal("detection job missing")
				}
				// Main-provider-only credentials must not reach any detection step,
				// including host-side redaction on a separate detection runner.
				for _, forbidden := range []string{baseURL, apiKey, "openrouter.ai", "secrets.OPENROUTER_API_KEY"} {
					if strings.Contains(detection, forbidden) {
						t.Errorf("main provider setting %q leaked into compiled detection job", forbidden)
					}
				}
				conclusion := extractJobSection(compiled, "conclusion")
				if !strings.Contains(conclusion, "::warning::Threat detection produced no security verdict.") {
					t.Fatal("conclusion must visibly warn about a missing verdict")
				}
			})
		}
	}
}

func TestCompiledOTLPEnvExcludedFromAgentDetectionAndEvals(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprintf("external=%t", external), func(t *testing.T) {
			workflowPath := filepath.Join(t.TempDir(), "otlp-detection.md")
			content := fmt.Sprintf(`---
on: push
engine: copilot
env:
  OTEL_EXPORTER_OTLP_TRACES_ENDPOINT: https://host.example.com/traces
  OTEL_EXPORTER_OTLP_METRICS_ENDPOINT: https://host.example.com/metrics
  OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: https://host.example.com/logs
observability:
  otlp:
    endpoint:
      - url: https://primary.example.com:4317
        headers: ${{ secrets.OTLP_HEADERS }}
      - url: https://secondary.example.com:4317
safe-outputs:
  create-issue:
  threat-detection: true
evals:
  - id: completed
    question: Did the workflow complete?
features:
  gh-aw-detection: %t
---
Test workflow
`, external)
			if err := os.WriteFile(workflowPath, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := NewCompiler().CompileWorkflow(workflowPath); err != nil {
				t.Fatal(err)
			}
			result, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
			if err != nil {
				t.Fatal(err)
			}
			compiled := string(result)
			for _, name := range otlpSandboxExcludedEnvVarNames {
				for _, job := range []string{"agent", "detection"} {
					section := extractJobSection(compiled, job)
					if section == "" {
						t.Fatalf("%s job missing", job)
					}
					if !strings.Contains(section, "--exclude-env "+name) {
						t.Errorf("%s AWF command must exclude %s", job, name)
					}
				}
			}
			for _, name := range []string{
				"OTEL_EXPORTER_OTLP_ENDPOINT",
				"OTEL_EXPORTER_OTLP_HEADERS",
				"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
				"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
				"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
			} {
				if !strings.Contains(compiled, name+":") {
					t.Errorf("host-side OTLP environment must retain %s", name)
				}
			}
		})
	}
}

func TestThreatDetectionIsolation(t *testing.T) {
	compiler := NewCompiler()

	// Create a temporary directory for the test workflow
	tmpDir := testutil.TempDir(t, "test-*")
	workflowPath := filepath.Join(tmpDir, "test-isolation.md")

	workflowContent := `---
on: push
safe-outputs:
  create-issue:
features:
  gh-aw-detection: false
tools:
  github:
    allowed: ["*"]
---
Test workflow`

	// Write the workflow file
	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	// Compile the workflow
	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	// Read the compiled output
	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	yamlStr := string(result)

	// Detection is now a separate detection job - agent job should NOT contain inline detection steps
	agentSection := extractJobSection(yamlStr, "agent")
	if agentSection == "" {
		t.Fatal("Agent job not found in compiled workflow")
	}

	// Test 1: Detection job should exist as a separate job
	detectionSection := extractJobSection(yamlStr, "detection")
	if detectionSection == "" {
		t.Error("Detection job should exist as a separate job")
	}
	if !strings.Contains(detectionSection, "detection_guard") {
		t.Error("Detection job should contain detection_guard step")
	}
	if !strings.Contains(detectionSection, "detection_conclusion") {
		t.Error("Detection job should contain detection_conclusion step")
	}
	clearSessionState := strings.Index(detectionSection, "Clear inherited Copilot session state")
	detectionExecution := strings.Index(detectionSection, "id: detection_agentic_execution")
	if clearSessionState == -1 ||
		!strings.Contains(detectionSection, "rm -rf /tmp/gh-aw/sandbox/agent/logs/copilot-session-state") ||
		detectionExecution == -1 || clearSessionState > detectionExecution {
		t.Error("Detection job should clear inherited agent checkpoints before detection")
	}
	uploadStepStart := strings.Index(detectionSection, "      - name: Upload threat detection artifact\n")
	if uploadStepStart == -1 {
		t.Error("Inline detection path must upload the threat detection artifact")
	} else {
		uploadStep := detectionSection[uploadStepStart:]
		if uploadStepEnd := strings.Index(uploadStep[1:], "\n      - name: "); uploadStepEnd != -1 {
			uploadStep = uploadStep[:uploadStepEnd+1]
		}
		if !strings.Contains(uploadStep, "            "+constants.TmpGhAwDir+"/threat-detection/detection_usage.json\n") ||
			!strings.Contains(uploadStep, "            "+constants.TmpGhAwDir+"/threat-detection/detection_usage.jsonl\n") {
			t.Error("Inline detection path must upload detection AI Credits accounting")
		}
	}

	// Test 2: Detection engine step should use limited tools (no --allow-all-tools)
	// The detection copilot invocation uses only shell tools for analysis
	if !strings.Contains(detectionSection, "conclude_threat_detection.sh") {
		t.Error("Detection job should contain conclude_threat_detection.sh for detection")
	}

	// Test 3: Main agent job should still have --allow-tool or --allow-all-tools for the main agent execution
	if !strings.Contains(agentSection, "--allow-tool") && !strings.Contains(agentSection, "--allow-all-tools") {
		t.Error("Main agent job should have --allow-tool or --allow-all-tools arguments")
	}

	// Test 4: Main agent job should have MCP setup
	if !strings.Contains(agentSection, "Start MCP Gateway") {
		t.Error("Main agent job should have MCP setup step")
	}

	// Test 5: A separate detection job should exist
	if !strings.Contains(yamlStr, "  detection:") {
		t.Error("Separate detection job should exist")
	}
}

// TestDetectionStepSummaryOverride verifies that the deprecated flag uses bundled
// staging and host conclusion without publishing raw engine summaries.
func TestDetectionStepSummaryOverride(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-detection-step-summary-*")
	workflowPath := filepath.Join(tmpDir, "test-detection-step-summary.md")

	workflowContent := `---
on: push
safe-outputs:
  create-issue:
  threat-detection:
    continue-on-error: true
features:
  gh-aw-detection: false
tools:
  github:
    allowed: ["*"]
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	yamlStr := string(result)
	detectionSection := extractJobSection(yamlStr, "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	// Bundled staging owns the sandbox output; the host reads only the validated verdict.
	if !strings.Contains(detectionSection, "stage_threat_detection_runtime.cjs") || !strings.Contains(detectionSection, "conclude_threat_detection.sh") {
		t.Error("Detection should stage the bundled runtime and conclude on the host")
	}
	if strings.Contains(detectionSection, constants.ThreatDetectionStepSummaryPath) || strings.Contains(detectionSection, "Echo detection step summary") {
		t.Error("Bundled detection must not publish raw engine summaries")
	}

	// Test 4: The agent job must still use the original agent step summary path.
	agentSection := extractJobSection(yamlStr, "agent")
	if agentSection == "" {
		t.Fatal("Agent job not found in compiled workflow")
	}
	if !strings.Contains(agentSection, "GITHUB_STEP_SUMMARY: "+AgentStepSummaryPath) {
		t.Errorf("Agent job should still use AgentStepSummaryPath %q for GITHUB_STEP_SUMMARY", AgentStepSummaryPath)
	}
}

func TestCopilotStepSummaryPath(t *testing.T) {
	tests := []struct {
		name         string
		workflowData *EngineRun
		want         string
	}{
		{name: "agent", want: AgentStepSummaryPath},
		{name: "external detection", workflowData: testRun(runPhaseDetection, &WorkflowData{}), want: AgentStepSummaryPath},
		{name: "deprecated flag", workflowData: testRun(runPhaseDetection, &WorkflowData{Slices: FeatureSlices{WorkflowPolicy: workflowpolicy.Resolved{Features: map[string]any{"gh-aw-detection": false}}}}), want: AgentStepSummaryPath},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := copilotStepSummaryPath(tt.workflowData); got != tt.want {
				t.Errorf("copilotStepSummaryPath() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestExternalDetectorPath verifies that when features: gh-aw-detection: true is set,
// the compiler emits the external threat-detect binary path instead of the inline engine path.
func TestExternalDetectorPath(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-external-detector-*")
	workflowPath := filepath.Join(tmpDir, "test-external-detector.md")

	workflowContent := `---
on: push
engine: copilot
safe-outputs:
  create-issue:
features:
  gh-aw-detection: true
tools:
  github:
    allowed: ["*"]
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	yamlStr := string(result)
	detectionSection := extractJobSection(yamlStr, "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	// The external detector path uses the host reader, not the legacy inline parser.
	if strings.Contains(detectionSection, "parse_threat_detection_results.cjs") {
		t.Error("External detector path must NOT emit parse_threat_detection_results.cjs")
	}
	if !strings.Contains(detectionSection, "conclude_threat_detection.sh") {
		t.Error("External detector path must invoke conclude_threat_detection.sh for the conclude step")
	}
	if !strings.Contains(detectionSection, "GH_AW_DETECTION_CONTINUE_ON_ERROR") {
		t.Error("External detector path must pass GH_AW_DETECTION_CONTINUE_ON_ERROR to conclude_threat_detection.sh")
	}
	_, afterConclude, found := strings.Cut(detectionSection, "- name: Conclude threat detection\n")
	if !found {
		t.Fatal("External conclusion step not found")
	}
	concludeStep, _, _ := strings.Cut(afterConclude, "\n      - ")
	if strings.Contains(concludeStep, "continue-on-error:") {
		t.Error("External conclude must not suppress failures to record the conclusion")
	}

	// The install step must reference the pinned version
	if !strings.Contains(detectionSection, "install_awf_binary.sh") {
		t.Error("External detector path must emit 'install_awf_binary.sh' install step")
	}
	if strings.Contains(detectionSection, "threat_detect_install") || strings.Contains(detectionSection, "install_threat_detect_binary.sh") {
		t.Error("bundled detector must not download a release binary")
	}
	if !strings.Contains(detectionSection, "id: detection_awf_install") ||
		!strings.Contains(detectionSection, "steps.detection_awf_install.outcome == 'success'") {
		t.Error("External detector execution must require a successful verified AWF installation")
	}
	if !strings.Contains(detectionSection, "AWF_INSTALL_OUTCOME: ${{ steps.detection_awf_install.outcome }}") {
		t.Error("External detector conclude step must receive the AWF install outcome so a quota stop is reported explicitly")
	}
	if !strings.Contains(detectionSection, "install_copilot_cli.sh") {
		t.Error("External detector path must emit engine installation step for copilot")
	}
	// The AWF execution step must use threat-detect as the command
	if !strings.Contains(detectionSection, "detect_threats.cjs\" --launch-config") {
		t.Error("External detector path must invoke 'detect_threats.cjs\" --launch-config' inside AWF")
	}

	// The AWF execution step must prepend npm PATH setup so npm-installed engine CLIs
	// (e.g. claude, codex) are found by threat-detect inside the AWF chroot.
	if !strings.Contains(detectionSection, "RUNNER_TOOL_CACHE") {
		t.Error("External detector AWF step must prepend npm PATH setup (RUNNER_TOOL_CACHE) so engine CLIs are on PATH")
	}

	// The upload step must include detection_result.json
	if !strings.Contains(detectionSection, "detection_result.json") {
		t.Error("External detector path must upload detection_result.json")
	}

	// The detection guard and detection_conclusion step must still exist (gate contract preserved)
	if !strings.Contains(detectionSection, "detection_guard") {
		t.Error("External detector path must contain detection_guard step")
	}
	if !strings.Contains(detectionSection, "detection_conclusion") {
		t.Error("External detector path must contain detection_conclusion step")
	}
	if !strings.Contains(detectionSection, "id: parse_detection_token_usage") {
		t.Error("External detector path must contain parse_detection_token_usage step so detection AIC is exported")
	}
	if !strings.Contains(detectionSection, "detection_models: ${{ steps.parse_detection_token_usage.outputs.models }}") {
		t.Error("External detector path must expose observed Detection models")
	}
	if !strings.Contains(detectionSection, "detection_model_names_unavailable: ${{ steps.parse_detection_token_usage.outputs.model_names_unavailable }}") {
		t.Error("External detector path must expose when usage was observed without model names")
	}
	if !strings.Contains(detectionSection, "rm -rf /tmp/gh-aw/sandbox/firewall-audit-logs") {
		t.Error("External detector path must remove inherited legacy firewall audit logs")
	}
	parseIdx := strings.Index(detectionSection, "id: parse_detection_token_usage")
	concludeIdx := strings.Index(detectionSection, "id: detection_conclusion")
	if concludeIdx == -1 || parseIdx >= concludeIdx {
		t.Error("External detector path must emit parse_detection_token_usage before detection_conclusion so detection AIC is exported")
	}

	// The rw mount for the threat-detection directory must be present
	if !strings.Contains(detectionSection, "/tmp/gh-aw/threat-detection:/tmp/gh-aw/threat-detection:rw") {
		t.Error("External detector path must include read-write mount for /tmp/gh-aw/threat-detection")
	}

	// The detector invocation must pass the artifacts directory positionally and write a structured result file.
	invocationNeedle := "detect_threats.cjs\" --launch-config "
	invocationIndex := strings.Index(detectionSection, invocationNeedle)
	if invocationIndex == -1 {
		t.Error("External detector path must invoke threat-detect with --engine")
	} else {
		invocationLineEnd := strings.Index(detectionSection[invocationIndex:], "\n")
		if invocationLineEnd == -1 {
			invocationLineEnd = len(detectionSection) - invocationIndex
		}
		invocationLine := detectionSection[invocationIndex : invocationIndex+invocationLineEnd]
		if !strings.Contains(invocationLine, " /tmp/gh-aw/threat-detection") {
			t.Error("External detector path must pass /tmp/gh-aw/threat-detection as the positional artifacts directory")
		}
	}
	if !strings.Contains(detectionSection, "--output /tmp/gh-aw/threat-detection/detection_result.json") {
		t.Error("External detector path must pass --output /tmp/gh-aw/threat-detection/detection_result.json to threat-detect")
	}

	// The external detector must NOT pass --step-summary to threat-detect: the flag was
	// removed upstream in threat-detect v0.4.5+ (github/gh-aw-threat-detection#792), which
	// no longer writes any step-summary output. Passing the removed flag would be a
	// no-op at best or a hard CLI-parse failure at worst.
	if strings.Contains(detectionSection, "--step-summary") {
		t.Error("External detector path must NOT pass --step-summary to threat-detect (flag removed upstream)")
	}

	// The step-summary file must NOT be recreated before AWF execution: threat-detect no
	// longer writes to it, so touching/removing it here would be dead code.
	if strings.Contains(detectionSection, constants.ThreatDetectionStepSummaryPath) {
		t.Errorf("External detector path must NOT reference %s (threat-detect no longer produces step-summary output)", constants.ThreatDetectionStepSummaryPath)
	}

	// The "Append detection step summary" host-side step must NOT be present: it existed
	// solely to copy the file threat-detect used to write via --step-summary into the real
	// $GITHUB_STEP_SUMMARY, and threat-detect no longer writes that file.
	if strings.Contains(detectionSection, "Append detection step summary") {
		t.Error("External detector path must NOT include 'Append detection step summary' step (threat-detect no longer produces step-summary output)")
	}

	// The step-summary file must NOT be included in the artifact upload: it is derived from
	// untrusted agent-influenced content and is already appended directly to
	// $GITHUB_STEP_SUMMARY by the "Append detection step summary" step above, so persisting
	// it as a downloadable artifact would be an unnecessary secret-exfiltration path.
	uploadStepStart := strings.Index(detectionSection, "      - name: Upload threat detection artifact\n")
	if uploadStepStart == -1 {
		t.Error("External detector path must include upload threat detection artifact step")
	} else {
		uploadStepEnd := strings.Index(detectionSection[uploadStepStart+1:], "\n      - name: ")
		uploadStep := detectionSection[uploadStepStart:]
		if uploadStepEnd != -1 {
			uploadStep = detectionSection[uploadStepStart : uploadStepStart+1+uploadStepEnd]
		}
		if !strings.Contains(uploadStep, "            "+constants.ThreatDetectionResultPath+"\n") {
			t.Errorf("External detector path must upload %s", constants.ThreatDetectionResultPath)
		}
		if !strings.Contains(uploadStep, "            "+constants.TmpGhAwDir+"/threat-detection/detection_usage.jsonl\n") {
			t.Error("External detector path must upload detection AI Credits accounting")
		}
		// The raw engine log (detection.log) and step-summary must NOT be uploaded on the
		// external detector path: both can contain content derived from the untrusted agent
		// transcript passed to the detection engine, and persisting them as a downloadable
		// artifact would be a secret-exfiltration path. Only the structured verdict is uploaded.
		if strings.Contains(uploadStep, constants.ThreatDetectionLogPath) {
			t.Errorf("External detector path must NOT include %s in upload artifact path block (secret-exfil risk)", constants.ThreatDetectionLogPath)
		}

		parseUsageStep := strings.Index(detectionSection, "      - name: Parse threat detection token usage for step summary\n")
		if parseUsageStep == -1 || uploadStepStart == -1 || parseUsageStep > uploadStepStart {
			t.Error("External detector path must parse detection usage before uploading the detection artifact")
		}
		if strings.Contains(uploadStep, constants.ThreatDetectionStepSummaryPath) {
			t.Errorf("External detector path must NOT include %s in upload artifact path block (secret-exfil risk)", constants.ThreatDetectionStepSummaryPath)
		}
	}

	// The AWF execution pipeline must preserve non-zero threat-detect exits.
	if !strings.Contains(detectionSection, "set -o pipefail") {
		t.Error("External detector AWF step must use set -o pipefail so non-zero threat-detect exits fail the step")
	}

	// The external detector run must inherit engine runtime env config (auth/model/etc).
	if !strings.Contains(detectionSection, "COPILOT_GITHUB_TOKEN:") {
		t.Error("External detector path must configure engine auth env like the agent job")
	}

}

// TestExternalDetectorConcludeDoesNotReceiveStepSummaryFlag verifies that
// threat-detect conclude (which runs on the host where GITHUB_STEP_SUMMARY is
// writable) is NOT given --step-summary. The flag is only needed for the sandboxed
// execution step; conclude reads $GITHUB_STEP_SUMMARY by default and that works
// correctly on the host. This asymmetry must not be "cleaned up" by adding the flag
// to conclude as well.
func TestExternalDetectorConcludeDoesNotReceiveStepSummaryFlag(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-external-conclude-*")
	workflowPath := filepath.Join(tmpDir, "test-conclude.md")

	workflowContent := `---
on: push
engine: copilot
safe-outputs:
  create-issue:
features:
  gh-aw-detection: true
tools:
  github:
    allowed: ["*"]
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}
	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	yamlStr := string(result)
	detectionSection := extractJobSection(yamlStr, "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	// Locate the conclude step shell invocation.
	concludeIdx := strings.Index(detectionSection, "conclude_threat_detection.sh")
	if concludeIdx == -1 {
		t.Fatal("conclude_threat_detection.sh not found in detection section")
	}
	concludeLineEnd := strings.Index(detectionSection[concludeIdx:], "\n")
	if concludeLineEnd == -1 {
		concludeLineEnd = len(detectionSection) - concludeIdx
	}
	concludeLine := detectionSection[concludeIdx : concludeIdx+concludeLineEnd]

	// conclude runs on the host: GITHUB_STEP_SUMMARY is writable there and the flag is not needed.
	if strings.Contains(concludeLine, "--step-summary") {
		t.Errorf("conclude_threat_detection.sh must NOT receive --step-summary (runs on host); got: %s", concludeLine)
	}
}

func TestExternalDetectorPathUsesPiForPiWorkflows(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-external-detector-pi-*")
	workflowPath := filepath.Join(tmpDir, "test-external-detector-pi.md")

	workflowContent := `---
on: push
engine:
  id: pi
  model: copilot/gpt-5.4
safe-outputs:
  create-issue:
features:
  gh-aw-detection: true
tools:
  github:
    mode: gh-proxy
  cli-proxy: true
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	detectionSection := extractJobSection(string(result), "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	if strings.Contains(detectionSection, "install_copilot_cli.sh") {
		t.Error("Pi detector must not install Copilot")
	}
	if !strings.Contains(detectionSection, "@earendil-works/pi-coding-agent") {
		t.Error("Pi detector must install the shared Pi runtime")
	}
	if !strings.Contains(detectionSection, "stage_threat_detection_runtime.cjs\" pi") {
		t.Error("Pi detector must stage the Pi adapter")
	}
	if !strings.Contains(detectionSection, "COPILOT_GITHUB_TOKEN:") {
		t.Error("Pi using GitHub inference must retain its provider credentials")
	}
}

func TestDeprecatedDetectionFlagUsesPiForPiWorkflows(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-inline-detector-pi-*")
	workflowPath := filepath.Join(tmpDir, "test-inline-detector-pi.md")

	workflowContent := `---
on: push
features:
  gh-aw-detection: false
engine:
  id: pi
  model: copilot/gpt-5.4
safe-outputs:
  create-issue:
tools:
  github:
    mode: gh-proxy
  cli-proxy: true
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	detectionSection := extractJobSection(string(result), "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	if strings.Contains(detectionSection, "install_copilot_cli.sh") {
		t.Error("Bundled Pi detection must not install Copilot")
	}
	if !strings.Contains(detectionSection, "@earendil-works/pi-coding-agent") {
		t.Error("Bundled Pi detection must install Pi")
	}
	if !strings.Contains(detectionSection, "COPILOT_GITHUB_TOKEN:") {
		t.Error("Bundled Pi detection must inherit Copilot provider auth")
	}
}

func TestExternalDetectorPathPreparesCodexConfig(t *testing.T) {
	compiler := NewCompiler()

	tmpDir := testutil.TempDir(t, "test-external-detector-codex-*")
	workflowPath := filepath.Join(tmpDir, "test-external-detector-codex.md")

	workflowContent := `---
on: push
engine:
  id: codex
  model-provider: github
model: auto
permissions:
  copilot-requests: write
safe-outputs:
  create-issue:
  threat-detection:
    engine:
      id: codex
      model-provider: github
features:
  gh-aw-detection: true
tools:
  github:
    mode: gh-proxy
---
Test workflow`

	if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("Failed to write workflow file: %v", err)
	}

	if err := compiler.CompileWorkflow(workflowPath); err != nil {
		t.Fatalf("Failed to compile workflow: %v", err)
	}

	lockFile := stringutil.MarkdownToLockFile(workflowPath)
	result, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read compiled workflow: %v", err)
	}

	detectionSection := extractJobSection(string(result), "detection")
	if detectionSection == "" {
		t.Fatal("Detection job not found in compiled workflow")
	}

	if !strings.Contains(detectionSection, "Prepare Codex config for threat-detect") {
		t.Error("Codex external detector path must prepare Codex config files before execution")
	}
	if !strings.Contains(detectionSection, string(constants.ShellMcpServersJsonPath)) {
		t.Error("Codex external detector path must create an empty mcp-servers.json for Codex")
	}
	if !strings.Contains(detectionSection, string(constants.TmpMcpConfigDir)+"/config.toml") {
		t.Error("Codex external detector path must create a writable CODEX_HOME config.toml")
	}
	if !strings.Contains(detectionSection, "model_provider = \"openai-proxy\"") {
		t.Error("Codex external detector path must route Codex through the AWF OpenAI proxy")
	}
	if !strings.Contains(detectionSection, "api_base = \"http://") {
		t.Error("Codex external detector path must set api_base in config.toml")
	}
	if !strings.Contains(detectionSection, "wss_base = \"ws://") {
		t.Error("Codex external detector path must set wss_base in config.toml")
	}
	if !strings.Contains(detectionSection, "supports_websockets = false") {
		t.Error("Codex external detector path must disable websocket startup for the proxy config")
	}
	if !strings.Contains(detectionSection, "env_key = \"CODEX_API_KEY\"") {
		t.Error("Codex external detector path must use the Codex BYOK API key")
	}
	if !strings.Contains(detectionSection, "wire_api = \"responses\"") {
		t.Error("Codex external detector path must use the Responses API")
	}
	if !strings.Contains(detectionSection, "requires_openai_auth = false") {
		t.Error("Codex external detector path must use BYOK authentication")
	}
	expectedCopilotBaseURL := "http://" + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CopilotLLMGatewayPort))
	if !strings.Contains(detectionSection, `base_url = "`+expectedCopilotBaseURL+`"`) {
		t.Errorf("Codex external detector path must use the reflected Copilot provider endpoint %q", expectedCopilotBaseURL)
	}
	if !strings.Contains(detectionSection, `export CODEX_API_KEY="$`+constants.CopilotBYOKDummyAPIKeyEnvVar+`" &&`) {
		t.Error("Codex external detector path must activate the BYOK proxy route")
	}
	if !strings.Contains(detectionSection, "--exclude-env COPILOT_GITHUB_TOKEN") {
		t.Error("Codex external detector path must keep the GitHub token out of the sandbox")
	}
	if !strings.Contains(detectionSection, "--direct-tools") {
		t.Error("Codex Copilot external detector path must generate the direct-tool model catalog")
	}
}

func TestExternalDetectorCodexCopilotDirectToolStaging(t *testing.T) {
	t.Run("Copilot modes and topologies", func(t *testing.T) {
		for _, tc := range []struct {
			name                 string
			extraFrontmatter     string
			engineFrontmatter    string
			wantManagedHome      string
			wantModelCatalogPath string
			wantCandidateCopy    bool
			wantArcStage         bool
		}{
			{
				name:                 "standard candidate mode via copilot model prefix",
				engineFrontmatter:    "engine: codex\nmodel: copilot/gpt-5.6-terra\n",
				wantManagedHome:      constants.TmpMcpConfigDir,
				wantModelCatalogPath: detectorCandidateDir + "/codex-home/models.json",
				wantCandidateCopy:    true,
			},
			{
				name:                 "arc-dind candidate mode",
				extraFrontmatter:     "runs-on: arc-scale-set\nrunner:\n  topology: arc-dind\n",
				engineFrontmatter:    "engine:\n  id: codex\n  model-provider: github\nmodel: auto\n",
				wantManagedHome:      constants.ThreatDetectionDir + "/codex-home",
				wantModelCatalogPath: detectorCandidateDir + "/codex-home/models.json",
				wantCandidateCopy:    true,
				wantArcStage:         true,
			},
			{
				name:                 "standard legacy non-candidate mode",
				extraFrontmatter:     "sandbox:\n  agent:\n    version: v0.29.21\n",
				engineFrontmatter:    "engine:\n  id: codex\n  model-provider: github\nmodel: auto\n",
				wantManagedHome:      constants.TmpMcpConfigDir,
				wantModelCatalogPath: constants.TmpMcpConfigDir + "/models.json",
				wantCandidateCopy:    false,
			},
			{
				name:                 "arc-dind legacy non-candidate mode",
				extraFrontmatter:     "runs-on: arc-scale-set\nrunner:\n  topology: arc-dind\nsandbox:\n  agent:\n    version: v0.29.21\n",
				engineFrontmatter:    "engine:\n  id: codex\n  model-provider: github\nmodel: auto\n",
				wantManagedHome:      constants.ThreatDetectionDir + "/codex-home",
				wantModelCatalogPath: constants.GhAwRootDirShell + "/threat-detection/codex-home/models.json",
				wantCandidateCopy:    false,
				wantArcStage:         true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tmpDir := testutil.TempDir(t, "codex-detection-direct-tools-*")
				workflowPath := filepath.Join(tmpDir, "workflow.md")
				content := fmt.Sprintf(`---
on: workflow_dispatch
%s%spermissions:
  copilot-requests: write
safe-outputs:
  create-issue:
  threat-detection: true
---
Analyze outputs.
`, tc.extraFrontmatter, tc.engineFrontmatter)
				require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o600))
				require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
				compiled, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)

				detection := extractJobSection(string(compiled), "detection")
				require.NotEmpty(t, detection)

				_, afterPrepare, found := strings.Cut(detection, "- name: Prepare Codex config for threat-detect\n")
				require.True(t, found)
				prepareStep, _, _ := strings.Cut(afterPrepare, "\n      - name: ")
				_, afterExec, found := strings.Cut(detection, "- name: "+constants.ThreatDetectionExecutionStepName+"\n")
				require.True(t, found)
				execStep, _, _ := strings.Cut(afterExec, "\n      - name: ")

				require.Contains(t, prepareStep, fmt.Sprintf(`model_catalog_json = "%s"`, tc.wantModelCatalogPath))
				require.Contains(t, prepareStep, "[features]\n          code_mode = false\n          code_mode_only = false\n          plugins = false\n          shell_tool = true\n")
				// Catalog generation must run inside the continue-on-error execution step
				// so CLI/catalog failures honor detector warn mode.
				require.NotContains(t, prepareStep, "--direct-tools")
				require.Contains(t, execStep, "continue-on-error: true")

				wantGen := fmt.Sprintf(`env -u CODEX_HOME codex debug models --bundled | CODEX_HOME=%q "${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/convert_gateway_config_codex.cjs" --direct-tools || exit 1`, tc.wantManagedHome)
				require.Contains(t, execStep, wantGen)
				require.Less(t, strings.Index(execStep, "set -o pipefail"), strings.Index(execStep, wantGen))
				require.Less(t, strings.Index(execStep, wantGen), strings.Index(execStep, "stage_threat_detection_runtime.cjs"))
				if tc.wantArcStage {
					require.Less(t, strings.Index(execStep, wantGen), strings.Index(execStep, `stage_threat_detection_arc_dind.sh" stage`))
				}

				hostInstall := fmt.Sprintf(`install -m 600 %q "${RUNNER_TEMP}/gh-aw/mcp-config/models.json" || exit 1`, tc.wantManagedHome+"/models.json")
				candidateCopy := `cp "${RUNNER_TEMP}/gh-aw/mcp-config/models.json" "$CODEX_HOME/models.json"`
				if tc.wantCandidateCopy {
					require.Contains(t, execStep, hostInstall)
					require.Contains(t, execStep, candidateCopy)
					t.Run("sandbox does not launch without the catalog", func(t *testing.T) {
						bash, err := exec.LookPath("bash")
						if err != nil {
							t.Skip("bash is required to run the compiled sandbox command")
						}
						const homeExport = `export CODEX_HOME=`
						_, afterHomeExport, found := strings.Cut(execStep, homeExport)
						require.True(t, found)
						setup, _, found := strings.Cut(afterHomeExport, `"${RUNNER_TEMP}/gh-aw/threat-detection-runtime/node"`)
						require.True(t, found)
						run := func() ([]byte, error) {
							cmd := exec.Command(bash, "-c", homeExport+setup+`cat "$CODEX_HOME/models.json"; printf '\ndetector launched'`)
							cmd.Env = append(os.Environ(), "RUNNER_TEMP="+tmpDir, "RUNNER_TOOL_CACHE="+tmpDir)
							return cmd.CombinedOutput()
						}
						stageDir := filepath.Join(tmpDir, "gh-aw", "mcp-config")
						require.NoError(t, os.MkdirAll(stageDir, 0o700))
						require.NoError(t, os.WriteFile(filepath.Join(stageDir, "config.toml"), nil, 0o600))

						output, err := run()
						require.ErrorAs(t, err, new(*exec.ExitError))
						require.NotContains(t, string(output), "detector launched")

						const catalog = `{"models":[]}`
						require.NoError(t, os.WriteFile(filepath.Join(stageDir, "models.json"), []byte(catalog), 0o600))
						output, err = run()
						require.NoError(t, err, "%s", output)
						gotCatalog, launched := strings.CutSuffix(string(output), "\ndetector launched")
						require.True(t, launched, "%s", output)
						require.JSONEq(t, catalog, gotCatalog)
					})
				} else {
					require.NotContains(t, execStep, hostInstall)
					require.NotContains(t, execStep, candidateCopy)
				}
			})
		}
	})

	t.Run("catalog failure honors warn and strict modes", func(t *testing.T) {
		for _, tc := range []struct {
			name            string
			continueOnError bool
			wantConclusion  string
		}{
			{name: "warn mode", continueOnError: true, wantConclusion: "GH_AW_DETECTION_CONTINUE_ON_ERROR: \"true\""},
			{name: "strict mode", continueOnError: false, wantConclusion: "GH_AW_DETECTION_CONTINUE_ON_ERROR: \"false\""},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tmpDir := testutil.TempDir(t, "codex-detection-warn-mode-*")
				workflowPath := filepath.Join(tmpDir, "workflow.md")
				content := fmt.Sprintf(`---
on: workflow_dispatch
engine:
  id: codex
  model-provider: github
model: auto
permissions:
  copilot-requests: write
safe-outputs:
  create-issue:
  threat-detection:
    continue-on-error: %t
---
Analyze outputs.
`, tc.continueOnError)
				require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o600))
				require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
				compiled, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
				require.NoError(t, err)

				detection := extractJobSection(string(compiled), "detection")
				_, afterExec, found := strings.Cut(detection, "- name: "+constants.ThreatDetectionExecutionStepName+"\n")
				require.True(t, found)
				execStep, _, _ := strings.Cut(afterExec, "\n      - name: ")
				require.Contains(t, execStep, "continue-on-error: true")
				require.Contains(t, execStep, "--direct-tools || exit 1")
				require.Less(t, strings.Index(execStep, "--direct-tools || exit 1"), strings.Index(execStep, "run_awf_with_startup_retries.sh"))
				require.Contains(t, detection, tc.wantConclusion)
			})
		}
	})

	t.Run("non-Copilot providers stay unchanged", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			data *WorkflowData
		}{
			{
				name: "native OpenAI",
				data: &WorkflowData{
					EngineConfig: &EngineConfig{ID: "codex"},
					SafeOutputs:  &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				},
			},
			{
				name: "Azure OIDC",
				data: &WorkflowData{
					EngineConfig: &EngineConfig{
						ID: "codex",
						Auth: &EngineAuthConfig{
							Type: "github-oidc", Provider: "azure",
							AzureTenantID: "tenant", AzureClientID: "client",
						},
					},
					SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				},
			},
			{
				name: "OpenAI WIF",
				data: &WorkflowData{
					EngineConfig: &EngineConfig{
						ID: "codex",
						Auth: &EngineAuthConfig{
							Type: "github-oidc", Provider: "openai",
							OpenAIIdentityProviderID: "idp-1", ServiceAccountID: "sa-1", Audience: "https://api.openai.com",
						},
					},
					SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				compiler := NewCompiler()
				prepare := strings.Join(compiler.buildPrepareDetectionEngineConfigForExternalDetectorStep(tc.data), "")
				execStep := strings.Join(compiler.buildExternalDetectorExecutionStep(tc.data), "")
				for _, forbidden := range []string{"--direct-tools", "models.json", "model_catalog_json", "[features]", "code_mode"} {
					require.NotContains(t, prepare, forbidden)
				}
				for _, forbidden := range []string{"--direct-tools", "mcp-config/models.json", "$CODEX_HOME/models.json", "model_catalog_json", "code_mode"} {
					require.NotContains(t, execStep, forbidden)
				}
			})
		}
	})
}

// TestExternalDetectorCodexConfigUsesOpenAIProxyPort verifies that the detection
// config.toml pins Codex to an ingress that speaks the OpenAI Responses wire API.
// Pointing it at the Anthropic ingress (port 10001) makes every detection request
// fail with 403 "Credentials for Anthropic (port 10001) are not configured", so the
// engine never produces a verdict and the detection job fails with ERR_SYSTEM.
func TestExternalDetectorCodexConfigUsesOpenAIProxyPort(t *testing.T) {
	tests := []struct {
		name       string
		engineYAML string
		wantError  string
	}{
		{
			name:       "default provider",
			engineYAML: "engine:\n  id: codex\n",
		},
		{
			name:       "anthropic provider override",
			engineYAML: "engine:\n  id: codex\n  model-provider: anthropic\n",
			wantError:  "Responses-compatible",
		},
	}

	openAIBaseURL := "http://" + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CodexLLMGatewayPort))
	anthropicHostPort := net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.ClaudeLLMGatewayPort))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			tmpDir := testutil.TempDir(t, "test-external-detector-codex-port-*")
			workflowPath := filepath.Join(tmpDir, "test-codex-port.md")

			workflowContent := `---
on: push
` + tt.engineYAML + `safe-outputs:
  create-issue:
features:
  gh-aw-detection: true
---
Test workflow`

			if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
				t.Fatalf("Failed to write workflow file: %v", err)
			}
			if err := compiler.CompileWorkflow(workflowPath); tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("Expected unsupported provider error containing %q, got %v", tt.wantError, err)
				}
				return
			} else if err != nil {
				t.Fatalf("Failed to compile workflow: %v", err)
			}

			result, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowPath))
			if err != nil {
				t.Fatalf("Failed to read compiled workflow: %v", err)
			}

			detectionSection := extractJobSection(string(result), "detection")
			if detectionSection == "" {
				t.Fatal("Detection job not found in compiled workflow")
			}

			for _, key := range []string{"base_url", "api_base"} {
				expected := key + ` = "` + openAIBaseURL + `"`
				if !strings.Contains(detectionSection, expected) {
					t.Errorf("Codex detection config must set %s to the OpenAI ingress (%s)", key, openAIBaseURL)
				}
			}
			expectedWSS := `wss_base = "ws://` + net.JoinHostPort(constants.AWFAPIProxyContainerIP, strconv.Itoa(constants.CodexLLMGatewayPort)) + `"`
			if !strings.Contains(detectionSection, expectedWSS) {
				t.Errorf("Codex detection config must set wss_base to the OpenAI ingress (%s)", expectedWSS)
			}
			if strings.Contains(detectionSection, `base_url = "http://`+anthropicHostPort+`"`) {
				t.Errorf("Codex detection config must never point at the Anthropic ingress (%s)", anthropicHostPort)
			}
			if !strings.Contains(detectionSection, `CODEX_API_KEY: ${{ secrets.CODEX_API_KEY || secrets.OPENAI_API_KEY }}`) {
				t.Error("Codex detection execution must use the OpenAI credential expression")
			}
			if strings.Contains(detectionSection, `CODEX_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}`) {
				t.Error("Codex detection execution must never use the Anthropic credential expression")
			}
		})
	}
}

// TestExternalDetectorCodexConfigModelProviderAtRoot verifies that the top-level
// model_provider selector is emitted before any TOML table header ([history],
// [model_providers.*]). If it appears after [history], TOML parses it as
// history.model_provider, which Codex ignores, causing it to fall back to the
// default openai provider and bypass the AWF api-proxy sidecar (401 Unauthorized).
func TestExternalDetectorCodexConfigModelProviderAtRoot(t *testing.T) {
	for _, tc := range []struct {
		name             string
		modelCatalogPath string
	}{
		{name: "without model catalog"},
		{name: "with Copilot direct-tool catalog", modelCatalogPath: "/home/runner/work/_temp/gh-aw/threat-detection-candidate/codex-home/models.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := buildExternalDetectorCodexConfig("http://172.30.0.30:10000", "ws://172.30.0.30:10000", false, tc.modelCatalogPath)

			// Strip any leading whitespace from each line so the config reads as plain
			// TOML regardless of the exact indentation used in the source template.
			var trimmedLines []string
			for line := range strings.SplitSeq(config, "\n") {
				trimmedLines = append(trimmedLines, strings.TrimLeft(line, " \t"))
			}
			rawTOML := strings.Join(trimmedLines, "\n")

			var parsed map[string]any
			require.NoError(t, toml.Unmarshal([]byte(rawTOML), &parsed))
			require.Equal(t, codexOpenAIProxyProviderID, parsed["model_provider"])
			history, ok := parsed["history"].(map[string]any)
			require.True(t, ok, "expected [history] table")
			require.Equal(t, "none", history["persistence"])
			require.NotContains(t, history, "model_provider")

			if tc.modelCatalogPath == "" {
				require.NotContains(t, parsed, "model_catalog_json")
				require.NotContains(t, parsed, "features")
			} else {
				require.Equal(t, tc.modelCatalogPath, parsed["model_catalog_json"])
				features, ok := parsed["features"].(map[string]any)
				require.True(t, ok, "expected [features] table")
				require.Equal(t, false, features["code_mode"])
				require.Equal(t, false, features["code_mode_only"])
				require.Equal(t, false, features["plugins"])
				require.Equal(t, true, features["shell_tool"])
			}
		})
	}
}

// TestExternalDetectorCodexFirewallDomains verifies that the Codex external detection
// path uses proxy inference without inheriting direct vendor access.
func TestExternalDetectorCodexFirewallDomains(t *testing.T) {
	for _, tt := range []struct {
		name, provider string
		vendorOptIn    bool
	}{
		{name: "OpenAI transport", provider: "openai"},
		{name: "GitHub transport", provider: "github"},
		{name: "explicit vendor opt-in", provider: "openai", vendorOptIn: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := NewCompiler()

			tmpDir := testutil.TempDir(t, "test-external-detector-codex-fw-*")
			workflowPath := filepath.Join(tmpDir, "test-codex-fw.md")

			network := ""
			if tt.vendorOptIn {
				network = "network:\n  allowed: [codex-vendor]\n"
			}
			workflowContent := fmt.Sprintf(`---
on: push
engine:
  id: codex
  model-provider: %s
%spermissions:
  contents: read
  copilot-requests: write
safe-outputs:
  create-issue:
  threat-detection:
    engine:
      id: codex
      model-provider: %s
features:
  gh-aw-detection: true
tools:
  github:
    mode: gh-proxy
---
Test workflow`, tt.provider, network, tt.provider)

			if err := os.WriteFile(workflowPath, []byte(workflowContent), 0644); err != nil {
				t.Fatalf("Failed to write workflow file: %v", err)
			}

			if err := compiler.CompileWorkflow(workflowPath); err != nil {
				t.Fatalf("Failed to compile workflow: %v", err)
			}

			lockFile := stringutil.MarkdownToLockFile(workflowPath)
			result, err := os.ReadFile(lockFile)
			if err != nil {
				t.Fatalf("Failed to read compiled workflow: %v", err)
			}

			detectionSection := extractJobSection(string(result), "detection")
			if detectionSection == "" {
				t.Fatal("Detection job not found in compiled workflow")
			}

			allowDomainsLine := ""
			for line := range strings.SplitSeq(detectionSection, "\n") {
				if strings.Contains(line, "allowDomains") {
					allowDomainsLine = line
					break
				}
			}
			if allowDomainsLine == "" {
				t.Fatal("Detection job AWF config must include network.allowDomains")
			}
			allowDomainsLine = strings.ReplaceAll(allowDomainsLine, `\"`, `"`)

			// Assert against the specific AWF allowDomains JSON line to avoid false positives
			// from unrelated occurrences elsewhere in the rendered detection job.
			for _, domain := range []string{"github.com", "api.github.com", "host.docker.internal"} {
				if !strings.Contains(allowDomainsLine, strconv.Quote(domain)) {
					t.Errorf("Codex external detector AWF allowDomains must include %q", domain)
				}
			}
			for _, domain := range []string{"openai.com", "chatgpt.com"} {
				if strings.Contains(allowDomainsLine, strconv.Quote(domain)) {
					t.Errorf("Codex external detector must not allow vendor parent %q", domain)
				}
			}
			if got := strings.Contains(allowDomainsLine, strconv.Quote("api.openai.com")); got {
				t.Errorf("OpenAI API transport allowed=%t for provider %q", got, tt.provider)
			}
			if tt.provider == "github" && strings.Contains(allowDomainsLine, strconv.Quote("api.githubcopilot.com")) {
				t.Error("GitHub-hosted detector must not grant direct Copilot API egress")
			}
			for _, domain := range []string{"auth.openai.com", "ab.chatgpt.com"} {
				if got := strings.Contains(allowDomainsLine, strconv.Quote(domain)); got {
					t.Errorf("detector must not allow vendor host %q", domain)
				}
			}
			if tt.vendorOptIn {
				agentSection := extractJobSection(string(result), "agent")
				agentDomains := firewallDomainRules(t, agentSection, "allowDomains")
				for _, domain := range []string{"auth.openai.com", "ab.chatgpt.com"} {
					if !slices.Contains(agentDomains, domain) {
						t.Errorf("compiled agent network.allowed codex-vendor must allow %q, got %v", domain, agentDomains)
					}
				}
				for _, domain := range []string{"openai.com", "chatgpt.com", "codex-vendor"} {
					if slices.Contains(agentDomains, domain) {
						t.Errorf("compiled agent firewall must not contain %q", domain)
					}
				}
			}
		})
	}
}

func TestCompiledCopilotDetectionDoesNotInheritNpmRegistry(t *testing.T) {
	for _, optIn := range []bool{false, true} {
		t.Run(fmt.Sprintf("opt-in=%t", optIn), func(t *testing.T) {
			network := "  allowed: []\n"
			if optIn {
				network = "  allowed: [node]\n  blocked: [npmjs.org]\n"
			}
			content := fmt.Sprintf(`---
on: push
engine: copilot
network:
%spermissions:
  contents: read
  copilot-requests: write
safe-outputs:
  create-issue:
features:
  gh-aw-detection: false
---
Test workflow
`, network)
			path := filepath.Join(testutil.TempDir(t, "detection-registry-*"), "test.md")
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			if err := NewCompiler().CompileWorkflow(path); err != nil {
				t.Fatal(err)
			}
			lock, err := os.ReadFile(stringutil.MarkdownToLockFile(path))
			if err != nil {
				t.Fatal(err)
			}
			job := extractJobSection(string(lock), "detection")
			if job == "" {
				t.Fatal("missing detection job")
			}
			var rules []string
			if strings.Contains(job, "allowDomains") {
				rules = firewallDomainRules(t, job, "allowDomains")
			}
			allowed := false
			for _, rule := range rules {
				allowed = allowed || awfDomainAllowsHost(rule, "registry.npmjs.org")
			}
			if allowed {
				t.Fatalf("inline detector must not inherit registry access; rules: %v", rules)
			}
			if optIn && !slices.Contains(firewallDomainRules(t, job, "blockDomains"), "npmjs.org") {
				t.Fatal("expected registry parent block in detection AWF config")
			}
		})
	}
}

func TestCompiledExternalCopilotDetectionDoesNotInheritNpmRegistryOptIn(t *testing.T) {
	content := `---
on: push
engine: copilot
network:
  allowed: [node]
permissions:
  contents: read
  copilot-requests: write
safe-outputs:
  create-issue:
features:
  gh-aw-detection: true
---
Test workflow
`
	path := filepath.Join(testutil.TempDir(t, "external-detection-registry-*"), "test.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := NewCompiler().CompileWorkflow(path); err != nil {
		t.Fatal(err)
	}
	lock, err := os.ReadFile(stringutil.MarkdownToLockFile(path))
	if err != nil {
		t.Fatal(err)
	}
	job := extractJobSection(string(lock), "detection")
	if job == "" {
		t.Fatal("missing external detection job")
	}
	if strings.Contains(job, "registry.npm.org") {
		t.Fatal("external detection must not inherit the node registry opt-in")
	}
}

func TestCommittedDefaultCopilotDetectionLockfileDoesNotAllowNpmRegistry(t *testing.T) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	lock, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "smoke-copilot-small.lock.yml"))
	if err != nil {
		t.Fatal(err)
	}
	job := extractJobSection(string(lock), "detection")
	if job == "" {
		t.Fatal("missing committed detection job")
	}
	rules := firewallDomainRules(t, job, "allowDomains")
	for _, rule := range rules {
		if awfDomainAllowsHost(rule, "registry.npmjs.org") {
			t.Fatalf("committed default-network detection job allows registry.npmjs.org: %v", rules)
		}
	}
}

// TestDetectionAndEvalsSidecarOutputUnchanged pins the sidecar-related output for
// detection and evals runs. These runs have no MCP sidecars, so the MCP gateway
// host and DIFC/CLI proxy host must stay on the non-isolated values even though
// the LLM gateway URL follows the AWF topology. Detector egress remains restricted.
func TestStandaloneCLIProxyStep(t *testing.T) {
	data := &WorkflowData{Tools: NewTools(map[string]any{"github": map[string]any{"mode": "cli"}})}
	gotStep := NewCompiler().buildStartCliProxyStepYAML(data)
	wantStep := `      - name: Start CLI Proxy
        env:
          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
          GITHUB_SERVER_URL: ${{ github.server_url }}
          GITHUB_API_URL: ${{ github.api_url }}
          GH_HOST: ${{ env.GH_HOST }}
          GITHUB_HOST: ${{ env.GITHUB_HOST }}
          GITHUB_ENTERPRISE_HOST: ${{ env.GITHUB_ENTERPRISE_HOST }}
          GITHUB_GRAPHQL_URL: ${{ env.GITHUB_GRAPHQL_URL }}
          GITHUB_COPILOT_BASE_URL: ${{ env.GITHUB_COPILOT_BASE_URL }}
          CLI_PROXY_POLICY: '{"allow-only":{"repos":"${{ steps.determine-automatic-lockdown.outputs.repos }}","min-integrity":"${{ steps.determine-automatic-lockdown.outputs.min_integrity }}"}}'
          CLI_PROXY_IMAGE: '` + resolveProxyContainerImage(data.Slices.Sandbox.MCP, data) + `'
        run: |
          bash "${RUNNER_TEMP}/gh-aw/actions/start_cli_proxy.sh"
`
	if gotStep != wantStep {
		t.Errorf("CLI proxy step changed.\ngot:\n%s\nwant:\n%s", gotStep, wantStep)
	}
}

func TestDetectionAndEvalsSidecarOutputUnchanged(t *testing.T) {
	cliTools := func() map[string]any { return map[string]any{"github": map[string]any{"mode": "cli"}} }
	detectionData := newDetectionBase(&WorkflowData{EngineConfig: &EngineConfig{ID: "copilot"}}, "claude", actionPinServices{})
	detectionData.Tools = NewTools(cliTools())
	evalsData := testRun(runPhaseEvals, &WorkflowData{
		EngineConfig: &EngineConfig{ID: "claude"},
		Tools:        NewTools(cliTools()),
		Slices:       FeatureSlices{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Type: SandboxTypeAWF}}},
	})

	for _, tt := range []struct {
		name string
		data *EngineRun
	}{
		{name: "detection", data: detectionData},
		{name: "evals", data: evalsData},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if isAWFNetworkIsolationEnabled(tt.data) {
				t.Fatal("detection and evals runs must not attach sidecars to the isolated topology")
			}

			_, domain, _, _, _ := resolveMCPGatewayValues(tt.data, &sandbox.MCPConfig{})
			if domain != "host.docker.internal" {
				t.Errorf("MCP gateway domain = %q, want %q", domain, "host.docker.internal")
			}

			gotArgs := appendCliProxyArgs(AWFCommandConfig{Run: tt.data}, nil, nil)
			wantArgs := []string{"--difc-proxy-host", "host.docker.internal:18443", "--difc-proxy-ca-cert", constants.TmpDIFCProxyTLSCACert}
			if !slices.Equal(gotArgs, wantArgs) {
				t.Errorf("CLI proxy args = %q, want %q", gotArgs, wantArgs)
			}

			configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
				EngineName:     "claude",
				Run:            tt.data,
				AllowedDomains: "api.github.com,example.com",
			})
			if err != nil {
				t.Fatal(err)
			}
			var config map[string]json.RawMessage
			if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
				t.Fatal(err)
			}
			if got, want := string(config["network"]), `{"allowDomains":["api.github.com","example.com"]}`; got != want {
				t.Errorf("awf-config network section = %s, want %s", got, want)
			}
		})
	}

	// Compiled jobs shaped like the affected locks must carry no sidecar topology.
	_, evalsJob := compileClaudeEvalsWorkflow(t, "engine:\n  id: claude\n  model-provider: github\n")
	compiledJobs := map[string]string{
		"inline detection":   compileClaudeOnCopilotDetectionWorkflow(t, false),
		"external detection": compileClaudeOnCopilotDetectionWorkflow(t, true),
	}
	if strings.Contains(evalsJob, "awf-config.json") || strings.Contains(evalsJob, "api-proxy") {
		t.Error("evals must call the controlled endpoint directly without AWF")
	}
	for name, job := range compiledJobs {
		if !strings.Contains(job, `awf-config.json`) {
			t.Errorf("%s job must write an awf-config.json", name)
		}
		// An explicit empty allow-list enforces the detector policy without
		// attaching MCP sidecars or changing their network topology.
		if rules := firewallDomainRules(t, job, "allowDomains"); len(rules) != 0 {
			t.Errorf("%s must retain an empty detector allow-list, got %v", name, rules)
		}
		for _, forbidden := range []string{"--network-isolation", "GH_AW_NETWORK_ISOLATION", "MCP_GATEWAY_DOMAIN", "awmg-mcpg", "awmg-cli-proxy", "topologyAttach"} {
			if strings.Contains(job, forbidden) {
				t.Errorf("%s job must not contain %q", name, forbidden)
			}
		}
	}
}
