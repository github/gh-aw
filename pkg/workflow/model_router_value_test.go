//go:build !integration

package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/require"
)

const routerValueBase = "---\non: workflow_dispatch\npermissions:\n  contents: read\n"

var awInfoModelConfigPattern = regexp.MustCompile(`GH_AW_INFO_MODEL_CONFIG: '([^']*)'`)

// routedObjective returns the routing objective and candidate models of the
// compiled workflow's (single) routed AWF config.
func routedObjective(t *testing.T, c defaultRoutingCompilation) (map[string]any, any) {
	t.Helper()
	require.NoError(t, c.err)
	configs := c.awfConfigs(t)
	require.Len(t, configs, 1, "an explicit router value must not be runtime-guarded")
	routing, ok := configs[0]["apiProxy"].(map[string]any)["routing"].(map[string]any)
	require.True(t, ok, "routing config must be emitted")
	return routing["objective"].(map[string]any), routing["candidateModels"]
}

func TestCompileRouterModelValue_Accepted(t *testing.T) {
	for _, tc := range []struct {
		name       string
		files      map[string]string
		mode       string
		requested  string
		candidates any
		disallowed any
	}{
		{
			name:      "model: router",
			files:     map[string]string{"main.md": routerValueBase + "model: router\nengine: copilot\n---\nReport.\n"},
			mode:      "auto",
			requested: "router",
		},
		{
			name:      "model: router/economy",
			files:     map[string]string{"main.md": routerValueBase + "model: router/economy\nengine: copilot\n---\nReport.\n"},
			mode:      "economy",
			requested: "router/economy",
		},
		{
			name:      "engine.model router/balanced",
			files:     map[string]string{"main.md": routerValueBase + "engine:\n  id: copilot\n  model: router/balanced\n---\nReport.\n"},
			mode:      "balanced",
			requested: "router/balanced",
		},
		{
			name:      "engine.model router value wins over top-level pinned model",
			files:     map[string]string{"main.md": routerValueBase + "model: gpt-5.6-luna\nengine:\n  id: copilot\n  model: router/robust\n---\nReport.\n"},
			mode:      "robust",
			requested: "router/robust",
		},
		{
			name:      "engine.model router value wins over top-level router value",
			files:     map[string]string{"main.md": routerValueBase + "model: router/economy\nengine:\n  id: copilot\n  model: router/balanced\n---\nReport.\n"},
			mode:      "balanced",
			requested: "router/balanced",
		},
		{
			name:       "claude on github keeps the claude family",
			files:      map[string]string{"main.md": routerValueBase + "model: router\nengine:\n  id: claude\n  model-provider: github\n---\nReport.\n"},
			mode:       "auto",
			requested:  "router",
			candidates: []any{"github-copilot/claude-*"},
		},
		{
			name:       "models.blocked narrows the routed choice",
			files:      map[string]string{"main.md": routerValueBase + "model: router/robust\nengine: copilot\nmodels:\n  blocked: [\"claude-opus-*\"]\n---\nReport.\n"},
			mode:       "robust",
			requested:  "router/robust",
			disallowed: []any{"claude-opus-*"},
		},
		{
			name: "router value in an imported shared file",
			files: map[string]string{
				"main.md":           routerValueBase + "engine: copilot\nimports:\n  - shared/routing.md\n---\nReport.\n",
				"shared/routing.md": "---\nmodel: router/economy\n---\n# Shared\n",
			},
			mode:      "economy",
			requested: "router/economy",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileDefaultRoutingFiles(t, tc.files)
			objective, candidates := routedObjective(t, compiled)
			require.Equal(t, map[string]any{"goal": "cost", "mode": tc.mode}, objective)
			if tc.candidates != nil {
				require.Equal(t, tc.candidates, candidates)
			}
			if tc.disallowed != nil {
				proxy := compiled.awfConfigs(t)[0]["apiProxy"].(map[string]any)
				require.Equal(t, tc.disallowed, proxy["disallowedModels"])
			}
			require.Empty(t, compiled.data.Model, "a router value is not a model")
			require.NotContains(t, compiled.stderr, defaultRoutingNoticeMarker, "an explicit router value is not the implicit default")
			require.NotContains(t, compiled.lock, "id: resolve-model-routing", "an explicit router value is not runtime-guarded")
			require.Contains(t, compiled.lock, `"requested":"`+tc.requested+`"`)
		})
	}
}

func TestCompileRouterModelValue_ImportedValueLosesToOwnModel(t *testing.T) {
	compiled := compileDefaultRoutingFiles(t, map[string]string{
		"main.md":           routerValueBase + "model: gpt-5.6-luna\nengine: copilot\nimports:\n  - shared/routing.md\n---\nReport.\n",
		"shared/routing.md": "---\nmodel: router/economy\n---\n# Shared\n",
	})
	require.NoError(t, compiled.err)
	require.Equal(t, "gpt-5.6-luna", compiled.data.Model)
	require.NotContains(t, compiled.lock, `\"routing\":{`)
	require.NotContains(t, compiled.lock, "router/economy")
}

// A router value compiles to the same routing configuration as the matching
// engine.model-routing block; only the recorded requested value differs.
func TestCompileRouterModelValue_EquivalentToModelRoutingBlock(t *testing.T) {
	for _, tc := range []struct{ value, mode string }{
		{"router", "auto"},
		{"router/economy", "economy"},
		{"router/balanced", "balanced"},
		{"router/robust", "robust"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			routed := compileDefaultRoutingSource(t, routerValueBase+"model: "+tc.value+"\nengine: copilot\n---\nReport.\n")
			explicit := compileDefaultRoutingSource(t, routerValueBase+"engine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: "+tc.mode+"\n---\nReport.\n")
			require.NoError(t, routed.err)
			require.NoError(t, explicit.err)
			require.Equal(t, explicit.awfConfigs(t), routed.awfConfigs(t))

			routedConfig := lockModelConfig(t, routed.lock)
			explicitConfig := lockModelConfig(t, explicit.lock)
			routedRouting := routedConfig["routing"].(map[string]any)
			require.Equal(t, tc.value, routedRouting["requested"])
			delete(routedRouting, "requested")
			require.Equal(t, explicitConfig, routedConfig)
		})
	}
}

func TestCompileRouterModelValue_TopLevelShortlist(t *testing.T) {
	const list = "allowed-models: [gpt-5.6-luna, claude-haiku-4.5]\n"
	const block = "model-routing:\n  " + list
	const body = "---\nReport.\n"
	legacy := compileDefaultRoutingSource(t, routerValueBase+"engine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: economy\n    "+list+body)
	require.NoError(t, legacy.err)

	for _, tc := range []struct {
		name, main, shared string
	}{
		{"main workflow", "model: router/economy\n" + block, ""},
		{"imported shortlist", "model: router/economy\n", block},
		{"imported router and shortlist", "", "model: router/economy\n" + block},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			main := routerValueBase + "engine: copilot\n" + tc.main
			if tc.shared != "" {
				files["shared/routing.md"] = "---\n" + tc.shared + body
				main += "imports: [shared/routing.md]\n"
			}
			files["main.md"] = main + body
			got := compileDefaultRoutingFiles(t, files)
			_, candidates := routedObjective(t, got)
			require.Equal(t, []any{"github-copilot/gpt-5.6-luna", "github-copilot/claude-haiku-4.5"}, candidates)
			// Compare the entire proxy configuration, not just its candidate list:
			// a shortlist must not become a policy on other model requests.
			require.Equal(t, legacy.awfConfigs(t), got.awfConfigs(t))
			config := lockModelConfig(t, got.lock)
			routing := config["routing"].(map[string]any)
			require.Equal(t, "router/economy", routing["requested"])
			delete(routing, "requested")
			require.Equal(t, lockModelConfig(t, legacy.lock), config)
		})
	}
	for _, tc := range []struct{ name, main, shared, want string }{
		{"implicit default", block, "", "requires an explicit router model value"},
		{"pinned model", "model: gpt-5.6-luna\n" + block, "", "requires an explicit router model value"},
		{"runtime expression", "model: ${{ inputs.level }}\n" + block, "", "requires an explicit router model value"},
		{"legacy block", "model: router\n" + block + "engine:\n  id: copilot\n  model-routing: {goal: cost, mode: auto}\n", "", "both choose model routing"},
		{"imported opt-out", "model: router\n" + block, "engine:\n  id: copilot\n  model-routing: false\n", "engine.model-routing: false"},
		{"two shortlists", "model: router\n" + block, block, "more than one top-level router shortlist"},
		{"goal in new block", "model: router\n" + block + "  goal: cost\n", "", "goal"},
		{"empty shortlist", "model: router\nmodel-routing: {allowed-models: []}\n", "", "allowed-models"},
		{"old firewall", "model: router\n" + block + "sandbox:\n  agent:\n    id: awf\n    version: v0.28.31\n", "", "cannot restrict only the router's candidates"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			main := routerValueBase + tc.main
			if tc.shared != "" {
				files["shared/routing.md"] = "---\n" + tc.shared + body
				main += "imports: [shared/routing.md]\n"
			}
			files["main.md"] = main + body
			require.ErrorContains(t, compileDefaultRoutingFiles(t, files).err, tc.want)
		})
	}
}

func TestCompileRouterModelValue_ImportedShortlistInputSubstitution(t *testing.T) {
	const body = "---\nReport.\n"
	const shared = `---
import-schema:
  candidates:
    type: array
    items:
      type: string
    required: true
  goal:
    type: string
model-routing:
  allowed-models: ${{ github.aw.import-inputs.candidates }}
`
	main := routerValueBase + `model: router/economy
engine: copilot
imports:
  - uses: shared/routing.md
    with:
      candidates: [gpt-5.6-luna, claude-haiku-4.5]
`
	valid := compileDefaultRoutingFiles(t, map[string]string{
		"main.md":           main + body,
		"shared/routing.md": shared + body,
	})
	_, candidates := routedObjective(t, valid)
	require.Equal(t, []any{"github-copilot/gpt-5.6-luna", "github-copilot/claude-haiku-4.5"}, candidates)

	invalidShared := strings.Replace(shared, "  allowed-models:", "  goal: ${{ github.aw.import-inputs.goal }}\n  allowed-models:", 1)
	invalidMain := strings.Replace(main, "      candidates:", "      goal: cost\n      candidates:", 1)
	invalid := compileDefaultRoutingFiles(t, map[string]string{
		"main.md":           invalidMain + body,
		"shared/routing.md": invalidShared + body,
	})
	require.ErrorContains(t, invalid.err, "model-routing")
	require.ErrorContains(t, invalid.err, "goal")
}

func TestCompileRouterOptOut(t *testing.T) {
	const body = "---\nReport.\n"
	const engine = "engine: copilot\n"
	const off = "model-routing: false\n"
	const legacy = "engine:\n  id: copilot\n  model-routing: false\n"
	for _, scope := range []string{"workflow", "import"} {
		t.Run(scope, func(t *testing.T) {
			compile := func(setting string) defaultRoutingCompilation {
				if scope == "workflow" {
					return compileDefaultRoutingSource(t, routerValueBase+setting+body)
				}
				return compileDefaultRoutingFiles(t, map[string]string{
					"main.md":          routerValueBase + "imports: [shared/policy.md]\n" + body,
					"shared/policy.md": "---\n" + setting + body,
				})
			}
			old := compile(legacy)
			got := compile(engine + off)
			requireNoDefaultRouting(t, old)
			requireNoDefaultRouting(t, got)
			require.Equal(t, old.awfConfigs(t), got.awfConfigs(t))
			require.True(t, got.data.Engine.ModelRoutingDisabled)
			require.Empty(t, got.data.Model)
			// This is the generated runtime choice, both with and without overrides.
			require.Contains(t, got.lock, "COPILOT_MODEL: ${{ vars.GH_AW_MODEL_AGENT_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'auto' }}")
			require.Equal(t, 1, strings.Count(old.stderr, "engine.model-routing is deprecated"))
			require.NotContains(t, got.stderr, "deprecated")
			if scope == "import" {
				require.Contains(t, old.stderr, "shared/policy.md")
			}
		})
	}
	for _, tc := range []struct{ main, shared, want string }{
		{"model: router\n" + off, "", "cannot be combined with model-routing: false"},
		{"model: router/economy\n", off, "cannot be combined with model-routing: false"},
		{off, "model-routing: {allowed-models: [small]}\n", "a top-level router shortlist requires an explicit router model value"},
		{"model-routing: true\n", "", "model-routing"},
		{"", "model-routing: true\n", "model-routing"},
	} {
		files := map[string]string{"main.md": routerValueBase + engine + tc.main + body}
		if tc.shared != "" {
			files["main.md"] = routerValueBase + engine + tc.main + "imports: [shared/policy.md]\n" + body
			files["shared/policy.md"] = "---\n" + tc.shared + body
		}
		require.ErrorContains(t, compileDefaultRoutingFiles(t, files).err, tc.want)
	}
}

func TestCompileLegacyRoutingMigrationWarnings(t *testing.T) {
	for _, tc := range []struct{ mode, want string }{
		{"auto", "Use model: router for cost routing"},
		{"robust", "Use model: router/robust for cost routing"},
	} {
		for _, shared := range []bool{false, true} {
			setting := "engine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: " + tc.mode + "\n    allowed-models: [gpt-5.6-luna]\n"
			files := map[string]string{"main.md": routerValueBase + setting + "---\nReport.\n"}
			if shared {
				files = map[string]string{"main.md": routerValueBase + "imports: [shared/route.md]\n---\nReport.\n", "shared/route.md": "---\n" + setting + "---\n"}
			}
			got := compileDefaultRoutingFiles(t, files)
			objective, candidates := routedObjective(t, got)
			require.Equal(t, map[string]any{"goal": "cost", "mode": tc.mode}, objective)
			require.Equal(t, []any{"github-copilot/gpt-5.6-luna"}, candidates)
			require.Equal(t, 1, strings.Count(got.stderr, "engine.model-routing is deprecated"))
			require.Contains(t, got.stderr, tc.want)
			require.Contains(t, got.stderr, "top-level model-routing.allowed-models")
			if shared {
				require.Contains(t, got.stderr, "shared/route.md")
			}
		}
	}
}

func TestCompileRejectsCostSpeedGoal(t *testing.T) {
	const costSpeedEngine = "engine:\n  id: copilot\n  model-routing:\n    goal: cost-speed\n    mode: balanced\n    allowed-models: [gpt-5.6-luna]\n"
	const costEngine = "engine:\n  id: copilot\n  model-routing:\n    goal: cost\n    mode: balanced\n    allowed-models: [gpt-6-sol]\n"
	const oldPin = "sandbox:\n  agent:\n    version: v0.29.16\n"

	for _, tc := range []struct {
		name      string
		mainPath  string
		files     map[string]string
		wantField string
	}{
		{
			name:      "main workflow with default AWF",
			mainPath:  ".github/workflows/main.md",
			files:     map[string]string{".github/workflows/main.md": routerValueBase + costSpeedEngine + "---\nReport.\n"},
			wantField: "engine.model-routing.goal",
		},
		{
			name:      "main workflow with pre-v0.29.17 AWF pin",
			mainPath:  ".github/workflows/main.md",
			files:     map[string]string{".github/workflows/main.md": routerValueBase + oldPin + costSpeedEngine + "---\nReport.\n"},
			wantField: "engine.model-routing.goal",
		},
		{
			name:     "main workflow with engine.pi.model-routing",
			mainPath: ".github/workflows/main.md",
			files: map[string]string{
				".github/workflows/main.md": routerValueBase + "engine:\n  pi:\n    model-routing:\n      goal: cost-speed\n      mode: balanced\n---\nReport.\n",
			},
			wantField: "engine.pi.model-routing.goal",
		},
		{
			name:     "shared import under .github/workflows",
			mainPath: ".github/workflows/main.md",
			files: map[string]string{
				".github/workflows/main.md":         routerValueBase + oldPin + "imports: [shared/route.md]\n---\nReport.\n",
				".github/workflows/shared/route.md": "---\n" + costSpeedEngine + "---\n",
			},
			wantField: "engine.model-routing.goal",
		},
		{
			name:     "shared import outside .github/workflows merged into goal cost workflow",
			mainPath: "main.md",
			files: map[string]string{
				"main.md":         routerValueBase + oldPin + "imports: [shared/route.md]\n" + costEngine + "---\nReport.\n",
				"shared/route.md": "---\n" + costSpeedEngine + "---\n",
			},
			wantField: "engine.model-routing.goal",
		},
		{
			name:     "body include outside .github/workflows merged into goal cost workflow",
			mainPath: "main.md",
			files: map[string]string{
				"main.md":         routerValueBase + oldPin + costEngine + "---\n@include shared/route.md\nReport.\n",
				"shared/route.md": "---\n" + costSpeedEngine + "---\n",
			},
			wantField: "engine.model-routing.goal",
		},
		{
			name:     "nested body include outside .github/workflows",
			mainPath: "main.md",
			files: map[string]string{
				"main.md":                 routerValueBase + oldPin + costEngine + "---\n@include shared/outer.md\nReport.\n",
				"shared/outer.md":         "Shared prompt.\n@include routing/route.md\n",
				"shared/routing/route.md": "---\n" + costSpeedEngine + "---\n",
			},
			wantField: "engine.model-routing.goal",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				full := filepath.Join(dir, name)
				require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
				require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
			}
			err := NewCompiler().CompileWorkflow(filepath.Join(dir, tc.mainPath))
			require.Error(t, err)
			require.ErrorContains(t, err, tc.wantField)
			require.ErrorContains(t, err, "cost-speed model routing is no longer supported")
			require.ErrorContains(t, err, "model: router")
			require.ErrorContains(t, err, "top-level model-routing.allowed-models")
			require.ErrorContains(t, err, "not an alias for cost")
		})
	}

	t.Run("only config inspection rejects local cost-speed", func(t *testing.T) {
		dir := t.TempDir()
		source := routerValueBase + oldPin + costSpeedEngine + "---\nReport.\n"
		path := filepath.Join(dir, "main.md")
		c := NewCompiler()
		id, err := c.ResolveEffectiveEngineID(source, path)
		require.NoError(t, err)
		require.Equal(t, "copilot", id)
		_, err = c.ResolveEffectiveEngineConfig(source, path)
		require.EqualError(t, err, validateModelRoutingGoal("cost-speed").Error())
		require.ErrorContains(t, err, "engine.model-routing.goal")
		require.ErrorContains(t, err, "cost-speed model routing is no longer supported")
		require.ErrorContains(t, err, "not an alias for cost")
	})
}

func TestCompileRouterOptOutImportPrecedence(t *testing.T) {
	const oldRoute = "engine:\n  id: copilot\n  model-routing: {goal: cost, mode: robust}\n"
	const off = "model-routing: false\n"
	const body = "---\nReport.\n"
	compile := func(main, shared string) defaultRoutingCompilation {
		return compileDefaultRoutingFiles(t, map[string]string{
			"main.md":          routerValueBase + main + "imports: [shared/policy.md]\n" + body,
			"shared/policy.md": "---\n" + shared + body,
		})
	}
	requireNoDefaultRouting(t, compile(off, oldRoute))
	requireNoDefaultRouting(t, compile("engine: copilot\n", off))
	got := compile(oldRoute, off)
	objective, _ := routedObjective(t, got)
	require.Equal(t, map[string]any{"goal": "cost", "mode": "robust"}, objective)
	require.ErrorContains(t, compile(oldRoute+off, "").err, "both top-level and nested routing")
	require.ErrorContains(t, compile("", oldRoute+off).err, "not both")
}

func lockModelConfig(t *testing.T, lock string) map[string]any {
	t.Helper()
	match := awInfoModelConfigPattern.FindStringSubmatch(lock)
	require.NotNil(t, match, "GH_AW_INFO_MODEL_CONFIG must be emitted")
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(match[1]), &config))
	return config
}

func TestCompileRouterModelValue_Rejected(t *testing.T) {
	routingBlock := "  model-routing:\n    goal: cost\n    mode: economy\n"
	for _, tc := range []struct {
		name      string
		files     map[string]string
		wantError []string
	}{
		{name: "router/fast", files: map[string]string{"main.md": routerValueBase + "model: router/fast\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"unknown router value", "router, router/economy, router/balanced, router/robust"}},
		{name: "router/auto", files: map[string]string{"main.md": routerValueBase + "model: router/auto\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"unknown router value", "router, router/economy, router/balanced, router/robust"}},
		{name: "router/Economy", files: map[string]string{"main.md": routerValueBase + "model: router/Economy\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"unknown router value", "router values are case-sensitive", "router, router/economy, router/balanced, router/robust"}},
		{name: "unknown router value in engine.model", files: map[string]string{"main.md": routerValueBase + "engine:\n  id: copilot\n  model: router/fast\n---\nReport.\n"},
			wantError: []string{"unknown router value"}},
		{name: "effort parameter", files: map[string]string{"main.md": routerValueBase + "model: router/economy?effort=high\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"router values do not take parameters", "pin a model to set the effort"}},
		{name: "unknown router value with parameters", files: map[string]string{"main.md": routerValueBase + "model: router/fast?effort=high\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"unknown router value", "router, router/economy, router/balanced, router/robust"}},
		{name: "with engine.model-routing", files: map[string]string{"main.md": routerValueBase + "model: router/economy\nengine:\n  id: copilot\n" + routingBlock + "---\nReport.\n"},
			wantError: []string{"a router value and engine.model-routing both choose model routing"}},
		{name: "with imported engine.model-routing", files: map[string]string{
			"main.md":           routerValueBase + "model: router\nimports:\n  - shared/routing.md\n---\nReport.\n",
			"shared/routing.md": "---\nengine:\n  id: copilot\n" + routingBlock + "---\n# Shared\n",
		}, wantError: []string{"a router value and engine.model-routing both choose model routing"}},
		{name: "with engine.model-routing false", files: map[string]string{"main.md": routerValueBase + "model: router\nengine:\n  id: copilot\n  model-routing: false\n---\nReport.\n"},
			wantError: []string{"cannot be combined with engine.model-routing: false"}},
		{name: "with engine.fallback-models", files: map[string]string{"main.md": routerValueBase + "model: router\nengine:\n  id: copilot\n  fallback-models: [gpt-5.6-luna]\n---\nReport.\n"},
			wantError: []string{"cannot be combined with engine.fallback-models"}},
		{name: "inline sub-agent with effort parameter", files: map[string]string{"main.md": routerValueBase + "engine: copilot\n---\n# Main\n\n## agent: `helper`\n---\nmodel: router/economy?effort=high\n---\nWork.\n"},
			wantError: []string{"router values do not take parameters", `sub-agent "helper" model`}},
		{name: "inline sub-agent with unknown router value", files: map[string]string{"main.md": routerValueBase + "engine: copilot\n---\n# Main\n\n## agent: `helper`\n---\nmodel: router/fast\n---\nWork.\n"},
			wantError: []string{"unknown router value", `sub-agent "helper" model`}},
		{name: "imported agent file router value", files: map[string]string{
			"main.md":                    routerValueBase + "engine: copilot\nimports:\n  - .github/agents/external.md\n---\n# Main\n",
			".github/agents/external.md": "---\nmodel: router/economy\n---\nWork.\n",
		}, wantError: []string{"supported only on inline sub-agents", `sub-agent "external.md" model`}},
		{name: "threat detection", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    model: router/economy\n---\nReport.\n"},
			wantError: []string{"only the main agent can be routed", "safe-outputs.threat-detection.model"}},
		{name: "threat detection engine.model", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nsafe-outputs:\n  create-issue:\n  threat-detection:\n    engine:\n      id: copilot\n      model: router\n---\nReport.\n"},
			wantError: []string{"only the main agent can be routed", "safe-outputs.threat-detection.model"}},
		{name: "evals", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nevals:\n  model: router\n  questions:\n    - id: useful\n      question: Was the result useful?\n---\nReport.\n"},
			wantError: []string{"only the main agent can be routed", "evals.model"}},
		{name: "models.allowed", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nmodels:\n  allowed: [router/economy]\n---\nReport.\n"},
			wantError: []string{"router values are not models", "models.allowed"}},
		{name: "models.blocked", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nmodels:\n  blocked: [router]\n---\nReport.\n"},
			wantError: []string{"router values are not models", "models.blocked"}},
		{name: "fallback-models", files: map[string]string{"main.md": routerValueBase + "model: gpt-5.6-luna\nengine:\n  id: copilot\n  fallback-models: [router/robust]\n---\nReport.\n"},
			wantError: []string{"router values are not models", "engine.fallback-models"}},
		{name: "models alias entry", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nmodels:\n  cheap: [router/economy]\n---\nReport.\n"},
			wantError: []string{"router values are not models", "models.cheap"}},
		{name: "models alias named router", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nmodels:\n  router: [gpt-5.6-luna]\n---\nReport.\n"},
			wantError: []string{"router and the router/* namespace are reserved and cannot be defined as model aliases"}},
		{name: "mixed-case models alias named router", files: map[string]string{"main.md": routerValueBase + "engine: copilot\nmodels:\n  Router: [gpt-5.6-luna]\n---\nReport.\n"},
			wantError: []string{"router and the router/* namespace are reserved and cannot be defined as model aliases"}},
		{name: "gemini", files: map[string]string{"main.md": routerValueBase + "model: router\nengine: gemini\n---\nReport.\n"},
			wantError: []string{"supported only by Copilot, Claude, Codex, and pi"}},
		{name: "sandbox.agent false", files: map[string]string{"main.md": "---\non: workflow_dispatch\nstrict: false\npermissions:\n  contents: read\nfeatures:\n  dangerously-disable-sandbox-agent: true\nsandbox:\n  agent: false\nmodel: router\nengine: copilot\n---\nReport.\n"},
			wantError: []string{"requires the AWF firewall"}},
		{name: "endpoint outside GitHub Copilot", files: map[string]string{"main.md": routerValueBase + "model: router\nengine:\n  id: copilot\n  model-provider: openai\n---\nReport.\n"},
			wantError: []string{`resolves to the "openai" provider`}},
		{name: "custom api-target", files: map[string]string{"main.md": routerValueBase + "model: router\nengine:\n  id: claude\n  api-target: api.example.com\n---\nReport.\n"},
			wantError: []string{"native HTTPS endpoint"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compiled := compileDefaultRoutingFiles(t, tc.files)
			require.Error(t, compiled.err)
			for _, want := range tc.wantError {
				require.ErrorContains(t, compiled.err, want)
			}
		})
	}
}

func TestValidateRouterModelValuePlacement_ReservedAliasNamespace(t *testing.T) {
	for _, alias := range []string{"router/economy", "Router/Economy"} {
		t.Run(alias, func(t *testing.T) {
			err := validateRouterModelValuePlacement(&WorkflowData{
				ModelPolicy: modelpolicy.Resolved{
					Aliases: map[string][]string{alias: {}},
				},
			})
			require.ErrorContains(t, err, "router and the router/* namespace are reserved and cannot be defined as model aliases")
		})
	}
}

func TestIsReservedRouterModelName(t *testing.T) {
	for model, want := range map[string]bool{
		"router":                  true,
		"router/economy":          true,
		"Router/Economy":          true,
		"router/fast":             true,
		"router?effort=high":      true,
		"openrouter/auto":         false,
		"copilot/router":          false,
		"routerless":              false,
		"gpt-6.1-sol":             false,
		"${{ vars.MODEL }}":       false,
		"router/${{ vars.MODE }}": false,
		"":                        false,
	} {
		require.Equal(t, want, isReservedRouterModelName(model), model)
	}
}

// The activation router-value guard must check the model the harness uses, so it
// receives the same model-variable fallback the engine applies when a model
// expression resolves empty.
func TestCompileModelExpressionPublishesHarnessFallbackToActivation(t *testing.T) {
	infoFallback := regexp.MustCompile(`(?m)^\s+GH_AW_INFO_MODEL_FALLBACK: (.+)$`)
	engineFallback := regexp.MustCompile(`(?m)^\s+GH_AW_MODEL_FALLBACK: (.+)$`)
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			compiled := compileDefaultRoutingSource(t, "---\non:\n  workflow_dispatch:\n    inputs:\n      model:\n        type: string\npermissions:\n  contents: read\nmodel: ${{ inputs.model }}\nengine: "+engine+"\n---\nReport.\n")
			require.NoError(t, compiled.err)
			info := infoFallback.FindStringSubmatch(compiled.lock)
			require.NotNil(t, info, "activation must publish GH_AW_INFO_MODEL_FALLBACK")
			harness := engineFallback.FindAllStringSubmatch(compiled.lock, -1)
			require.NotEmpty(t, harness, "the engine step must set GH_AW_MODEL_FALLBACK")
			require.Equal(t, harness[0][1], info[1])
			require.Contains(t, info[1], "vars.GH_AW_MODEL_AGENT_")
		})
	}
	t.Run("literal model", func(t *testing.T) {
		compiled := compileDefaultRoutingSource(t, routerValueBase+"model: gpt-5.6-luna\nengine: copilot\n---\nReport.\n")
		require.NoError(t, compiled.err)
		require.NotContains(t, compiled.lock, "GH_AW_INFO_MODEL_FALLBACK")
	})
}
