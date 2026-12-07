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
	StructuralDiffs *bool                      `json:"structural-diffs,omitempty" yaml:"structural-diffs,omitempty"`
	StructuralDiff  *LSPStructuralDiffConfig   `json:"structural-diff,omitempty" yaml:"structural-diff,omitempty"`
	Servers         map[string]LSPServerConfig `json:"servers,omitempty" yaml:"servers,omitempty"`
	Pins            LSPInstallPins             `json:"pins,omitzero" yaml:"pins,omitempty"`
}

// LSPStructuralDiffConfig enables structural diffs and filters snapshot paths.
type LSPStructuralDiffConfig struct {
	Includes []string `json:"includes,omitempty" yaml:"includes,omitempty"`
	Excludes []string `json:"excludes,omitempty" yaml:"excludes,omitempty"`
}

type resolvedWorkflowLSP struct {
	agentServers        map[string]LSPServerConfig
	analysisServers     map[string]LSPServerConfig
	mcpExtensions       map[string]string
	mcpBackends         []string
	mcpCustomServers    map[string]LSPServerConfig
	structuralDiffs     bool
	structuralDiffFiles *LSPStructuralDiffConfig
	agentConfigPath     string
	pins                LSPInstallPins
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
	if config.StructuralDiffs != nil && !*config.StructuralDiffs && config.StructuralDiff != nil {
		return resolvedWorkflowLSP{}, NewValidationError(
			"tools.lsp.structural-diff", "", "structural diff capture is explicitly disabled by structural-diffs: false",
			"Remove structural-diffs: false to enable structural-diff, or remove structural-diff to leave capture disabled.",
		)
	}
	if err := validateLSPStructuralDiffFiles(config.StructuralDiff); err != nil {
		return resolvedWorkflowLSP{}, err
	}
	result := resolvedWorkflowLSP{
		structuralDiffs:     config.StructuralDiff != nil || (config.StructuralDiffs != nil && *config.StructuralDiffs),
		structuralDiffFiles: config.StructuralDiff,
		agentConfigPath:     "tools.lsp.servers",
	}
	diffField := ""
	if result.structuralDiffs {
		diffField = "tools.lsp.structural-diffs"
		if config.StructuralDiff != nil {
			diffField = "tools.lsp.structural-diff"
		}
	}
	builtins, err := resolveBuiltInLSPServers(config.Languages, diffField)
	if err != nil {
		return resolvedWorkflowLSP{}, err
	}
	for _, key := range sliceutil.SortedKeys(builtins) {
		if lspInstallSpecs[key].AgentUnsupported && !result.structuralDiffs && !config.MCP {
			return resolvedWorkflowLSP{}, fmt.Errorf("tools.lsp.languages: %q has no native agent LSP server; set tools.lsp.mcp: true or enable tools.lsp.structural-diffs", key)
		}
	}
	agentEnabled := config.Agent == nil || *config.Agent
	if err := config.Pins.validate(builtins, agentEnabled, config.MCP, result.structuralDiffs); err != nil {
		return resolvedWorkflowLSP{}, err
	}
	result.pins = config.Pins
	if !agentEnabled && len(config.Servers) > 0 && !config.MCP {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp.servers with agent: false requires tools.lsp.mcp: true to run custom servers as read-only MCP backends; use tools.lsp.languages to select trusted built-in servers for structural diffs")
	}
	if result.structuralDiffs && len(builtins) == 0 {
		return resolvedWorkflowLSP{}, fmt.Errorf("%s requires at least one language in tools.lsp.languages", diffField)
	}
	if config.MCP {
		customMCP := !agentEnabled && len(config.Servers) > 0
		if len(builtins) == 0 && !customMCP {
			return resolvedWorkflowLSP{}, errors.New("tools.lsp.mcp requires at least one language in tools.lsp.languages (" + lspMCPLanguageList + ") or, with agent: false, a custom server in tools.lsp.servers")
		}
		result.mcpExtensions = make(map[string]string)
		for _, key := range sliceutil.SortedKeys(builtins) {
			if _, ok := lspMCPBackends[key]; !ok {
				return resolvedWorkflowLSP{}, fmt.Errorf("tools.lsp.mcp cannot safely run the %q language server; select only %s, or set mcp: false", key, lspMCPLanguageList)
			}
			result.mcpBackends = append(result.mcpBackends, key)
			maps.Copy(result.mcpExtensions, builtins[key].FileExtensions)
		}
		if customMCP {
			custom, err := resolveLSPMCPCustomServers(config.Servers, result.mcpExtensions)
			if err != nil {
				return resolvedWorkflowLSP{}, err
			}
			result.mcpCustomServers = custom
			for _, server := range custom {
				maps.Copy(result.mcpExtensions, server.FileExtensions)
			}
		}
	}
	if result.structuralDiffs {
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
		maps.DeleteFunc(result.agentServers, func(key string, _ LSPServerConfig) bool { return lspInstallSpecs[key].AgentUnsupported })
		maps.Copy(result.agentServers, NewLSPManager(config.Servers).servers)
	}
	return result, nil
}

func validateLSPStructuralDiffFiles(filters *LSPStructuralDiffConfig) error {
	if filters == nil {
		return nil
	}
	const field = "tools.lsp.structural-diff"
	for _, list := range []struct {
		name     string
		patterns []string
	}{{"includes", filters.Includes}, {"excludes", filters.Excludes}} {
		for index, pattern := range list.patterns {
			if reason := invalidStructuralDiffGlob(pattern); reason != "" {
				return NewValidationError(
					fmt.Sprintf("%s.%s[%d]", field, list.name, index), fmt.Sprintf("%q", pattern), reason,
					"Use a checkout-relative path or glob with * within one segment or ** as a whole segment, for example '**/*.generated.ts'.",
				)
			}
		}
	}
	return nil
}

func invalidStructuralDiffGlob(pattern string) string {
	if strings.TrimSpace(pattern) != pattern || strings.IndexFunc(pattern, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
		return "pattern contains surrounding whitespace or control characters"
	}
	if strings.HasPrefix(pattern, "!") || strings.ContainsAny(pattern, `\:?[]{}()`) {
		return "pattern contains unsupported glob syntax or path separators"
	}
	for part := range strings.SplitSeq(pattern, "/") {
		switch {
		case part == "", part == ".", part == "..", strings.EqualFold(part, ".git"):
			return "pattern must use normalized checkout-relative path segments"
		case part != "**" && strings.Contains(part, "**"):
			return "** must occupy a whole path segment"
		}
	}
	return ""
}

func resolveBuiltInLSPServers(languages []string, diffField string) (map[string]LSPServerConfig, error) {
	structuralDiffs := diffField != ""
	servers := make(map[string]LSPServerConfig)
	for _, language := range languages {
		key, spec, ok := lookupBuiltInLSPLanguage(language)
		if !ok {
			return nil, fmt.Errorf("tools.lsp.languages: unknown language %q; supported languages: %s", language, supportedLSPLanguages(structuralDiffs))
		}
		if structuralDiffs && spec.AnalysisCommand == "" {
			return nil, fmt.Errorf("tools.lsp.languages: %q does not support %s; select only %s or remove the structural diff configuration", language, diffField, supportedLSPLanguages(true))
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
		if (structuralDiffs && spec.AnalysisCommand == "") || (!structuralDiffs && spec.AgentUnsupported) {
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

// IsLSPMCPLanguage reports whether a tools.lsp.languages selector has a read-only LSP MCP backend.
func IsLSPMCPLanguage(language string) bool {
	key, _, ok := lookupBuiltInLSPLanguage(language)
	if !ok {
		return false
	}
	_, ok = lspMCPBackends[key]
	return ok
}

// LSPMCPLanguagesForServer returns the tools.lsp.languages selectors whose read-only MCP backend
// covers every file extension of an agent LSP server definition. It returns false when the
// server is not a built-in with an MCP backend or declares extensions the backend does not cover.
func LSPMCPLanguagesForServer(key string, fileExtensions map[string]string) ([]string, bool) {
	spec, ok := lspInstallSpecs[key]
	if !ok || len(fileExtensions) == 0 {
		return nil, false
	}
	if _, ok := lspMCPBackends[key]; !ok {
		return nil, false
	}
	covered := make(map[string]bool, len(fileExtensions))
	var languages []string
	for _, language := range sliceutil.SortedKeys(spec.Languages) {
		matched := false
		for extension := range spec.Languages[language] {
			if _, ok := fileExtensions[extension]; ok {
				covered[extension] = true
				matched = true
			}
		}
		if matched {
			languages = append(languages, language)
		}
	}
	if len(covered) != len(fileExtensions) {
		return nil, false
	}
	return languages, true
}
