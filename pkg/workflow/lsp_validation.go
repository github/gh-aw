package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var lspValidationLog = logger.New("workflow:lsp_validation")

func (c *Compiler) validateLSPSupport(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	if err := validateLSPMCPWorkflow(workflowData); err != nil {
		return err
	}
	settings := &workflowData.effectiveTools().LSP
	manager := NewLSPManager(settings.AgentServers)
	_, analysisUsesTypeScript := settings.AnalysisServers["typescript"]
	_, agentUsesTypeScript := manager.servers["typescript"]
	if (analysisUsesTypeScript || agentUsesTypeScript) && typescriptLSPPinsErr != nil {
		return fmt.Errorf("tools.lsp: the bundled TypeScript language server metadata could not be loaded; reinstall or upgrade gh-aw: %w", typescriptLSPPinsErr)
	}
	if len(settings.AgentServers) == 0 {
		return nil
	}

	lspValidationLog.Printf("validateLSPSupport: validating %d LSP config(s)", len(settings.AgentServers))

	field := settings.AgentConfigPath
	if field == "" {
		field = "lsp"
	}
	if err := manager.validateAt(field); err != nil {
		return err
	}
	if config, ok := manager.servers["typescript"]; ok {
		if config.Version != "" && strings.TrimPrefix(config.Version, "v") != typescriptLSPVersion {
			return NewValidationError(
				field+".typescript.version", config.Version,
				"the built-in TypeScript language server only supports locked version "+typescriptLSPVersion,
				fmt.Sprintf("Omit the version or set version: %q.", typescriptLSPVersion),
			)
		}
	}
	if config := manager.servers["java"]; config.Command == javaLSPCommand {
		if config.Version != "" {
			return NewValidationError(field+".java.version", config.Version,
				"the built-in Java language server does not support version overrides",
				"Omit the version or configure a custom server command and install it separately.")
		}
		if len(config.Args) > 0 {
			return NewValidationError(field+".java.args", fmt.Sprint(config.Args),
				"args is not supported by the built-in Java language server",
				"Omit args or configure and install a custom Java server to supply arguments.")
		}
		if isWindowsWSLRunner(workflowData.RunsOn) {
			return NewValidationError("runs-on", fmt.Sprint(workflowData.RunsOn),
				"the built-in Java language server requires a Linux runner",
				"Use an Ubuntu runner or configure and install a custom Java language server.")
		}
	}
	if config, ok := manager.servers["markdown"]; ok && config.Version != "" && config.Version != markdownLSPVersion {
		return NewValidationError(
			field+".markdown.version", config.Version,
			"the built-in Markdown language server only supports pinned release "+markdownLSPVersion,
			fmt.Sprintf("Omit the version or set version: %q.", markdownLSPVersion),
		)
	}
	for _, key := range sliceutil.SortedKeys(manager.servers) {
		config := manager.servers[key]
		spec := lspInstallSpecs[key]
		if config.Version != "" && (spec.DefaultVersion != "" || len(spec.NpmPackages) > 0) && !semverutil.IsValid(config.Version) {
			return NewValidationError(field+"."+key+".version", config.Version,
				"the server installation version must be a semantic version", "Use a version such as '1.2.3'.")
		}
	}

	engineID := ResolveEngineID(workflowData)
	if engineID == "" {
		engineID = "copilot"
	}

	if engineID != "copilot" {
		lspValidationLog.Printf("validateLSPSupport: rejecting unsupported engine %q for LSP", engineID)
		if field == "lsp" {
			return fmt.Errorf("lsp is currently only supported for engine: copilot (found engine: %s); the top-level lsp section is deprecated, use tools.lsp instead; set engine: copilot or migrate to tools.lsp and set tools.lsp.agent: false", engineID)
		}
		return NewValidationError("engine", engineID,
			"tools.lsp agent support is only available for engine: copilot",
			"Set engine: copilot or set tools.lsp.agent: false to use structural diffs or MCP without agent LSP.")
	}

	lspValidationLog.Printf("validateLSPSupport: LSP validation passed for engine %q", engineID)
	return nil
}
