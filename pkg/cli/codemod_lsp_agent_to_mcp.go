package cli

import (
	"slices"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/codemod"
)

var lspAgentToMCPCodemodLog = logger.New("cli:codemod_lsp_agent_to_mcp")

func getLSPAgentToMCPCodemod() Codemod {
	return Codemod{
		ID:           "lsp-agent-to-mcp",
		Name:         "Migrate native Copilot agent LSP to the read-only LSP MCP server",
		Description:  "Replaces deprecated native Copilot agent LSP in tools.lsp with tools.lsp.mcp: true and tools.lsp.agent: false, converting built-in tools.lsp.servers entries to tools.lsp.languages.",
		IntroducedIn: "1.5.0",
		Apply: func(content string, frontmatter map[string]any) (string, bool, error) {
			languages, migrate := planLSPAgentToMCPMigration(frontmatter)
			if !migrate {
				return content, false, nil
			}
			lspAgentToMCPCodemodLog.Printf("Migrating native agent LSP to LSP MCP for languages %v", languages)
			return codemod.Apply(content, func(f *codemod.Frontmatter) error {
				if _, exists := f.Lookup("tools", "lsp", "servers"); exists {
					if err := f.Remove("tools", "lsp", "servers"); err != nil {
						return err
					}
				}
				if err := f.Set([]string{"tools", "lsp", "languages"}, languages); err != nil {
					return err
				}
				if err := f.Set([]string{"tools", "lsp", "mcp"}, true); err != nil {
					return err
				}
				return f.Set([]string{"tools", "lsp", "agent"}, false)
			})
		},
	}
}

// planLSPAgentToMCPMigration returns the merged tools.lsp.languages list when the native agent
// LSP configuration can be replaced by built-in read-only MCP backends without losing coverage.
func planLSPAgentToMCPMigration(frontmatter map[string]any) ([]any, bool) {
	tools, ok := frontmatter["tools"].(map[string]any)
	if !ok {
		return nil, false
	}
	lsp, ok := tools["lsp"].(map[string]any)
	if !ok {
		return nil, false
	}
	if agent, exists := lsp["agent"]; exists {
		if enabled, ok := agent.(bool); !ok || !enabled {
			return nil, false
		}
	}
	if mcpServers, ok := frontmatter["mcp-servers"].(map[string]any); ok {
		if _, conflict := mcpServers["lsp"]; conflict {
			lspAgentToMCPCodemodLog.Print("Skipping: mcp-servers.lsp conflicts with tools.lsp.mcp")
			return nil, false
		}
	}
	if pins, ok := lsp["pins"].(map[string]any); ok {
		if _, agentOnly := pins["java"]; agentOnly {
			lspAgentToMCPCodemodLog.Print("Skipping: tools.lsp.pins.java only applies to native agent LSP")
			return nil, false
		}
	}

	var languages []string
	if rawLanguages, exists := lsp["languages"]; exists {
		list, ok := rawLanguages.([]any)
		if !ok {
			return nil, false
		}
		for _, raw := range list {
			language, ok := raw.(string)
			if !ok || !workflow.IsLSPMCPLanguage(language) {
				lspAgentToMCPCodemodLog.Printf("Skipping: language %v has no read-only MCP backend", raw)
				return nil, false
			}
			languages = append(languages, language)
		}
	}

	if rawServers, exists := lsp["servers"]; exists {
		servers, ok := rawServers.(map[string]any)
		if !ok {
			return nil, false
		}
		for _, key := range sliceutil.SortedKeys(servers) {
			extensions, ok := lspServerFileExtensions(servers[key])
			if !ok {
				return nil, false
			}
			serverLanguages, ok := workflow.LSPMCPLanguagesForServer(key, extensions)
			if !ok {
				lspAgentToMCPCodemodLog.Printf("Skipping: server %q cannot be replaced by a built-in MCP backend", key)
				return nil, false
			}
			for _, language := range serverLanguages {
				if !slices.Contains(languages, language) {
					languages = append(languages, language)
				}
			}
		}
	}

	if len(languages) == 0 {
		return nil, false
	}
	result := make([]any, len(languages))
	for i, language := range languages {
		result[i] = language
	}
	return result, true
}

func lspServerFileExtensions(raw any) (map[string]string, bool) {
	server, ok := raw.(map[string]any)
	if !ok {
		return nil, false
	}
	rawExtensions, ok := server["fileExtensions"].(map[string]any)
	if !ok {
		return nil, false
	}
	extensions := make(map[string]string, len(rawExtensions))
	for extension, language := range rawExtensions {
		id, ok := language.(string)
		if !ok {
			return nil, false
		}
		extensions[extension] = id
	}
	return extensions, true
}
