package workflow

import (
	"fmt"
	"maps"
	"path"

	"github.com/github/gh-aw/pkg/constants"
)

func (e *AgyEngine) GetExecutionSteps(workflowData *EngineRun, logFile string) []GitHubActionStep {
	return e.prepareExecution(workflowData, logFile, actionPinServices{}).steps(nil)
}

func (e *AgyEngine) prepareExecution(workflowData *EngineRun, logFile string, pins actionPinServices) engineExecution {
	pins.launch = newLaunchValues(workflowData)
	firewallEnabled := runFirewallEnabled(workflowData)
	commandName := "agy"
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Command != "" {
		commandName = workflowData.EngineConfig().Command
	}
	engineCommand := fmt.Sprintf("%s %s %s", nodeRuntimeResolutionCommand,
		path.Join(SetupActionDestinationShell, e.GetHarnessScriptName()), shellEscapeArg(commandName))
	command := e.buildExecutionCommand(workflowData, logFile, engineCommand, firewallEnabled, pins)
	return engineExecution{
		values:  pins.launch,
		header:  executionHeader(workflowData, "Execute experimental Agy CLI", ""),
		command: wrapAgentExecutionCommand(command),
		env:     e.executionBindings(workflowData, pins),
	}
}

func (e *AgyEngine) executionBindings(data *EngineRun, _ actionPinServices) map[string]string {
	return filteredExecutionEnv(data, e.buildExecutionEnv(data, runFirewallEnabled(data)), e.GetRequiredSecretNames(data))
}

func (e *AgyEngine) buildExecutionCommand(workflowData *EngineRun, logFile, engineCommand string, firewallEnabled bool, pins actionPinServices) string {
	if !firewallEnabled {
		engineCommand = simpleLaunchArgs(engineCommand, pins.launch.bind)
		return fmt.Sprintf("set -o pipefail\nexport no_proxy=\"${NO_PROXY:-}\"\nprintf '%%s' \"$(date +%%s%%3N)\" > %s\ntouch %s\n%s 2>&1 | tee -a %s",
			AgentCLIStartMsPath, AgentStepSummaryPath, engineCommand, logFile)
	}
	engineCommand = fmt.Sprintf("export no_proxy=\"${NO_PROXY:-}\" && %s && %s", GetNpmBinPathSetup(), engineCommand)
	if cliPath := GetMicroVMNpmCLIPathSetup(workflowData); cliPath != "" {
		engineCommand = fmt.Sprintf("%s && %s", cliPath, engineCommand)
	}
	if cliPath := mcpCLIPathSetup(workflowData, false); cliPath != "" {
		engineCommand = fmt.Sprintf("%s && %s", cliPath, engineCommand)
	}
	allowedDomains := e.allowedDomains(workflowData)
	return BuildAWFCommand(AWFCommandConfig{
		EngineName:         e.GetID(),
		EngineCommand:      engineCommand,
		LogFile:            logFile,
		Run:                workflowData,
		UsesTTY:            false,
		PathSetup:          "touch " + AgentStepSummaryPath,
		AllowedDomains:     allowedDomains,
		ExcludeEnvVarNames: ComputeAWFExcludeEnvVarNamesForRun(workflowData, e.GetRequiredSecretNames(workflowData)),
		actionPins:         pins,
	})
}

func (e *AgyEngine) allowedDomains(workflowData *EngineRun) string {
	allowedDomains := mergeDomainsWithNetworkToolsAndRuntimes(AgyDefaultDomains, new(workflowData.Network()), workflowData.EngineVisibleTools(), workflowData.Runtimes().Merged)
	return mergeAPITargetDomains(allowedDomains, explicitGeminiAPITargetHost(workflowData, e.GetID()))
}

func (e *AgyEngine) buildExecutionEnv(workflowData *EngineRun, firewallEnabled bool) map[string]string {
	env := map[string]string{
		"GH_AW_PROMPT":          constants.AwPromptsFile,
		"GITHUB_WORKSPACE":      "${{ github.workspace }}",
		"GITHUB_STEP_SUMMARY":   AgentStepSummaryPath,
		"GH_AW_TIMEOUT_MINUTES": resolveStepTimeoutValue(workflowData.TimeoutMinutes()),
		"NO_PROXY":              constants.AWFNoProxyHosts,
		"RUNNER_TEMP":           "${{ runner.temp }}",
		"GH_AW_AGY_MODEL":       constants.AgyDefaultModel,
		"GH_AW_ENGINE_VERSION":  string(constants.DefaultAgyVersion),
		"GEMINI_API_KEY":        "${{ secrets.GEMINI_API_KEY }}",
	}
	if firewallEnabled {
		env["AWF_REFLECT_ENABLED"] = "1"
	}
	if hasRunMCPServers(workflowData) {
		env["GH_AW_MCP_CONFIG"] = "${{ github.workspace }}/.agents/mcp_config.json"
	}
	injectWorkflowCallNetworkAllowedEnv(env, workflowData)
	maps.Copy(env, workflowData.SafeOutputEnv())
	applyDefaultMaxAICreditsEnvToMap(env, workflowData)
	applyAWFRuntimeAgentTimeoutEnvToMap(env, workflowData)
	applyTraceContextEnvToMap(env)
	applyOptionalEngineToolTimeouts(env, workflowData)
	applyEngineMaxTurnsEnv(env, workflowData)
	applyEngineVersionEnv(env, workflowData)
	applyEngineAndAgentEnv(env, workflowData, agyLog)
	applyModelAliasesEnv(env, workflowData)
	applyDurableExecutionEnv(env, workflowData)
	if workflowData.Model() != "" {
		env[e.GetModelEnvVarName()] = workflowData.Model()
	}
	return env
}
