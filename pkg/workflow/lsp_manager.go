package workflow

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var lspManagerLog = logger.New("workflow:lsp_manager")

// LSPServerConfig describes a language server and its file selectors.
type LSPServerConfig = lsp.ServerConfig

// LSPManager handles LSP configuration normalization, validation, and generation.
type LSPManager struct {
	servers map[string]LSPServerConfig
}

func NewLSPManager(servers map[string]LSPServerConfig) *LSPManager {
	return &LSPManager{servers: lsp.NormalizeServers(servers)}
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
	return lsp.ValidateServers(m.servers, field)
}

func (m *LSPManager) CopilotLSPServers() map[string]LSPServerConfig {
	if !m.HasServers() {
		return nil
	}
	result := make(map[string]LSPServerConfig, len(m.servers))
	maps.Copy(result, m.servers)
	return result
}

// Zero values keep install scripts disabled and npm cooldown enabled.
type lspInstallOptions struct {
	pins                                                  LSPInstallPins
	isolated, windows, runInstallScripts, disableCooldown bool
}

// GenerateInstallSteps returns install steps for external callers. A nil workflow
// keeps npm install scripts disabled and cooldown enabled.
func (m *LSPManager) GenerateInstallSteps(data *WorkflowData) []GitHubActionStep {
	var opts lspInstallOptions
	if data != nil {
		opts.pins = data.EffectiveTools().LSP.Pins
		opts.windows = isWindowsWSLRunner(data.RunsOn)
		opts.runInstallScripts = data.Runtimes.RunInstallScripts
		opts.disableCooldown = !resolveRuntimeCooldown(data.Runtimes, "node")
	}
	var steps []GitHubActionStep
	for _, step := range m.generateInstallSteps(opts) {
		steps = append(steps, workflowyaml.EngineStep(step))
	}
	return steps
}

func pinnedLSPInstall(name, command string, timeout int) actions.RunStep {
	var step actions.RunStep
	step.Name, step.Run, step.TimeoutMinutes = name, command, timeout
	step.Shell = "bash --noprofile --norc -eo pipefail {0}"
	step.SetEnv("BASH_ENV", actions.Literal(""))
	return step
}

func (m *LSPManager) generateInstallSteps(opts lspInstallOptions) []actions.RunStep {
	if !m.HasServers() {
		return nil
	}

	pins, isolated := opts.pins, opts.isolated
	runInstallScripts, cooldownEnabled := opts.runInstallScripts, !opts.disableCooldown

	var steps []actions.RunStep
	for _, language := range slices.Sorted(maps.Keys(m.servers)) {
		spec, ok := lspInstallSpecs[language]
		builtIn, hasBuiltIn := lsp.BuiltIn(language)
		if !ok || !hasBuiltIn || isolated && !builtIn.AnalysisSupported || !isolated && !builtIn.AgentSupported {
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

		var step actions.RunStep
		switch {
		case language == "typescript":
			step = appendNpmLSPInstallPolicy(generateTypeScriptLSPInstallStep(pins.TypeScript), runInstallScripts, cooldownEnabled)
			if opts.windows {
				// Only the trusted installer may forward registry credentials to WSL.
				names := append(slices.Sorted(maps.Keys(step.Env)), "NPM_CONFIG_REGISTRY", "NPM_CONFIG_USERCONFIG", "NODE_AUTH_TOKEN")
				step.Shell = "pwsh"
				step.Run = strings.Join(windowsWSLRunWrapper(step.Run, names), "\n") + "\n"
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

func generateNpmLSPInstallStep(spec lspInstallSpec, effectiveVersion string, runInstallScripts, cooldownEnabled, isolated bool) actions.RunStep {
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
	var step actions.RunStep
	step.Name, step.Run = spec.StepName, strings.Join(args, " ")
	if isolated {
		step = isolatedLSPInstallStep(step.Name, step.Run)
	}
	return appendNpmLSPInstallPolicy(step, runInstallScripts, cooldownEnabled)
}

func appendNpmLSPInstallPolicy(step actions.RunStep, runInstallScripts, cooldownEnabled bool) actions.RunStep {
	if !runInstallScripts {
		step.SetEnv("NPM_CONFIG_IGNORE_SCRIPTS", actions.Literal("true"))
	}
	if cooldownEnabled {
		step.SetEnv("NPM_CONFIG_MIN_RELEASE_AGE", actions.Literal(strconv.Itoa(npmDefaultCooldownDays)))
	}
	step.TimeoutMinutes = 10
	return step
}

func generateNonNpmLSPInstallStep(language string, spec lspInstallSpec, effectiveVersion string, isolated bool) actions.RunStep {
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
	default:
		installCmd = "rustup component add rust-analyzer"
	}
	var step actions.RunStep
	step.Name, step.Run = spec.StepName, installCmd
	if isolated {
		step = isolatedLSPInstallStep(spec.StepName, `GOBIN="`+lspAnalysisDir+`/bin" GOENV=off GOWORK=off GOTOOLCHAIN=local `+installCmd)
	}
	step.TimeoutMinutes = 10
	return step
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
	AnalysisNpmArgs    []string // additional flags for isolated npm installs
	StepName           string
	NpmPackages        []string          // Non-nil: install these packages globally via npm (respects RunInstallScripts + cooldown)
	NpmPackageVersions map[string]string // Default pinned version for each npm package; key = package name
	DefaultVersion     string            // Default pinned version for non-npm installs
	RuntimeID          string            // runtime manager ID for the runtime needed to run this LSP server
}

var lspInstallSpecs = map[string]lspInstallSpec{
	"csharp": {
		StepName: "Install pinned Roslyn C# language server",
	},
	"go": {
		StepName:       "Install Go LSP dependencies",
		DefaultVersion: goplsVersion,
		RuntimeID:      "go",
	},
	"java": {
		StepName: "Install Java LSP dependencies",
	},
	"markdown": {
		StepName: "Install Markdown LSP dependencies",
	},
	"python": {
		AnalysisNpmArgs:    []string{"--omit=optional"},
		StepName:           "Install Python LSP dependencies",
		NpmPackages:        []string{"pyright"},
		NpmPackageVersions: map[string]string{"pyright": "1.1.399"},
		RuntimeID:          "node",
	},
	"rust": {
		StepName:  "Install Rust LSP dependencies",
		RuntimeID: "", // Rust is not in knownRuntimes; runtime setup is done via rustup
	},
	"typescript": {
		RuntimeID: "node",
	},
	"yaml": {
		StepName:           "Install YAML LSP dependencies",
		NpmPackages:        []string{"yaml-language-server"},
		NpmPackageVersions: map[string]string{"yaml-language-server": "1.15.0"},
		RuntimeID:          "node",
	},
}
