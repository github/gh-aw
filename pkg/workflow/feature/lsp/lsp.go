// Package lsp owns decoding, validation, and resolution for the workflow's
// tools.lsp (and legacy top-level lsp) configuration.
package lsp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/validationerror"
)

var log = logger.New("workflow:lsp")

// FieldName is the frontmatter key for legacy top-level lsp and tools.lsp.
const FieldName = "lsp"

// JavaCommand is the wrapper binary name for the built-in Java language server.
const JavaCommand = "gh-aw-jdtls"

// MCPLanguageList names the tools.lsp.languages values that tools.lsp.mcp supports.
const MCPLanguageList = "csharp, go, java, javascript, markdown, python, rust, typescript, or yaml"

// ServerConfig describes a language server and its file selectors.
type ServerConfig struct {
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	FileExtensions map[string]string `json:"fileExtensions,omitempty"`
	// Version pins the package version for the language server. When set, it overrides the
	// built-in default version for known LSP servers that support overrides. Has no effect
	// for custom servers not in the built-in install spec table. TypeScript and Markdown
	// only support their pinned versions.
	Version string `json:"version,omitempty"`
}

// StructuralDiffConfig enables structural diffs and configures evidence collection.
type StructuralDiffConfig struct {
	Includes             []string `json:"includes,omitempty" yaml:"includes,omitempty"`
	Excludes             []string `json:"excludes,omitempty" yaml:"excludes,omitempty"`
	CrossRunFingerprints bool     `json:"cross-run-fingerprints,omitempty" yaml:"cross-run-fingerprints,omitempty"`
}

// InstallPins overrides trusted built-in assets, independently of native server commands.
type InstallPins struct {
	Image      *ReleasePin  `json:"image,omitempty" yaml:"image,omitempty"`
	Java       *ReleasePin  `json:"java,omitempty" yaml:"java,omitempty"`
	TypeScript *ReleasePin  `json:"typescript,omitempty" yaml:"typescript,omitempty"`
	Markdown   *MarksmanPin `json:"markdown,omitempty" yaml:"markdown,omitempty"`
}

// ReleasePin pins a built-in release version and SHA-256 digest.
type ReleasePin struct {
	Version string `json:"version" yaml:"version"`
	SHA256  string `json:"sha256" yaml:"sha256"`
}

// MarksmanPin pins a Marksman release date and per-platform SHA-256 digests.
type MarksmanPin struct {
	Version string            `json:"version" yaml:"version"`
	SHA256  map[string]string `json:"sha256" yaml:"sha256"`
}

// ToolConfig configures language servers and their consumers under tools.lsp.
type ToolConfig struct {
	Languages       []string                `json:"languages,omitempty" yaml:"languages,omitempty"`
	Agent           *bool                   `json:"agent,omitempty" yaml:"agent,omitempty"`
	MCP             bool                    `json:"mcp,omitempty" yaml:"mcp,omitempty"`
	Refactor        bool                    `json:"refactor,omitempty" yaml:"refactor,omitempty"`
	StructuralDiffs *bool                   `json:"structural-diffs,omitempty" yaml:"structural-diffs,omitempty"`
	StructuralDiff  *StructuralDiffConfig   `json:"structural-diff,omitempty" yaml:"structural-diff,omitempty"`
	Servers         map[string]ServerConfig `json:"servers,omitempty" yaml:"servers,omitempty"`
	Pins            InstallPins             `json:"pins,omitzero" yaml:"pins,omitempty"`
}

// ValidationError is a structured validation error produced by the LSP slice.
// It embeds validationerror.Payload so callers can detect it via
// errors.As(err, &validationerror.ValidationError).
type ValidationError struct {
	validationerror.Payload
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	return validationerror.Format(fmt.Sprintf("Validation failed for field '%s'", e.Field), e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{
		Payload: validationerror.Payload{
			Field:      field,
			Value:      value,
			Reason:     reason,
			Suggestion: suggestion,
		},
	}
}

// BuiltInCapabilities reports which LSP consumers support a built-in server.
type BuiltInCapabilities struct {
	AgentSupported    bool
	AnalysisSupported bool
	MCPSupported      bool
}

type builtInSpec struct {
	command          string
	args             []string
	analysisCommand  string                       // absolute command inside the isolated analysis container
	analysisArgs     []string                     // optional override of args in the analysis container
	languages        map[string]map[string]string // selectable language ID -> extension -> LSP language ID
	agentUnsupported bool                         // never offered to the agent as a native LSP server
	mcpSupported     bool                         // supported by tools.lsp.mcp
}

// csharpAnalysisArgs launch Roslyn through /usr/bin/env in the structural-diff container with the
// .NET host offline and kept in the container's temporary storage. Never add --extension.
var csharpAnalysisArgs = []string{
	"PATH=/tools/csharp/dotnet:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp", "DOTNET_CLI_HOME=/tmp", "NUGET_PACKAGES=/tmp/nuget",
	"LD_LIBRARY_PATH=/tools/csharp/native",
	"DOTNET_ROOT=/tools/csharp/dotnet", "DOTNET_MULTILEVEL_LOOKUP=0", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1",
	"DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "DOTNET_gcServer=0", "DOTNET_EnableDiagnostics=0",
	"MSBUILDDISABLENODEREUSE=1",
	"/tools/csharp/dotnet/dotnet", "/tools/csharp/roslyn/Microsoft.CodeAnalysis.LanguageServer.dll",
	"--stdio", "--logLevel", "Warning", "--telemetryLevel", "off", "--extensionLogDirectory", "/tmp/logs",
}

var builtInSpecs = map[string]builtInSpec{
	// Roslyn would load repository projects and run MSBuild for the agent, so C# is available only
	// to isolated consumers that disable project loading.
	"csharp": {
		analysisCommand:  "/usr/bin/env",
		analysisArgs:     csharpAnalysisArgs,
		languages:        map[string]map[string]string{"csharp": {".cs": "csharp"}},
		agentUnsupported: true,
		mcpSupported:     true,
	},
	"go": {
		command:         "gopls",
		analysisCommand: "/tools/bin/gopls",
		languages:       map[string]map[string]string{"go": {".go": "go"}},
		mcpSupported:    true,
	},
	"java": {
		command:      JavaCommand,
		languages:    map[string]map[string]string{"java": {".java": "java"}},
		mcpSupported: true,
	},
	"markdown": {
		command:         "marksman",
		args:            []string{"server"},
		analysisCommand: "/tools/bin/marksman",
		languages:       map[string]map[string]string{"markdown": {".md": "markdown", ".markdown": "markdown"}},
		mcpSupported:    true,
	},
	"python": {
		command: "pyright-langserver",
		args:    []string{"--stdio"},
		// Pyright otherwise looks up a Python interpreter on PATH.
		analysisCommand: "/usr/bin/env",
		analysisArgs:    []string{"PATH=/nonexistent", "/usr/local/bin/node", "/tools/bin/pyright-langserver", "--stdio"},
		languages:       map[string]map[string]string{"python": {".py": "python", ".pyi": "python"}},
		mcpSupported:    true,
	},
	"rust": {
		command:      "rust-analyzer",
		languages:    map[string]map[string]string{"rust": {".rs": "rust"}},
		mcpSupported: true,
	},
	"typescript": {
		command:         "typescript-language-server",
		args:            []string{"--stdio"},
		analysisCommand: "/typescript/node_modules/.bin/typescript-language-server",
		languages: map[string]map[string]string{
			"javascript": {".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript"},
			"typescript": {".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript"},
		},
		mcpSupported: true,
	},
	"yaml": {
		command:         "yaml-language-server",
		args:            []string{"--stdio"},
		analysisCommand: "/tools/bin/yaml-language-server",
		languages:       map[string]map[string]string{"yaml": {".yaml": "yaml", ".yml": "yaml"}},
		mcpSupported:    true,
	},
}

// BuiltIn returns the consumer capabilities of the named built-in server.
func BuiltIn(name string) (BuiltInCapabilities, bool) {
	spec, ok := builtInSpecs[name]
	if !ok {
		return BuiltInCapabilities{}, false
	}
	return BuiltInCapabilities{
		AgentSupported:    !spec.agentUnsupported,
		AnalysisSupported: spec.analysisCommand != "",
		MCPSupported:      spec.mcpSupported,
	}, true
}

// BuiltInKeys returns the sorted built-in LSP server identifiers.
func BuiltInKeys() []string {
	return sliceutil.SortedKeys(builtInSpecs)
}

// Section holds the raw frontmatter inputs for LSP resolution: either the
// legacy top-level lsp section or tools.lsp (never both).
type Section struct {
	Legacy    any
	HasLegacy bool
	Tools     any
	HasTools  bool
}

// Config holds decoded LSP settings from either legacy top-level lsp or
// tools.lsp. Its zero value means LSP is not configured.
type Config struct {
	HasLegacy         bool
	LegacyServers     map[string]ServerConfig
	HasTools          bool
	Tools             ToolConfig
	ExplicitAgentTrue bool
}

// Resolved holds the resolved LSP configuration for a compiled workflow.
// Its zero value means no LSP consumers are configured.
type Resolved struct {
	AgentServers            map[string]ServerConfig
	AnalysisServers         map[string]ServerConfig
	MCPExtensions           map[string]string
	MCPBackends             []string
	MCPRefactor             bool
	StructuralDiffs         bool
	StructuralDiffFiles     *StructuralDiffConfig
	AgentConfigPath         string
	Pins                    InstallPins
	WarnDeprecatedAgentTrue bool
}

// Enabled reports whether any LSP consumer (agent, structural diffs, or MCP) is active.
func (r Resolved) Enabled() bool {
	return len(r.AgentServers) > 0 || r.StructuralDiffs || len(r.MCPExtensions) > 0
}

// MCPEnabled reports whether the built-in LSP MCP server is active.
func (r Resolved) MCPEnabled() bool {
	return len(r.MCPExtensions) > 0
}

// Decode decodes the workflow's legacy top-level lsp or tools.lsp section.
func Decode(section Section) (Config, error) {
	if section.HasLegacy && section.HasTools {
		return Config{}, errors.New("tools.lsp cannot be combined with top-level lsp; use only one declaration")
	}
	if section.HasLegacy {
		var servers map[string]ServerConfig
		if err := decodeObject("lsp", section.Legacy, &servers); err != nil {
			return Config{}, err
		}
		return Config{HasLegacy: true, LegacyServers: servers}, nil
	}
	if !section.HasTools {
		return Config{}, nil
	}

	var tools ToolConfig
	if err := decodeObject("tools.lsp", section.Tools, &tools); err != nil {
		return Config{}, err
	}
	explicitAgentTrue := false
	if rawMap, ok := section.Tools.(map[string]any); ok {
		explicitAgentTrue = rawMap["agent"] == true
	}
	return Config{HasTools: true, Tools: tools, ExplicitAgentTrue: explicitAgentTrue}, nil
}

func decodeObject(field string, raw any, target any) error {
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

// Resolve validates and resolves a decoded LSP configuration.
func Resolve(cfg Config) (Resolved, error) {
	if cfg.HasLegacy && cfg.HasTools {
		return Resolved{}, errors.New("tools.lsp cannot be combined with top-level lsp; use only one declaration")
	}
	if cfg.HasLegacy {
		if err := ValidateServers(cfg.LegacyServers, "lsp"); err != nil {
			return Resolved{}, err
		}
		return Resolved{
			AgentServers:    cloneServerMap(cfg.LegacyServers),
			AgentConfigPath: "lsp",
		}, nil
	}
	if !cfg.HasTools {
		return Resolved{}, nil
	}
	resolved, err := ResolveToolConfig(cfg.Tools)
	if err != nil {
		return Resolved{}, err
	}
	resolved.WarnDeprecatedAgentTrue = cfg.ExplicitAgentTrue
	return resolved, nil
}

// ResolveToolConfig validates and resolves a decoded tools.lsp configuration.
func ResolveToolConfig(config ToolConfig) (Resolved, error) {
	if config.StructuralDiffs != nil && !*config.StructuralDiffs && config.StructuralDiff != nil {
		return Resolved{}, newValidationError(
			"tools.lsp.structural-diff", "", "structural diff capture is explicitly disabled by structural-diffs: false",
			"Remove structural-diffs: false to enable structural-diff, or remove structural-diff to leave capture disabled.",
		)
	}
	if err := validateStructuralDiffFiles(config.StructuralDiff); err != nil {
		return Resolved{}, err
	}
	result := Resolved{
		StructuralDiffs:         config.StructuralDiff != nil || (config.StructuralDiffs != nil && *config.StructuralDiffs),
		StructuralDiffFiles:     cloneStructuralDiffConfig(config.StructuralDiff),
		AgentConfigPath:         "tools.lsp.servers",
		WarnDeprecatedAgentTrue: config.Agent != nil && *config.Agent,
	}
	diffField := ""
	if result.StructuralDiffs {
		diffField = "tools.lsp.structural-diffs"
		if config.StructuralDiff != nil {
			diffField = "tools.lsp.structural-diff"
		}
	}
	builtins, err := resolveBuiltInServers(config.Languages, diffField)
	if err != nil {
		return Resolved{}, err
	}
	for _, key := range sliceutil.SortedKeys(builtins) {
		if builtInSpecs[key].agentUnsupported && !result.StructuralDiffs && !config.MCP {
			return Resolved{}, fmt.Errorf("tools.lsp.languages: %q has no native agent LSP server; set tools.lsp.mcp: true or enable tools.lsp.structural-diffs", key)
		}
	}
	agentEnabled := config.Agent == nil || *config.Agent
	if err := config.Pins.Validate(builtins, agentEnabled, config.MCP, result.StructuralDiffs); err != nil {
		return Resolved{}, err
	}
	result.Pins = cloneInstallPins(config.Pins)
	if !agentEnabled && len(config.Servers) > 0 {
		return Resolved{}, errors.New("tools.lsp.servers requires agent LSP; use tools.lsp.languages to select trusted built-in servers for structural diffs or MCP")
	}
	if result.StructuralDiffs && len(builtins) == 0 {
		return Resolved{}, fmt.Errorf("%s requires at least one language in tools.lsp.languages", diffField)
	}
	if config.MCP {
		if len(builtins) == 0 {
			return Resolved{}, errors.New("tools.lsp.mcp requires at least one language in tools.lsp.languages: " + MCPLanguageList)
		}
		result.MCPExtensions = make(map[string]string)
		result.MCPRefactor = config.Refactor
		for _, key := range sliceutil.SortedKeys(builtins) {
			if !builtInSpecs[key].mcpSupported {
				return Resolved{}, fmt.Errorf("tools.lsp.mcp cannot safely run the %q language server; select only %s, or set mcp: false", key, MCPLanguageList)
			}
			result.MCPBackends = append(result.MCPBackends, key)
			maps.Copy(result.MCPExtensions, builtins[key].FileExtensions)
		}
	}
	if result.StructuralDiffs {
		result.AnalysisServers = make(map[string]ServerConfig, len(builtins))
		for key, server := range builtins {
			spec := builtInSpecs[key]
			server.Command = spec.analysisCommand
			if spec.analysisArgs != nil {
				server.Args = spec.analysisArgs
			}
			server.Args = slices.Clone(server.Args)
			server.FileExtensions = maps.Clone(server.FileExtensions)
			result.AnalysisServers[key] = server
		}
	}
	if agentEnabled {
		result.AgentServers = cloneServerMap(builtins)
		maps.DeleteFunc(result.AgentServers, func(key string, _ ServerConfig) bool { return builtInSpecs[key].agentUnsupported })
		maps.Copy(result.AgentServers, NormalizeServers(config.Servers))
		if err := ValidateServers(result.AgentServers, result.AgentConfigPath); err != nil {
			return Resolved{}, err
		}
	}
	return result, nil
}

// ValidateServers checks that every normalized server defines a command and at
// least one file extension mapping, reporting errors rooted at field.
func ValidateServers(servers map[string]ServerConfig, field string) error {
	normalized := NormalizeServers(servers)
	if len(normalized) == 0 {
		return nil
	}
	if field == "" {
		field = FieldName
	}
	for _, language := range sliceutil.SortedKeys(normalized) {
		config := normalized[language]
		if config.Command == "" {
			return fmt.Errorf("%s.%s.command is required", field, language)
		}
		if len(config.FileExtensions) == 0 {
			return fmt.Errorf("%s.%s.fileExtensions must define at least one file extension mapping", field, language)
		}
	}
	return nil
}

// NormalizeServers lowercases and trims language keys and trims commands in
// deterministic sorted-key order, discarding empty or duplicate normalized keys.
func NormalizeServers(servers map[string]ServerConfig) map[string]ServerConfig {
	keys := sliceutil.SortedKeys(servers)
	normalized := make(map[string]ServerConfig, len(servers))
	for _, key := range keys {
		language := strings.TrimSpace(strings.ToLower(key))
		if language == "" {
			log.Printf("Skipping invalid LSP language key: %q", key)
			continue
		}
		if _, exists := normalized[language]; exists {
			log.Printf("Duplicate LSP language key %q (normalizes to %q): entry ignored", key, language)
			continue
		}
		config := cloneServerConfig(servers[key])
		config.Command = strings.TrimSpace(config.Command)
		normalized[language] = config
	}
	return normalized
}

// SupportedLanguages returns a sorted comma-separated list of supported built-in
// language identifiers for either native agent LSP or structural-diff analysis.
func SupportedLanguages(structuralDiffs bool) string {
	var languages []string
	for _, spec := range builtInSpecs {
		if (structuralDiffs && spec.analysisCommand == "") || (!structuralDiffs && spec.agentUnsupported) {
			continue
		}
		languages = slices.AppendSeq(languages, maps.Keys(spec.languages))
	}
	slices.Sort(languages)
	return strings.Join(languages, ", ")
}

func validateStructuralDiffFiles(filters *StructuralDiffConfig) error {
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
				return newValidationError(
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

func resolveBuiltInServers(languages []string, diffField string) (map[string]ServerConfig, error) {
	structuralDiffs := diffField != ""
	servers := make(map[string]ServerConfig)
	for _, language := range languages {
		key, spec, ok := lookupBuiltInLanguage(language)
		if !ok {
			return nil, fmt.Errorf("tools.lsp.languages: unknown language %q; supported languages: %s", language, SupportedLanguages(structuralDiffs))
		}
		if structuralDiffs && spec.analysisCommand == "" {
			return nil, fmt.Errorf("tools.lsp.languages: %q does not support %s; select only %s or remove the structural diff configuration", language, diffField, SupportedLanguages(true))
		}
		server, exists := servers[key]
		if !exists {
			server = ServerConfig{
				Command:        spec.command,
				Args:           slices.Clone(spec.args),
				FileExtensions: make(map[string]string),
			}
		}
		maps.Copy(server.FileExtensions, spec.languages[language])
		servers[key] = server
	}
	return servers, nil
}

func lookupBuiltInLanguage(language string) (string, builtInSpec, bool) {
	for key, spec := range builtInSpecs {
		if _, ok := spec.languages[language]; ok {
			return key, spec, true
		}
	}
	return "", builtInSpec{}, false
}

var (
	sha256Pattern          = regexp.MustCompile(`^[0-9a-f]{64}$`)
	nodeTagPattern         = regexp.MustCompile(`^[0-9][0-9A-Za-z._-]{0,127}$`)
	jdtVersionPattern      = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-[0-9]{12}$`)
	npmVersionPattern      = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$`)
	marksmanVersionPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// Validate checks that every configured install pin matches an active built-in
// consumer and uses literal release versions and SHA-256 digests.
func (pins InstallPins) Validate(builtins map[string]ServerConfig, agent, mcp, analysis bool) error {
	for _, entry := range []struct {
		name           string
		pin            *ReleasePin
		versionPattern *regexp.Regexp
		selected       bool
	}{
		{"image", pins.Image, nodeTagPattern, mcp || analysis},
		{"java", pins.Java, jdtVersionPattern, agent && builtins["java"].Command != ""},
		{"typescript", pins.TypeScript, npmVersionPattern, (agent || mcp || analysis) && builtins["typescript"].Command != ""},
	} {
		if entry.pin == nil {
			continue
		}
		field := "tools.lsp.pins." + entry.name
		if !entry.selected {
			return fmt.Errorf("%s requires the corresponding built-in LSP consumer", field)
		}
		if !entry.versionPattern.MatchString(entry.pin.Version) || !sha256Pattern.MatchString(entry.pin.SHA256) {
			return fmt.Errorf("%s requires a literal release version and a 64-character lowercase hex SHA-256", field)
		}
	}
	if pin := pins.Markdown; pin != nil {
		if builtins["markdown"].Command == "" || (!agent && !mcp && !analysis) {
			return errors.New("tools.lsp.pins.markdown requires the built-in Markdown LSP")
		}
		if !marksmanVersionPattern.MatchString(pin.Version) || len(pin.SHA256) == 0 {
			return errors.New("tools.lsp.pins.markdown requires a literal YYYY-MM-DD release and platform SHA-256 pins")
		}
		for _, platform := range sliceutil.SortedKeys(pin.SHA256) {
			switch platform {
			case "linux-x64", "linux-arm64", "macos":
			default:
				return fmt.Errorf("tools.lsp.pins.markdown.sha256: unsupported platform %q", platform)
			}
			if !sha256Pattern.MatchString(pin.SHA256[platform]) {
				return fmt.Errorf("tools.lsp.pins.markdown.sha256.%s requires a 64-character lowercase hex SHA-256", platform)
			}
		}
	}
	return nil
}

func cloneServerConfig(src ServerConfig) ServerConfig {
	src.Args = slices.Clone(src.Args)
	src.FileExtensions = maps.Clone(src.FileExtensions)
	return src
}

func cloneServerMap(src map[string]ServerConfig) map[string]ServerConfig {
	if src == nil {
		return nil
	}
	dst := make(map[string]ServerConfig, len(src))
	for k, v := range src {
		dst[k] = cloneServerConfig(v)
	}
	return dst
}

func cloneStructuralDiffConfig(src *StructuralDiffConfig) *StructuralDiffConfig {
	if src == nil {
		return nil
	}
	return &StructuralDiffConfig{
		Includes:             slices.Clone(src.Includes),
		Excludes:             slices.Clone(src.Excludes),
		CrossRunFingerprints: src.CrossRunFingerprints,
	}
}

func cloneInstallPins(src InstallPins) InstallPins {
	var dst InstallPins
	if src.Image != nil {
		p := *src.Image
		dst.Image = &p
	}
	if src.Java != nil {
		p := *src.Java
		dst.Java = &p
	}
	if src.TypeScript != nil {
		p := *src.TypeScript
		dst.TypeScript = &p
	}
	if src.Markdown != nil {
		dst.Markdown = &MarksmanPin{
			Version: src.Markdown.Version,
			SHA256:  maps.Clone(src.Markdown.SHA256),
		}
	}
	return dst
}
