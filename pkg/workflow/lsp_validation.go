package workflow

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/github/gh-aw/pkg/parser"
)

func resolveWorkflowLSPWithMCP(frontmatter, tools, servers map[string]any) (resolvedWorkflowLSP, error) {
	lsp, err := resolveWorkflowLSP(frontmatter, tools)
	if err != nil || len(lsp.mcpExtensions) == 0 {
		return lsp, err
	}
	if _, exists := servers[lspMCPServerName]; exists {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp.mcp conflicts with mcp-servers.lsp; rename the custom server or set tools.lsp.mcp: false")
	}
	return lsp, validateLSPMCPRunner(frontmatter["runs-on"], lsp.mcpBackends)
}

// ValidateLSPMigration preflights an in-memory native LSP migration without compiling
// or writing files. With a workflow path, it resolves imports and includes offline
// (remote dependencies must be pinned and cached). Without a path, it checks only
// the authored workflow. It does not validate other compilation requirements.
func ValidateLSPMigration(content, workflowPath string) error {
	c := NewCompiler()
	c.SetReadOnly(true)
	return c.validateLSPMigration(content, workflowPath)
}

func (c *Compiler) validateLSPMigration(content, workflowPath string) error {
	result, err := parser.ExtractFrontmatterFromContent(content)
	if err != nil {
		return err
	}
	frontmatter := result.Frontmatter
	tools := extractToolsMapFromFrontmatter(frontmatter)
	lsp, err := resolveWorkflowLSP(frontmatter, tools)
	if err != nil || len(lsp.mcpExtensions) == 0 {
		return err
	}

	imports := &parser.ImportsResult{}
	servers := extractMCPServersMapFromFrontmatter(frontmatter)
	if workflowPath != "" {
		dir := filepath.Dir(workflowPath)
		imports, err = parser.ProcessImportsFromFrontmatterWithSource(frontmatter, dir, c.getSharedImportCache(), workflowPath, content)
		if err != nil {
			return fmt.Errorf("resolving LSP MCP prerequisites from imports: %w", err)
		}
		markdown, err := c.extractEffectiveMarkdown(imports, result.Markdown)
		if err != nil {
			return err
		}
		tools, servers, _, err = c.mergeWorkflowToolSources(tools, servers, markdown, dir, imports)
		if err != nil {
			return err
		}
		if _, authored := frontmatter["runs-on"]; !authored && imports.MergedRunsOn != nil {
			frontmatter["runs-on"] = imports.MergedRunsOn
		}
	}
	lsp, err = resolveWorkflowLSPWithMCP(frontmatter, tools, servers)
	if err != nil {
		return err
	}
	if err := c.validateLSPMCPConnectorName(frontmatter, imports.Connectors); err != nil {
		return err
	}
	data := &WorkflowData{
		lspMCPExtensions: lsp.mcpExtensions,
		lspMCPBackends:   lsp.mcpBackends,
		SandboxConfig:    c.extractSandboxConfig(frontmatter),
		Enclaves:         extractEnclavesConfig(frontmatter),
	}
	if err := configureWorkflowCheckout(data, frontmatter, nil, imports.MergedCheckout); err != nil {
		return err
	}
	return validateLSPMCPWorkflow(data)
}

func (c *Compiler) validateLSPMCPConnectorName(frontmatter map[string]any, imports []parser.ConnectorImport) error {
	// Only a connector that compiles to an agent MCP server can collide.
	local, _ := frontmatter["connectors"].(map[string]any)
	_, authored := local[lspMCPServerName]
	if !authored && !slices.ContainsFunc(imports, func(imported parser.ConnectorImport) bool {
		_, found := imported.Registrations[lspMCPServerName]
		return found
	}) {
		return nil
	}
	registrations, err := importedConnectorRegistrations(maps.Clone(frontmatter), imports)
	if err != nil {
		return err
	}
	resolved, err := c.resolveWorkflowConnectors(map[string]any{"connectors": map[string]any{lspMCPServerName: registrations[lspMCPServerName]}})
	if err != nil {
		return err
	}
	if connector := resolved[lspMCPServerName]; connector != nil && connector.Agent != nil {
		return errors.New("tools.lsp.mcp conflicts with the connector's MCP server; rename the lsp connector alias")
	}
	return nil
}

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
	return nil
}
