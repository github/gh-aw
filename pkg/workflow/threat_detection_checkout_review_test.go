//go:build !integration

package workflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/apptoken"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	yaml "github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func evaluateDetectionReviewGate(t *testing.T, node conditions.ConditionNode, values map[string]string) bool {
	t.Helper()
	if and, ok := node.(*conditions.AndNode); ok {
		return evaluateDetectionReviewGate(t, and.Left, values) && evaluateDetectionReviewGate(t, and.Right, values)
	}
	if expression, ok := node.(*conditions.ExpressionNode); ok {
		if property, ok := strings.CutSuffix(expression.Expression, " != ''"); ok {
			require.Contains(t, values, property)
			return values[property] != ""
		}
		switch expression.Expression {
		case "true":
			return true
		case "false":
			return false
		}
	}
	return evaluateDetectionRedactionGate(t, node, values)
}

func TestDetectionReplayAppConditions(t *testing.T) {
	for _, ignore := range []bool{true, false} {
		app := &GitHubAppConfig{AppID: "${{ vars.APP_ID }}", PrivateKey: "${{ secrets.APP_KEY }}", IgnoreIfMissing: ignore}
		data := &WorkflowData{Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{
			Repository: "org/source", Path: "source", DetectionGitHubApp: app,
		}}}}
		steps := detectionReviewSteps(t, strings.Join(newJobBuilderCompiler().testReplaySteps(t, data), ""))
		require.Len(t, steps, 6)
		for _, step := range steps {
			node, err := conditions.ParseExpression(conditions.StripExpressionWrapper(step["if"].(string)))
			require.NoError(t, err)
			verify := step["id"] == "detection_checkout_credentials"
			require.Equal(t, !verify, step["continue-on-error"] == true, step["name"])
			for _, tc := range []struct{ patch, sha, key string }{
				{"false", "abc", "key"}, {"true", "", "key"}, {"true", "abc", ""}, {"true", "abc", "key"},
			} {
				values := map[string]string{
					"needs.agent.outputs.has_patch": tc.patch, "vars.APP_ID": "app",
					"env." + apptoken.MissingPrivateKeyEnvVar:                                          tc.key,
					"fromJSON(steps.detection_checkout_state.outputs.state || '{}').checkout_0[0].sha": tc.sha,
				}
				want := tc.patch == "true" && (tc.sha != "" || step["id"] == "detection_checkout_state")
				if step["id"] == "checkout-app-token-0" && ignore && tc.key == "" {
					want = false
				}
				require.Equal(t, verify || want, evaluateDetectionReviewGate(t, node, values), "%v: %+v", step["name"], tc)
			}
		}
	}
}

func TestDetectionMintCombinesReplayAndStepGuard(t *testing.T) {
	lines := NewCompiler().standaloneSteps().jobRefs().renderAppTokenMint(&GitHubAppConfig{AppID: "app", PrivateKey: "key"}, nil, appTokenMintOptions{
		name: "Mint", id: "mint", optionalMint: true, optionalOwner: true,
		replay: "snapshot.sha != ''", conditions: []string{"inputs.enabled == 'true'"},
	})
	steps := detectionReviewSteps(t, workflowyaml.SharedSteps(lines...))
	node, err := conditions.ParseExpression(steps[0]["if"].(string))
	require.NoError(t, err)
	values := map[string]string{"needs.agent.outputs.has_patch": "true", "snapshot.sha": "abc", "inputs.enabled": "false"}
	require.False(t, evaluateDetectionReviewGate(t, node, values))
	values["inputs.enabled"] = "true"
	require.True(t, evaluateDetectionReviewGate(t, node, values))
	values["snapshot.sha"] = ""
	require.False(t, evaluateDetectionReviewGate(t, node, values))
}

func TestDetectionDynamicCheckoutRequiresPreparedPlan(t *testing.T) {
	entry := &resolvedCheckout{Target: checkoutKey{Multi: true, Path: "targets"}}
	before := *entry
	pin := NewCompiler().getActionPin
	steps := detectionReviewSteps(t, renderedSharedSteps(generateDynamicCheckoutSteps(entry, 0, dynamicCheckoutOptions{detectionState: "[]"}, pin)))
	require.Equal(t, before, *entry)
	require.Equal(t, "[]", steps[0]["env"].(map[string]any)["GH_AW_DYNAMIC_CHECKOUT_STATE"])
	require.NotContains(t, renderedSharedSteps(generateDynamicCheckoutSteps(entry, 0, dynamicCheckoutOptions{}, pin)), "GH_AW_DYNAMIC_CHECKOUT_STATE")
	for _, index := range []int{1, 2} {
		condition := steps[index]["if"].(string)
		require.Contains(t, condition, "steps.checkout-validate-0.outcome == 'success'")
		node, err := conditions.ParseExpression(condition)
		require.NoError(t, err)
		for _, outcome := range []string{"success", "failure", "skipped", "cancelled", ""} {
			values := map[string]string{"steps.checkout-validate-0.outcome": outcome, "steps.checkout-validate-0.conclusion": "success"}
			require.Equal(t, outcome == "success", evaluateDetectionRedactionGate(t, node, values))
		}
	}
	data := &WorkflowData{
		Checkout: checkout.Resolved{Disabled: true, Entries: []*CheckoutConfig{{Multi: true, Repository: "${{ inputs.repos }}", Path: "targets", AllowedRepos: []string{"org/*"}}}},
	}
	for _, step := range detectionReviewSteps(t, strings.Join(newJobBuilderCompiler().testReplaySteps(t, data), "")) {
		if step["uses"] == "./.gh-aw/checkouts/0" || step["name"] == "Finalize runtime checkouts (0)" {
			require.Equal(t, "always() && needs.agent.outputs.has_patch == 'true' && (fromJSON(steps.detection_checkout_state.outputs.state || '{}').checkout_0[0].sha != '' && (steps.checkout-validate-0.outcome == 'success'))", step["if"])
			require.Equal(t, true, step["continue-on-error"])
		}
	}
}

func TestCustomDetectionCredentialGateConditionFormats(t *testing.T) {
	for _, original := range []any{"always()", "always()\n&& true\n", "${{ always() }}", "${{\n always()\n}}", true, false} {
		t.Run(fmt.Sprint(original), func(t *testing.T) {
			input := map[string]any{"if": original, "run": "echo custom"} // No name: if serializes first.
			steps := detectionReviewSteps(t, strings.Join(NewCompiler().standaloneSteps().buildCustomThreatDetectionSteps([]any{input}), ""))
			require.Len(t, steps, 1)
			require.Equal(t, original, input["if"], "generation must not mutate the source map")
			condition := steps[0]["if"].(string)
			require.NotContains(t, condition, "${{")
			node, err := conditions.ParseExpression(condition)
			require.NoError(t, err)
			for _, outcome := range []string{"success", "failure", "skipped", "cancelled", ""} {
				want := outcome == "success" && original != false
				require.Equal(t, want, evaluateDetectionReviewGate(t, node, map[string]string{"steps.detection_checkout_credentials.outcome": outcome}))
			}
		})
	}
}

func TestDetectionAuthoredCheckoutInputTypes(t *testing.T) {
	for _, inputs := range []map[string]any{
		{"fetch-depth": "0", "lfs": "false", "sparse-checkout-cone-mode": "false", "sparse-checkout": "/go.mod\n/docs/"},
		{"fetch-depth": 0, "lfs": false, "sparse-checkout-cone-mode": false, "sparse-checkout": "/go.mod\n/docs/"},
	} {
		replay, err := parseDetectionAuthoredCheckout(inputs)
		require.NoError(t, err)
		require.Equal(t, 0, *replay.entry.FetchDepth)
		require.False(t, replay.entry.LFS)
		require.NotNil(t, replay.sparseConeMode)
		require.False(t, *replay.sparseConeMode)
		before := *replay.entry
		steps := renderedSharedSteps(buildStaticDetectionCheckoutSteps(NewCompiler().getActionPin, *replay.entry, *replay, "snapshot", "snapshot[0].sha != ''"))
		require.Contains(t, steps, "if: always() && needs.agent.outputs.has_patch == 'true' && (snapshot[0].sha != '')")
		require.Contains(t, steps, "continue-on-error: true")
		require.Equal(t, before, *replay.entry)
		require.NotContains(t, strings.Join(new(CheckoutManager).generateCheckoutStepLines(replay.entry, 0, NewCompiler().getActionPin).standalone(), ""), "sparse-checkout-cone-mode")
		require.Contains(t, steps, "sparse-checkout-cone-mode: false")
		require.Contains(t, steps, "/go.mod")
	}
	replay, err := parseDetectionAuthoredCheckout(map[string]any{"lfs": "true", "sparse-checkout-cone-mode": "true"})
	require.NoError(t, err)
	require.True(t, replay.entry.LFS)
	require.True(t, *replay.sparseConeMode)
	replay, err = parseDetectionAuthoredCheckout(nil)
	require.NoError(t, err)
	require.Nil(t, replay.sparseConeMode)
	for _, invalid := range []map[string]any{{"fetch-depth": "${{ steps.depth.outputs.value }}"}, {"fetch-depth": "-1"}, {"fetch-depth": "no"}, {"lfs": "no"}, {"sparse-checkout-cone-mode": "${{ inputs.mode }}"}} {
		_, err := parseDetectionAuthoredCheckout(invalid)
		require.Error(t, err)
	}
	_, err = checkoutConfigFromMap(map[string]any{"fetch-depth": "0"})
	require.Error(t, err, "authored-action normalization must not weaken frontmatter validation")
}

func TestDetectionAuthoredCheckoutOutcomes(t *testing.T) {
	lock := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
checkout: false
pre-steps:
  - id: gh-aw-captured-checkout-0
    run: echo reserve-id
steps:
  - id: initial
    uses: actions/checkout@v7
    with:
      persist-credentials: false
      token: ${{ secrets.READ_TOKEN }}
      fetch-depth: '0'
      lfs: 'false'
      sparse-checkout-cone-mode: 'false'
      sparse-checkout: |
        /go.mod
        /docs/
pre-agent-steps:
  - if: ${{ false }}
    uses: actions/checkout@v7
    with:
      persist-credentials: false
      token: ${{ secrets.SKIPPED_TOKEN }}
      fetch-depth: 1
safe-outputs:
  create-pull-request:
---
Make a change.
`)
	var workflow struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	ids := map[string]bool{}
	for _, step := range workflow.Jobs["agent"].Steps {
		id, _ := step["id"].(string)
		if id != "" {
			require.False(t, ids[id], "duplicate step ID: %s", id)
			ids[id] = true
		}
		if id == "gh-aw-captured-checkout-1" {
			require.Equal(t, "false", step["if"], "the skipped checkout must remain skipped")
		}
		if id == "capture_checkout_state" {
			env := step["env"].(map[string]any)
			require.Equal(t, "${{ steps.initial.outcome }}", env["GH_AW_CHECKOUT_STATE_0_OUTCOME"])
			require.Equal(t, "0", env["GH_AW_CHECKOUT_STATE_0_FETCH_DEPTH"])
			require.Equal(t, "${{ steps.gh-aw-captured-checkout-1.outcome }}", env["GH_AW_CHECKOUT_STATE_1_OUTCOME"])
			_, hasDepth1 := env["GH_AW_CHECKOUT_STATE_1_FETCH_DEPTH"]
			require.False(t, hasDepth1, "positive-depth checkout must not mark full-history replay")
		}
	}
	require.True(t, ids["initial"])
	require.True(t, ids["gh-aw-captured-checkout-1"])
	require.Contains(t, lock, "sparse-checkout-cone-mode: false")
}

func TestDetectionCheckoutStepIDsAreStableAcrossSections(t *testing.T) {
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
		PreSteps:      testSteps(t, "pre-steps:\n  - uses: actions/checkout@v7 # checkout version\n"),
		Steps:         testSteps(t, "steps:\n  - uses: actions/checkout@v7\n"),
		PreAgentSteps: testSteps(t, "pre-agent-steps:\n  - id: existing\n    uses: actions/checkout@v7\n"),
	}
	data.PreSteps[0]["uses"] = "actions/checkout@v7 # checkout version"
	prepared := prepareDetectionCheckoutStepSections(data)
	require.NotContains(t, data.PreSteps[0], "id")
	require.NotContains(t, data.Steps[0], "id")
	require.Equal(t, "gh-aw-captured-checkout-0", prepared.preSteps[0]["id"])
	require.Contains(t, testSection(t, "pre-steps", prepared.preSteps), "# checkout version")
	require.Equal(t, "gh-aw-captured-checkout-1", prepared.customSteps[0]["id"])
	require.Equal(t, "existing", prepared.preAgentSteps[0]["id"])
	repeated := prepareDetectionCheckoutStepSections(data)
	require.Equal(t, prepared, repeated)
}
