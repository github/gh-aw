package workflow

import (
	"fmt"
	"strconv"
	"strings"
)

func needsDetectionCheckoutState(data *WorkflowData) bool {
	return data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && IsDetectionJobEnabled(data.SafeOutputs)
}

// Capture the prepared checkout before agent execution. Job outputs preserve the
// captured SHAs independently of the agent's writable workspace and artifacts.
func (c *Compiler) buildCaptureDetectionCheckoutStateStep(data *WorkflowData) string {
	if !needsDetectionCheckoutState(data) {
		return ""
	}
	manager := NewCheckoutManager(data.CheckoutConfigs)
	var env strings.Builder
	count := 0
	add := func(key, repository, checkoutPath, dynamic string) {
		prefix := fmt.Sprintf("GH_AW_CHECKOUT_STATE_%d_", count)
		for _, field := range []struct{ name, value string }{{"KEY", key}, {"REPOSITORY", repository}, {"PATH", checkoutPath}, {"DYNAMIC", dynamic}} {
			writeYAMLEnv(&env, "          ", prefix+field.name, field.value)
		}
		count++
	}
	if !data.CheckoutDisabled && !data.CheckoutSkipDefault {
		add("root", "${{ github.repository }}", ".", "")
	}
	for index, entry := range manager.ordered {
		if entry.isDefault() {
			continue
		}
		repository := entry.key.repository
		if entry.key.wiki {
			repository = wikiRepository(repository)
		} else if repository == "" {
			repository = "${{ github.repository }}"
		}
		dynamic := ""
		if entry.key.multi {
			dynamic = strconv.Itoa(index)
		}
		add(fmt.Sprintf("checkout_%d", index), repository, entry.key.path, dynamic)
	}
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_STATE_COUNT", strconv.Itoa(count))
	return fmt.Sprintf("      - name: Record checkouts for threat detection\n        id: capture_checkout_state\n        uses: %s\n        env:\n%s        with:\n          script: |\n            const { capture } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            core.setOutput('state', capture());\n", c.getActionPin("actions/github-script"), env.String())
}

// Detection uses the same checkout generators as the agent, with immutable HEADs
// and without the safe_outputs job's credential-persistence mode.
func (c *Compiler) buildWorkspaceCheckoutForDetectionStep(data *WorkflowData) []string {
	if c.getActionPin("actions/checkout") == "" {
		return nil
	}
	condition := &ExpressionNode{Expression: "needs.agent.outputs.has_patch == 'true'"}
	manager := NewCheckoutManager(data.CheckoutConfigs)
	manager.SetSkipDefaultCheckout(data.CheckoutDisabled || data.CheckoutSkipDefault)
	state := "fromJSON(steps.detection_checkout_state.outputs.state || '{}')"
	steps := []string{fmt.Sprintf("      - name: Validate agent checkout state\n        id: detection_checkout_state\n        uses: %s\n        env:\n          GH_AW_CHECKOUT_STATE: ${{ needs.agent.outputs.checkout_state }}\n        with:\n          script: |\n            const { validate } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            const state = validate(process.env.GH_AW_CHECKOUT_STATE);\n            core.setOutput('state', state);\n            core.setOutput('paths', [...new Set(Object.values(state).flat().map(entry => entry.path))]);\n", c.getActionPin("actions/github-script"))}
	if manager.HasAppAuth() {
		steps = append(steps, manager.GenerateCheckoutAppTokenSteps(c, resolveCheckoutAppTokenPermissions(data))...)
	}
	if !manager.skipDefaultCheckout {
		manager.defaultRefOverride = "${{ " + state + ".root[0].sha }}"
		steps = append(steps, injectStepCondition(manager.GenerateDefaultCheckoutStep(c.trialMode, c.trialLogicalRepoSlug, c.getActionPin), &ExpressionNode{Expression: state + ".root[0].sha != ''"})...)
	}
	for index, entry := range manager.ordered {
		if entry.isDefault() {
			continue
		}
		if entry.key.multi {
			copy := *entry
			copy.detectionState = "${{ toJSON(" + state + fmt.Sprintf(".checkout_%d", index) + ") }}"
			steps = append(steps, generateDynamicCheckoutSteps(&copy, index, false, "", c.getActionPin)...)
		} else {
			copy := *entry
			copy.ref = "${{ " + state + fmt.Sprintf(".checkout_%d[0].sha", index) + " }}"
			steps = append(steps, injectStepCondition(generateCheckoutStepLines(&copy, index, false, "", c.getActionPin), &ExpressionNode{Expression: state + fmt.Sprintf(".checkout_%d[0].sha != ''", index)})...)
		}
	}
	// Also verifies cleanup for additional repositories and submodules. No checkout
	// token is placed in job-level env or the detector execution environment.
	cleanup := strings.Replace(generateCheckoutCredentialsCleanupStep(), "name: Clean git credentials after checkout", "name: Verify detection checkout credentials", 1)
	steps = append(steps, cleanup)
	return injectStepCondition(steps, condition)
}
