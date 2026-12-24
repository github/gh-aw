package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func generateSingleCheckoutValidationStep(entry *resolvedCheckout, index int, gate string, pin func(string) string) actions.ActionStep {
	step := actions.GitHubScript(pin("actions/github-script"), workflowyaml.RunnerTempScript(`const { validateSingleRepository } = require('${{ runner.temp }}/gh-aw/actions/checkout_dynamic.cjs');
validateSingleRepository(process.env.GH_AW_CHECKOUT_REPOSITORY);
`))
	step.Name = fmt.Sprintf("Validate single checkout repository (%d)", index)
	step.SetEnv("GH_AW_CHECKOUT_REPOSITORY", actions.Literal(entry.Repository))
	replayGate("").apply(&step.StepOptions, gate)
	return step
}

type dynamicCheckoutOptions struct {
	prGate          string
	keepCredentials bool
	pushToken       string
	verifyRemote    bool
	detectionState  string
	replay          replayGate
}

func generateDynamicCheckoutSteps(entry *resolvedCheckout, index int, opts dynamicCheckoutOptions, pin func(string) string) []actions.Step {
	build := func(name, function, invocation string) actions.ActionStep {
		step := actions.ActionStep{Uses: fmt.Sprintf("./.gh-aw/checkouts/%d", index)}
		if function != "" {
			script := fmt.Sprintf("const { %s } = require('${{ runner.temp }}/gh-aw/actions/checkout_dynamic.cjs');\n%s\n", function, invocation)
			step = actions.GitHubScript(pin("actions/github-script"), workflowyaml.RunnerTempScript(script))
		}
		step.Name = fmt.Sprintf("%s (%d)", name, index)
		gate := opts.prGate
		if function == "prepare" {
			step.ID = actions.StepID(fmt.Sprintf("checkout-validate-%d", index))
		} else if opts.detectionState != "" {
			gate = fmt.Sprintf("steps.checkout-validate-%d.outcome == 'success'", index)
		}
		opts.replay.apply(&step.StepOptions, gate)
		setDynamicCheckoutEnvironment(&step, entry, index, opts, pin)
		return step
	}
	prepare := build("Validate runtime checkout repositories", "prepare", "await prepare({ core, github, getOctokit });")
	checkout := build("Checkout runtime repositories", "", "")
	finish := build("Finalize runtime checkouts", "finish", fmt.Sprintf("await finish({ cleanCredentials: %t });", !opts.keepCredentials))
	if opts.verifyRemote {
		finish.SetEnv("GH_AW_DYNAMIC_VERIFY_REMOTE", actions.Literal("true"))
	}
	steps := []actions.Step{prepare, checkout}
	if entry.CleanCreds && !opts.keepCredentials {
		steps = append(steps, checkoutCleanupStep())
	}
	return append(steps, finish)
}

func dynamicCheckoutFailureOutput(configs []*CheckoutConfig) string {
	var outputs []string
	for index, entry := range checkout.Merge(configs).Ordered {
		if entry.Multi {
			outputs = append(outputs, fmt.Sprintf("steps.checkout-validate-%d.outputs.checkout_error", index))
		}
	}
	if len(outputs) == 0 {
		return ""
	}
	return "${{ " + strings.Join(outputs, " || ") + " }}"
}

func buildDynamicCheckoutFailureEnv(data *WorkflowData, jobName string) scriptEnv {
	if dynamicCheckoutFailureOutput(data.Checkout.Entries) == "" {
		return nil
	}
	checkoutError := "needs." + jobName + ".outputs.checkout_error"
	if usesPatchesAndCheckouts(data.SafeOutputs) {
		checkoutError += " || needs.safe_outputs.outputs.checkout_error"
	}
	return scriptEnv{{"GH_AW_CHECKOUT_ERROR", "${{ " + checkoutError + " }}"}}
}

func dynamicCheckoutToken(entry *resolvedCheckout, index int, keepCredentials bool, pushToken string) string {
	token := resolveCheckoutTokenExpression(entry, index, false)
	if keepCredentials && entry.SafeOutputApp != nil {
		token = fmt.Sprintf("${{ steps.checkout-safe-output-app-token-%d.outputs.token }}", index)
		if entry.SafeOutputApp.ShouldIgnoreMissingKey() {
			fallback := resolveCheckoutTokenExpression(entry, index, true)
			if entry.GitHubApp == nil && entry.Token == "" && pushToken != "" {
				fallback = pushToken
			}
			token = combineTokenExpressions(token, fallback)
		}
	}
	if token == "" {
		token = pushToken
	}
	if token == "" {
		token = resolveGitHubToken("")
	}
	return token
}

func setDynamicCheckoutEnvironment(step *actions.ActionStep, entry *resolvedCheckout, index int, opts dynamicCheckoutOptions, getActionPin func(string) string) {
	depth := 1
	if entry.FetchDepth != nil {
		depth = *entry.FetchDepth
	}

	step.SetEnv("GH_AW_DYNAMIC_CHECKOUT_INDEX", actions.Literal(strconv.Itoa(index)))
	if opts.detectionState != "" {
		step.SetEnv("GH_AW_DYNAMIC_CHECKOUT_STATE", actions.Literal(opts.detectionState))
	}
	step.SetEnv("GH_AW_DYNAMIC_REPOSITORIES", actions.Literal(entry.Repository))
	// Expressions remain data in environment variables, never executable script text.
	step.SetEnv("GH_AW_DYNAMIC_ALLOWED_REPOS", actions.Literal(strings.Join(entry.AllowedRepos, "\n")))
	step.SetEnv("GH_AW_DYNAMIC_MAX_REPOS", actions.Literal(strconv.Itoa(entry.MaxRepos)))
	step.SetEnv("GH_AW_DYNAMIC_ALLOW_PRIVATE_REPOS", actions.Literal(strconv.FormatBool(entry.AllowPrivateRepos)))
	step.SetEnv("GH_AW_DYNAMIC_PREFIX", actions.Literal(entry.Path))
	step.SetEnv("GH_AW_DYNAMIC_REF", actions.Literal(entry.Ref))
	step.SetEnv("GH_AW_DYNAMIC_FETCH_DEPTH", actions.Literal(strconv.Itoa(depth)))
	step.SetEnv("GH_AW_DYNAMIC_SPARSE", actions.Literal(strings.Join(entry.SparsePatterns, "\n")))
	step.SetEnv("GH_AW_DYNAMIC_SUBMODULES", actions.Literal(entry.Submodules))
	step.SetEnv("GH_AW_DYNAMIC_LFS", actions.Literal(strconv.FormatBool(entry.LFS)))
	step.SetEnv("GH_AW_DYNAMIC_FETCH_COUNT", actions.Literal(strconv.Itoa(len(entry.FetchRefs))))
	for i, ref := range entry.FetchRefs {
		step.SetEnv(fmt.Sprintf("GH_AW_DYNAMIC_FETCH_%d", i), actions.Literal(ref))
	}
	step.SetEnv("GH_AW_DYNAMIC_PERSIST", actions.Literal(strconv.FormatBool(opts.keepCredentials || entry.CleanCreds)))
	checkoutAction, _, _ := strings.Cut(getActionPin("actions/checkout"), " #")
	step.SetEnv("GH_AW_DYNAMIC_CHECKOUT_ACTION", actions.Literal(checkoutAction))
	step.SetEnv("GH_AW_DYNAMIC_TOKEN", actions.Literal(dynamicCheckoutToken(entry, index, opts.keepCredentials, opts.pushToken)))
}
