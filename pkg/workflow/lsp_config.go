package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
)

// LSPToolConfig configures language servers and their consumers under tools.lsp.
type LSPToolConfig struct {
	Languages       []string                   `json:"languages,omitempty" yaml:"languages,omitempty"`
	Agent           *bool                      `json:"agent,omitempty" yaml:"agent,omitempty"`
	MCP             bool                       `json:"mcp,omitempty" yaml:"mcp,omitempty"`
	StructuralDiffs bool                       `json:"structural-diffs,omitempty" yaml:"structural-diffs,omitempty"`
	Servers         map[string]LSPServerConfig `json:"servers,omitempty" yaml:"servers,omitempty"`
}

type resolvedWorkflowLSP struct {
	agentServers    map[string]LSPServerConfig
	analysisServers map[string]LSPServerConfig
	mcpExtensions   map[string]string
	structuralDiffs bool
	agentConfigPath string
}

func resolveWorkflowLSP(frontmatter map[string]any, tools map[string]any) (resolvedWorkflowLSP, error) {
	rawLegacy, legacy := frontmatter["lsp"]
	rawTools, configured := tools["lsp"]
	if legacy && configured {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp cannot be combined with top-level lsp; use only one declaration")
	}
	if legacy {
		var servers map[string]LSPServerConfig
		if err := decodeLSPObject("lsp", rawLegacy, &servers); err != nil {
			return resolvedWorkflowLSP{}, err
		}
		return resolvedWorkflowLSP{agentServers: servers, agentConfigPath: "lsp"}, nil
	}
	if !configured {
		return resolvedWorkflowLSP{}, nil
	}

	var config LSPToolConfig
	if err := decodeLSPObject("tools.lsp", rawTools, &config); err != nil {
		return resolvedWorkflowLSP{}, err
	}
	return resolveLSPToolConfig(config)
}

func decodeLSPObject(field string, raw any, target any) error {
	object, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("%s must be an object", field)
	}
	for _, key := range sliceutil.SortedKeys(object) {
		if object[key] == nil {
			return fmt.Errorf("%s.%s must not be null", field, key)
		}
	}
	data, err := json.Marshal(object)
	if err != nil {
		return fmt.Errorf("encode %s: %w", field, err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("invalid %s configuration: %w", field, err)
	}
	return nil
}

func resolveLSPToolConfig(config LSPToolConfig) (resolvedWorkflowLSP, error) {
	builtins, err := resolveBuiltInLSPServers(config.Languages, config.StructuralDiffs)
	if err != nil {
		return resolvedWorkflowLSP{}, err
	}
	agentEnabled := config.Agent == nil || *config.Agent
	if !agentEnabled && len(config.Servers) > 0 {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp.servers requires agent LSP; use tools.lsp.languages to select trusted built-in servers for structural diffs or read-only MCP")
	}
	if config.StructuralDiffs && len(builtins) == 0 {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp.structural-diffs requires at least one language in tools.lsp.languages")
	}
	result := resolvedWorkflowLSP{structuralDiffs: config.StructuralDiffs, agentConfigPath: "tools.lsp.servers"}
	if config.MCP {
		if len(builtins) == 0 {
			return resolvedWorkflowLSP{}, errors.New("tools.lsp.mcp requires at least one language in tools.lsp.languages: typescript or javascript")
		}
		for _, key := range sliceutil.SortedKeys(builtins) {
			if key != "typescript" {
				return resolvedWorkflowLSP{}, fmt.Errorf("tools.lsp.mcp cannot safely run the %q language server; select only typescript or javascript, or set mcp: false", key)
			}
		}
		result.mcpExtensions = maps.Clone(builtins["typescript"].FileExtensions)
	}
	if config.StructuralDiffs {
		result.analysisServers = make(map[string]LSPServerConfig, len(builtins))
		for key, server := range builtins {
			spec := lspInstallSpecs[key]
			server.Command = spec.AnalysisCommand
			if spec.AnalysisArgs != nil {
				server.Args = spec.AnalysisArgs
			}
			server.Args = slices.Clone(server.Args)
			server.FileExtensions = maps.Clone(server.FileExtensions)
			result.analysisServers[key] = server
		}
	}
	if agentEnabled {
		result.agentServers = maps.Clone(builtins)
		maps.Copy(result.agentServers, NewLSPManager(config.Servers).servers)
	}
	return result, nil
}

func resolveBuiltInLSPServers(languages []string, structuralDiffs bool) (map[string]LSPServerConfig, error) {
	servers := make(map[string]LSPServerConfig)
	for _, language := range languages {
		key, spec, ok := lookupBuiltInLSPLanguage(language)
		if !ok {
			return nil, fmt.Errorf("tools.lsp.languages: unknown language %q; supported languages: %s", language, supportedLSPLanguages(structuralDiffs))
		}
		if structuralDiffs && spec.AnalysisCommand == "" {
			return nil, fmt.Errorf("tools.lsp.languages: %q does not support tools.lsp.structural-diffs; select only %s or set structural-diffs: false", language, supportedLSPLanguages(true))
		}
		server, exists := servers[key]
		if !exists {
			server = LSPServerConfig{
				Command:        spec.Command,
				Args:           slices.Clone(spec.Args),
				FileExtensions: make(map[string]string),
			}
		}
		maps.Copy(server.FileExtensions, spec.Languages[language])
		servers[key] = server
	}
	return servers, nil
}

func supportedLSPLanguages(structuralDiffs bool) string {
	var languages []string
	for _, spec := range lspInstallSpecs {
		if structuralDiffs && spec.AnalysisCommand == "" {
			continue
		}
		languages = slices.AppendSeq(languages, maps.Keys(spec.Languages))
	}
	slices.Sort(languages)
	return strings.Join(languages, ", ")
}

func lookupBuiltInLSPLanguage(language string) (string, lspInstallSpec, bool) {
	for key, spec := range lspInstallSpecs {
		if _, ok := spec.Languages[language]; ok {
			return key, spec, true
		}
	}
	return "", lspInstallSpec{}, false
}
