package workflow

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

// awInfoModelRouting is the configured routing policy recorded in aw_info.model_config.
// It retains the compiled objective, never the router's per-run selection.
type awInfoModelRouting struct {
	Enabled bool   `json:"enabled"`
	Goal    string `json:"goal,omitempty"`
	Mode    string `json:"mode,omitempty"`
	// Requested is the router value (for example router/economy) the workflow set as
	// its model; it is omitted when routing comes from engine.model-routing.
	Requested string `json:"requested,omitempty"`
	// Provider is the native routing provider (anthropic or openai) sent to AWF as
	// apiProxy.routing.provider; it is omitted for GitHub Copilot routing.
	Provider      string   `json:"provider,omitempty"`
	AllowedModels []string `json:"allowed_models,omitempty"`
	// CandidateModels is the router's effective pool sent to AWF: allowed-models with
	// aliases expanded and narrowed by models.allowed and models.blocked.
	CandidateModels []string `json:"candidate_models,omitempty"`
}

type awInfoModelPolicy struct {
	Allowed []string `json:"allowed"`
	Blocked []string `json:"blocked"`
}

// awInfoModelConfig is the compiled model configuration published by generate_aw_info.
// The runner later adds the resolved baseline model; the collector projects it as model.config.
type awInfoModelConfig struct {
	Routing            awInfoModelRouting `json:"routing"`
	Models             *awInfoModelPolicy `json:"models,omitempty"`
	MaxAICreditsSource string             `json:"max_ai_credits_source,omitempty"`
}

// copilotEngineHarness returns the compiled Copilot harness identifier, or "" for other engines.
func copilotEngineHarness(engineID string, data *WorkflowData) string {
	if engineID != "copilot" {
		return ""
	}
	if isCopilotSDKMode(workflowEngineSettings(data)) {
		return "copilot-sdk"
	}
	return "copilot-cli"
}

// buildAwInfoModelConfigWithCache returns the JSON model configuration and the budget value
// (a literal or a GitHub Actions expression) for the aw_info step.
func buildAwInfoModelConfigWithCache(data *WorkflowData, cache *actioncache.ActionCache) (string, string) {
	run := workflowEngineSettings(data)
	config := awInfoModelConfig{}
	if isModelRoutingEnabled(run) {
		routing := data.Engine.ModelRouting
		config.Routing = awInfoModelRouting{
			Enabled:   true,
			Goal:      routing.Goal,
			Mode:      routing.Mode,
			Requested: routing.Requested,
			Provider:  modelRoutingNativeProvider(data.Engine.ID, run),
		}
		if groups, err := resolveModelRoutingCandidateGroups(run, data.Engine.ID); err == nil {
			allowed := make([]string, 0, len(groups))
			for _, group := range groups {
				// Expression candidates resolve at runtime; omit the list rather than record a partial one.
				if conditions.ContainsExpression(group.Name) {
					allowed = nil
					break
				}
				allowed = append(allowed, group.Name)
			}
			if len(allowed) > 0 {
				config.Routing.AllowedModels = allowed
			}
		}
		policyAllowed, policyBlocked := resolveModelPolicyForAWFConfig(data.ModelPolicy)
		if candidates, err := modelRoutingAWFCandidatesWithCache(run, data.Engine.ID, policyAllowed, policyBlocked, cache); err == nil &&
			!slices.ContainsFunc(candidates, conditions.ContainsExpression) {
			config.Routing.CandidateModels = candidates
		}
	}
	budget := ""
	if workflowFirewallEnabled(data) {
		allowed, blocked := resolveModelPolicyForAWFConfig(data.ModelPolicy)
		// Expression rules resolve at runtime; omit the policy rather than record a partial one.
		if !slices.ContainsFunc(allowed, conditions.ContainsExpression) && !slices.ContainsFunc(blocked, conditions.ContainsExpression) {
			config.Models = &awInfoModelPolicy{Allowed: append([]string{}, allowed...), Blocked: append([]string{}, blocked...)}
		}
		creditLimit := data.Budgets.MaxAICredits
		switch {
		case creditLimit.Numeric > 0:
			budget = strconv.FormatInt(creditLimit.Numeric, 10)
			config.MaxAICreditsSource = "frontmatter"
		case creditLimit.Numeric == 0:
			env := map[string]string{}
			applyDefaultMaxAICreditsEnvToMap(env, run)
			budget = env[awfMaxAICreditsVarName]
			config.MaxAICreditsSource = "default"
			if expr := data.Budgets.EffectiveCreditExpression(); expr != "" && expr == budget {
				config.MaxAICreditsSource = "frontmatter"
			}
		}
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		compilerYamlStepLifecycleLog.Printf("Failed to marshal aw_info model config: %v", err)
		return "", ""
	}
	return string(encoded), budget
}
