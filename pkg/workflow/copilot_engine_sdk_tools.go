package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const copilotSDKToolConfigVersion = 1

type copilotSDKToolCapabilities struct {
	Bash             bool `json:"bash"`
	Edit             bool `json:"edit"`
	WebFetch         bool `json:"webFetch"`
	WebSearch        bool `json:"webSearch"`
	DynamicWorkflows bool `json:"dynamicWorkflows"`
	MCP              bool `json:"mcp"`
	CLIProxy         bool `json:"cliProxy"`
}

type copilotSDKPermissionConfig struct {
	AllowedTools []string `json:"allowedTools"`
	AllowAllURLs bool     `json:"allowAllUrls,omitempty"`
}

type copilotSDKToolConfig struct {
	Version                 int                        `json:"version"`
	Capabilities            copilotSDKToolCapabilities `json:"capabilities"`
	Permissions             copilotSDKPermissionConfig `json:"permissions"`
	MaxToolCalls            string                     `json:"maxToolCalls,omitempty"`
	ExplicitlyDisabledTools []string                   `json:"explicitlyDisabledTools,omitempty"`
}

func isCopilotSDKMode(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.EngineConfig() != nil && workflowData.EngineConfig().CopilotSDK
}

func isCopilotToolValueEnabled(tools map[string]any, name string) bool {
	value, exists := tools[name]
	if !exists {
		return false
	}
	if enabled, ok := value.(bool); ok {
		return enabled
	}
	return true
}

func isCopilotEditToolEnabled(tools map[string]any, workflowData *EngineRun) bool {
	if workflowData != nil {
		// ExplicitlyDisabledTools is captured before default-tool resolution can
		// remove edit:false. Keep this guard before drive-memory so an author
		// can explicitly refuse write/edit tools even when drive-memory is used.
		if _, explicitlyDisabled := workflowData.EffectiveTools().ExplicitlyDisabledTools["edit"]; explicitlyDisabled {
			return false
		}
	}
	if value, configured := tools["edit"]; configured {
		if enabled, ok := value.(bool); ok {
			return enabled
		}
		return true
	}
	if workflowData != nil && workflowData.Memory().Drive != nil && len(workflowData.Memory().Drive.Drives) > 0 {
		return true
	}
	if workflowData != nil && workflowData.Tools() != nil {
		return workflowData.Tools().Edit != nil
	}
	return false
}

func validateCopilotSDKEngineArgs(workflowData *WorkflowData) error {
	if !isCopilotSDKMode(workflowData) {
		return nil
	}
	allowAll, deny := builtinCopilotSDKURLFlags(workflowData.Engine)
	if allowAll && deny {
		return errors.New("engine.args cannot combine --allow-all-urls with --deny-url in Copilot SDK mode; remove --allow-all-urls to preserve URL denials")
	}
	for _, arg := range workflowData.Engine.Args {
		flag, _, hasValue := strings.Cut(arg, "=")
		if workflowData.Engine.Driver == "" && flag == "--allow-all-urls" && hasValue {
			return errors.New("engine.args does not support --allow-all-urls=<value> in the built-in Copilot SDK driver; use the literal --allow-all-urls flag")
		}
		switch flag {
		case "--allow-tool", "--allow-all-tools", "--deny-tool", "--available-tools", "--excluded-tools", "--allow-all", "--yolo":
			return fmt.Errorf("engine.args cannot override Copilot SDK tool permissions with %q; configure workflow tools instead", flag)
		}
	}
	if workflowData.Engine.Driver == "" {
		run := NewMainEngineRun(workflowData)
		args, toolArgs := NewCopilotEngine().buildCopilotArgs(run)
		for i, arg := range args {
			if strings.Contains(arg, "${{") {
				input := fmt.Sprintf("generated argument %d (check tool and memory settings)", i)
				example := `tools: {bash: ["curl:*"]}`
				if i >= len(args)-len(workflowData.Engine.Args) {
					input = fmt.Sprintf("engine.args[%d]", i-(len(args)-len(workflowData.Engine.Args)))
					example = `engine.args: ["--no-custom-instructions"]`
				} else if i > 0 && args[i-1] == "--agent" {
					input = "engine.agent"
					example = "engine.agent: reviewer"
				} else if strings.HasPrefix(arg, "shell(") {
					input = fmt.Sprintf("generated argument %d (check tools.bash and CLI proxy commands)", i)
				}
				return fmt.Errorf("actions expressions in built-in Copilot SDK sidecar arguments are not supported: %s; use a literal, for example %s", input, example)
			}
		}
		if strings.Contains(buildCopilotSDKToolConfigJSON(run, toolArgs), "${{") {
			input := "tool settings"
			example := `tools: {bash: ["curl:*"]}`
			if strings.Contains(run.Budgets().MaxToolCalls, "${{") {
				input = "max-tool-calls"
				example = "max-tool-calls: 100"
			}
			return fmt.Errorf("actions expressions in built-in Copilot SDK tool configuration are not supported: %s; use a literal, for example %s", input, example)
		}
	}
	return nil
}

func builtinCopilotSDKURLFlags(engine *EngineConfig) (allowAll, deny bool) {
	if engine == nil || engine.Driver != "" {
		return false, false
	}
	for _, arg := range engine.Args {
		flag, _, hasValue := strings.Cut(arg, "=")
		switch {
		case arg == "--":
			return allowAll, deny
		case flag == "--allow-all-urls" && !hasValue:
			allowAll = true
		case flag == "--deny-url":
			deny = true
		}
	}
	return allowAll, deny
}

// validateCopilotSDKModelCatalog rejects engine.copilot-sdk with engine.model-catalog: false:
// SDK startup resolves its provider and model from the live catalogue.
func validateCopilotSDKModelCatalog(workflowData *WorkflowData) error {
	if !isCopilotSDKMode(workflowData) || !workflowData.Engine.ModelCatalogDisabled {
		return nil
	}
	return NewValidationError("engine.copilot-sdk", "true", "Copilot SDK mode resolves its provider and model from the live model catalogue, which engine.model-catalog: false disables",
		"Use Copilot CLI mode by removing engine.copilot-sdk, or remove engine.model-catalog: false.")
}

func isCopilotBashToolEnabled(tools map[string]any) bool {
	value, exists := tools["bash"]
	if !exists {
		return false
	}
	switch bash := value.(type) {
	case bool:
		return bash
	case []any:
		return len(bash) > 0
	default:
		return true
	}
}

func hasCopilotSDKMCPTools(workflowData *EngineRun, tools map[string]any) bool {
	if workflowData.SafeOutputsEnabled() || workflowData.MCPScripts().Enabled() || usesWebFetchMCPForEngine(NewCopilotEngine(), workflowData) {
		return true
	}
	if workflowData.EffectiveTools().LSP.MCPEnabled() {
		return true
	}
	for name, value := range tools {
		if !isCopilotToolValueEnabled(tools, name) {
			continue
		}
		switch name {
		case "github":
			// ExplicitlyDisabledTools is captured before default-tool resolution, which can
			// re-add a "github" entry (e.g. for steering issue comments) even when the author
			// explicitly set github: false. Honor the author's explicit refusal here.
			if _, explicitlyDisabled := workflowData.EffectiveTools().ExplicitlyDisabledTools["github"]; explicitlyDisabled {
				continue
			}
			return true
		case "bash", "edit", "web-fetch", "web-search", "playwright", "agentic-workflows", "cli-proxy":
			continue
		}
		if config, ok := value.(map[string]any); ok {
			if hasMCP, _ := hasMCPConfig(config); hasMCP {
				return true
			}
		}
	}
	return false
}

func extractCopilotAllowedTools(args []string) []string {
	allowed := map[string]struct{}{"read": {}}
	expectTool := false
	for _, arg := range args {
		if !expectTool {
			expectTool = arg == "--allow-tool"
			continue
		}
		value := strings.TrimSpace(arg)
		if value != "" && !strings.HasPrefix(value, "--") {
			allowed[value] = struct{}{}
		}
		expectTool = false
	}
	result := make([]string, 0, len(allowed))
	for value := range allowed {
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func buildCopilotSDKToolConfig(workflowData *EngineRun, toolArgs []string) copilotSDKToolConfig {
	if workflowData == nil {
		workflowData = NewMainEngineRun(&WorkflowData{})
	}
	maxToolCalls := workflowData.Budgets().MaxToolCalls
	dynamicWorkflows := dynamicWorkflowsEnabled(NewCopilotEngine(), workflowData.EngineConfig())
	sdkToolArgs := append([]string(nil), toolArgs...)
	if dynamicWorkflows {
		sdkToolArgs = append(sdkToolArgs, "--allow-tool", "workflow")
	}
	tools := workflowData.EngineVisibleTools()
	allowAllURLs, _ := builtinCopilotSDKURLFlags(workflowData.EngineConfig())
	config := copilotSDKToolConfig{
		Version:      copilotSDKToolConfigVersion,
		MaxToolCalls: maxToolCalls,
		Capabilities: copilotSDKToolCapabilities{
			Bash:             !workflowData.EffectiveTools().BashDisabled && isCopilotBashToolEnabled(tools),
			Edit:             isCopilotEditToolEnabled(tools, workflowData),
			WebSearch:        false,
			DynamicWorkflows: dynamicWorkflows,
			MCP:              hasCopilotSDKMCPTools(workflowData, tools),
			CLIProxy:         workflowData.EffectiveTools().CLIProxy,
		},
		Permissions: copilotSDKPermissionConfig{
			AllowedTools: extractCopilotAllowedTools(sdkToolArgs),
			AllowAllURLs: allowAllURLs,
		},
	}
	for name := range workflowData.EffectiveTools().ExplicitlyDisabledTools {
		config.ExplicitlyDisabledTools = append(config.ExplicitlyDisabledTools, name)
	}
	if _, explicitlyDisabled := workflowData.EffectiveTools().ExplicitlyDisabledTools["bash"]; workflowData.EffectiveTools().BashDisabled && !explicitlyDisabled {
		config.ExplicitlyDisabledTools = append(config.ExplicitlyDisabledTools, "bash")
	}
	slices.Sort(config.ExplicitlyDisabledTools)
	return config
}

func buildCopilotSDKToolConfigJSON(workflowData *EngineRun, toolArgs []string) string {
	if !isCopilotSDKMode(workflowData) {
		return ""
	}
	configJSON, err := json.Marshal(buildCopilotSDKToolConfig(workflowData, toolArgs))
	if err != nil {
		panic(fmt.Sprintf("BUG: failed to marshal Copilot SDK tool config: %v", err))
	}
	return string(configJSON)
}
