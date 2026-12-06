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
	Languages       []string                 `json:"languages,omitempty" yaml:"languages,omitempty"`
	MCP             bool                     `json:"mcp,omitempty" yaml:"mcp,omitempty"`
	StructuralDiffs *bool                    `json:"structural-diffs,omitempty" yaml:"structural-diffs,omitempty"`
	StructuralDiff  *LSPStructuralDiffConfig `json:"structural-diff,omitempty" yaml:"structural-diff,omitempty"`
	Pins            LSPInstallPins           `json:"pins,omitzero" yaml:"pins,omitempty"`
}

// LSPStructuralDiffConfig enables structural diffs and filters snapshot paths.
type LSPStructuralDiffConfig struct {
	Includes []string `json:"includes,omitempty" yaml:"includes,omitempty"`
	Excludes []string `json:"excludes,omitempty" yaml:"excludes,omitempty"`
}

type resolvedWorkflowLSP struct {
	analysisServers     map[string]LSPServerConfig
	mcpExtensions       map[string]string
	mcpBackends         []string
	structuralDiffs     bool
	structuralDiffFiles *LSPStructuralDiffConfig
	pins                LSPInstallPins
}

func resolveWorkflowLSP(frontmatter map[string]any, tools map[string]any) (resolvedWorkflowLSP, error) {
	engine, _ := frontmatter["engine"].(map[string]any)
	rawTools, configured := tools["lsp"]
	if err := validateRemovedLSPFields(frontmatter, engine, rawTools); err != nil {
		return resolvedWorkflowLSP{}, err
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

// ValidateLSPToolConfig checks a proposed tools.lsp configuration and its runner.
func ValidateLSPToolConfig(config map[string]any, runsOn any) error {
	resolved, err := resolveWorkflowLSP(nil, map[string]any{"lsp": config})
	if err != nil {
		return err
	}
	if len(resolved.mcpBackends) > 0 {
		return validateLSPMCPRunner(runsOn, resolved.mcpBackends)
	}
	return nil
}

func validateRemovedLSPFields(frontmatter, engine map[string]any, rawToolsLSP any) error {
	const migration = "native Copilot LSP was removed; run 'gh aw fix --write' to migrate to read-only tools.lsp.mcp"
	if _, exists := frontmatter["lsp"]; exists {
		return fmt.Errorf("top-level lsp: %s", migration)
	}
	if _, exists := engine["lsp"]; exists {
		return fmt.Errorf("engine.lsp: %s", migration)
	}
	lsp, _ := rawToolsLSP.(map[string]any)
	for _, field := range []string{"agent", "servers"} {
		if _, exists := lsp[field]; exists {
			return fmt.Errorf("tools.lsp.%s: %s", field, migration)
		}
	}
	return nil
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
	if len(builtins) > 0 && !result.structuralDiffs && !config.MCP {
		return resolvedWorkflowLSP{}, errors.New("tools.lsp.languages requires tools.lsp.mcp: true or structural diffs; run 'gh aw fix --write' to migrate legacy native LSP")
	}
	if err := config.Pins.validate(builtins, config.MCP, result.structuralDiffs); err != nil {
		return resolvedWorkflowLSP{}, err
	}
	result.pins = config.Pins
	if result.structuralDiffs && len(builtins) == 0 {
		return resolvedWorkflowLSP{}, fmt.Errorf("%s requires at least one language in tools.lsp.languages", diffField)
	}
	if config.MCP {
		if len(builtins) == 0 {
			return resolvedWorkflowLSP{}, errors.New("tools.lsp.mcp requires at least one language in tools.lsp.languages: " + lspMCPLanguageList)
		}
		result.mcpExtensions = make(map[string]string)
		for _, key := range sliceutil.SortedKeys(builtins) {
			if _, ok := lspMCPBackends[key]; !ok {
				return resolvedWorkflowLSP{}, fmt.Errorf("tools.lsp.mcp cannot safely run the %q language server; select only %s, or set mcp: false", key, lspMCPLanguageList)
			}
			result.mcpBackends = append(result.mcpBackends, key)
			maps.Copy(result.mcpExtensions, builtins[key].FileExtensions)
		}
	}
	if result.structuralDiffs {
		result.analysisServers = builtins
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
				Command:        spec.AnalysisCommand,
				Args:           slices.Clone(spec.AnalysisArgs),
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
