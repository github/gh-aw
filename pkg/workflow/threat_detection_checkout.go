package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

const detectionPatchCondition = "always() && needs.agent.outputs.has_patch == 'true'"

// A replay gate checks the recorded checkout before any operation-specific guard.
// Keep wrapped credential checks wrapped and leave ordinary checkout steps alone.
type replayGate string

func (present replayGate) condition(guard string) string {
	if present == "" {
		return guard
	}
	if inner, ok := extractWrappedGitHubExpression(guard); ok {
		return wrapGitHubExpression(fmt.Sprintf("(%s) && ((%s) && (%s))", detectionPatchCondition, present, inner))
	}
	check := string(present)
	if guard != "" {
		check += " && (" + guard + ")"
	}
	return detectionPatchCondition + " && (" + check + ")"
}

func (present replayGate) apply(step *actions.StepOptions, guard string) {
	if present != "" {
		step.ContinueOnError = actions.Boolean(true)
	}
	if condition := present.condition(guard); condition != "" {
		step.If = actions.Context(conditions.StripExpressionWrapper(condition))
	}
}

func needsDetectionCheckoutState(outputs *SafeOutputsConfig) bool {
	return outputs != nil && outputs.ThreatDetection != nil && IsDetectionJobEnabled(outputs)
}

// Capture the prepared checkout before agent execution. Job outputs preserve the
// captured SHAs independently of the agent's writable workspace and artifacts.
func captureCheckoutStateStep(pin func(string) string, checkouts []detectionCheckout) string {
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
	return fmt.Sprintf("      - name: Record checkouts for threat detection\n        id: capture_checkout_state\n        uses: %s\n        env:\n%s        with:\n          script: |\n            const { capture } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');\n            core.setOutput('state', capture());\n", pin("actions/github-script"), env.String())
}

// Detection uses the same checkout generators as the agent, with immutable HEADs
// and without the safe_outputs job's credential-persistence mode.
func renderDetectionCheckouts(refs jobActionRefs, pin func(string) string, appTokens *appTokenOrigins, perms *Permissions, checkouts []detectionCheckout) ([]actions.Step, []string) {
	if pin("actions/checkout") == "" {
		return nil, nil
	}
	inputs := []string{"${{ " + detectionPatchCondition + " }}"}
	state := "fromJSON(steps.detection_checkout_state.outputs.state || '{}')"
	validate := actions.GitHubScript(pin("actions/github-script"), workflowyaml.RunnerTempScript(`const { validate } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');
const state = validate(process.env.GH_AW_CHECKOUT_STATE);
core.setOutput('state', state);
core.setOutput('paths', [...new Set(Object.values(state).flat().map(entry => entry.path))]);
`))
	validate.Name = "Validate agent checkout state"
	validate.If = actions.Context(detectionPatchCondition)
	validate.ContinueOnError = actions.Boolean(true)
	validate.ID = "detection_checkout_state"
	validate.SetEnv("GH_AW_CHECKOUT_STATE", actions.Literal("${{ needs.agent.outputs.checkout_state }}"))
	steps := []actions.Step{validate}
	for _, checkout := range checkouts {
		entry := *checkout.entry
		snapshot := state + "." + checkout.key
		present := replayGate(snapshot + "[0].sha != ''")
		entry.Ref = "${{ " + snapshot + "[0].sha }}"
		if entry.GitHubApp != nil {
			repository := "${{ " + snapshot + "[0].repository }}"
			if entry.Multi {
				repository = ""
			}
			opts := appTokenMintOptions{
				name:                  fmt.Sprintf("Generate GitHub App token for checkout (%d)", checkout.index),
				id:                    fmt.Sprintf("checkout-app-token-%d", checkout.index),
				ownerSourceRepository: repository, replay: present, optionalOwner: true, optionalMint: true,
			}
			permissions := resolveCheckoutAppTokenPermissions(perms)
			if entry.DetectionApp != nil {
				// An independent detector credential starts with read-only contents
				// access, not the agent's potentially broader API permissions.
				permissions = tokenperms.NewContentsRead()
				app := entry.GitHubApp.Clone()
				if len(app.Repositories) == 0 {
					owner, scope := buildGitHubAppScopeResolutionSteps(opts, true, entry.Wiki)
					steps = append(steps, scope...)
					if app.Owner == "" {
						app.Owner = owner
					}
					app.Repositories = []string{"${{ steps." + opts.id + "-owner.outputs.repository }}"}
				}
				entry.GitHubApp = app
			}
			mint := refs.mint(appTokens, "detection", entry.GitHubApp, permissions, opts)
			steps = append(steps, mint...)
		}
		// The App's missing-key guard reads the same credentials as the mint.
		if app := entry.GitHubApp; app != nil {
			inputs = append(inputs, app.AppID, app.Owner)
			if !app.WorkloadFederation {
				inputs = append(inputs, app.PrivateKey)
			}
			inputs = append(inputs, app.Repositories...)
		}
		inputs = append(inputs, dynamicCheckoutToken(&entry, checkout.index, false, ""), entry.Submodules)
		inputs = append(inputs, entry.SparsePatterns...)
		var replay []actions.Step
		if entry.Multi {
			inputs = append(inputs, entry.Path)
			inputs = append(inputs, entry.AllowedRepos...)
			entry.CleanCreds = false
			entry.FetchRefs = nil // Replay captured objects; never resolve mutable branch names again.
			opts := dynamicCheckoutOptions{detectionState: "${{ toJSON(" + snapshot + ") }}", replay: present}
			entry.Repository = ""
			replay = generateDynamicCheckoutSteps(&entry, checkout.index, opts, pin)
		} else {
			replay = buildStaticDetectionCheckoutSteps(pin, entry, checkout, snapshot, present)
		}
		steps = append(steps, replay...)
	}
	// Missing objects are reported by artifact preparation under its configured
	// continue-on-error policy. Credential verification is always mandatory.
	cleanup := checkoutCleanupStep()
	cleanup.Name = "Verify detection checkout credentials"
	cleanup.ID = "detection_checkout_credentials"
	cleanup.If = actions.Context("always()")
	return append(steps, cleanup), extractNeedsJobReferencesFromPrompt(strings.Join(inputs, "\n"))
}

// Use the shared checkout inputs, then restore captured refs without interpolating
// the recorded path into a shell command.
func buildStaticDetectionCheckoutSteps(pin func(string) string, entry resolvedCheckout, checkout detectionCheckout, snapshot string, present replayGate) []actions.Step {
	entry.Repository = "${{ " + snapshot + "[0].repository }}"
	entry.Path = "${{ " + snapshot + "[0].path }}"
	entry.Wiki = false // The recorded repository already includes .wiki.
	name := "Checkout repository (gh-aw default)"
	if checkout.key != "root" {
		name = fmt.Sprintf("Checkout recorded repository (%d)", checkout.index)
	}
	action := renderCheckoutAction(&entry, checkoutActionOptions{
		name: name, token: resolveCheckoutTokenExpression(&entry, checkout.index, false),
		sparseConeMode: checkout.sparseConeMode, replay: present,
	}, pin)

	depth := 1
	if entry.FetchDepth != nil {
		depth = *entry.FetchDepth
	}
	step := actions.GitHubScript(pin("actions/github-script"), workflowyaml.RunnerTempScript(`const { validate, restoreRefs } = require('${{ runner.temp }}/gh-aw/actions/checkout_state.cjs');
const entries = validate(JSON.stringify({root: JSON.parse(process.env.GH_AW_CHECKOUT_SNAPSHOT)})).root;
for (const entry of entries) restoreRefs(entry, process.env.GH_AW_CHECKOUT_TOKEN, Number(process.env.GH_AW_CHECKOUT_DEPTH));
`))
	step.Name = fmt.Sprintf("Restore recorded checkout refs (%d)", checkout.index)
	present.apply(&step.StepOptions, "")
	step.SetEnv("GH_AW_CHECKOUT_SNAPSHOT", actions.Literal("${{ toJSON("+snapshot+") }}"))
	step.SetEnv("GH_AW_CHECKOUT_DEPTH", actions.Literal(strconv.Itoa(depth)))
	step.SetEnv("GH_AW_CHECKOUT_TOKEN", actions.Literal(dynamicCheckoutToken(&entry, checkout.index, false, "")))
	return []actions.Step{action, step}
}
