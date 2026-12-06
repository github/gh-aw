package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var lspManagerLog = logger.New("workflow:lsp_manager")

// LSPServerConfig describes a language server and its file selectors.
type LSPServerConfig struct {
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	FileExtensions map[string]string `json:"fileExtensions,omitempty"`
	// Version pins the package version for the language server. When set, it overrides the
	// built-in default version for known LSP servers that support overrides. Has no effect
	// for custom servers not in the built-in install spec table. TypeScript and Markdown
	// only support their pinned versions.
	Version string `json:"version,omitempty"`
}

// LSPManager handles LSP configuration normalization, validation, and generation.
type LSPManager struct {
	servers map[string]LSPServerConfig
}

func NewLSPManager(servers map[string]LSPServerConfig) *LSPManager {
	// Sort keys for deterministic normalization order so that when two keys
	// collapse to the same lowercase value (e.g. "TypeScript" and "typescript"),
	// the lexicographically first original key always wins and the duplicate is
	// logged rather than silently lost.
	keys := make([]string, 0, len(servers))
	for k := range servers {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	normalized := make(map[string]LSPServerConfig, len(servers))
	for _, key := range keys {
		language := strings.TrimSpace(strings.ToLower(key))
		if language == "" {
			lspManagerLog.Printf("Skipping invalid LSP language key: %q", key)
			continue
		}
		if _, exists := normalized[language]; exists {
			lspManagerLog.Printf("Duplicate LSP language key %q (normalizes to %q): entry ignored", key, language)
			continue
		}
		config := servers[key]
		config.Command = strings.TrimSpace(config.Command)
		normalized[language] = config
	}
	return &LSPManager{servers: normalized}
}

func (m *LSPManager) HasServers() bool {
	return m != nil && len(m.servers) > 0
}

func (m *LSPManager) Validate() error {
	return m.validateAt("lsp")
}

func (m *LSPManager) validateAt(field string) error {
	if !m.HasServers() {
		return nil
	}
	for _, language := range slices.Sorted(maps.Keys(m.servers)) {
		config := m.servers[language]
		if config.Command == "" {
			return fmt.Errorf("%s.%s.command is required", field, language)
		}
		if len(config.FileExtensions) == 0 {
			return fmt.Errorf("%s.%s.fileExtensions must define at least one file extension mapping", field, language)
		}
	}
	return nil
}

func (m *LSPManager) CopilotLSPServers() map[string]LSPServerConfig {
	if !m.HasServers() {
		return nil
	}
	result := make(map[string]LSPServerConfig, len(m.servers))
	maps.Copy(result, m.servers)
	return result
}

// GenerateInstallSteps generates GitHub Actions steps that install the LSP server
// binary dependencies for all configured LSP servers.
//
// For npm-based servers the generated install command respects the workflow's
// runtime-manager settings:
//   - workflowData.RunInstallScripts (runtimes.node.run-install-scripts) controls
//     whether NPM_CONFIG_IGNORE_SCRIPTS is injected (default: scripts disabled).
//   - resolveRuntimeCooldown (runtimes.node.cooldown) controls whether
//     NPM_CONFIG_MIN_RELEASE_AGE is injected (default: cooldown enabled).
//
// Pass nil for workflowData to get secure defaults (scripts disabled, cooldown on).
func (m *LSPManager) GenerateInstallSteps(workflowData *WorkflowData) []GitHubActionStep {
	var pins LSPInstallPins
	if workflowData != nil {
		pins = workflowData.lspPins
	}
	return m.generateInstallSteps(workflowData, false, pins)
}

func (m *LSPManager) generateInstallSteps(workflowData *WorkflowData, isolated bool, pins LSPInstallPins) []GitHubActionStep {
	if !m.HasServers() {
		return nil
	}

	// Determine npm install policy from runtime-manager settings.
	// Defaults match the runtime manager's secure defaults:
	//   - NPM_CONFIG_IGNORE_SCRIPTS ON (supply-chain protection)
	//   - cooldown ON (NPM_CONFIG_MIN_RELEASE_AGE)
	runInstallScripts := false
	cooldownEnabled := true
	if workflowData != nil {
		runInstallScripts = workflowData.RunInstallScripts
		cooldownEnabled = resolveRuntimeCooldown(workflowData, "node")
	}

	var steps []GitHubActionStep
	for _, language := range slices.Sorted(maps.Keys(m.servers)) {
		spec, ok := lspInstallSpecs[language]
		if !ok || isolated && spec.AnalysisCommand == "" || !isolated && spec.AgentUnsupported {
			continue
		}

		// Resolve effective version: frontmatter overrides the spec default.
		// Strip any leading 'v' prefix so both "0.17.0" and "v0.17.0" are handled
		// consistently, avoiding malformed version strings like "@vv0.17.0".
		config := m.servers[language]
		effectiveVersion := ""
		if !isolated {
			effectiveVersion = strings.TrimPrefix(config.Version, "v")
		}

		var step GitHubActionStep
		switch {
		case language == "typescript":
			step = appendNpmLSPInstallPolicy(generateTypeScriptLSPInstallStep(pins.TypeScript), runInstallScripts, cooldownEnabled)
			if workflowData != nil && isWindowsWSLRunner(workflowData.RunsOn) {
				step = renderWindowsTypeScriptLSPInstallStep(step)
			}
		case language == "java":
			if config.Command != javaLSPCommand {
				continue
			}
			step = generateJavaLSPInstallStep(spec.StepName, pins.Java)
		case language == "csharp":
			step = csharpInstallStep(spec.StepName, csharpAnalysisDir)
		case language == "markdown":
			step = generateMarkdownLSPInstallStep(spec.StepName, isolated, pins.Markdown)
		case len(spec.NpmPackages) > 0:
			step = generateNpmLSPInstallStep(spec, effectiveVersion, runInstallScripts, cooldownEnabled, isolated)
		default:
			step = generateNonNpmLSPInstallStep(language, spec, effectiveVersion, isolated)
		}
		steps = append(steps, step)
	}

	return steps
}

func generateNpmLSPInstallStep(spec lspInstallSpec, effectiveVersion string, runInstallScripts, cooldownEnabled, isolated bool) GitHubActionStep {
	args := []string{"npm", "install", "-g"}
	if isolated {
		args = append(args, `--prefix "`+lspAnalysisDir+`"`)
		args = append(args, spec.AnalysisNpmArgs...)
	}
	// The primary (last) package is the LSP binary; only its version is overridden.
	var primaryPkg string
	for _, pkg := range spec.NpmPackages {
		primaryPkg = pkg
	}
	for _, pkg := range spec.NpmPackages {
		ver := spec.NpmPackageVersions[pkg]
		if pkg == primaryPkg && effectiveVersion != "" {
			ver = effectiveVersion
		}
		if ver != "" {
			args = append(args, pkg+"@"+ver)
		} else {
			args = append(args, pkg)
		}
	}
	step := GitHubActionStep{
		"      - name: " + spec.StepName,
		"        run: " + strings.Join(args, " "),
	}
	if isolated {
		step = isolatedLSPInstallStep(spec.StepName, strings.Join(args, " "))
	}
	return appendNpmLSPInstallPolicy(step, runInstallScripts, cooldownEnabled)
}

func appendNpmLSPInstallPolicy(step GitHubActionStep, runInstallScripts, cooldownEnabled bool) GitHubActionStep {
	if !runInstallScripts || cooldownEnabled {
		step = append(step, "        env:")
	}
	if !runInstallScripts {
		step = append(step, "          NPM_CONFIG_IGNORE_SCRIPTS: 'true'")
	}
	if cooldownEnabled {
		step = append(step,
			fmt.Sprintf("          NPM_CONFIG_MIN_RELEASE_AGE: '%d'", npmDefaultCooldownDays),
		)
	}
	return append(step, "        timeout-minutes: 10")
}

func generateNonNpmLSPInstallStep(language string, spec lspInstallSpec, effectiveVersion string, isolated bool) GitHubActionStep {
	ver := spec.DefaultVersion
	if effectiveVersion != "" {
		ver = effectiveVersion
	}
	var installCmd string
	switch language {
	case "go":
		if ver != "" {
			installCmd = "go install golang.org/x/tools/gopls@v" + ver
		} else {
			installCmd = "go install golang.org/x/tools/gopls@latest"
		}
	case "ruby":
		if ver != "" {
			installCmd = "gem install solargraph -v " + ver
		} else {
			installCmd = "gem install solargraph"
		}
	default:
		installCmd = "rustup component add rust-analyzer"
	}
	if isolated {
		return append(isolatedLSPInstallStep(spec.StepName, `GOBIN="`+lspAnalysisDir+`/bin" GOENV=off GOWORK=off GOTOOLCHAIN=local `+installCmd),
			"        timeout-minutes: 10")
	}
	return GitHubActionStep{
		"      - name: " + spec.StepName,
		"        run: " + installCmd,
		"        timeout-minutes: 10",
	}
}

// RuntimeRequirements returns the set of runtime requirements for all configured LSP
// servers. These are returned as [RuntimeRequirement] values so that the caller can
// feed them into the standard runtime manager (DetectRuntimeRequirements /
// GenerateRuntimeSetupSteps), which emits properly SHA-pinned setup actions.
//
// Only languages that have a matching entry in knownRuntimes are included; languages
// whose runtime is not tracked by the runtime manager (e.g. "rust") are silently
// skipped — their install commands still appear in GenerateInstallSteps.
func (m *LSPManager) RuntimeRequirements() []RuntimeRequirement {
	if !m.HasServers() {
		return nil
	}

	seen := make(map[string]struct{})
	var result []RuntimeRequirement

	for _, language := range slices.Sorted(maps.Keys(m.servers)) {
		spec, ok := lspInstallSpecs[language]
		if !ok || spec.RuntimeID == "" {
			continue
		}
		if _, ok := seen[spec.RuntimeID]; ok {
			continue
		}
		seen[spec.RuntimeID] = struct{}{}
		runtime := findRuntimeByID(spec.RuntimeID)
		if runtime == nil {
			lspManagerLog.Printf("LSP language %q specifies unknown runtime ID %q; skipping runtime requirement", language, spec.RuntimeID)
			continue
		}
		result = append(result, RuntimeRequirement{
			Runtime:  runtime,
			Version:  "",
			Cooldown: true,
		})
	}
	return result
}

type lspInstallSpec struct {
	Command            string
	Args               []string
	AnalysisCommand    string                       // absolute command inside the isolated analysis container
	AnalysisArgs       []string                     // optional override of Args in the analysis container
	AnalysisNpmArgs    []string                     // additional flags for isolated npm installs
	Languages          map[string]map[string]string // selectable language ID -> extension -> LSP language ID
	StepName           string
	NpmPackages        []string          // Non-nil: install these packages globally via npm (respects RunInstallScripts + cooldown)
	NpmPackageVersions map[string]string // Default pinned version for each npm package; key = package name
	DefaultVersion     string            // Default pinned version for non-npm installs (go, gem)
	RuntimeID          string            // runtime manager ID for the runtime needed to run this LSP server
	AgentUnsupported   bool              // never offered to the agent as a native LSP server
}

var lspInstallSpecs = map[string]lspInstallSpec{
	// Roslyn would load repository projects and run MSBuild for the agent, so C# is available only
	// to isolated consumers that disable project loading.
	"csharp": {
		AnalysisCommand:  "/usr/bin/env",
		AnalysisArgs:     csharpAnalysisArgs,
		Languages:        map[string]map[string]string{"csharp": {".cs": "csharp"}},
		StepName:         "Install pinned Roslyn C# language server",
		AgentUnsupported: true,
	},
	"go": {
		Command:         "gopls",
		AnalysisCommand: "/tools/bin/gopls",
		Languages:       map[string]map[string]string{"go": {".go": "go"}},
		StepName:        "Install Go LSP dependencies",
		DefaultVersion:  "0.18.1",
		RuntimeID:       "go",
	},
	"java": {
		Command:   javaLSPCommand,
		Languages: map[string]map[string]string{"java": {".java": "java"}},
		StepName:  "Install Java LSP dependencies",
	},
	"markdown": {
		Command:         "marksman",
		Args:            []string{"server"},
		AnalysisCommand: "/tools/bin/marksman",
		Languages:       map[string]map[string]string{"markdown": {".md": "markdown", ".markdown": "markdown"}},
		StepName:        "Install Markdown LSP dependencies",
	},
	"python": {
		Command: "pyright-langserver",
		Args:    []string{"--stdio"},
		// Pyright otherwise looks up a Python interpreter on PATH.
		AnalysisCommand:    "/usr/bin/env",
		AnalysisArgs:       []string{"PATH=/nonexistent", "/usr/local/bin/node", "/tools/bin/pyright-langserver", "--stdio"},
		AnalysisNpmArgs:    []string{"--omit=optional"},
		Languages:          map[string]map[string]string{"python": {".py": "python", ".pyi": "python"}},
		StepName:           "Install Python LSP dependencies",
		NpmPackages:        []string{"pyright"},
		NpmPackageVersions: map[string]string{"pyright": "1.1.399"},
		RuntimeID:          "node",
	},
	"ruby": {
		Command:        "solargraph",
		Args:           []string{"stdio"},
		Languages:      map[string]map[string]string{"ruby": {".rb": "ruby", ".rake": "ruby", ".gemspec": "ruby"}},
		StepName:       "Install Ruby LSP dependencies",
		DefaultVersion: "0.50.0",
		RuntimeID:      "ruby",
	},
	"rust": {
		Command:   "rust-analyzer",
		Languages: map[string]map[string]string{"rust": {".rs": "rust"}},
		StepName:  "Install Rust LSP dependencies",
		RuntimeID: "", // Rust is not in knownRuntimes; runtime setup is done via rustup
	},
	"typescript": {
		Command:         "typescript-language-server",
		Args:            []string{"--stdio"},
		AnalysisCommand: "/typescript/node_modules/.bin/typescript-language-server",
		Languages: map[string]map[string]string{
			"javascript": {".js": "javascript", ".jsx": "javascriptreact", ".mjs": "javascript", ".cjs": "javascript"},
			"typescript": {".ts": "typescript", ".tsx": "typescriptreact", ".mts": "typescript", ".cts": "typescript"},
		},
		RuntimeID: "node",
	},
	"yaml": {
		Command:            "yaml-language-server",
		Args:               []string{"--stdio"},
		AnalysisCommand:    "/tools/bin/yaml-language-server",
		Languages:          map[string]map[string]string{"yaml": {".yaml": "yaml", ".yml": "yaml"}},
		StepName:           "Install YAML LSP dependencies",
		NpmPackages:        []string{"yaml-language-server"},
		NpmPackageVersions: map[string]string{"yaml-language-server": "1.15.0"},
		RuntimeID:          "node",
	},
}
