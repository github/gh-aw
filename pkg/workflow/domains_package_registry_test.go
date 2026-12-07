//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// GitHub Packages is a documented exception, tested separately below.
var packageRegistryDomains = []string{
	"registry.npmjs.org",
	"registry.npmjs.com",
	"pypi.org",
	"files.pythonhosted.org",
}

var githubPackageRegistryDomains = []string{
	"npm.pkg.github.com",
	"nuget.pkg.github.com",
	"maven.pkg.github.com",
	"rubygems.pkg.github.com",
}

// AWF treats both bare domains and leading wildcards as suffix rules. Do not use
// matchesDomain here: that helper intentionally has different classification semantics.
func awfDomainAllowsHost(rule, host string) bool {
	suffix := strings.TrimPrefix(rule, "*.")
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func awfDomainRulesOverlap(a, b string) bool {
	return awfDomainAllowsHost(a, strings.TrimPrefix(b, "*.")) ||
		awfDomainAllowsHost(b, strings.TrimPrefix(a, "*."))
}

func TestAWFDomainRulesOverlap(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"*.googleapis.com", "storage.googleapis.com", true},
		{"googleapis.com", "maven-central.storage-download.googleapis.com", true},
		{"github.com", "npm.pkg.github.com", true},
		{"api.github.com", "npm.pkg.github.com", false},
		{"generativelanguage.googleapis.com", "storage.googleapis.com", false},
		{"*.pythonhosted.org", "files.pythonhosted.org", true},
		{"*.example.com", "*.nested.example.com", true},
		{"example.com", "*.example.com", true},
		{"example.com", "notexample.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.a+"/"+tt.b, func(t *testing.T) {
			assert.Equal(t, tt.want, awfDomainRulesOverlap(tt.a, tt.b))
			assert.Equal(t, tt.want, awfDomainRulesOverlap(tt.b, tt.a))
		})
	}
}

func TestChromeDomainsRequireSeparateOptIns(t *testing.T) {
	tests := []struct {
		ecosystem string
		host      string
	}{
		{"gemini-vendor", "generativelanguage.googleapis.com"},
		{"node", "storage.googleapis.com"},
		{"go", "storage.googleapis.com"},
		{"dart", "storage.googleapis.com"},
		{"java", "maven-central.storage-download.googleapis.com"},
		{"java", "maven.google.com"},
		{"java", "dl.google.com"},
		{"linux-distros", "packages.cloud.google.com"},
	}
	for _, tt := range tests {
		t.Run(tt.ecosystem+"/"+tt.host, func(t *testing.T) {
			for _, optIn := range []bool{false, true} {
				allowed := []string{"chrome"}
				if optIn {
					allowed = append(allowed, tt.ecosystem)
				}
				domains := GetAllowedDomains(&NetworkPermissions{Allowed: allowed})
				reachable := false
				for _, rule := range domains {
					reachable = reachable || awfDomainAllowsHost(rule, tt.host)
				}
				assert.Equal(t, optIn, reachable, "host %q with %q opt-in=%t", tt.host, tt.ecosystem, optIn)
			}
		})
	}
}

// allEngines is the set of engines whose default domain lists are asserted below.
var allEngines = []constants.EngineName{
	constants.CopilotEngine,
	constants.ClaudeEngine,
	constants.CodexEngine,
	constants.GeminiEngine,
	constants.AgyEngine,
	constants.PiEngine,
}

func domainSet(t *testing.T, csv string) map[string]struct{} {
	t.Helper()
	set := make(map[string]struct{})
	for d := range strings.SplitSeq(csv, ",") {
		d = strings.TrimSpace(d)
		if d != "" {
			set[d] = struct{}{}
		}
	}
	return set
}

// TestEngineDefaultDomainsExcludePackageRegistries verifies that selecting an engine alone
// never grants access to npm or PyPI. Engine CLIs and SDKs are installed by trusted runner
// steps outside the AWF sandbox, so registries do not belong in the engine default lists.
func TestEngineDefaultDomainsExcludePackageRegistries(t *testing.T) {
	for _, engine := range allEngines {
		t.Run(string(engine), func(t *testing.T) {
			defaults, err := GetDefaultDomainsForEngine(engine, "")
			require.NoError(t, err)
			for _, registry := range packageRegistryDomains {
				for _, rule := range defaults {
					assert.False(t, awfDomainAllowsHost(rule, registry),
						"engine %q rule %q must not allow package registry %q", engine, rule, registry)
				}
			}
		})
	}

	// Pi's provider-specific and static default lists must be clean too.
	for _, registry := range packageRegistryDomains {
		assert.NotContains(t, PiBaseDefaultDomains, registry)
		assert.NotContains(t, PiDefaultDomains, registry)
	}
}

// TestEngineDefaultDomainsKeepTransportDomains verifies that the static engine sets retain
// gateway/GitHub transport without granting direct vendor model API egress.
func TestEngineDefaultDomainsKeepTransportDomains(t *testing.T) {
	required := map[constants.EngineName][]string{
		constants.CopilotEngine: {"host.docker.internal"},
		constants.ClaudeEngine:  {"host.docker.internal"},
		constants.CodexEngine:   {"host.docker.internal"},
		constants.GeminiEngine:  {"host.docker.internal"},
		constants.PiEngine:      {"host.docker.internal"},
	}
	directAPIs := map[constants.EngineName]string{
		constants.CopilotEngine: "api.githubcopilot.com",
		constants.ClaudeEngine:  "api.anthropic.com",
		constants.CodexEngine:   "api.openai.com",
		constants.GeminiEngine:  "generativelanguage.googleapis.com",
		constants.PiEngine:      "api.githubcopilot.com",
	}

	for engine, domains := range required {
		t.Run(string(engine), func(t *testing.T) {
			var defaults []string
			if engine == constants.PiEngine {
				defaults = PiDefaultDomains
			} else {
				var err error
				defaults, err = GetDefaultDomainsForEngine(engine, "")
				require.NoError(t, err)
			}
			for _, domain := range domains {
				assert.Contains(t, defaults, domain,
					"engine %q must keep required transport domain %q", engine, domain)
			}
			assert.NotContains(t, defaults, directAPIs[engine],
				"engine %q transport defaults must not grant direct model API egress", engine)
		})
	}
}

type engineEcosystemDomainOverlap struct {
	engine, rule, ecosystem, domain string
}

func engineDefaultEcosystemOverlaps(ecosystems, defaults map[string][]string) []engineEcosystemDomainOverlap {
	// These categories describe shared transport or vendor services rather than
	// gated package ecosystems.
	excludedEcosystems := []string{
		"chrome", "codex-vendor", "copilot-vendor", "defaults", "dev-tools", "gemini-vendor",
		"fonts", "gh-aw", "github", "github-actions", "local", "threat-detection",
	}

	var overlaps []engineEcosystemDomainOverlap
	for ecosystem, domains := range ecosystems {
		if slices.Contains(excludedEcosystems, ecosystem) {
			continue
		}
		for engine, rules := range defaults {
			for _, domain := range domains {
				for _, rule := range rules {
					if rule == "github.com" && slices.Contains(githubPackageRegistryDomains, domain) {
						continue
					}
					if awfDomainRulesOverlap(rule, domain) {
						overlaps = append(overlaps, engineEcosystemDomainOverlap{engine, rule, ecosystem, domain})
					}
				}
			}
		}
	}
	return overlaps
}

// Compare effective suffix/wildcard coverage, not just identical strings. Only the
// exact github.com rule may overlap the four documented GitHub Packages hosts.
func TestEngineDefaultDomainsDoNotOverlapEcosystems(t *testing.T) {
	ecosystems := getLoadedDomainSets().Ecosystems
	require.NotEmpty(t, ecosystems)
	assert.Empty(t, engineDefaultEcosystemOverlaps(ecosystems, engineDefaultDomainSets),
		"package ecosystems require explicit opt-in via network.allowed or runtimes")
}

func TestBehaviorDefinedEngineDefaultsDoNotOverlapEcosystems(t *testing.T) {
	paths, err := filepath.Glob("../../.github/workflows/shared/*.md")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	defaults := make(map[string][]string)
	checkedBehaviorDefinedEngines := 0
	for _, path := range paths {
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		frontmatter, err := parser.ExtractFrontmatterFromContent(strings.TrimPrefix(string(content), "\uFEFF"))
		require.NoError(t, err, path)
		if _, ok := frontmatter.Frontmatter["engine"]; !ok {
			continue
		}
		frontmatterYAML, err := yaml.Marshal(frontmatter.Frontmatter)
		require.NoError(t, err, path)
		var parsedFrontmatter struct {
			Engine yaml.Node `yaml:"engine"`
		}
		require.NoError(t, yaml.Unmarshal(frontmatterYAML, &parsedFrontmatter), path)
		require.Equal(t, yaml.MappingNode, parsedFrontmatter.Engine.Kind, path)
		var definition EngineDefinition
		require.NoError(t, parsedFrontmatter.Engine.Decode(&definition), path)
		if definition.Behaviors == nil || definition.Behaviors.Network == nil {
			continue
		}
		checkedBehaviorDefinedEngines++
		network := definition.Behaviors.Network
		defaults[path+"/defaults"] = expandAllowedDomains(network.Defaults)
		for provider, domain := range network.ProviderDomains {
			defaults[path+"/provider/"+provider] = []string{domain}
		}
	}
	require.NotEmpty(t, defaults, "shared behavior-defined engines must be checked")
	require.Equal(t, 10, checkedBehaviorDefinedEngines, "all behavior-defined engines with network policies must be checked")
	assert.Empty(t, engineDefaultEcosystemOverlaps(getLoadedDomainSets().Ecosystems, defaults),
		"behavior-defined engine defaults and provider domains require the same package ecosystem opt-in as static engines")
}

func TestEngineDefaultEcosystemOverlapGuard(t *testing.T) {
	tests := []struct {
		engine, rule, ecosystem, domain string
	}{
		{"copilot", "*.bazel.build", "bazel", "releases.bazel.build"},
		{"copilot", "*.docker.io", "containers", "*.docker.io"},
		{"copilot", "*.debian.org", "linux-distros", "deb.debian.org"},
		{"threat-detection", "*.bazel.build", "bazel", "releases.bazel.build"},
		{"threat-detection", "*.docker.io", "containers", "*.docker.io"},
		{"threat-detection", "*.debian.org", "linux-distros", "deb.debian.org"},
		{"threat-detection", "*.npmjs.org", "node", "registry.npmjs.org"},
		{"threat-detection", "registry.npmjs.org", "node", "registry.npmjs.org"},
		{"threat-detection", "pypi.org", "python", "pypi.org"},
		{"copilot", "registry.npmjs.org", "node", "registry.npmjs.org"},
		{"copilot", "*.github.com", "node", "npm.pkg.github.com"},
		{"threat-detection", "*.github.com", "node", "npm.pkg.github.com"},
		{"mini-swe-agent", "pypi.org", "python", "pypi.org"},
		{"mini-swe-agent", "files.pythonhosted.org", "python", "files.pythonhosted.org"},
		{"shared/mini-swe-agent.md/defaults", "pypi.org", "python-native", "pypi.org"},
		{"shared/mini-swe-agent.md/defaults", "files.pythonhosted.org", "python-native", "*.pythonhosted.org"},
	}
	for _, tt := range tests {
		t.Run(tt.engine+"/"+tt.rule, func(t *testing.T) {
			defaults := maps.Clone(engineDefaultDomainSets)
			defaults[tt.engine] = append(slices.Clone(defaults[tt.engine]), tt.rule)
			assert.Contains(t, engineDefaultEcosystemOverlaps(getLoadedDomainSets().Ecosystems, defaults),
				engineEcosystemDomainOverlap{tt.engine, tt.rule, tt.ecosystem, tt.domain})
		})
	}

	t.Run("new ecosystems are checked automatically", func(t *testing.T) {
		ecosystems := maps.Clone(getLoadedDomainSets().Ecosystems)
		ecosystems["future-packages"] = []string{"registry.example.com"}
		defaults := map[string][]string{"copilot": {"*.example.com"}}
		assert.Equal(t, []engineEcosystemDomainOverlap{
			{"copilot", "*.example.com", "future-packages", "registry.example.com"},
		}, engineDefaultEcosystemOverlaps(ecosystems, defaults))
	})

	t.Run("exact exceptions remain allowed", func(t *testing.T) {
		defaults := map[string][]string{
			"copilot":          {"github.com"},
			"threat-detection": {"github.com"},
		}
		assert.Empty(t, engineDefaultEcosystemOverlaps(getLoadedDomainSets().Ecosystems, defaults))
	})
}

func TestGitHubTransportPackageRegistryException(t *testing.T) {
	// Direct repository clone/web access needs github.com. AWF has no exact-host-only
	// spelling, so that capability also permits GitHub Packages without a language opt-in.
	sets := map[string][]string{"github": getEcosystemDomains("github")}
	maps.Copy(sets, engineDefaultDomainSets)
	for name, domains := range sets {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, domains, "github.com", "preserve direct GitHub repository access")
			for _, registry := range githubPackageRegistryDomains {
				assert.True(t, awfDomainAllowsHost("github.com", registry))
				assert.NotContains(t, domains, registry, "do not add registries as transport hosts")
			}
		})
	}

	t.Run("explicit package restriction preserves repository access", func(t *testing.T) {
		network := &NetworkPermissions{Allowed: []string{"github"}, Blocked: []string{"pkg.github.com"}}
		allowed := GetAllowedDomains(network)
		blocked := GetBlockedDomains(network)
		for _, host := range append([]string{"github.com", "api.github.com"}, githubPackageRegistryDomains...) {
			reachable, denied := false, false
			for _, rule := range allowed {
				reachable = reachable || awfDomainAllowsHost(rule, host)
			}
			for _, rule := range blocked {
				denied = denied || awfDomainAllowsHost(rule, host)
			}
			assert.Equal(t, !slices.Contains(githubPackageRegistryDomains, host), reachable && !denied, host)
		}
	})
}

func TestBehaviorEngineGitHubTransportEffectiveRules(t *testing.T) {
	baseline := []string{"host.docker.internal", "github.com", "raw.githubusercontent.com"}
	native := append(slices.Clone(baseline), "api.github.com", "objects.githubusercontent.com")
	for _, tt := range []struct {
		name     string
		expected []string
	}{
		{"aider", native},
		{"crush", append(slices.Clone(native), "release-assets.githubusercontent.com")},
		{"deepseek-harness", native},
		{"goose", append(slices.Clone(native), "release-assets.githubusercontent.com")},
		{"opencode", baseline},
		{"cursor", native},
		{"kiro", native},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source, err := os.ReadFile("../../.github/workflows/shared/" + tt.name + ".md")
			require.NoError(t, err)
			parts := strings.SplitN(string(source), "---", 3)
			require.Len(t, parts, 3)
			var frontmatter struct {
				Engine EngineDefinition `yaml:"engine"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))
			engine, err := NewBehaviorDefinedEngine(&frontmatter.Engine)
			require.NoError(t, err)
			for _, config := range []struct {
				name    string
				allowed []string
				blocked []string
			}{
				{name: "empty"},
				{name: "node", allowed: []string{"node"}},
				{name: "dotnet", allowed: []string{"dotnet"}},
				{name: "java", allowed: []string{"java"}},
				{name: "ruby", allowed: []string{"ruby"}},
				{name: "blocked despite opt-in", allowed: []string{"node"}, blocked: []string{"pkg.github.com"}},
			} {
				t.Run(config.name, func(t *testing.T) {
					data := &WorkflowData{
						Model:              "copilot/auto",
						EngineConfig:       &EngineConfig{ID: tt.name},
						NetworkPermissions: &NetworkPermissions{Allowed: config.allowed, Blocked: config.blocked, ExplicitlyDefined: true},
					}
					command := engine.buildFirewallCommand(frontmatter.Engine.Behaviors.Execution, data, "/tmp/gh-aw/agent-stdio.log", "agent", UniversalLLMBackendCopilot)
					allowed := firewallDomainRules(t, command, "allowDomains")
					if len(config.allowed) == 0 {
						assert.ElementsMatch(t, tt.expected, allowed)
					} else {
						assert.Contains(t, allowed, getEcosystemDomains(config.allowed[0])[0])
					}
					var blocked []string
					if len(config.blocked) > 0 {
						blocked = firewallDomainRules(t, command, "blockDomains")
						assert.Equal(t, config.blocked, blocked)
					}
					for _, host := range append([]string{"github.com", "api.github.com"}, githubPackageRegistryDomains...) {
						reachable, denied := false, false
						for _, rule := range allowed {
							reachable = reachable || awfDomainAllowsHost(rule, host)
						}
						for _, rule := range blocked {
							denied = denied || awfDomainAllowsHost(rule, host)
						}
						assert.Equal(t, len(config.blocked) == 0 || !slices.Contains(githubPackageRegistryDomains, host), reachable && !denied, host)
					}
				})
			}
		})
	}
}

// TestNetworkPermissionsGatePackageRegistries is the end-to-end guarantee: a restrictive
// network configuration excludes package registries, and explicit ecosystem opt-in
// (network.allowed or runtimes) brings them back.
func TestNetworkPermissionsGatePackageRegistries(t *testing.T) {
	tests := []struct {
		name              string
		network           *NetworkPermissions
		runtimes          map[string]any
		expectContains    []string
		expectNotContains []string
	}{
		{
			name:              "deny-all network excludes registries",
			network:           &NetworkPermissions{Allowed: []string{}},
			expectNotContains: packageRegistryDomains,
		},
		{
			name:              "defaults + github excludes registries",
			network:           &NetworkPermissions{Allowed: []string{"defaults", "github"}},
			expectContains:    []string{"github.com"},
			expectNotContains: packageRegistryDomains,
		},
		{
			name:              "nil network excludes registries",
			network:           nil,
			expectNotContains: packageRegistryDomains,
		},
		{
			name:              "explicit node ecosystem includes npm but not pypi",
			network:           &NetworkPermissions{Allowed: []string{"defaults", "node"}},
			expectContains:    []string{"registry.npmjs.org"},
			expectNotContains: []string{"pypi.org", "files.pythonhosted.org"},
		},
		{
			name:              "explicit python ecosystem includes pypi but not npm",
			network:           &NetworkPermissions{Allowed: []string{"defaults", "python"}},
			expectContains:    []string{"pypi.org", "files.pythonhosted.org"},
			expectNotContains: []string{"registry.npmjs.org"},
		},
		{
			name:           "node runtime declaration includes npm",
			network:        &NetworkPermissions{Allowed: []string{"defaults"}},
			runtimes:       map[string]any{"node": map[string]any{"version": "24"}},
			expectContains: []string{"registry.npmjs.org"},
		},
		{
			name:           "python runtime declaration includes pypi",
			network:        &NetworkPermissions{Allowed: []string{"defaults"}},
			runtimes:       map[string]any{"python": map[string]any{"version": "3.12"}},
			expectContains: []string{"pypi.org", "files.pythonhosted.org"},
		},
	}

	for _, tt := range tests {
		for _, engine := range allEngines {
			t.Run(tt.name+"/"+string(engine), func(t *testing.T) {
				result, err := GetAllowedDomainsForEngineWithModel(engine, "", tt.network, nil, tt.runtimes)
				require.NoError(t, err)
				domains := domainSet(t, result)

				for _, expected := range tt.expectContains {
					assert.Contains(t, domains, expected,
						"engine %q should allow %q for %s", engine, expected, tt.name)
				}
				for _, unexpected := range tt.expectNotContains {
					for rule := range domains {
						assert.False(t, awfDomainAllowsHost(rule, unexpected),
							"engine %q rule %q must not allow %q for %s", engine, rule, unexpected, tt.name)
					}
				}
			})
		}
	}
}
