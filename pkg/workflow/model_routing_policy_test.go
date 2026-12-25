package workflow

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Models the pinned AWF guard's star and provider matching for these fixtures;
// they do not exercise dynamic models, query strings, or catalogue aliases.
func awfTestPolicyPermits(proxy map[string]any, provider, model string) bool {
	aliases := []string{provider}
	switch provider {
	case "copilot":
		aliases = []string{"copilot", "github-copilot", "github"}
	case "gemini":
		aliases = []string{"gemini", "google"}
	}
	native := model
	for _, alias := range aliases {
		if strings.HasPrefix(strings.ToLower(native), alias+"/") {
			native = native[len(alias)+1:]
			break
		}
	}
	matches := func(key string) bool {
		rules, _ := proxy[key].([]any)
		for _, raw := range rules {
			rule := raw.(string)
			pattern := "(?is)^" + strings.ReplaceAll(regexp.QuoteMeta(rule), `\*`, ".*") + "$"
			names := []string{native}
			if strings.Contains(rule, "/") {
				names = nil
				for _, alias := range aliases {
					names = append(names, alias+"/"+native)
				}
			}
			for _, name := range names {
				if matched, _ := regexp.MatchString(pattern, name); matched {
					return true
				}
			}
		}
		return false
	}
	return !matches("disallowedModels") && (proxy["allowedModels"] == nil || matches("allowedModels"))
}

func routedPolicyWorkflowData(engine, awfVersion string, allowed, blocked, candidates []string) *WorkflowData {
	return &WorkflowData{
		Engine: &EngineConfig{
			ID:           engine,
			LLMProvider:  LLMProviderGitHub,
			ModelRouting: &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced", AllowedModels: candidates},
		},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: awfVersion}},
		ModelPolicy: modelpolicy.Resolved{
			Allowed: allowed,
			Blocked: blocked,
		},
	}
}

func buildRoutedAPIProxyConfig(t *testing.T, engine string, data *WorkflowData) map[string]any {
	t.Helper()
	configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: engine, AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
	require.NoError(t, err)
	require.NoError(t, validateAWFConfigJSON(configJSON))
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(configJSON), &config))
	return config["apiProxy"].(map[string]any)
}

func anySlice(values []string) any {
	if values == nil {
		return nil
	}
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}

// TestBuildAWFConfigJSON_ModelRoutingPolicyMatrix covers the eight combinations of
// models.allowed (A), models.blocked (B) and engine.model-routing.allowed-models (C).
func TestBuildAWFConfigJSON_ModelRoutingPolicyMatrix(t *testing.T) {
	a := []string{"gpt-5.6-sol", "gpt-5.4-mini", "claude-sonnet-5"}
	b := []string{"gpt-5.4-mini"}
	c := []string{"gpt-5.6-sol", "gpt-5.4-mini", "gpt-5.6-luna"}
	aMinusB := []string{"gpt-5.6-sol", "claude-sonnet-5"}

	for _, tc := range []struct {
		name           string
		engine         string
		allowed        []string
		blocked        []string
		candidates     []string
		wantAllowed    []string
		wantDisallowed []string
		wantCandidates []string
	}{
		{name: "row 1 copilot", engine: "copilot"},
		{name: "row 1 pi", engine: "pi"},
		{name: "row 1 claude", engine: "claude", wantCandidates: []string{"github-copilot/claude-*"}},
		{name: "row 1 codex", engine: "codex", wantCandidates: []string{"github-copilot/gpt-*"}},
		{name: "row 2 copilot", engine: "copilot", candidates: c,
			wantCandidates: []string{"github-copilot/gpt-5.6-sol", "github-copilot/gpt-5.4-mini", "github-copilot/gpt-5.6-luna"}},
		{name: "row 3 copilot", engine: "copilot", blocked: b, wantDisallowed: b},
		{name: "row 3 claude", engine: "claude", blocked: b, wantDisallowed: b, wantCandidates: []string{"github-copilot/claude-*"}},
		{name: "row 3 codex", engine: "codex", blocked: b, wantDisallowed: b, wantCandidates: []string{"github-copilot/gpt-*"}},
		{name: "row 4 copilot", engine: "copilot", blocked: b, candidates: c, wantDisallowed: b,
			wantCandidates: []string{"github-copilot/gpt-5.6-sol", "github-copilot/gpt-5.6-luna"}},
		{name: "row 5 copilot", engine: "copilot", allowed: a, wantAllowed: a},
		{name: "row 5 claude", engine: "claude", allowed: a, wantAllowed: a, wantCandidates: []string{"github-copilot/claude-*"}},
		{name: "row 5 codex", engine: "codex", allowed: a, wantAllowed: a, wantCandidates: []string{"github-copilot/gpt-*"}},
		{name: "row 6 copilot", engine: "copilot", allowed: a, candidates: c, wantAllowed: a,
			wantCandidates: []string{"github-copilot/gpt-5.6-sol", "github-copilot/gpt-5.4-mini"}},
		{name: "row 7 copilot", engine: "copilot", allowed: a, blocked: b, wantAllowed: aMinusB, wantDisallowed: b},
		{name: "row 7 claude", engine: "claude", allowed: a, blocked: b, wantAllowed: aMinusB, wantDisallowed: b,
			wantCandidates: []string{"github-copilot/claude-*"}},
		{name: "row 7 codex", engine: "codex", allowed: a, blocked: b, wantAllowed: aMinusB, wantDisallowed: b,
			wantCandidates: []string{"github-copilot/gpt-*"}},
		{name: "row 8 copilot", engine: "copilot", allowed: a, blocked: b, candidates: c, wantAllowed: aMinusB, wantDisallowed: b,
			wantCandidates: []string{"github-copilot/gpt-5.6-sol"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := routedPolicyWorkflowData(tc.engine, "", tc.allowed, tc.blocked, tc.candidates)
			require.True(t, apiProxySupportsRoutingCandidateModelsWithCache(workflowEngineSettings(data), nil))
			proxy := buildRoutedAPIProxyConfig(t, tc.engine, data)
			require.Equal(t, anySlice(tc.wantAllowed), proxy["allowedModels"], "allowedModels")
			require.Equal(t, anySlice(tc.wantDisallowed), proxy["disallowedModels"], "disallowedModels")
			routing := proxy["routing"].(map[string]any)
			if tc.wantCandidates == nil {
				require.NotContains(t, routing, "candidateModels", "an omitted candidate list must leave the key out, never an empty array")
			} else {
				require.Equal(t, anySlice(tc.wantCandidates), routing["candidateModels"])
			}
		})
	}
}

func TestNarrowModelRoutingCandidate_NamespacedPolicy(t *testing.T) {
	const candidate = "openrouter/anthropic/claude-opus-4"

	t.Run("blocked exact namespaced model", func(t *testing.T) {
		require.Empty(t, narrowModelRoutingCandidate(candidate, nil, []string{candidate}, false))
	})
	t.Run("allowed provider wildcard does not cross namespace segments", func(t *testing.T) {
		require.Empty(t, narrowModelRoutingCandidate(candidate, []string{"openrouter/*"}, nil, false))
	})
}

func TestBuildAWFConfigJSON_ModelRoutingPolicyErrors(t *testing.T) {
	t.Run("policy excludes every candidate", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "", []string{"gpt-5.6-sol"}, nil, []string{"gpt-5.4-mini"})
		_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
		require.ErrorContains(t, err, "all engine.model-routing.allowed-models are excluded by models.allowed or models.blocked policy")
	})
	t.Run("expression candidates with a policy", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "", nil, []string{"gpt-5.4-mini"}, []string{"${{ inputs.model }}"})
		_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
		require.ErrorContains(t, err, "cannot be checked against models.allowed or models.blocked")
	})
	for _, tc := range []struct {
		name    string
		engine  string
		allowed []string
		blocked []string
	}{
		{name: "claude family outside models.allowed", engine: "claude", allowed: []string{"gpt-5.6-sol"}},
		{name: "codex family outside models.allowed", engine: "codex", allowed: []string{"claude-sonnet-5", "gemini-*"}},
		{name: "claude allowed models all blocked", engine: "claude", allowed: []string{"claude-sonnet-5", "gpt-5.6-sol"}, blocked: []string{"claude-sonnet-*"}},
		{name: "claude family blocked", engine: "claude", blocked: []string{"claude-*"}},
		{name: "codex family blocked", engine: "codex", blocked: []string{"github-copilot/gpt*"}},
		{name: "codex family blocked by wildcard", engine: "codex", allowed: []string{"gpt-5.6-sol"}, blocked: []string{"*"}},
		{name: "claude family blocked by copilot/ alias", engine: "claude", blocked: []string{"copilot/claude-*"}},
		{name: "claude family blocked by github/ alias", engine: "claude", blocked: []string{"github/claude-*"}},
		{name: "claude family blocked case-insensitively", engine: "claude", blocked: []string{"Claude-*"}},
		{name: "claude family unsupported block fails closed", engine: "claude", blocked: []string{"claude-opus-*", "claude-?"}},
	} {
		t.Run("default family "+tc.name, func(t *testing.T) {
			data := routedPolicyWorkflowData(tc.engine, "", tc.allowed, tc.blocked, nil)
			const want = "all engine.model-routing.allowed-models are excluded by models.allowed or models.blocked policy"
			_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: tc.engine, AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
			require.ErrorContains(t, err, want)
			require.ErrorContains(t, err, "the "+tc.engine+" engine uses its model family")
			require.ErrorContains(t, validateModelRoutingWithCache(workflowEngineSettings(data), tc.engine, nil), want)
		})
	}
	for _, tc := range []struct {
		name    string
		engine  string
		allowed []string
		blocked []string
	}{
		{name: "claude family glob allowed", engine: "claude", allowed: []string{"*sonnet*"}},
		{name: "codex family glob allowed", engine: "codex", allowed: []string{"*-5.6-*"}},
		{name: "codex model allowed", engine: "codex", allowed: []string{"claude-sonnet-5", "github-copilot/gpt-5.6-sol"}},
		{name: "copilot is not family limited", engine: "copilot", allowed: []string{"claude-sonnet-5"}, blocked: []string{"gpt-*"}},
	} {
		t.Run("default family "+tc.name, func(t *testing.T) {
			data := routedPolicyWorkflowData(tc.engine, "", tc.allowed, tc.blocked, nil)
			_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: tc.engine, AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
			require.NoError(t, err)
			require.NoError(t, validateModelRoutingWithCache(workflowEngineSettings(data), tc.engine, nil))
		})
	}
	t.Run("default family claude family partly blocked", func(t *testing.T) {
		data := routedPolicyWorkflowData("claude", "", nil, []string{"claude-opus-*"}, nil)
		proxy := buildRoutedAPIProxyConfig(t, "claude", data)
		require.NoError(t, validateModelRoutingWithCache(workflowEngineSettings(data), "claude", nil))
		require.Equal(t, []any{"claude-opus-*"}, proxy["disallowedModels"])
		require.Equal(t, []any{"github-copilot/claude-*"}, proxy["routing"].(map[string]any)["candidateModels"])
		require.False(t, awfTestPolicyPermits(proxy, "copilot", "github-copilot/claude-opus-4"))
		require.True(t, awfTestPolicyPermits(proxy, "copilot", "github-copilot/claude-sonnet-5"))
	})
	t.Run("literal family check still applies", func(t *testing.T) {
		data := routedPolicyWorkflowData("claude", "", nil, nil, []string{"gpt-5.6-sol"})
		_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "claude", AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
		require.ErrorContains(t, err, "native Messages API")
	})
}

func TestBuildAWFConfigJSON_ModelRoutingBeforeCandidateModels(t *testing.T) {
	t.Run("allow list is the candidates narrowed by policy", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "v0.28.31", []string{"gpt-5.6-sol", "gpt-5.4-mini"}, []string{"gpt-5.4-mini"},
			[]string{"gpt-5.6-sol", "gpt-5.4-mini", "gpt-5.6-luna"})
		require.False(t, apiProxySupportsRoutingCandidateModelsWithCache(workflowEngineSettings(data), nil))
		proxy := buildRoutedAPIProxyConfig(t, "copilot", data)
		require.Equal(t, []any{"github-copilot/gpt-5.6-sol"}, proxy["allowedModels"])
		require.Equal(t, []any{"gpt-5.4-mini"}, proxy["disallowedModels"])
		require.NotContains(t, proxy["routing"].(map[string]any), "candidateModels")
	})
	t.Run("allowed-models is required", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "v0.28.31", nil, nil, nil)
		_, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
		require.ErrorContains(t, err, "missing model-routing candidates")
		require.ErrorContains(t, err, "v0.28.33")
	})
}

func TestWarnRoutedModelPolicy(t *testing.T) {
	warn := func(data *WorkflowData) (string, int) {
		compiler := &Compiler{}
		stderr := testutil.CaptureStderr(t, func() {
			warnRoutedSubAgentModels(compiler.report.Warning, compiler.actionCache, routingModels{workflowEngineSettings(data), data.SubAgentModels})
		})
		return stderr, compiler.BatchReport().WarningCount
	}

	t.Run("policy removes some candidates", func(t *testing.T) {
		stderr, count := warn(routedPolicyWorkflowData("copilot", "", []string{"gpt-5.6-sol", "gpt-5.4-mini"}, []string{"gpt-5.4-mini"},
			[]string{"gpt-5.6-sol", "gpt-5.4-mini", "gpt-5.6-luna"}))
		require.Contains(t, stderr, "engine.model-routing.allowed-models entries excluded by models.allowed or models.blocked will not be selected: gpt-5.4-mini, gpt-5.6-luna")
		require.Equal(t, 1, count)
	})
	t.Run("policy keeps every candidate", func(t *testing.T) {
		stderr, count := warn(routedPolicyWorkflowData("copilot", "", []string{"gpt-5.6-sol"}, nil, []string{"gpt-5.6-sol"}))
		require.NotContains(t, stderr, "will not be selected")
		require.Zero(t, count)
	})
	t.Run("candidates omitted", func(t *testing.T) {
		stderr, count := warn(routedPolicyWorkflowData("copilot", "", []string{"gpt-5.6-sol"}, nil, nil))
		require.NotContains(t, stderr, "will not be selected")
		require.Zero(t, count)
	})

	subAgents := []parser.SubAgentModel{
		{Name: "inside", Model: "gpt-5.6-luna"},
		{Name: "outside", Model: "claude-haiku-4.5"},
	}
	t.Run("sub-agent model outside policy", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "", []string{"gpt-5.6-sol", "gpt-5.6-luna"}, nil, nil)
		data.SubAgentModels = subAgents
		stderr, count := warn(data)
		require.Contains(t, stderr, `sub-agent "outside" model "claude-haiku-4.5" is outside models.allowed or models.blocked`)
		require.Contains(t, stderr, "AWF will reject its requests")
		require.NotContains(t, stderr, `sub-agent "inside"`)
		require.Equal(t, 1, count)
	})
	t.Run("sub-agent model blocked", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "", nil, []string{"claude-*"}, nil)
		data.SubAgentModels = subAgents
		stderr, _ := warn(data)
		require.Contains(t, stderr, `sub-agent "outside" model "claude-haiku-4.5" is outside models.allowed or models.blocked`)
	})
	t.Run("sub-agent models without a policy", func(t *testing.T) {
		data := routedPolicyWorkflowData("copilot", "", nil, nil, []string{"gpt-5.6-sol"})
		data.SubAgentModels = subAgents
		stderr, count := warn(data)
		require.NotContains(t, stderr, "AWF will reject its requests")
		require.Zero(t, count)
	})
}

func TestBuildAWFConfigJSON_ModelRoutingEndpoints(t *testing.T) {
	t.Run("emits engine-supported endpoints on v0.29.21 and newer", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			engine   string
			provider LLMProvider
			want     []string
		}{
			{name: "copilot on github", engine: "copilot", provider: LLMProviderGitHub, want: []string{"/responses", "/chat/completions"}},
			{name: "claude on github", engine: "claude", provider: LLMProviderGitHub, want: []string{"/v1/messages"}},
			{name: "claude on native anthropic", engine: "claude", provider: LLMProviderAnthropic, want: []string{"/v1/messages"}},
			{name: "codex on github", engine: "codex", provider: LLMProviderGitHub, want: []string{"/responses"}},
			{name: "codex on native openai", engine: "codex", provider: LLMProviderOpenAI, want: []string{"/responses"}},
			{name: "pi on github", engine: "pi", provider: LLMProviderGitHub, want: []string{"/v1/messages", "/responses", "/chat/completions"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				data := routedPolicyWorkflowData(tc.engine, "", nil, nil, nil)
				data.Engine.LLMProvider = tc.provider
				require.True(t, apiProxySupportsRoutingEndpointsWithCache(workflowEngineSettings(data), nil))
				routing := buildRoutedAPIProxyConfig(t, tc.engine, data)["routing"].(map[string]any)
				require.Equal(t, anySlice(tc.want), routing["endpoints"])
			})
		}
	})

	t.Run("copilot SDK native anthropic and pi static model api narrow endpoints", func(t *testing.T) {
		sdkAnthropic := routedPolicyWorkflowData("copilot", "", nil, nil, nil)
		sdkAnthropic.Engine.CopilotSDK = true
		sdkAnthropic.Engine.LLMProvider = LLMProviderAnthropic
		require.Equal(t, []string{"/v1/messages"}, modelRoutingEngineEndpointsForWorkflow("copilot", NewMainEngineRun(sdkAnthropic)))

		for _, tc := range []struct {
			api  string
			want []string
		}{
			{api: "anthropic-messages", want: []string{"/v1/messages"}},
			{api: "openai-responses", want: []string{"/responses"}},
			{api: "openai-completions", want: []string{"/chat/completions"}},
		} {
			t.Run("pi "+tc.api, func(t *testing.T) {
				piData := routedPolicyWorkflowData("pi", "", nil, nil, nil)
				piData.Engine.Config = `{"model":{"api":"` + tc.api + `"}}`
				routing := buildRoutedAPIProxyConfig(t, "pi", piData)["routing"].(map[string]any)
				require.Equal(t, anySlice(tc.want), routing["endpoints"])
			})
		}
	})

	t.Run("engine.model-catalog false omits apiProxy.models", func(t *testing.T) {
		data := &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot", ModelCatalogDisabled: true},
			Network:     NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
			ModelPolicy: modelpolicy.Resolved{Aliases: BuiltinModelAliases()},
		}
		configJSON, err := BuildAWFConfigJSON(AWFCommandConfig{EngineName: "copilot", AllowedDomains: "github.com", Run: NewMainEngineRun(data)})
		require.NoError(t, err)
		var cfg map[string]any
		require.NoError(t, json.Unmarshal([]byte(configJSON), &cfg))
		apiProxy := cfg["apiProxy"].(map[string]any)
		require.NotContains(t, apiProxy, "models")
	})

	t.Run("omits endpoints on older AWF pins across all engines", func(t *testing.T) {
		for _, engine := range []string{"copilot", "claude", "codex", "pi"} {
			t.Run(engine, func(t *testing.T) {
				data := routedPolicyWorkflowData(engine, "v0.29.20", nil, nil, nil)
				require.False(t, apiProxySupportsRoutingEndpointsWithCache(workflowEngineSettings(data), nil))
				routing := buildRoutedAPIProxyConfig(t, engine, data)["routing"].(map[string]any)
				require.NotContains(t, routing, "endpoints")
			})
		}
	})

	t.Run("respects custom sandbox.agent.images.apiProxy tag", func(t *testing.T) {
		for _, tc := range []struct {
			name            string
			firewallVersion string
			imageTag        string
			wantEndpoints   bool
		}{
			{name: "matching v0.29.21 image on v0.29.21", firewallVersion: "v0.29.21", imageTag: "0.29.21", wantEndpoints: true},
			{name: "older 0.29.20 image on v0.29.21", firewallVersion: "v0.29.21", imageTag: "0.29.20", wantEndpoints: false},
			{name: "unpinned latest image on v0.29.21", firewallVersion: "v0.29.21", imageTag: "latest", wantEndpoints: false},
			{name: "unpinned latest firewall with 0.29.21 image", firewallVersion: "latest", imageTag: "0.29.21", wantEndpoints: false},
			{name: "newer 0.29.21 image on older v0.29.20 firewall", firewallVersion: "v0.29.20", imageTag: "0.29.21", wantEndpoints: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				data := routedPolicyWorkflowData("codex", tc.firewallVersion, nil, nil, []string{"gpt-5.6-luna"})
				setRoutingCandidateModelsProxyImage(data, tc.imageTag)
				require.Equal(t, tc.wantEndpoints, apiProxySupportsRoutingEndpointsWithCache(workflowEngineSettings(data), nil))
				routing := buildRoutedAPIProxyConfig(t, "codex", data)["routing"].(map[string]any)
				if tc.wantEndpoints {
					require.Equal(t, []any{"/responses"}, routing["endpoints"])
				} else {
					require.NotContains(t, routing, "endpoints")
				}
			})
		}
	})
}

func TestBuildAWFConfigJSON_ModelRoutingSupportedEfforts(t *testing.T) {
	for _, tc := range []struct {
		engine string
		want   []string
	}{
		{engine: "copilot", want: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
		{engine: "claude", want: []string{"low", "medium", "high", "xhigh", "max"}},
		{engine: "codex", want: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
		{engine: "pi", want: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			data := routedPolicyWorkflowData(tc.engine, "", nil, nil, nil)
			require.True(t, apiProxySupportsRoutingEffortsWithCache(workflowEngineSettings(data), nil))
			routing := buildRoutedAPIProxyConfig(t, tc.engine, data)["routing"].(map[string]any)
			require.Equal(t, anySlice(tc.want), routing["supportedEfforts"])
			require.NotContains(t, routing, "allowNoEffort", "drivers permit effort-free models by default")
		})
	}

	for _, tc := range []struct {
		name, version, imageTag string
		want                    bool
	}{
		{name: "matching releases", version: "v0.29.22", imageTag: "0.29.22", want: true},
		{name: "older firewall", version: "v0.29.21", imageTag: "0.29.22"},
		{name: "older proxy", version: "v0.29.22", imageTag: "0.29.21"},
		{name: "latest firewall", version: "latest", imageTag: "0.29.22"},
		{name: "latest proxy", version: "v0.29.22", imageTag: "latest"},
		{name: "unknown proxy version", version: "v0.29.22", imageTag: "development"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := routedPolicyWorkflowData("claude", tc.version, nil, nil, []string{"claude-sonnet-5"})
			setRoutingCandidateModelsProxyImage(data, tc.imageTag)
			require.Equal(t, tc.want, apiProxySupportsRoutingEffortsWithCache(workflowEngineSettings(data), nil))
			routing := buildRoutedAPIProxyConfig(t, "claude", data)["routing"].(map[string]any)
			if tc.want {
				require.Equal(t, anySlice([]string{"low", "medium", "high", "xhigh", "max"}), routing["supportedEfforts"])
			} else {
				require.NotContains(t, routing, "supportedEfforts")
			}
		})
	}
	t.Run("pi 1.0 to 1.2 excludes max from supportedEfforts", func(t *testing.T) {
		for _, tc := range []struct {
			version string
			want    []string
		}{
			{version: "1.0.0", want: []string{"none", "minimal", "low", "medium", "high", "xhigh"}},
			{version: "1.2.9", want: []string{"none", "minimal", "low", "medium", "high", "xhigh"}},
			{version: "${{ inputs.pi_version }}", want: []string{"none", "minimal", "low", "medium", "high", "xhigh"}},
			{version: "1.3.0", want: []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}},
		} {
			t.Run(tc.version, func(t *testing.T) {
				data := routedPolicyWorkflowData("pi", "", nil, nil, nil)
				data.Engine.Version = tc.version
				routing := buildRoutedAPIProxyConfig(t, "pi", data)["routing"].(map[string]any)
				require.Equal(t, anySlice(tc.want), routing["supportedEfforts"])
			})
		}
	})

	require.Nil(t, modelRoutingEngineSupportedEffortsForWorkflow("custom", nil))
	require.False(t, apiProxySupportsRoutingEffortsWithCache(nil, nil))
}

// TestBundledModelRoutingEnginesMatchSetupAction verifies that the setup action ships an
// identical copy of the built-in engine capability table (run 'make sync-model-routing-engines').
func TestBundledModelRoutingEnginesMatchSetupAction(t *testing.T) {
	bundled, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", "js", "model_routing_engines.json"))
	require.NoError(t, err)
	assert.True(t, bytes.Equal(builtinModelRoutingEnginesJSON, bundled),
		"actions/setup/js/model_routing_engines.json must match pkg/workflow/data/model_routing_engines.json; run 'make sync-model-routing-engines'")
}

// TestModelRoutingEnginesTable validates the schema invariants of model_routing_engines.json
// and checks that the compiler helpers reflect every table entry.
func TestModelRoutingEnginesTable(t *testing.T) {
	table, err := loadModelRoutingEngines()
	require.NoError(t, err)
	require.NotEmpty(t, table.ReasoningEfforts)
	require.NotEmpty(t, table.Endpoints)
	require.NotEmpty(t, table.Engines)

	for engine, cap := range table.Engines {
		t.Run(engine, func(t *testing.T) {
			require.NotEmpty(t, cap.Endpoints)
			for _, ep := range cap.Endpoints {
				require.Contains(t, table.Endpoints, ep, "endpoint must be in top-level endpoints list")
			}
			seenEfforts := make(map[string]bool, len(cap.SupportedEfforts))
			for _, effort := range cap.SupportedEfforts {
				require.Contains(t, table.ReasoningEfforts, effort, "supported effort must be in top-level reasoning_efforts list")
				require.False(t, seenEfforts[effort], "duplicate supported effort %q", effort)
				seenEfforts[effort] = true
			}
			for effort, minVer := range cap.EffortMinVersions {
				require.True(t, seenEfforts[effort], "effort_min_versions key %q must be in supported_efforts", effort)
				require.NotEmpty(t, minVer)
				require.True(t, semverutil.IsValid(minVer), "effort_min_versions value %q must be a valid semver", minVer)
			}
			for effort, mapped := range cap.EffortMap {
				require.True(t, seenEfforts[effort], "effort_map key %q must be in supported_efforts", effort)
				require.NotEmpty(t, mapped)
			}
			seenProviders := make(map[string]bool, len(cap.SelectorProviders))
			for _, provider := range cap.SelectorProviders {
				require.Contains(t, []string{"copilot", "openai", "anthropic"}, provider, "selector_providers entry must be a canonical provider")
				require.False(t, seenProviders[provider], "duplicate selector_providers entry %q", provider)
				seenProviders[provider] = true
			}
			require.Equal(t, cap.Endpoints, modelRoutingEngineEndpointsForWorkflow(engine, nil))
			require.Equal(t, cap.SupportedEfforts, modelRoutingEngineSupportedEffortsForWorkflow(engine, nil))

			// Verify returned slices are isolated copies that cannot mutate the embedded table.
			if got := modelRoutingEngineEndpointsForWorkflow(engine, nil); len(got) > 0 {
				got[0] = "/mutated"
				require.Equal(t, cap.Endpoints, modelRoutingEngineEndpointsForWorkflow(engine, nil))
			}
			if got := modelRoutingEngineSupportedEffortsForWorkflow(engine, nil); len(got) > 0 {
				got[0] = "mutated"
				require.Equal(t, cap.SupportedEfforts, modelRoutingEngineSupportedEffortsForWorkflow(engine, nil))
			}
			if len(cap.EffortMinVersions) > 0 {
				data := routedPolicyWorkflowData(engine, "", nil, nil, nil)
				data.Engine.Version = "0.0.1"
				got := modelRoutingEngineSupportedEffortsForWorkflow(engine, NewMainEngineRun(data))
				for effort := range cap.EffortMinVersions {
					require.False(t, slices.Contains(got, effort), "version 0.0.1 must exclude version-gated effort %q", effort)
				}
			}
		})
	}

	require.Nil(t, modelRoutingEngineEndpointsForWorkflow("custom", nil))
	for _, nonDeclarative := range []string{"copilot", "claude", "codex", "pi", "custom"} {
		require.False(t, engineUsesDeclarativeTierSelector(nonDeclarative), "engine %q must not opt into declarative tier selector", nonDeclarative)
	}
	// Opting declarative engines into the non-routed tier selector must not enable router classification.
	for _, declarative := range []string{"aider", "crush", "deepseek-harness", "goose", "opencode"} {
		require.True(t, engineUsesDeclarativeTierSelector(declarative), "engine %q must opt into declarative tier selector", declarative)
		routed := routedPolicyWorkflowData(declarative, "", nil, nil, nil)
		want := "task-level model routing is supported only"
		if declarative == "aider" || declarative == "crush" || declarative == "deepseek-harness" || declarative == "opencode" {
			want = "requires an explicit router model"
		}
		require.ErrorContains(t, validateModelRoutingWithCache(workflowEngineSettings(routed), declarative, nil), want, "tier selector alone must not enable task routing")
		defaults := &WorkflowData{
			Engine:  &EngineConfig{ID: declarative, LLMProvider: LLMProviderGitHub},
			Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
		}
		require.Equal(t, "unsupported engine", modelRoutingRuntimeIneligibility(defaults))
	}
}

func TestAPIProxySupportsVersion_FeatureMatrix(t *testing.T) {
	nonRouted := func(version, imageTag string) *WorkflowData {
		data := &WorkflowData{
			Engine:  &EngineConfig{ID: "copilot"},
			Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: version}},
		}
		if imageTag != "" {
			setRoutingCandidateModelsProxyImage(data, imageTag)
		}
		return data
	}

	digestOnly := nonRouted("v0.29.22", "0.29.22")
	digestOnly.Sandbox.Agent.Images[awfImageRoleAPIProxy] = "ghcr.io/github/gh-aw-firewall/api-proxy@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	routed02922 := routedPolicyWorkflowData("copilot", "v0.29.22", nil, nil, nil)
	setRoutingCandidateModelsProxyImage(routed02922, "0.29.22")

	routedLatestFirewall := routedPolicyWorkflowData("copilot", "latest", nil, nil, nil)
	setRoutingCandidateModelsProxyImage(routedLatestFirewall, "0.29.22")

	routedMissingPin := &WorkflowData{
		Engine:  &EngineConfig{ID: "copilot", ModelRouting: &CopilotModelRoutingConfig{Goal: "cost", Mode: "auto"}},
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true, Version: "v0.29.99"}},
	}

	for _, tc := range []struct {
		name                                                   string
		data                                                   *WorkflowData
		wantFallback, wantSelector, wantEndpoints, wantEfforts bool
	}{
		{name: "nil workflow", data: nil, wantFallback: true, wantSelector: true},
		{name: "non-routed default AWF without custom image", data: nonRouted("", ""), wantFallback: true, wantSelector: true},
		{name: "non-routed v0.29.22 with 0.29.21 custom proxy", data: nonRouted("v0.29.22", "0.29.21"), wantFallback: true},
		{name: "non-routed v0.29.22 with latest custom proxy", data: nonRouted("v0.29.22", "latest")},
		{name: "non-routed v0.29.22 with digest-only custom proxy", data: digestOnly},
		{name: "routed v0.29.22 with 0.29.22 proxy", data: routed02922, wantFallback: true, wantSelector: true, wantEndpoints: true, wantEfforts: true},
		{name: "routed unpinned version without resolved proxy pin", data: routedMissingPin, wantFallback: true, wantSelector: true},
		{name: "routed latest firewall with 0.29.22 proxy", data: routedLatestFirewall},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := workflowEngineSettings(tc.data)
			require.Equal(t, tc.wantFallback, apiProxySupportsRoutingFallback(run), "fallback")
			require.Equal(t, tc.wantSelector, apiProxySupportsModelSelector(run), "selector")
			require.Equal(t, tc.wantEndpoints, apiProxySupportsRoutingEndpointsWithCache(run, nil), "endpoints")
			require.Equal(t, tc.wantEfforts, apiProxySupportsRoutingEffortsWithCache(run, nil), "efforts")
		})
	}
}

func writeDeclarativeSelectorFixture(t *testing.T, dir, actionsDir string) {
	t.Helper()
	routingPath, err := json.Marshal(filepath.Join(actionsDir, "awf_model_routing.cjs"))
	require.NoError(t, err)
	source := `const routing = require(` + string(routingPath) + `);
Object.assign(exports, routing);
exports.selectDeclarativeModelFromAWF = options => routing.selectDeclarativeModelFromAWF({
  ...options, reflectUrl: process.env.TEST_AWF_REFLECT_URL,
});`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "awf_model_routing.cjs"), []byte(source), 0o600))
}

func collectUnifiedSessionModelResolution(t *testing.T, rootDir, engine string) []map[string]any {
	t.Helper()
	return collectUnifiedSessionEventData(t, rootDir, engine, "model.resolution")
}

func collectUnifiedSessionEventData(t *testing.T, rootDir, engine, eventType string) []map[string]any {
	t.Helper()
	actionsDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "model_routing_policy_collect_unified_session_event_data.cjs"), filepath.Join(actionsDir, "unified_session.cjs"), rootDir, engine)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	var records []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		if event["type"] == eventType {
			data, ok := event["data"].(map[string]any)
			require.True(t, ok)
			records = append(records, data)
		}
	}
	return records
}
