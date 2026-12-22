package workflow

import (
	"fmt"
	"strconv"
	"strings"

	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"

	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func needsDetectionCheckoutState(data *WorkflowData) bool {
	return data.SafeOutputs != nil && data.SafeOutputs.ThreatDetection != nil && IsDetectionJobEnabled(data.SafeOutputs)
}

// Capture the prepared checkout before agent execution. Job outputs preserve the
// captured SHAs independently of the agent's writable workspace and artifacts.
func (c *compilerInputs) buildCaptureDetectionCheckoutStateStep(data *WorkflowData) string {
	if !needsDetectionCheckoutState(data) {
		return ""
	}
	checkouts, _ := c.detectionCheckouts(data)
	var env strings.Builder
	count := 0
	add := func(key, repository, checkoutPath, dynamic string) {
		prefix := fmt.Sprintf("GH_AW_CHECKOUT_STATE_%d_", count)
		for _, field := range []struct{ name, value string }{{"KEY", key}, {"REPOSITORY", repository}, {"PATH", checkoutPath}, {"DYNAMIC", dynamic}} {
			writeYAMLEnv(&env, "          ", prefix+field.name, field.value)
		}
		count++
	}
	for _, checkout := range checkouts {
		entry := checkout.entry
		repository := entry.RepositoryName()
		if repository == "" {
			repository = "${{ github.repository }}"
		}
		dynamic := ""
		if entry.Multi {
			dynamic = strconv.Itoa(checkout.index)
		}
		if checkout.stepID != "" {
			writeYAMLEnv(&env, "          ", fmt.Sprintf("GH_AW_CHECKOUT_STATE_%d_OUTCOME", count), "${{ steps."+checkout.stepID+".outcome }}")
		}
		if entry.FetchDepth != nil && *entry.FetchDepth == 0 {
			writeYAMLEnv(&env, "          ", fmt.Sprintf("GH_AW_CHECKOUT_STATE_%d_FETCH_DEPTH", count), "0")
		}
		add(checkout.key, repository, entry.Path, dynamic)
	}
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_STATE_COUNT", strconv.Itoa(count))
	return fmt.Sprintf("      - name: Record checkouts for threat detection\n        id: capture_checkout_state\n        uses: %s\n        env:\n%s        with:\n          script: |\n            const { capture } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            core.setOutput('state', capture());\n", c.getActionPin("actions/github-script"), env.String())
}

// Detection uses the same checkout generators as the agent, with immutable HEADs
// and without the safe_outputs job's credential-persistence mode.
func (c *compilation) buildWorkspaceCheckoutForDetectionStep(data *WorkflowData) []string {
	if c.getActionPin("actions/checkout") == "" {
		return nil
	}
	condition := &conditions.ExpressionNode{Expression: "always() && needs.agent.outputs.has_patch == 'true'"}
	checkouts, _ := c.detectionCheckouts(data)
	state := "fromJSON(steps.detection_checkout_state.outputs.state || '{}')"
	steps := []string{fmt.Sprintf("      - name: Validate agent checkout state\n        id: detection_checkout_state\n        uses: %s\n        env:\n          GH_AW_CHECKOUT_STATE: ${{ needs.agent.outputs.checkout_state }}\n        with:\n          script: |\n            const { validate } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            const state = validate(process.env.GH_AW_CHECKOUT_STATE);\n            core.setOutput('state', state);\n            core.setOutput('paths', [...new Set(Object.values(state).flat().map(entry => entry.path))]);\n", c.getActionPin("actions/github-script"))}
	for _, checkout := range checkouts {
		entry := *checkout.entry
		snapshot := state + "." + checkout.key
		present := &conditions.ExpressionNode{Expression: snapshot + "[0].sha != ''"}
		entry.CleanCreds = false
		entry.FetchRefs = nil // Replay captured objects; never resolve mutable branch names again.
		entry.Ref = "${{ " + snapshot + "[0].sha }}"
		if entry.GitHubApp != nil {
			repository := "${{ " + snapshot + "[0].repository }}"
			if entry.Multi {
				repository = ""
			}
			stepName := fmt.Sprintf("Generate GitHub App token for checkout (%d)", checkout.index)
			permissions := c.resolveCheckoutAppTokenPermissions(data)
			var scopeSteps []string
			if entry.DetectionApp != nil {
				// An independent detector credential starts with read-only contents
				// access, not the agent's potentially broader API permissions.
				permissions = tokenperms.NewContentsRead()
				app := entry.GitHubApp.Clone()
				if len(app.Repositories) == 0 {
					stepID := fmt.Sprintf("checkout-app-token-%d", checkout.index)
					owner, scope := buildGitHubAppScopeResolutionSteps(repository, stepName, stepID, true, entry.Wiki, false)
					scopeSteps = collapseYAMLLinesIntoSteps(scope)
					if app.Owner == "" {
						app.Owner = owner
					}
					app.Repositories = []string{"${{ steps." + stepID + "-owner.outputs.repository }}"}
				}
				entry.GitHubApp = app
			}
			steps = append(steps, injectStepCondition(scopeSteps, present)...)
			mint := collapseYAMLLinesIntoSteps(c.buildGitHubAppTokenMintStepForJob("detection", entry.GitHubApp, permissions, "", repository,
				stepName, fmt.Sprintf("checkout-app-token-%d", checkout.index)))
			steps = append(steps, injectStepCondition(mint, present)...)
		}
		var replay []string
		if entry.Multi {
			opts := dynamicCheckoutOptions{detectionState: "${{ toJSON(" + snapshot + ") }}"}
			entry.Repository = ""
			replay = generateDynamicCheckoutSteps(&entry, checkout.index, opts, c.getActionPin)
		} else {
			replay = c.buildStaticDetectionCheckoutSteps(entry, checkout, snapshot)
		}
		steps = append(steps, injectStepCondition(replay, present)...)
	}
	// Missing objects are reported by artifact preparation under its configured
	// continue-on-error policy. Credential verification is always mandatory.
	for index, step := range steps {
		if !strings.Contains(step, "        continue-on-error:") {
			steps[index] = strings.Replace(step, "\n", "\n        continue-on-error: true\n", 1)
		}
	}
	steps = injectStepCondition(steps, condition)
	cleanup := strings.Replace(generateCheckoutCredentialsCleanupStep(), "name: Clean git credentials after checkout", "name: Verify detection checkout credentials\n        id: detection_checkout_credentials\n        if: always()", 1)
	return append(steps, cleanup)
}

// Use the shared checkout inputs, then restore captured refs without interpolating
// the recorded path into a shell command.
func (c *compilerInputs) buildStaticDetectionCheckoutSteps(entry resolvedCheckout, checkout detectionCheckout, snapshot string) []string {
	var replay []string
	entry.Repository = "${{ " + snapshot + "[0].repository }}"
	entry.Path = "${{ " + snapshot + "[0].path }}"
	entry.Wiki = false // The recorded repository already includes .wiki.
	token := resolveCheckoutTokenExpression(&entry, checkout.index, false)
	for _, step := range renderCheckoutStepLines(&entry, checkout.index, false, token, checkout.sparseConeMode, c.getActionPin) {
		if strings.Contains(step, "name: Validate single checkout repository") {
			continue // All recorded repositories were validated in detection_checkout_state.
		}
		if strings.Contains(step, "name: Clear partial clone markers") {
			continue // The replay helper clears markers using an argv-based Git call.
		}
		if strings.Contains(step, "\n        uses: actions/checkout@") {
			name := "Checkout repository (gh-aw default)"
			if checkout.key != "root" {
				name = fmt.Sprintf("Checkout recorded repository (%d)", checkout.index)
			}
			_, rest, _ := strings.Cut(step, "\n")
			step = "      - name: " + name + "\n" + rest
		}
		replay = append(replay, step)
	}
	depth := 1
	if entry.FetchDepth != nil {
		depth = *entry.FetchDepth
	}
	var env strings.Builder
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_SNAPSHOT", "${{ toJSON("+snapshot+") }}")
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_DEPTH", strconv.Itoa(depth))
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_TOKEN", dynamicCheckoutToken(&entry, checkout.index, false, ""))
	replay = append(replay, fmt.Sprintf("      - name: Restore recorded checkout refs (%d)\n        uses: %s\n        env:\n%s        with:\n          script: |\n            const { validate, restoreRefs } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            const entries = validate(JSON.stringify({root: JSON.parse(process.env.GH_AW_CHECKOUT_SNAPSHOT)})).root;\n            for (const entry of entries) restoreRefs(entry, process.env.GH_AW_CHECKOUT_TOKEN, Number(process.env.GH_AW_CHECKOUT_DEPTH));\n", checkout.index, c.getActionPin("actions/github-script"), env.String()))
	return replay
}
