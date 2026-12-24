package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var mcpSetupScriptsLog = logger.New("workflow:mcp_setup_scripts")

func generateMCPScriptsSetup(result *agentResult, yaml *strings.Builder, mcpScripts *MCPScriptsConfig) error {
	if !mcpScripts.Enabled() {
		mcpSetupScriptsLog.Print("MCP scripts not enabled, skipping setup generation")
		return nil
	}

	// Tool metadata and bodies can contain authored Actions expressions.
	mcpSetupScriptsLog.Printf("Generating MCP scripts setup: tools=%d", len(mcpScripts.Tools))
	var script strings.Builder
	config := actions.RunStep{BlankLineAfter: true}
	config.Name = "Write MCP Scripts Config"
	config.Before = map[string]string{"run": "# runner-guard:ignore RGS-018 -- writes first-party mcp-scripts tools.json manifest and mcp-server.cjs shim generated verbatim from the gh-aw compiler template, not an attacker-controlled dropper."}
	script.WriteString("mkdir -p \"${RUNNER_TEMP}/gh-aw/mcp-scripts/logs\"\n")

	toolsJSON := GenerateMCPScriptsToolsConfig(mcpScripts)
	toolsDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_TOOLS", toolsJSON)
	if err := ValidateHeredocContent(toolsJSON, toolsDelimiter); err != nil {
		return fmt.Errorf("mcp-scripts tools.json: %w", err)
	}
	script.WriteString("cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/tools.json\" << '" + toolsDelimiter + "'\n")
	for line := range strings.SplitSeq(toolsJSON, "\n") {
		script.WriteString("" + line + "\n")
	}
	script.WriteString("" + toolsDelimiter + "\n")

	mcpScriptsMCPServer := GenerateMCPScriptsMCPServerScript(mcpScripts)
	serverDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_SERVER", mcpScriptsMCPServer)
	if err := ValidateHeredocContent(mcpScriptsMCPServer, serverDelimiter); err != nil {
		return fmt.Errorf("mcp-scripts mcp-server.cjs: %w", err)
	}
	script.WriteString("cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/mcp-server.cjs\" << '" + serverDelimiter + "'\n")
	for _, line := range FormatJavaScriptForYAML(mcpScriptsMCPServer) {
		script.WriteString(strings.TrimPrefix(line, "          "))
	}
	script.WriteString("" + serverDelimiter + "\n")
	script.WriteString("chmod +x \"${RUNNER_TEMP}/gh-aw/mcp-scripts/mcp-server.cjs\"\n")
	config.Run = script.String()
	script.Reset()
	mcpScriptToolNames := sliceutil.MapKeys(mcpScripts.Tools)
	slices.Sort(mcpScriptToolNames)
	mcpSetupScriptsLog.Printf("Writing %d MCP script tool file(s)", len(mcpScriptToolNames))
	for _, toolName := range mcpScriptToolNames {
		toolConfig := mcpScripts.Tools[toolName]
		if err := appendMCPScriptToolFile(&script, toolName, toolConfig); err != nil {
			return err
		}
	}
	files := actions.RunStep{Run: script.String(), BlankLineAfter: true}
	files.Name = "Write MCP Scripts Tool Files"
	result.addGenerated(yaml, []actions.Step{actions.WithAuthorText(config), actions.WithAuthorText(files)})
	result.addGenerated(yaml, mcpScriptsServerSteps(mcpScripts))
	return nil
}

func mcpScriptsServerSteps(config *MCPScriptsConfig) []actions.Step {
	setup := actions.RunStep{Run: fmt.Sprintf(`# Generate a secure random API key (360 bits of entropy, 40+ chars)
# Mask immediately to prevent timing vulnerabilities
API_KEY=$(openssl rand -base64 45 | tr -d '/+=')
echo "::add-mask::${API_KEY}"

PORT=%d

# Set outputs for next steps
{
  echo "mcp_scripts_api_key=${API_KEY}"
  echo "mcp_scripts_port=${PORT}"
} >> "$GITHUB_OUTPUT"

echo "MCP Scripts server will run on port ${PORT}"
`, constants.DefaultMCPServerPort)}
	setup.Name = "Generate MCP Scripts Server Config"
	setup.BlankLineAfter = true
	setup.ID = "mcp-scripts-config"
	start := actions.RunStep{Run: `# Environment variables are set above to prevent template injection
export DEBUG
export GH_AW_MCP_SCRIPTS_PORT
export GH_AW_MCP_SCRIPTS_API_KEY

bash "${RUNNER_TEMP}/gh-aw/actions/start_mcp_scripts_server.sh"
`}
	start.Name = "Start MCP Scripts HTTP Server"
	start.BlankLineAfter = true
	start.ID = "mcp-scripts-start"
	start.SetEnv("DEBUG", actions.Literal(mcpDebugEnv))
	start.SetEnv("GH_AW_MCP_SCRIPTS_PORT", actions.Literal("${{ steps.mcp-scripts-config.outputs.mcp_scripts_port }}"))
	start.SetEnv("GH_AW_MCP_SCRIPTS_API_KEY", actions.Literal("${{ steps.mcp-scripts-config.outputs.mcp_scripts_api_key }}"))
	secrets := collectMCPScriptsSecrets(config)
	for _, key := range sliceutil.SortedKeys(secrets) {
		start.SetEnv(key, actions.Literal(secrets[key]))
	}
	return []actions.Step{setup, start}
}

func appendMCPScriptToolFile(script *strings.Builder, toolName string, toolConfig *MCPScriptToolConfig) error {
	if toolConfig.Script != "" {
		mcpSetupScriptsLog.Printf("Appending MCP script tool %q (type=js)", toolName)
		toolScript := GenerateMCPScriptJavaScriptToolScript(toolConfig)
		jsDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_JS_"+strings.ToUpper(toolName), toolScript)
		if err := ValidateHeredocContent(toolScript, jsDelimiter); err != nil {
			return fmt.Errorf("mcp-scripts tool %q (js): %w", toolName, err)
		}
		fmt.Fprintf(script, "cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.cjs\" << '%s'\n", toolName, jsDelimiter)
		for _, line := range FormatJavaScriptForYAML(toolScript) {
			script.WriteString(strings.TrimPrefix(line, "          "))
		}
		fmt.Fprintf(script, "%s\n", jsDelimiter)
		return nil
	}
	if toolConfig.Run != "" {
		mcpSetupScriptsLog.Printf("Appending MCP script tool %q (type=sh)", toolName)
		toolScript := GenerateMCPScriptShellToolScript(toolConfig)
		shDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_SH_"+strings.ToUpper(toolName), toolScript)
		if err := ValidateHeredocContent(toolScript, shDelimiter); err != nil {
			return fmt.Errorf("mcp-scripts tool %q (sh): %w", toolName, err)
		}
		fmt.Fprintf(script, "cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.sh\" << '%s'\n", toolName, shDelimiter)
		for line := range strings.SplitSeq(toolScript, "\n") {
			script.WriteString("" + line + "\n")
		}
		fmt.Fprintf(script, "%s\n", shDelimiter)
		fmt.Fprintf(script, "chmod +x \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.sh\"\n", toolName)
		return nil
	}
	if toolConfig.Py != "" {
		mcpSetupScriptsLog.Printf("Appending MCP script tool %q (type=py)", toolName)
		toolScript := GenerateMCPScriptPythonToolScript(toolConfig)
		pyDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_PY_"+strings.ToUpper(toolName), toolScript)
		if err := ValidateHeredocContent(toolScript, pyDelimiter); err != nil {
			return fmt.Errorf("mcp-scripts tool %q (py): %w", toolName, err)
		}
		fmt.Fprintf(script, "cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.py\" << '%s'\n", toolName, pyDelimiter)
		for line := range strings.SplitSeq(toolScript, "\n") {
			script.WriteString("" + line + "\n")
		}
		fmt.Fprintf(script, "%s\n", pyDelimiter)
		fmt.Fprintf(script, "chmod +x \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.py\"\n", toolName)
		return nil
	}
	if toolConfig.Go != "" {
		mcpSetupScriptsLog.Printf("Appending MCP script tool %q (type=go)", toolName)
		toolScript := GenerateMCPScriptGoToolScript(toolConfig)
		goDelimiter := GenerateHeredocDelimiterFromContent("MCP_SCRIPTS_GO_"+strings.ToUpper(toolName), toolScript)
		if err := ValidateHeredocContent(toolScript, goDelimiter); err != nil {
			return fmt.Errorf("mcp-scripts tool %q (go): %w", toolName, err)
		}
		fmt.Fprintf(script, "cat > \"${RUNNER_TEMP}/gh-aw/mcp-scripts/%s.go\" << '%s'\n", toolName, goDelimiter)
		for line := range strings.SplitSeq(toolScript, "\n") {
			script.WriteString("" + line + "\n")
		}
		fmt.Fprintf(script, "%s\n", goDelimiter)
	}
	return nil
}
