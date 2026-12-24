//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/stretchr/testify/require"
)

func TestValidateLSPSupport(t *testing.T) {
	compiler := NewCompiler()

	validLSP := map[string]LSPServerConfig{
		"typescript": {
			Command: "typescript-language-server",
			Args:    []string{"--stdio"},
			FileExtensions: map[string]string{
				".ts": "typescript",
			},
		},
	}

	t.Run("copilot engine accepts lsp", func(t *testing.T) {
		err := compiler.validateLSPSupport(&WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			Tools:  &ToolsConfig{LSP: lsp.Resolved{AgentServers: validLSP}},
		})
		require.NoError(t, err)
	})

	t.Run("non-copilot engine rejects lsp", func(t *testing.T) {
		err := compiler.validateLSPSupport(&WorkflowData{
			Engine: &EngineConfig{ID: "codex"},
			Tools:  &ToolsConfig{LSP: lsp.Resolved{AgentServers: validLSP}},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "only supported for engine: copilot")
		require.ErrorContains(t, err, "top-level lsp section is deprecated")
		require.ErrorContains(t, err, "use tools.lsp instead")
	})

	t.Run("invalid lsp config fails validation", func(t *testing.T) {
		err := compiler.validateLSPSupport(&WorkflowData{
			Engine: &EngineConfig{ID: "copilot"},
			Tools: &ToolsConfig{LSP: lsp.Resolved{AgentServers: map[string]LSPServerConfig{
				"python": {
					Command: "",
					FileExtensions: map[string]string{
						".py": "python",
					},
				},
			}}},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "lsp.python.command is required")
	})
}

func TestValidateTypeScriptLSPLockedVersion(t *testing.T) {
	const unsupported = "0.0.0"
	for _, version := range []string{"", typescriptLSPVersion, "v" + typescriptLSPVersion, unsupported} {
		t.Run(version, func(t *testing.T) {
			config := LSPServerConfig{
				Command:        "typescript-language-server",
				FileExtensions: map[string]string{".ts": "typescript"},
				Version:        version,
			}

			data := &WorkflowData{Tools: &ToolsConfig{LSP: lsp.Resolved{AgentServers: map[string]LSPServerConfig{"TypeScript": config}}}}
			err := NewCompiler().validateLSPSupport(data)
			if version == unsupported {
				require.ErrorContains(t, err, "lsp.typescript.version")
				require.ErrorContains(t, err, `version: "`+typescriptLSPVersion+`"`)
				require.ErrorContains(t, err, "Omit the version")
				config.Version = ""
				data.Tools.LSP.AgentServers = map[string]LSPServerConfig{"custom-server": config}
				require.NoError(t, NewCompiler().validateLSPSupport(data))
				require.Empty(t, NewLSPManager(data.Tools.LSP.AgentServers).generateInstallSteps(lspInstallOptions{pins: data.Tools.LSP.Pins}))
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateLSPInstallVersionWithoutTypeScript(t *testing.T) {
	data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, Tools: &ToolsConfig{LSP: lsp.Resolved{
		AgentConfigPath: "tools.lsp.servers",
		AgentServers: map[string]LSPServerConfig{
			"yaml": {
				Command:        "yaml-language-server",
				FileExtensions: map[string]string{".yaml": "yaml"},
				Version:        "latest",
			},
		},
	}}}
	require.ErrorContains(t, NewCompiler().validateLSPSupport(data), "tools.lsp.servers.yaml.version")
}

func TestValidateJavaLSPProvisioning(t *testing.T) {
	for _, tt := range []struct {
		name, command, runsOn, version, wantError string
		args                                      []string
		install                                   bool
	}{
		{name: "built-in", command: javaLSPCommand, runsOn: "ubuntu-latest", install: true},
		{name: "unpinned", command: javaLSPCommand, version: "1.64.0", wantError: "tools.lsp.servers.java.version"},
		{name: "extra arguments", command: javaLSPCommand, args: []string{"-data"}, wantError: "tools.lsp.servers.java.args"},
		{name: "Windows", command: javaLSPCommand, runsOn: "windows-latest", wantError: "requires a Linux runner"},
		{name: "custom", command: "other-jdtls", runsOn: "windows-latest"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{ID: "copilot"}, RunsOn: tt.runsOn, Tools: &ToolsConfig{LSP: lsp.Resolved{
				AgentConfigPath: "tools.lsp.servers",
				AgentServers: map[string]LSPServerConfig{
					"java": {Command: tt.command, Args: tt.args, Version: tt.version, FileExtensions: map[string]string{".java": "java"}},
				},
			}}}
			err := NewCompiler().validateLSPSupport(data)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			steps := NewLSPManager(data.Tools.LSP.AgentServers).generateInstallSteps(lspInstallOptions{pins: data.Tools.LSP.Pins})
			if tt.install {
				require.Len(t, steps, 1)
			} else {
				require.Empty(t, steps)
				require.Equal(t, "copilot", prependJavaLSPPath(NewMainEngineRun(data), "copilot"))
			}
		})
	}
}
