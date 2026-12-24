package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var engineOutputLog = logger.New("workflow:engine_output")

// RedactedURLsLogPath is the path where redacted URL domains are logged during sanitization
const RedactedURLsLogPath = "/tmp/gh-aw/redacted-urls.log"

// AgentStepSummaryPath is the path used as GITHUB_STEP_SUMMARY inside the agent sandbox.
// The agent writes its step summary content to this file, which is then appended to the
// real $GITHUB_STEP_SUMMARY after secret redaction.
const AgentStepSummaryPath = "/tmp/gh-aw/agent-step-summary.md"

// AgentCLIStartMsPath is the path where the epoch-millisecond timestamp of the
// "Execute Agent CLI" step start is written on the host (before the AWF container
// launches). It is read by sendJobConclusionSpan to set the start time of the
// dedicated agent span (invoke_agent <workflow>, or gh-aw.<job>.agent with gen_ai_compat), excluding pre-agent overhead such as the
// workspace audit and CLI proxy startup.
const AgentCLIStartMsPath = "/tmp/gh-aw/agent_cli_start_ms.txt"

// Files under /tmp/gh-aw/ stay available for the unified artifact upload.
func generateCleanupStep(outputFiles []string) (actions.RunStep, bool) {
	var script strings.Builder
	var values launchValues
	for _, file := range outputFiles {
		if !strings.HasPrefix(file, constants.TmpGhAwDirSlash) {
			if strings.Contains(file, "${{") {
				file = values.argument(file)
			}
			script.WriteString("rm -fr " + file + "\n")
		}
	}
	if script.Len() == 0 {
		engineOutputLog.Print("No workspace files to clean up")
		return actions.RunStep{}, false
	}
	step := actions.RunStep{Run: script.String()}
	for _, binding := range values.bindings {
		step.SetEnv(binding.key, actions.Literal(binding.value))
	}
	step.Name = "Clean up engine output files"
	return step, true
}

// getEngineArtifactPaths returns the file paths declared by the engine that should be
// included in the unified agent artifact. The redacted URLs log is always appended.
// Returns nil if the engine declares no output files.
func getEngineArtifactPaths(engine CodingAgentEngine) []string {
	outputFiles := engine.GetDeclaredOutputFiles()
	if len(outputFiles) == 0 {
		return nil
	}
	// Always include the redacted URLs log alongside engine output files.
	// This file is created during content sanitization when URLs were redacted.
	outputFiles = append(outputFiles, RedactedURLsLogPath)
	return outputFiles
}
