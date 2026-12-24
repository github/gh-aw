//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	"github.com/stretchr/testify/require"
)

func TestSizeAliasRouting(t *testing.T) {
	const child = "\n## agent: `helper`\n---\ndescription: Helps\nmodel: %s\n---\nReview the diff.\n"
	for _, tc := range []struct{ engine, alias, mode, provider string }{
		{"copilot", "small", "economy", "copilot"},
		{"\n  id: copilot\n  copilot-sdk: true", "medium", "balanced", "copilot"},
		{"claude", "large", "robust", "anthropic"},
		{"codex", "medium", "balanced", "openai"},
		{"pi", "small", "economy", "copilot"},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			source := routerValueBase + "engine: " + tc.engine + "\nmodel: " + tc.alias + "\n---\nMain.\n" + fmt.Sprintf(child, tc.alias)
			compiled := compileDefaultRoutingSource(t, source)
			objective, _ := routedObjective(t, compiled)
			require.Equal(t, tc.mode, objective["mode"])
			require.Contains(t, compiled.lock, `GH_AW_INFO_MODEL: "`+tc.alias+`"`)
			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_PROVIDER: "`+tc.provider+`"`)
			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_AUTO: "helper"`)
		})
	}

	for name, config := range map[string]string{
		"opt-out":                    "engine: copilot\nmodel-routing: false\n",
		"shadowed even if identical": "engine: copilot\nmodels:\n  small: [mini]\n",
		"old pin":                    "engine: copilot\nsandbox:\n  agent:\n    id: awf\n    version: v0.29.24\n",
		"no catalogue":               "engine:\n  id: copilot\n  model-catalog: false\n",
		"fallback chain":             "engine:\n  id: copilot\n  fallback-models: [copilot/gpt-5.6-luna]\n",
	} {
		t.Run(name, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, routerValueBase+config+"model: small\n---\nMain.\n"+fmt.Sprintf(child, "small"))
			requireNoDefaultRouting(t, compiled)
			require.Equal(t, "small", compiled.data.Model)
			require.NotContains(t, compiled.lock, "GH_AW_ROUTING_SUBAGENTS_FILE")
		})
	}

	t.Run("Pi default alias cannot change the size provider", func(t *testing.T) {
		source := routerValueBase + "engine: pi\nmodel: small\nmodels:\n  \"\": [openai/gpt-5.4]\n---\nMain.\n" + fmt.Sprintf(child, "medium")
		compiled := compileDefaultRoutingSource(t, source)
		routedObjective(t, compiled)
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_PROVIDER: "copilot"`)
		require.NotContains(t, compiled.lock, "secrets.OPENAI_API_KEY")
	})

	t.Run("Windows forwards staged roles to the WSL launcher", func(t *testing.T) {
		source := routerValueBase + "runs-on: windows-latest\nengine: copilot\nmodel: gpt-5.4\n---\nMain.\n" + fmt.Sprintf(child, "medium")
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		steps := lockJobs(t, compiled.lock)["agent"]["steps"].([]any)
		for _, raw := range steps {
			step := raw.(map[string]any)
			if step["name"] == copilotExecutionStepName {
				require.Equal(t, "pwsh", step["shell"])
				require.Contains(t, step["run"], "'GH_AW_ROUTED_SIZE_ALIASES'")
				return
			}
		}
		t.Fatal("no Copilot CLI launch step")
	})

	t.Run("same-engine detection inherits the original size only", func(t *testing.T) {
		compiled := compileDefaultRoutingSource(t, routerValueBase+"engine: copilot\nmodel: large\n---\nReport.\n")
		objective, _ := routedObjective(t, compiled)
		require.Equal(t, "robust", objective["mode"])
		require.Equal(t, "large", resolveThreatDetectionModel(compiled.data, "copilot", nil))
		require.Empty(t, inheritedDetectionModel(compiled.data, "claude"))
	})

	t.Run("explicit child does not override opt-out", func(t *testing.T) {
		source := routerValueBase + "engine: copilot\nmodel-routing: false\nmodel: gpt-5.4\n---\nMain.\n" + fmt.Sprintf(child, "small") +
			"\n## agent: `other`\n---\nmodel: router/economy\n---\nCheck.\n"
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		require.Contains(t, compiled.lock, "subagentsFile")
		require.NotContains(t, compiled.lock, "GH_AW_ROUTING_SUBAGENTS_AUTO")
	})

	t.Run("only direct bare unshadowed sizes", func(t *testing.T) {
		source := routerValueBase + "engine: copilot\nmodels:\n  auto: [mini]\n  custom: [small]\nmodel: large?effort=high\n---\nMain.\n" + fmt.Sprintf(child, "medium") +
			"\n## agent: `custom`\n---\nmodel: custom\n---\nCheck.\n\n## agent: `fixed`\n---\nmodel: small?effort=low\n---\nCheck.\n"
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		require.Equal(t, "large?effort=high", compiled.data.Model)
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_AUTO: "helper"`)
	})
}

func TestRoutedBaselineAuthoredModelMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		authored    bool
	}{
		{"omitted", "", false},
		{"auto", "model: auto\n", true},
		{"agent", "model: agent\n", true},
		{"pin", "model: gpt-5.4\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, routerValueBase+"engine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: balanced\n"+tc.model+"---\nMain.\n")
			require.NoError(t, compiled.err)
			if tc.authored {
				require.Contains(t, compiled.lock, `GH_AW_INFO_MODEL_AUTHORED: "true"`)
			} else {
				require.NotContains(t, compiled.lock, "GH_AW_INFO_MODEL_AUTHORED")
			}
		})
	}
}

func TestInlineSubAgentRouterValues_CompiledEngines(t *testing.T) {
	tests := []struct {
		name           string
		frontmatter    string
		subagentBlock  string
		wantProvider   string
		wantEngineID   string
		wantMainRouted bool
	}{
		{
			name:           "copilot cli pinned main with router/economy sub-agent",
			frontmatter:    "model: gpt-5.4\nengine: copilot\n",
			subagentBlock:  "## agent: `triage`\n---\nmodel: router/economy\ndescription: Classifies failures\n---\nClassify the failure.\n",
			wantProvider:   "copilot",
			wantEngineID:   "copilot",
			wantMainRouted: false,
		},
		{
			name:           "copilot cli routed main with router sub-agent",
			frontmatter:    "model: router/robust\nengine: copilot\n",
			subagentBlock:  "## agent: `triage`\n---\nmodel: router\n---\nClassify the failure.\n",
			wantProvider:   "copilot",
			wantEngineID:   "copilot",
			wantMainRouted: true,
		},
		{
			name:           "copilot sdk native openai pinned main with router/balanced sub-agent",
			frontmatter:    "model: gpt-5.4\nengine:\n  id: copilot\n  copilot-sdk: true\n  model-provider: openai\n",
			subagentBlock:  "## agent: `reviewer`\n---\nmodel: router/balanced\n---\nReview the diff.\n",
			wantProvider:   "openai",
			wantEngineID:   "copilot",
			wantMainRouted: false,
		},
		{
			name:           "claude native anthropic pinned main with router/economy sub-agent",
			frontmatter:    "model: claude-sonnet-5\nengine: claude\n",
			subagentBlock:  "## agent: `classifier`\n---\nmodel: router/economy\n---\nClassify.\n",
			wantProvider:   "anthropic",
			wantEngineID:   "claude",
			wantMainRouted: false,
		},
		{
			name:           "claude github routed main with router/robust sub-agent",
			frontmatter:    "model: router\nengine:\n  id: claude\n  model-provider: github\n",
			subagentBlock:  "## agent: `deep`\n---\nmodel: router/robust\n---\nAnalyze deeply.\n",
			wantProvider:   "copilot",
			wantEngineID:   "claude",
			wantMainRouted: true,
		},
		{
			name:           "codex native openai pinned main with router/economy sub-agent",
			frontmatter:    "model: gpt-5.4\nengine: codex\n",
			subagentBlock:  "## agent: `checker`\n---\nmodel: router/economy\n---\nCheck output.\n",
			wantProvider:   "openai",
			wantEngineID:   "codex",
			wantMainRouted: false,
		},
		{
			name:           "pi copilot pinned main with router/balanced sub-agent",
			frontmatter:    "model: copilot/claude-sonnet-5\nengine: pi\n",
			subagentBlock:  "## agent: `helper`\n---\nmodel: router/balanced\ndescription: Helps with analysis\n---\nAnalyze files.\n",
			wantProvider:   "copilot",
			wantEngineID:   "pi",
			wantMainRouted: false,
		},
		{
			name:           "pi native anthropic with model-routing false and router/economy sub-agent",
			frontmatter:    "model-routing: false\nmodel: anthropic/claude-sonnet-5\nengine: pi\n",
			subagentBlock:  "## agent: `helper`\n---\nmodel: router/economy\ndescription: Quick helper\n---\nSummarize.\n",
			wantProvider:   "anthropic",
			wantEngineID:   "pi",
			wantMainRouted: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := routerValueBase + tc.frontmatter + "---\n# Main task\nDelegate to sub-agent.\n\n" + tc.subagentBlock
			compiled := compileDefaultRoutingSource(t, source)
			require.NoError(t, compiled.err)

			configs := compiled.awfConfigs(t)
			require.Len(t, configs, 1)
			cfg := configs[0]
			require.Equal(t, true, cfg["experimental"].(map[string]any)["modelRouting"])

			routing := cfg["apiProxy"].(map[string]any)["routing"].(map[string]any)
			require.Equal(t, awfRoutingSubagentsRuntimePathExpr, routing["subagentsFile"])
			if tc.wantMainRouted {
				require.Contains(t, routing, "objective")
				require.Contains(t, routing, "task")
			} else {
				require.NotContains(t, routing, "objective")
				require.NotContains(t, routing, "task")
			}

			images := cfg["container"].(map[string]any)["images"].(map[string]any)
			require.Contains(t, images, awfImageRoleRouter, "router image must be included for routed sub-agents")

			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_FILE: ${{ runner.temp }}/awf-routing-subagents.json`)
			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_PROVIDER: "`+tc.wantProvider+`"`)
			require.Contains(t, compiled.lock, `GH_AW_ENGINE_ID: "`+tc.wantEngineID+`"`)
			require.Contains(t, compiled.lock, `\"patterns\":[]`, "routed sub-agent must emit empty compile-time attribution patterns")
			require.NotContains(t, compiled.stderr, "may be incompatible with the")
		})
	}
}

func TestInlineSubAgentRouterValues_EligibilityRejections(t *testing.T) {
	const routedHelper = "\n## agent: `helper`\n---\nmodel: router/economy\ndescription: Helper\n---\nDo work.\n"
	const pinnedDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	var seventeenAgents strings.Builder
	for i := range 17 {
		fmt.Fprintf(&seventeenAgents, "\n## agent: `helper-%02d`\n---\nmodel: router/economy\ndescription: Helper\n---\nWork.\n", i)
	}

	tests := []struct {
		name      string
		source    string
		wantError string
	}{
		{
			name:      "unsupported gemini engine",
			source:    routerValueBase + "model: gemini-2.5-pro\nengine: gemini\n---\nMain.\n" + routedHelper,
			wantError: "supported only by the built-in Copilot, Claude, Codex, and Pi engines",
		},
		{
			name:      "sandbox disabled",
			source:    "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nfeatures:\n  dangerously-disable-sandbox-agent: true\nsandbox:\n  agent: false\nmodel: gpt-5.4\nengine: copilot\n---\nMain.\n" + routedHelper,
			wantError: "requires the AWF firewall",
		},
		{
			name:      "model catalog disabled",
			source:    routerValueBase + "model: gpt-5.4\nengine:\n  id: copilot\n  model-catalog: false\n---\nMain.\n" + routedHelper,
			wantError: "engine.model-catalog: false",
		},
		{
			name:      "AWF version older than v0.29.25",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    version: v0.29.24\n---\nMain.\n" + routedHelper,
			wantError: "requires AWF and an apiProxy image at v0.29.25 or newer",
		},
		{
			name:      "AWF version latest rejected",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    version: latest\n---\nMain.\n" + routedHelper,
			wantError: "requires AWF and an apiProxy image at v0.29.25 or newer",
		},
		{
			name: "closed sandbox.agent.images missing router role",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    images:\n" +
				"      squid: registry.example.com/awf/squid:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      agent: registry.example.com/awf/agent:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      api-proxy: registry.example.com/awf/api-proxy:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      cli-proxy: registry.example.com/awf/cli-proxy:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"---\nMain.\n" + routedHelper,
			wantError: "requires a router entry when sandbox.agent.images is configured",
		},
		{
			name: "closed sandbox.agent.images with old api-proxy tag",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    images:\n" +
				"      squid: registry.example.com/awf/squid:v0.29.24@sha256:" + pinnedDigest + "\n" +
				"      agent: registry.example.com/awf/agent:v0.29.24@sha256:" + pinnedDigest + "\n" +
				"      api-proxy: registry.example.com/awf/api-proxy:v0.29.24@sha256:" + pinnedDigest + "\n" +
				"      cli-proxy: registry.example.com/awf/cli-proxy:v0.29.24@sha256:" + pinnedDigest + "\n" +
				"      router: registry.example.com/awf/router:v0.29.24@sha256:" + pinnedDigest + "\n" +
				"---\nMain.\n" + routedHelper,
			wantError: "requires AWF and an apiProxy image at v0.29.25 or newer",
		},
		{
			name:      "COPILOT_PROVIDER_WIRE_MODEL override",
			source:    routerValueBase + "model: gpt-5.4\nengine:\n  id: copilot\n  env:\n    COPILOT_PROVIDER_WIRE_MODEL: gpt-5.4\n---\nMain.\n" + routedHelper,
			wantError: "COPILOT_PROVIDER_WIRE_MODEL",
		},
		{
			name:      "workflow wire model override",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nenv:\n  COPILOT_PROVIDER_WIRE_MODEL: gpt-5.4\n---\nMain.\n" + routedHelper,
			wantError: "cannot be combined with COPILOT_PROVIDER_WIRE_MODEL",
		},
		{
			name:      "workflow Copilot provider endpoint override",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nenv:\n  COPILOT_PROVIDER_BASE_URL: https://byok.example.com/v1\n---\nMain.\n" + routedHelper,
			wantError: "does not support custom Copilot targets",
		},
		{
			name:      "engine disables catalogue via environment",
			source:    routerValueBase + "model: gpt-5.4\nengine:\n  id: copilot\n  env:\n    GH_AW_MODEL_CATALOG: 'false'\n---\nMain.\n" + routedHelper,
			wantError: "requires the live model catalogue",
		},
		{
			name:      "router experiment variant",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nexperiments:\n  child: [router/economy, gpt-5.4]\n---\nMain.\n" + strings.Replace(routedHelper, "model: router/economy", "model: ${{ experiments.child }}", 1),
			wantError: "router values are not supported as sub-agent experiment variants",
		},
		{
			name:      "conflicting Codex provider override",
			source:    routerValueBase + "model: gpt-5.4\nengine:\n  id: codex\n  env:\n    GH_AW_LLM_PROVIDER: github\n---\nMain.\n" + routedHelper,
			wantError: "GH_AW_LLM_PROVIDER overrides the provider",
		},
		{
			name:      "custom AWF launcher",
			source:    routerValueBase + "strict: false\nmodel: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    command: custom-awf\n---\nMain.\n" + routedHelper,
			wantError: "requires the managed AWF launcher",
		},
		{
			name:      "pi google provider unsupported",
			source:    routerValueBase + "model: google/gemini-2.5-pro\nengine: pi\n---\nMain.\n" + routedHelper,
			wantError: `Pi resolves to "google"`,
		},
		{
			name:      "claude custom native api-target",
			source:    routerValueBase + "model: claude-sonnet-5\nengine:\n  id: claude\n  api-target: proxy.example.com\n---\nMain.\n" + routedHelper,
			wantError: "native HTTPS endpoint",
		},
		{
			name:      "reserved role name main",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `main`\n---\nmodel: router/economy\n---\nWork.\n",
			wantError: "role name 'main' is reserved",
		},
		{
			name:      "role cannot be attributed",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n" + strings.Replace(routedHelper, "description: Helper", "name: _reviewer", 1),
			wantError: "invalid routed sub-agent role name",
		},
		{
			name:      "routed role collides with pinned role",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n" + routedHelper + "\n## agent: `pinned`\n---\nname: helper\nmodel: gpt-5.4\n---\nWork.\n",
			wantError: "duplicate routed sub-agent role name",
		},
		{
			name:      "Codex description-only role cannot launch",
			source:    routerValueBase + "model: gpt-5.4\nengine: codex\n---\nMain.\n" + strings.Replace(routedHelper, "Do work.\n", "", 1),
			wantError: "require non-empty instructions",
		},
		{
			name:      "empty prompt and description",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `empty`\n---\nmodel: router/economy\n---\n",
			wantError: "require non-empty instructions",
		},
		{
			name:      "copilot description-only routed sub-agent requires instructions body",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `triage`\n---\nmodel: router/economy\ndescription: Classifies failures\n---\n",
			wantError: "require non-empty instructions",
		},
		{
			name:      "copilot BYOK base URL rejected",
			source:    routerValueBase + "model: gpt-5.4\nengine:\n  id: copilot\n  env:\n    COPILOT_PROVIDER_BASE_URL: https://byok.example.com/v1\n---\nMain.\n" + routedHelper,
			wantError: "does not support custom Copilot targets or BYOK overrides",
		},
		{
			name:      "copilot custom sandbox target rejected",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    targets:\n      copilot:\n        auth-header: x-api-key\n---\nMain.\n" + routedHelper,
			wantError: "does not support custom Copilot targets or BYOK overrides",
		},
		{
			name:      "more than 16 routed sub-agents",
			source:    routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n" + seventeenAgents.String(),
			wantError: "at most 16 routed inline sub-agents",
		},
		{
			name:      "arc-dind runner topology",
			source:    routerValueBase + "runner:\n  topology: arc-dind\nmodel: gpt-5.4\nengine: copilot\n---\nMain.\n" + routedHelper,
			wantError: "Docker-in-Docker",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, tc.source)
			require.ErrorContains(t, compiled.err, tc.wantError)
		})
	}

	t.Run("copilot token-broker rejected", func(t *testing.T) {
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot"},
			TokenBroker: tokenbroker.Resolved{CopilotRequest: true},
			Network:     NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			SubAgents: []parser.InlineSubAgent{
				{Name: "helper", Content: "---\nmodel: router/economy\n---\nClassify.\n"},
			},
		}
		err := validateSubagentModelRouting(workflowEngineSettings(data), "copilot")
		require.ErrorContains(t, err, "Copilot token-broker")
	})

	t.Run("explicit frontmatter name aligns attribution role key", func(t *testing.T) {
		source := routerValueBase + "model: router\nengine: copilot\n---\n# Main\nDelegate.\n\n## agent: `review`\n---\nname: reviewer\nmodel: router/economy\n---\nReview the diff.\n"
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		require.Contains(t, compiled.lock, `\"name\":\"reviewer\"`, "attribution declaration must match staged/launched role name")
		require.Contains(t, compiled.lock, `\"patterns\":[]`)
	})

	t.Run("subagentsFile-only AWF config satisfies embedded schema", func(t *testing.T) {
		data := &WorkflowData{
			Engine:  &EngineConfig{ID: "copilot"},
			Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			SubAgents: []parser.InlineSubAgent{
				{Name: "helper", Content: "---\nmodel: router/economy\n---\nClassify.\n"},
			},
		}
		configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{
			EngineName:     "copilot",
			AllowedDomains: "github.com",
			Run:            NewMainEngineRun(data),
		})
		require.NoError(t, err)
		require.NoError(t, validateAWFConfigJSON(configJSON))
		require.Contains(t, configJSON, `"subagentsFile":"${RUNNER_TEMP}/awf-routing-subagents.json"`)
		require.NotContains(t, configJSON, `"objective"`)
		require.NotContains(t, configJSON, `"task"`)
	})
}

func TestInlineSubAgentAutoModel_UnifiedRouterStaging(t *testing.T) {
	tests := []struct {
		name           string
		frontmatter    string
		subagentBlock  string
		wantProvider   string
		wantEngineID   string
		wantMainRouted bool
		wantRoleName   string
	}{
		{
			name:           "copilot cli pinned main with bare auto sub-agent",
			frontmatter:    "model: gpt-5.4\nengine: copilot\n",
			subagentBlock:  "## agent: `triage`\n---\nmodel: auto\ndescription: Classifies failures\n---\nClassify the failure.\n",
			wantProvider:   "copilot",
			wantEngineID:   "copilot",
			wantMainRouted: false,
		},
		{
			name:           "copilot cli routed main with copilot/auto?effort=medium and explicit name",
			frontmatter:    "model: router\nengine: copilot\n",
			subagentBlock:  "## agent: `review`\n---\nname: reviewer\nmodel: copilot/auto?effort=medium\n---\nReview the diff.\n",
			wantProvider:   "copilot",
			wantEngineID:   "copilot",
			wantMainRouted: true,
			wantRoleName:   "reviewer",
		},
		{
			name:           "copilot sdk native openai pinned main with openai/auto?effort=high",
			frontmatter:    "model: gpt-5.4\nengine:\n  id: copilot\n  copilot-sdk: true\n  model-provider: openai\n",
			subagentBlock:  "## agent: `reviewer`\n---\nmodel: openai/auto?effort=high\n---\nReview the diff.\n",
			wantProvider:   "openai",
			wantEngineID:   "copilot",
			wantMainRouted: false,
		},
		{
			name:           "claude native anthropic routed main with anthropic/auto",
			frontmatter:    "model: router\nengine: claude\n",
			subagentBlock:  "## agent: `classifier`\n---\nmodel: anthropic/auto\n---\nClassify.\n",
			wantProvider:   "anthropic",
			wantEngineID:   "claude",
			wantMainRouted: true,
		},
		{
			name:           "codex native openai pinned main with auto?effort=low",
			frontmatter:    "model: gpt-5.4\nengine: codex\n",
			subagentBlock:  "## agent: `checker`\n---\nmodel: auto?effort=low\n---\nCheck output.\n",
			wantProvider:   "openai",
			wantEngineID:   "codex",
			wantMainRouted: false,
		},
		{
			name:           "pi copilot pinned main with auto sub-agent",
			frontmatter:    "model: copilot/claude-sonnet-5\nengine: pi\n",
			subagentBlock:  "## agent: `helper`\n---\nmodel: auto\ndescription: Helps with analysis\n---\nAnalyze files.\n",
			wantProvider:   "copilot",
			wantEngineID:   "pi",
			wantMainRouted: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			source := routerValueBase + tc.frontmatter + "---\n# Main task\nDelegate to sub-agent.\n\n" + tc.subagentBlock
			compiled := compileDefaultRoutingSource(t, source)
			require.NoError(t, compiled.err)

			configs := compiled.awfConfigs(t)
			require.Len(t, configs, 1)
			cfg := configs[0]
			require.Equal(t, true, cfg["experimental"].(map[string]any)["modelRouting"])

			routing := cfg["apiProxy"].(map[string]any)["routing"].(map[string]any)
			require.Equal(t, awfRoutingSubagentsRuntimePathExpr, routing["subagentsFile"])
			if tc.wantMainRouted {
				require.Contains(t, routing, "objective")
				require.Contains(t, routing, "task")
			} else {
				require.NotContains(t, routing, "objective")
				require.NotContains(t, routing, "task")
			}

			images := cfg["container"].(map[string]any)["images"].(map[string]any)
			require.Contains(t, images, awfImageRoleRouter, "router image must be included for auto-routed sub-agents")

			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_FILE: ${{ runner.temp }}/awf-routing-subagents.json`)
			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_PROVIDER: "`+tc.wantProvider+`"`)
			require.Contains(t, compiled.lock, `GH_AW_ENGINE_ID: "`+tc.wantEngineID+`"`)
			stem := strings.Split(tc.subagentBlock, "`")[1]
			require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_AUTO: "`+stem+`"`)
			require.Contains(t, compiled.lock, nodeRuntimeResolutionCommand+` "${RUNNER_TEMP}/gh-aw/actions/stage_routing_subagents.cjs" --drop-unstaged-auto`)
			require.NotContains(t, compiled.lock, `GH_AW_MODEL_ROUTING_DISABLED`)
			if tc.wantRoleName != "" {
				require.Contains(t, compiled.lock, `\"name\":\"`+tc.wantRoleName+`\"`)
			}
			require.NotContains(t, compiled.stderr, "may be incompatible with the")
		})
	}
}

func TestInlineSubAgentAutoModel_HostRuntimeMapping(t *testing.T) {
	catalog := NewEngineCatalog(NewEngineRegistry())
	catalog.Register(&EngineDefinition{ID: "copilot", RuntimeID: "claude"})
	c := NewCompiler(WithEngineCatalog(catalog))
	source := routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `helper`\n---\nmodel: anthropic/auto\n---\nHelp.\n"
	data, err := c.ParseWorkflowString(source, "mapped.md")
	require.NoError(t, err)
	require.Equal(t, "claude", c.engineRuntimeID(data.Engine.ID))
	lock, err := c.CompileToYAML(data, "mapped.md")
	require.NoError(t, err)
	require.NotContains(t, lock, "GH_AW_ROUTING_SUBAGENTS_FILE")
	require.NotContains(t, lock, "awf-routing-subagents.json")
}

func TestInlineSubAgentAutoModel_CleanRollbackWithoutErrors(t *testing.T) {
	const autoHelper = "\n## agent: `helper`\n---\nmodel: auto\ndescription: Helper\n---\nDo work.\n"
	const pinnedDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "prefix match does not opt a configured engine into implicit routing",
			source: routerValueBase + "model: gpt-5.4\nengine: codex-experimental\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "model-routing false opts out",
			source: routerValueBase + "model-routing: false\nmodel: gpt-5.4\nengine: copilot\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "shadowed models.auto alias",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nmodels:\n  auto: [claude-haiku-4.5]\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "sandbox disabled",
			source: "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nfeatures:\n  dangerously-disable-sandbox-agent: true\nsandbox:\n  agent: false\nmodel: gpt-5.4\nengine: copilot\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "model catalog disabled",
			source: routerValueBase + "model: gpt-5.4\nengine:\n  id: copilot\n  model-catalog: false\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "older AWF pin v0.29.24",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    version: v0.29.24\n---\nMain.\n" + autoHelper,
		},
		{
			name: "closed sandbox.agent.images without router role",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    images:\n" +
				"      squid: registry.example.com/awf/squid:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      agent: registry.example.com/awf/agent:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      api-proxy: registry.example.com/awf/api-proxy:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"      cli-proxy: registry.example.com/awf/cli-proxy:v0.29.25@sha256:" + pinnedDigest + "\n" +
				"---\nMain.\n" + autoHelper,
		},
		{
			name:   "unsupported google provider on Pi",
			source: routerValueBase + "model: google/gemini-2.5-pro\nengine: pi\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "workflow COPILOT_PROVIDER_WIRE_MODEL env override",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\nenv:\n  COPILOT_PROVIDER_WIRE_MODEL: gpt-5.4\n---\nMain.\n" + autoHelper,
		},
		{
			name:   "mismatched provider prefix openai/auto on copilot",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `helper`\n---\nmodel: openai/auto\n---\nDo work.\n",
		},
		{
			name:   "empty body on copilot auto sub-agent",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `helper`\n---\nmodel: auto\ndescription: Helper\n---\n",
		},
		{
			name:   "invalid role name on auto sub-agent",
			source: routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n\n## agent: `helper`\n---\nname: _helper\nmodel: auto\n---\nDo work.\n",
		},
		{
			name:   "legacy AWF --image-registry selector conflicts with synthesized router manifest",
			source: routerValueBase + "strict: false\nmodel: gpt-5.4\nengine: copilot\nsandbox:\n  agent:\n    id: awf\n    args: ['--image-registry', 'registry.example.com/awf']\n---\nMain.\n" + autoHelper,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, tc.source)
			require.NoError(t, compiled.err, "ineligible or opted-out auto sub-agent must compile without error")
			require.NotContains(t, compiled.lock, "GH_AW_ROUTING_SUBAGENTS_FILE")
			require.NotContains(t, compiled.lock, "GH_AW_ROUTING_SUBAGENTS_AUTO")
			require.NotContains(t, compiled.lock, "subagentsFile")
		})
	}

	t.Run("overriding models.large alone does not shadow built-in models.auto", func(t *testing.T) {
		source := routerValueBase + "model: gpt-5.4\nengine: copilot\nmodels:\n  large: [gpt-5.4]\n---\nMain.\n" + autoHelper
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_FILE: ${{ runner.temp }}/awf-routing-subagents.json`)
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_AUTO: "helper"`)
	})

	t.Run("17 shuffled auto sub-agents admit first 16 by filename stem matching host stager", func(t *testing.T) {
		var blocks strings.Builder
		blocks.WriteString("\n## agent: `a-first`\n---\nmodel: small\n---\nDo not displace auto roles.\n")
		for i := 16; i >= 0; i-- {
			fmt.Fprintf(&blocks, "\n## agent: `agent-%02d`\n---\nname: role-%02d\nmodel: auto\n---\nWork %d.\n", i, i, i)
		}
		source := routerValueBase + "model: gpt-5.4\nengine: copilot\n---\nMain.\n" + blocks.String()
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		var wantStems []string
		for i := range 16 {
			wantStems = append(wantStems, fmt.Sprintf("agent-%02d", i))
		}
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_AUTO: "`+strings.Join(wantStems, ",")+`"`)
		require.Contains(t, compiled.lock, `\"name\":\"role-00\"`)
		require.Contains(t, compiled.lock, `\"name\":\"role-16\"`, "a role beyond the cap can still select through an active router")
	})

	t.Run("model-routing false with explicit router sub-agent signals opt-out for auto siblings", func(t *testing.T) {
		source := routerValueBase + "model-routing: false\nmodel: gpt-5.4\nengine: copilot\n---\nMain.\n\n" +
			"## agent: `routed`\n---\nmodel: router/economy\n---\nClassify.\n\n" +
			"## agent: `auto-sibling`\n---\nmodel: auto\n---\nSummarize.\n"
		compiled := compileDefaultRoutingSource(t, source)
		require.NoError(t, compiled.err)
		require.Contains(t, compiled.lock, `GH_AW_ROUTING_SUBAGENTS_FILE: ${{ runner.temp }}/awf-routing-subagents.json`)
		require.NotContains(t, compiled.lock, "GH_AW_ROUTING_SUBAGENTS_AUTO")
		require.Contains(t, compiled.lock, `GH_AW_MODEL_ROUTING_DISABLED: "1"`)
	})
}
