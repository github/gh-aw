//go:build !integration

package workflow

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBehaviorDefinedEngineProxyProviderHostsAreNotAgentEgress(t *testing.T) {
	for _, path := range []string{
		"../../.github/workflows/shared/factory.md",
		"../../.github/workflows/shared/mini-swe-agent.md",
		"../../.github/workflows/shared/langgraph.md",
		"../../.github/workflows/shared/aider.md",
		"../../.github/workflows/shared/crush.md",
		"../../.github/workflows/shared/deepseek-harness.md",
		"../../.github/workflows/shared/goose.md",
		"../../.github/workflows/shared/opencode.md",
	} {
		var definition struct {
			Engine EngineDefinition `yaml:"engine"`
		}
		readConformanceFrontmatter(t, path, &definition)
		engine, err := NewBehaviorDefinedEngine(&definition.Engine)
		require.NoError(t, err, path)
		require.NotNil(t, definition.Engine.Behaviors.Network, path)

		for provider, host := range definition.Engine.Behaviors.Network.ProviderDomains {
			t.Run(definition.Engine.ID+"/"+provider, func(t *testing.T) {
				data := &WorkflowData{
					DisplayName: definition.Engine.ID,
					Model:       provider + "/fixture-model",
					Engine:      &EngineConfig{ID: definition.Engine.ID, Version: definition.Engine.Version},
					Network:     NetworkPermissions{Allowed: []string{}},
				}
				assert.NotContains(t, emittedAWFAllowedDomains(t, engine, data), host)

				data.Network.Allowed = []string{host}
				assert.Contains(t, emittedAWFAllowedDomains(t, engine, data), host)
			})
		}
	}

	t.Run("vendor bundle opt-in remains available", func(t *testing.T) {
		var definition struct {
			Engine EngineDefinition `yaml:"engine"`
		}
		readConformanceFrontmatter(t, "../../.github/workflows/shared/aider.md", &definition)
		engine, err := NewBehaviorDefinedEngine(&definition.Engine)
		require.NoError(t, err)
		data := &WorkflowData{
			DisplayName: definition.Engine.ID,
			Model:       "copilot/fixture-model",
			Engine:      &EngineConfig{ID: definition.Engine.ID, Version: definition.Engine.Version},
			Network:     NetworkPermissions{Allowed: []string{"copilot-vendor"}},
		}
		assert.Contains(t, emittedAWFAllowedDomains(t, engine, data), "api.enterprise.githubcopilot.com")
	})
}

func TestBehaviorDefinedEngineDirectProviderDomainsRemainAvailable(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(&EngineDefinition{
		ID: "direct-provider",
		Behaviors: &EngineBehaviorDefinition{
			Network: &EngineNetworkDefinition{
				ProviderDomains: map[string]string{"openai": "api.openai.com"},
			},
			Execution: &EngineExecutionDefinition{},
		},
	})
	require.NoError(t, err)

	data := &WorkflowData{
		Model:   "openai/fixture-model",
		Engine:  &EngineConfig{ID: "direct-provider"},
		Network: NetworkPermissions{Allowed: []string{}},
	}
	assert.Contains(t, domainSet(t, engine.allowedDomains(NewMainEngineRun(data))), "api.openai.com")
}

func TestAgentFirewallDomainsUsesDurableExecutionProviderMode(t *testing.T) {
	definition := &EngineDefinition{
		ID: "durable-provider-mode",
		Behaviors: &EngineBehaviorDefinition{
			Network: &EngineNetworkDefinition{
				Defaults:        []string{"agent.example.com"},
				ProviderDomains: map[string]string{"openai": "api.openai.com"},
			},
			Execution: &EngineExecutionDefinition{
				CommandName:     "ordinary",
				ProviderEnvMode: behaviorProviderEnvModeUniversalLLMConsumer,
			},
			Durable: &EngineDurableDefinition{
				Files:     []string{"/tmp/gh-aw/agent/example/sessions"},
				Execution: &EngineExecutionDefinition{CommandName: "durable"},
			},
		},
	}
	engine, err := NewBehaviorDefinedEngine(definition)
	require.NoError(t, err)
	registry := NewEngineRegistry()
	require.NoError(t, registry.Register(engine))
	catalog := NewEngineCatalog(registry)
	catalog.Register(definition)
	compiler := NewCompiler(WithEngineCatalog(catalog))
	data := &WorkflowData{
		Model:   "openai/fixture-model",
		Engine:  &EngineConfig{ID: definition.ID},
		Network: NetworkPermissions{Allowed: []string{}},
	}

	allowed, _, err := compiler.AgentFirewallDomains(data)
	require.NoError(t, err)
	assert.NotContains(t, allowed, "api.openai.com")

	data.Engine.Durable = &DurableConfig{}
	allowed, _, err = compiler.AgentFirewallDomains(data)
	require.NoError(t, err)
	assert.Contains(t, allowed, "agent.example.com")
	assert.Contains(t, allowed, "api.openai.com")
}

func TestNativeEngineVendorOptInPreservesMCPGatewayProxyCompatibility(t *testing.T) {
	tests := []struct {
		id           string
		path         string
		vendorSet    string
		vendorHosts  []string
		downloadHost string
	}{
		{
			id: "cursor", path: "../../.github/workflows/shared/cursor.md",
			vendorSet: "cursor-vendor",
			vendorHosts: []string{
				"api2.cursor.sh", "agentn.global.api5.cursor.sh",
			},
			downloadHost: "downloads.cursor.com",
		},
		{
			id: "kiro", path: "../../.github/workflows/shared/kiro.md",
			vendorSet: "kiro-vendor",
			vendorHosts: []string{
				"runtime.us-east-1.kiro.dev", "management.us-east-1.kiro.dev",
				"cognito-identity.us-east-1.amazonaws.com",
				"codewhisperer.us-east-1.amazonaws.com", "q.us-east-1.amazonaws.com",
			},
			downloadHost: "prod.download.cli.kiro.dev",
		},
	}
	gatewayDomains := []string{
		"host.docker.internal", "github.com", "raw.githubusercontent.com",
		"api.github.com", "objects.githubusercontent.com",
	}

	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			var definition struct {
				Engine EngineDefinition `yaml:"engine"`
			}
			readConformanceFrontmatter(t, test.path, &definition)
			engine, err := NewBehaviorDefinedEngine(&definition.Engine)
			require.NoError(t, err)
			require.NotNil(t, definition.Engine.Behaviors.MCP)

			data := &WorkflowData{
				DisplayName: test.id,
				Model:       test.id + "/auto",
				Engine:      &EngineConfig{ID: test.id},
				Network:     NetworkPermissions{Allowed: []string{}},
			}
			defaultAllowList := emittedAWFAllowedDomains(t, engine, data)
			for _, host := range gatewayDomains {
				assert.Contains(t, defaultAllowList, host, "gateway/GitHub transport baseline must remain available")
			}
			for _, host := range append(test.vendorHosts, test.downloadHost) {
				assert.NotContains(t, defaultAllowList, host, "vendor and download egress must not be granted by default")
			}

			data.Network.Allowed = []string{test.vendorSet}
			optedInAllowList := emittedAWFAllowedDomains(t, engine, data)
			for _, host := range test.vendorHosts {
				assert.Contains(t, optedInAllowList, host, "explicit vendor opt-in must restore engine API access")
			}
			assert.Contains(t, optedInAllowList, test.downloadHost, "explicit vendor opt-in must allow the CLI download")

			assert.Contains(t, definition.Engine.Behaviors.MCP.ConfigAdapter, "host.docker.internal")
			assert.Contains(t, definition.Engine.Behaviors.MCP.ConfigAdapter, "${gatewayURL}/mcp/")
		})
	}
}

func emittedAWFAllowedDomains(t *testing.T, engine *BehaviorDefinedEngine, data *WorkflowData) []string {
	t.Helper()
	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
		EngineName:     engine.GetID(),
		Run:            NewMainEngineRun(data),
		AllowedDomains: engine.allowedDomains(NewMainEngineRun(data)),
	})
	require.NoError(t, err)

	var config struct {
		Network *AWFNetworkConfig `json:"network"`
	}
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	if config.Network == nil {
		return nil
	}
	return config.Network.AllowDomains
}
