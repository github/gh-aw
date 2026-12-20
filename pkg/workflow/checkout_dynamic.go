package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

func generateSingleCheckoutValidationStep(entry *resolvedCheckout, index int, getActionPin func(string) string) string {
	var env strings.Builder
	writeYAMLEnv(&env, "          ", "GH_AW_CHECKOUT_REPOSITORY", entry.Repository)
	return fmt.Sprintf("      - name: Validate single checkout repository (%d)\n        uses: %s\n        env:\n%s        with:\n          script: |\n            const { validateSingleRepository } = require('${{ runner.temp }}/gh-aw/actions/checkout_dynamic.cjs');\n            validateSingleRepository(process.env.GH_AW_CHECKOUT_REPOSITORY);\n",
		index, getActionPin("actions/github-script"), env.String())
}

type dynamicCheckoutOptions struct {
	keepCredentials bool
	pushToken       string
	verifyRemote    bool
	detectionState  string
}

func generateDynamicCheckoutSteps(entry *resolvedCheckout, index int, opts dynamicCheckoutOptions, getActionPin func(string) string) []string {
	env := buildDynamicCheckoutEnvironment(entry, index, opts, getActionPin)
	prepare := buildDynamicCheckoutScriptStep("Validate runtime checkout repositories", "prepare", "await prepare({ core, github, getOctokit });", index, env, getActionPin)
	checkout := fmt.Sprintf("      - name: Checkout runtime repositories (%d)\n        uses: ./.gh-aw/checkouts/%d\n        env:\n%s", index, index, env)
	finishEnv := env
	if opts.verifyRemote {
		finishEnv += formatYAMLEnv("          ", "GH_AW_DYNAMIC_VERIFY_REMOTE", "true")
	}
	finish := buildDynamicCheckoutScriptStep("Finalize runtime checkouts", "finish",
		fmt.Sprintf("await finish({ cleanCredentials: %t });", !opts.keepCredentials), index, finishEnv, getActionPin)
	if opts.detectionState != "" {
		// Detection tolerates preparation errors. Never run a local action (or
		// consume its plan) unless this job successfully created it itself.
		prepared := &conditions.ExpressionNode{Expression: fmt.Sprintf("steps.checkout-validate-%d.outcome == 'success'", index)}
		checkout = injectStepCondition([]string{checkout}, prepared)[0]
		finish = injectStepCondition([]string{finish}, prepared)[0]
	}
	steps := []string{prepare, checkout}
	if entry.CleanCreds && !opts.keepCredentials {
		steps = append(steps, generateCheckoutCredentialsCleanupStep())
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

func buildDynamicCheckoutFailureEnv(data *WorkflowData, jobName string) []string {
	if dynamicCheckoutFailureOutput(data.Checkout.Entries) == "" {
		return nil
	}
	checkoutError := "needs." + jobName + ".outputs.checkout_error"
	if usesPatchesAndCheckouts(data.SafeOutputs) {
		checkoutError += " || needs.safe_outputs.outputs.checkout_error"
	}
	return []string{"          GH_AW_CHECKOUT_ERROR: ${{ " + checkoutError + " }}\n"}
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

func buildDynamicCheckoutEnvironment(entry *resolvedCheckout, index int, opts dynamicCheckoutOptions, getActionPin func(string) string) string {
	depth := 1
	if entry.FetchDepth != nil {
		depth = *entry.FetchDepth
	}
	var env strings.Builder
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_CHECKOUT_INDEX", strconv.Itoa(index))
	if opts.detectionState != "" {
		writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_CHECKOUT_STATE", opts.detectionState)
	}
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_REPOSITORIES", entry.Repository)
	// Expressions remain data in environment variables, never executable script text.
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_ALLOWED_REPOS", strings.Join(entry.AllowedRepos, "\n"))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_MAX_REPOS", strconv.Itoa(entry.MaxRepos))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_ALLOW_PRIVATE_REPOS", strconv.FormatBool(entry.AllowPrivateRepos))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_PREFIX", entry.Path)
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_REF", entry.Ref)
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_FETCH_DEPTH", strconv.Itoa(depth))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_SPARSE", strings.Join(entry.SparsePatterns, "\n"))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_SUBMODULES", entry.Submodules)
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_LFS", strconv.FormatBool(entry.LFS))
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_FETCH_COUNT", strconv.Itoa(len(entry.FetchRefs)))
	for i, ref := range entry.FetchRefs {
		writeYAMLEnv(&env, "          ", fmt.Sprintf("GH_AW_DYNAMIC_FETCH_%d", i), ref)
	}
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_PERSIST", strconv.FormatBool(opts.keepCredentials || entry.CleanCreds))
	checkoutAction, _, _ := strings.Cut(getActionPin("actions/checkout"), " #")
	writeYAMLEnv(&env, "          ", "GH_AW_DYNAMIC_CHECKOUT_ACTION", checkoutAction)
	env.WriteString("          GH_AW_DYNAMIC_TOKEN: " + dynamicCheckoutToken(entry, index, opts.keepCredentials, opts.pushToken) + "\n")
	return env.String()
}

func buildDynamicCheckoutScriptStep(name, function, invocation string, index int, env string, getActionPin func(string) string) string {
	stepID := ""
	if function == "prepare" {
		stepID = fmt.Sprintf("        id: checkout-validate-%d\n", index)
	}
	return fmt.Sprintf("      - name: %s (%d)\n%s        uses: %s\n        env:\n%s        with:\n          script: |\n            const { %s } = require('${{ runner.temp }}/gh-aw/actions/checkout_dynamic.cjs');\n            %s\n",
		name, index, stepID, getActionPin("actions/github-script"), env, function, invocation)
}
