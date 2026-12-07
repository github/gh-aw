package workflow

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var lspValidationLog = logger.New("workflow:lsp_validation")

const nativeAgentLSPDeprecationMessage = "Native Copilot agent LSP is deprecated and will be removed in a future release. " +
	"Use the read-only LSP MCP server instead: set tools.lsp.mcp: true and tools.lsp.agent: false. " +
	"Run 'gh aw fix --write' to migrate automatically."

func (c *Compiler) validateLSPSupport(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	if err := validateLSPMCPWorkflow(workflowData); err != nil {
		return err
	}
	if _, usesTypeScript := workflowData.LSPAnalysisServers["typescript"]; usesTypeScript && typescriptLSPPinsErr != nil {
		return fmt.Errorf("load bundled TypeScript LSP pins: %w", typescriptLSPPinsErr)
	}
	if len(workflowData.LSP) == 0 {
		return nil
	}

	lspValidationLog.Printf("validateLSPSupport: validating %d LSP config(s)", len(workflowData.LSP))

	manager := NewLSPManager(workflowData.LSP)
	field := workflowData.lspAgentConfigPath
	if field == "" {
		field = "lsp"
	}
	if err := manager.validateAt(field); err != nil {
		return err
	}
	if config, ok := manager.servers["typescript"]; ok {
		if typescriptLSPPinsErr != nil {
			return fmt.Errorf("load bundled TypeScript LSP pins: %w", typescriptLSPPinsErr)
		}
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
			return fmt.Errorf("%s.java.args is not supported by the built-in Java language server; configure and install a custom Java server to supply arguments", field)
		}
		if isWindowsWSLRunner(workflowData.RunsOn) {
			return errors.New("the built-in Java language server requires a Linux runner; use an Ubuntu runner or configure and install a custom Java language server")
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
			return fmt.Errorf("lsp is currently only supported for engine: copilot (found engine: %s)", engineID)
		}
		return fmt.Errorf("tools.lsp agent support is only available for engine: copilot (found engine: %s); set tools.lsp.agent: false to use structural diffs or read-only MCP without agent LSP", engineID)
	}

	fmt.Fprintln(os.Stderr, console.FormatWarningMessage(nativeAgentLSPDeprecationMessage))
	c.IncrementWarningCount()

	lspValidationLog.Printf("validateLSPSupport: LSP validation passed for engine %q", engineID)
	return nil
}
