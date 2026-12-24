package workflow

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// GenerateCheckoutAppTokenSteps generates GitHub App token minting steps for all
// checkout entries that use app authentication. Each app-authenticated checkout
// gets its own minting step with a unique step ID, so the minted token can be
// referenced in the corresponding checkout step.
//
// The step ID for each checkout is "checkout-app-token-{index}" where index is
// the position in the ordered checkout list. Each returned slice element is a
// complete YAML step string.
func (cm *CheckoutManager) GenerateCheckoutAppTokenSteps(c *Compiler, permissions *Permissions) []string {
	return standaloneCheckoutMints(cm.generateCheckoutAppTokenStepsForJob(new(appTokenOrigins), c.standaloneSteps().jobRefs(), permissions, "agent"))
}

// Register token scope exemptions against the job that actually mints the token.
func (cm *CheckoutManager) generateCheckoutAppTokenStepsForJob(appTokens *appTokenOrigins, refs jobActionRefs, permissions *Permissions, jobName string) []actions.Step {
	checkoutManagerLog.Printf("Building app token minting steps for %d checkout entries", len(cm.merged.Ordered))
	var steps []actions.Step
	for checkoutIndex, entry := range cm.merged.Ordered {
		if entry.GitHubApp == nil {
			continue
		}
		if cm.skipDefaultCheckout && entry.IsDefault() {
			checkoutManagerLog.Printf("Skipping app token minting step for suppressed default checkout index=%d", checkoutIndex)
			continue
		}
		checkoutManagerLog.Printf("Generating app token minting step for checkout index=%d repo=%q", checkoutIndex, entry.Repository)
		repository := entry.Repository
		if entry.Multi {
			repository = ""
		}
		// Pass empty fallback so the app token defaults to github.event.repository.name.
		// Checkout-specific cross-repo scoping is handled via the explicit repository field.
		steps = append(steps, refs.mint(appTokens, jobName, entry.GitHubApp, permissions, appTokenMintOptions{
			ownerSourceRepository: repository, prGate: cm.prGate,
			name: fmt.Sprintf("Generate GitHub App token for checkout (%d)", checkoutIndex),
			id:   fmt.Sprintf("checkout-app-token-%d", checkoutIndex),
		})...)
	}
	return steps
}

// GenerateSafeOutputCheckoutAppTokenSteps generates GitHub App token minting steps
// for checkout.safe-outputs-github-app entries. These steps are consumed only by the
// safe_outputs job when choosing the checkout/push token for PR operations.
func (cm *CheckoutManager) GenerateSafeOutputCheckoutAppTokenSteps(c *Compiler, permissions *Permissions) []string {
	return standaloneCheckoutMints(cm.generateSafeOutputCheckoutAppTokenSteps(new(appTokenOrigins), c.standaloneSteps().jobRefs(), permissions))
}

func (c *Compiler) standaloneSteps() *compilation {
	// Standalone callers can supply different workflows, so don't cache
	// workflow-specific answers across calls.
	return c.newBuild(c.currentInputs(), c.buildSettings, c.engineBinding)
}

func (cm *CheckoutManager) generateSafeOutputCheckoutAppTokenSteps(appTokens *appTokenOrigins, refs jobActionRefs, permissions *Permissions) []actions.Step {
	checkoutManagerLog.Printf("Building safe_outputs app token minting steps for %d checkout entries", len(cm.merged.Ordered))
	var steps []actions.Step
	for checkoutIndex, entry := range cm.merged.Ordered {
		if entry.SafeOutputApp == nil {
			continue
		}
		if cm.skipDefaultCheckout && entry.IsDefault() {
			checkoutManagerLog.Printf("Skipping safe_outputs app token minting step for suppressed default checkout index=%d", checkoutIndex)
			continue
		}
		checkoutManagerLog.Printf("Generating safe_outputs app token minting step for checkout index=%d repo=%q", checkoutIndex, entry.Repository)
		repository := entry.Repository
		if entry.Multi {
			repository = ""
		}
		app, tokenPermissions := entry.SafeOutputApp, permissions
		if repo := cm.unsignedPushRepositories[checkoutIndex]; repo != "" {
			owner, name, _ := strings.Cut(repo, "/")
			app = app.Clone()
			app.Owner = owner
			app.Repositories = []string{name}
			app.Permissions = nil
			tokenPermissions = tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionContents: PermissionWrite})
			if cm.unsignedPushWorkflows[checkoutIndex] {
				tokenPermissions.Set(PermissionWorkflows, PermissionWrite)
			}
		}
		steps = append(steps, refs.mint(appTokens, "safe_outputs", app, tokenPermissions, appTokenMintOptions{
			ownerSourceRepository: repository, prGate: cm.prGate,
			name: fmt.Sprintf("Generate safe_outputs GitHub App token for checkout (%d)", checkoutIndex),
			id:   fmt.Sprintf("checkout-safe-output-app-token-%d", checkoutIndex),
		})...)
	}
	return steps
}

func standaloneCheckoutMints(steps []actions.Step) []string {
	var result []string
	for _, step := range steps {
		result = append(result, workflowyaml.SharedSteps(step))
	}
	return result
}

// GenerateAdditionalCheckoutSteps generates YAML step lines for all non-default
// (additional) checkouts — those that target a specific path other than the root.
// The caller is responsible for emitting the default workspace checkout separately.
func (cm *CheckoutManager) GenerateAdditionalCheckoutSteps(getActionPin func(string) string) []string {
	return cm.additionalCheckoutSteps(getActionPin).standalone()
}

// Only fetch and sparse reset still need legacy script fragments.
type checkoutStep struct {
	step   actions.Step
	script string
}
type checkoutSteps []checkoutStep

func (steps checkoutSteps) standalone() []string {
	var lines []string
	for _, s := range steps {
		if s.step != nil {
			lines = append(lines, workflowyaml.SharedSteps(s.step))
		} else {
			lines = append(lines, s.script)
		}
	}
	return lines
}

func (steps checkoutSteps) list() jobsteps.List {
	var list jobsteps.List
	for _, s := range steps {
		if s.step != nil {
			list.Append(jobsteps.Generated(s.step, &jobsteps.GeneratedOptions{Checkout: true}))
		} else {
			list.Append(jobsteps.LegacyText([]string{s.script}, &jobsteps.Legacy{CheckoutFragments: true}))
		}
	}
	return list
}

func (cm *CheckoutManager) additionalCheckoutSteps(getActionPin func(string) string) checkoutSteps {
	checkoutManagerLog.Printf("Generating additional checkout steps from %d configured entries", len(cm.merged.Ordered))
	var lines checkoutSteps
	for checkoutIndex, entry := range cm.merged.Ordered {
		// Skip the default checkout (handled separately)
		if entry.IsDefault() {
			continue
		}
		if entry.Multi {
			pushToken := cm.dynamicPushToken
			if pushToken == "" {
				pushToken = cm.pushToken
			}
			opts := dynamicCheckoutOptions{
				prGate:          cm.prGate,
				keepCredentials: cm.keepCredentialsForPush,
				pushToken:       pushToken,
				verifyRemote:    cm.unsignedPushRepositories[checkoutIndex] != "",
			}
			for _, step := range generateDynamicCheckoutSteps(entry, checkoutIndex, opts, getActionPin) {
				lines = append(lines, checkoutStep{step: step})
			}
			continue
		}
		lines = append(lines, cm.generateCheckoutStepLines(entry, checkoutIndex, getActionPin)...)
	}
	checkoutManagerLog.Printf("Generated %d additional checkout step(s)", len(lines))
	return lines
}

// GenerateCheckoutManifestStep emits a step that writes a JSON manifest describing
// each non-default cross-repository checkout, keyed by lowercase repo slug. The
// manifest records the on-disk path and the resolved default branch for each repo
// so the safe-outputs MCP server (which runs without credentials) can look up the
// base branch without making any network calls.
//
// The manifest file lives at $RUNNER_TEMP/gh-aw/safeoutputs/checkout-manifest.json
// (under safeoutputs/ so it is bind-mounted into the containerized safe-outputs MCP
// server). The default branch is resolved at runtime via:
//  1. `git symbolic-ref --short refs/remotes/origin/HEAD` on the local checkout
//     (works when actions/checkout left the remote HEAD set, typical for fetch-depth: 0)
//  2. `gh api repos/<owner>/<repo> --jq .default_branch` as a credentialed fallback
//
// Returns an empty slice when there are no non-default cross-repo checkouts to record.
func (cm *CheckoutManager) GenerateCheckoutManifestStep(getActionPin func(string) string) []string {
	step := cm.checkoutManifestStep(getActionPin)
	if step == nil {
		return nil
	}
	return []string{workflowyaml.SharedSteps(step)}
}

const checkoutManifestFallback = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"

func (cm *CheckoutManager) checkoutManifest(getActionPin func(string) string) jobsteps.List {
	step := cm.checkoutManifestStep(getActionPin)
	if step == nil {
		return jobsteps.List{}
	}
	return jobsteps.Generated(step, &jobsteps.GeneratedOptions{Tokens: map[string]jobsteps.TokenField{
		"GH_TOKEN": {Fallback: checkoutManifestFallback, Minted: combineTokenExpressions(mintedToken, checkoutManifestFallback)},
	}})
}

func (cm *CheckoutManager) checkoutManifestStep(getActionPin func(string) string) actions.Step {
	entries, dynamicIndexes := cm.checkoutManifestEntries()
	if len(entries) == 0 && len(dynamicIndexes) == 0 {
		return nil
	}

	checkoutManagerLog.Printf("Generating checkout manifest step for %d cross-repo entries", len(entries))

	step := actions.GitHubScript(getActionPin("actions/github-script"), workflowyaml.RunnerTempScript(`const { main } = require('${{ runner.temp }}/gh-aw/actions/build_checkout_manifest.cjs');
await main();
`))
	step.Name = "Build checkout manifest for safe-outputs handlers"
	replayGate("").apply(&step.StepOptions, cm.prGate)
	step.SetEnv("GH_TOKEN", actions.Literal(checkoutManifestFallback))
	step.SetEnv("GH_AW_CHECKOUT_MANIFEST_COUNT", actions.Literal(strconv.Itoa(len(entries))))
	if len(dynamicIndexes) > 0 {
		step.SetEnv("GH_AW_DYNAMIC_CHECKOUT_INDEXES", actions.Literal(strings.Join(dynamicIndexes, ",")))
		for checkoutIndex, entry := range cm.merged.Ordered {
			if repo := cm.unsignedPushRepositories[checkoutIndex]; cm.keepCredentialsForPush && entry.Multi && repo != "" {
				step.SetEnv("GH_AW_DYNAMIC_PUSH_REPO_"+strconv.Itoa(checkoutIndex), actions.Literal(repo))
				step.SetEnv(fmt.Sprintf("GH_AW_DYNAMIC_PUSH_MINTED_%d", checkoutIndex), actions.Literal(fmt.Sprintf("${{ steps.checkout-safe-output-app-token-%d.outputs.token != '' }}", checkoutIndex)))
			}
			if cm.keepCredentialsForPush && entry.Multi {
				if condition := explicitCheckoutCredentialCondition(entry, checkoutIndex, true); condition != "" {
					step.SetEnv(fmt.Sprintf("GH_AW_DYNAMIC_EXPLICIT_%d", checkoutIndex), actions.Literal(condition))
				}
				if entry.LFS {
					step.SetEnv("GH_AW_DYNAMIC_LFS_"+strconv.Itoa(checkoutIndex), actions.Literal("true"))
				}
			}
		}
	}
	for manifestIndex, e := range entries {
		repoKey := fmt.Sprintf("GH_AW_CHECKOUT_REPO_%d", manifestIndex)
		pathKey := fmt.Sprintf("GH_AW_CHECKOUT_PATH_%d", manifestIndex)
		step.SetEnv(repoKey, actions.Literal(checkoutManifestValue(e.repository)))
		if strings.Contains(e.repository, "${{") && cm.keepCredentialsForPush {
			step.SetEnv(fmt.Sprintf("GH_AW_CHECKOUT_RUNTIME_%d", manifestIndex), actions.Literal("true"))
			if e.explicitCredential != "" {
				step.SetEnv(fmt.Sprintf("GH_AW_CHECKOUT_EXPLICIT_%d", manifestIndex), actions.Literal(e.explicitCredential))
			}
			if e.lfs {
				step.SetEnv(fmt.Sprintf("GH_AW_CHECKOUT_LFS_%d", manifestIndex), actions.Literal("true"))
			}
		}
		step.SetEnv(pathKey, actions.Literal(checkoutManifestValue(e.path)))
		if e.token != "" {
			step.SetEnv(fmt.Sprintf("GH_AW_CHECKOUT_TOKEN_%d", manifestIndex), actions.Literal(checkoutManifestValue(e.token)))
		}
	}
	return step
}

func checkoutManifestValue(value string) string {
	if strings.Contains(value, "${{") {
		return githubExpressionWhitespaceReplacer.Replace(value)
	}
	return value
}

type checkoutManifestEntry struct {
	repository         string
	path               string
	token              string
	explicitCredential string
	lfs                bool
}

func explicitCheckoutCredentialCondition(entry *resolvedCheckout, index int, dynamic bool) string {
	if entry.Token == "" {
		return ""
	}
	var terms []string
	if dynamic && entry.SafeOutputApp != nil {
		terms = append(terms, fmt.Sprintf("steps.checkout-safe-output-app-token-%d.outputs.token == ''", index))
	}
	if entry.GitHubApp != nil {
		terms = append(terms, fmt.Sprintf("steps.checkout-app-token-%d.outputs.token == ''", index))
	}
	token := strings.TrimSpace(entry.Token)
	if actionslanguageservice.IsWholeExpression(token) {
		terms = append(terms, "("+strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(token, "${{"), "}}"))+") != ''")
	}
	if len(terms) == 0 {
		return "true"
	}
	return "${{ " + strings.Join(terms, " && ") + " }}"
}

func (cm *CheckoutManager) checkoutManifestEntries() ([]checkoutManifestEntry, []string) {
	var entries []checkoutManifestEntry
	var dynamicIndexes []string
	for checkoutIndex, entry := range cm.merged.Ordered {
		if entry.Multi {
			dynamicIndexes = append(dynamicIndexes, strconv.Itoa(checkoutIndex))
			continue
		}
		if entry.Wiki {
			continue
		}
		if entry.Repository == "" {
			continue
		}
		entries = append(entries, checkoutManifestEntry{
			repository:         entry.Repository,
			path:               entry.Path,
			token:              resolveCheckoutTokenExpression(entry, checkoutIndex, false),
			explicitCredential: explicitCheckoutCredentialCondition(entry, checkoutIndex, false),
			lfs:                entry.LFS,
		})
	}
	return entries, dynamicIndexes
}

// GenerateGitHubFolderCheckoutStep generates YAML step lines for a sparse checkout of
// the .github and .agents folders. This is used in the activation job to access workflow
// configuration and runtime imports.
//
// Parameters:
//   - repository: the repository to checkout. May be a literal "owner/repo" value or a
//     GitHub Actions expression such as "${{ steps.resolve-host-repo.outputs.target_repo }}".
//     Pass an empty string to omit the repository field and check out the current repository.
//   - ref: the branch, tag, or SHA to checkout. May be a literal value or a GitHub Actions
//     expression such as "${{ steps.resolve-host-repo.outputs.target_ref }}".
//     Pass an empty string to omit the ref field and use the repository's default branch.
//   - token: the GitHub token to use for authentication. Pass an empty string or
//     "${{ secrets.GITHUB_TOKEN }}" to use the default token (no token: field emitted).
//     For cross-org scenarios, pass a PAT or GitHub App token expression.
//   - getActionPin: resolves an action reference to a pinned SHA form.
//   - extraPaths: additional paths to include in the sparse-checkout beyond .github and .agents.
//
// Returns a slice of YAML lines (each ending with \n).
func (cm *CheckoutManager) GenerateGitHubFolderCheckoutStep(repository, ref, token string, getActionPin func(string) string, extraPaths ...string) []string {
	return standaloneCheckoutMints(cm.activationCheckoutSteps(repository, ref, token, getActionPin, false, "", extraPaths...))
}

func (cm *CheckoutManager) activationCheckoutSteps(repository, ref, token string, pin func(string) string, full bool, condition string, extraPaths ...string) []actions.Step {
	step := actions.ActionStep{Uses: pin("actions/checkout")}
	step.Name = "Checkout .github and .agents folders"
	if full {
		step.Name = "Checkout base repository snapshot"
	}
	replayGate("").apply(&step.StepOptions, condition)
	step.SetWith("persist-credentials", actions.Boolean(false))
	if repository != "" {
		step.SetWith("repository", actions.Literal(repository))
	}
	if ref != "" {
		step.SetWith("ref", actions.Literal(ref))
	}
	if token != "" && token != "${{ secrets.GITHUB_TOKEN }}" {
		step.SetWith("token", actions.Literal(token))
	}
	if !full {
		paths := pruneNestedSparseCheckoutPaths(append([]string{".github", ".agents"}, extraPaths...))
		step.SetWith("sparse-checkout", actions.Literal(strings.Join(paths, "\n")+"\n"))
		step.SetWith("sparse-checkout-cone-mode", actions.Boolean(true))
	}
	step.SetWith("fetch-depth", actions.Number(1))
	return []actions.Step{step}
}

func pruneNestedSparseCheckoutPaths(paths []string) []string {
	cleaned := make([]string, len(paths))
	for i, candidate := range paths {
		cleaned[i] = path.Clean(candidate)
	}

	result := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for i, candidate := range cleaned {
		if _, exists := seen[candidate]; exists {
			continue
		}

		covered := false
		for j, parent := range cleaned {
			if i != j && candidate != parent && strings.HasPrefix(candidate, parent+"/") {
				covered = true
				break
			}
		}
		if covered {
			continue
		}

		seen[candidate] = struct{}{}
		result = append(result, paths[i])
	}
	return result
}

func (cm *CheckoutManager) generateConfigureGitCredentialsStepsForRoot(token string, condition conditions.ConditionNode, root string) actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/configure_git_credentials.sh"`}
	step.Name = "Configure Git credentials"
	replayGate("").apply(&step.StepOptions, RenderCondition(condition))
	step.SetEnv("GH_AW_GIT_REPOSITORY", actions.Literal(root))
	step.SetEnv("GITHUB_SERVER_URL", actions.Literal("${{ github.server_url }}"))
	step.SetEnv("GIT_TOKEN", actions.Literal(token))
	repos := cm.credentialSubrepositories()
	candidates := runtimeRootCandidates(cm.merged)
	for _, repo := range repos {
		step.SetEnv(repo.envVarName, actions.Literal(checkoutManifestValue(repo.repository)))
		if repo.pathEnvVarName != "" {
			step.SetEnv(repo.pathEnvVarName, actions.Literal(checkoutManifestValue(repo.path)))
		}
	}
	if paths := cm.unsignedPushCheckoutPaths(); len(paths) > 0 {
		step.SetEnv("GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS", actions.Literal(strings.Join(paths, "\n")))
	}
	for _, repo := range candidates {
		step.SetEnv(repo.envVarName, actions.Literal(repo.repository))
		step.SetEnv(repo.pathEnvVarName, actions.Literal(repo.path))
	}
	if len(repos)+len(candidates) > 0 {
		step.Run = strings.Join(runtimeRootCredentialCommandLines(repos, candidates), "")
	}
	return step
}

// GenerateDefaultCheckoutStep emits the default workspace checkout, applying any
// user-supplied overrides (token, fetch-depth, ref, etc.) on top of the required
// security defaults (persist-credentials: false).
//
// Parameters:
//   - trialMode: if true, optionally sets repository and token for trial execution
//   - trialLogicalRepoSlug: the repository to checkout in trial mode
//   - getActionPin: resolves an action reference to a pinned SHA form
//
// Returns a slice of YAML lines (each ending with \n).
func (cm *CheckoutManager) GenerateDefaultCheckoutStep(
	trialMode bool,
	trialLogicalRepoSlug string,
	getActionPin func(string) string,
) []string {
	return cm.defaultCheckoutSteps(trialMode, trialLogicalRepoSlug, getActionPin).standalone()
}

func (cm *CheckoutManager) defaultCheckoutSteps(trialMode bool, trialLogicalRepoSlug string, getActionPin func(string) string) checkoutSteps {
	override := cm.GetDefaultCheckoutOverride()
	step := actions.ActionStep{Uses: getActionPin("actions/checkout")}
	step.Name = "Checkout repository (gh-aw default)"
	replayGate("").apply(&step.StepOptions, cm.prGate)
	cleanCreds := override != nil && override.CleanCreds
	step.SetWith("persist-credentials", actions.Boolean(cm.keepCredentialsForPush || cleanCreds))
	tokenEmitted := cm.writeDefaultCheckoutInputs(&step, override, trialMode, trialLogicalRepoSlug)
	if cm.defaultRefOverride != "" {
		step.SetWith("ref", actions.Literal(cm.defaultRefOverride))
	}
	defaultToken := cm.pushToken
	if cm.defaultPushToken != "" {
		defaultToken = cm.defaultPushToken
	}
	if !trialMode && !tokenEmitted && cm.keepCredentialsForPush && defaultToken != "" {
		step.SetWith("token", actions.Literal(defaultToken))
	}

	steps := checkoutSteps{{step: step}}
	if override != nil && len(override.SparsePatterns) > 0 {
		steps = append(steps, checkoutStep{script: cm.generateSparseCheckoutPartialCloneResetStep("")})
	}
	if cleanCreds && !cm.keepCredentialsForPush {
		steps = append(steps, checkoutStep{step: checkoutCleanupStep()})
	}

	// Emit a git fetch step if the user requested additional refs.
	// In trial mode the fetch step is still emitted so the behaviour
	// mirrors production as closely as possible.
	if override != nil && len(override.FetchRefs) > 0 {
		if fetchStep := cm.generateFetchStepLines(override, cm.merged.DefaultIndex); fetchStep != "" {
			steps = append(steps, checkoutStep{script: fetchStep})
		}
	}

	return steps
}

// generateCheckoutStepLines generates YAML step lines for a single non-default checkout.
// The index parameter identifies the checkout's position in the ordered list, used to
// reference the correct app token minting step when app authentication is configured.
// When keepCredentialsForPush is true (safe_outputs job), credentials are retained
// (persist-credentials: true) and the post-checkout cleanup step is suppressed so a later
// git fetch/push can authenticate.
func (cm *CheckoutManager) generateCheckoutStepLines(entry *resolvedCheckout, index int, getActionPin func(string) string) checkoutSteps {
	keepCredentialsForPush := cm.keepCredentialsForPush
	token := resolveCheckoutTokenExpression(entry, index, false)
	if cm.unsignedPushRepositories[index] != "" {
		keepCredentialsForPush = true
		token = dynamicCheckoutToken(entry, index, true, cm.pushToken)
	} else if token == "" && keepCredentialsForPush {
		token = cm.pushToken
	}
	checkoutManagerLog.Printf("Generating checkout step lines: index=%d, repo=%q, path=%q, ref=%q, appAuth=%v",
		index, entry.Repository, entry.Path, entry.Ref, entry.GitHubApp != nil)
	action := renderCheckoutAction(entry, checkoutActionOptions{
		prGate: cm.prGate,
		name:   "Checkout " + checkoutStepName(entry.Target), token: token,
		persistCredentials: keepCredentialsForPush || entry.CleanCreds,
	}, getActionPin)
	var steps checkoutSteps
	if conditions.ContainsExpression(entry.Repository) {
		steps = append(steps, checkoutStep{step: generateSingleCheckoutValidationStep(entry, index, cm.prGate, getActionPin)})
	}
	steps = append(steps, checkoutStep{step: action})
	if len(entry.SparsePatterns) > 0 {
		steps = append(steps, checkoutStep{script: cm.generateSparseCheckoutPartialCloneResetStep(entry.Path)})
	}
	if entry.CleanCreds && !keepCredentialsForPush {
		steps = append(steps, checkoutStep{step: checkoutCleanupStep()})
	}
	if fetchStep := cm.generateFetchStepLines(entry, index); fetchStep != "" {
		steps = append(steps, checkoutStep{script: fetchStep})
	}
	return steps
}

func (cm *CheckoutManager) prFields() string {
	if cm.prGate == "" {
		return ""
	}
	return "        if: " + cm.prGate + "\n"
}

type checkoutActionOptions struct {
	prGate             string
	replay             replayGate
	name, token        string
	persistCredentials bool
	sparseConeMode     *bool
}

func renderCheckoutAction(entry *resolvedCheckout, opts checkoutActionOptions, pin func(string) string) actions.ActionStep {
	step := actions.ActionStep{Uses: pin("actions/checkout")}
	step.Name = opts.name
	opts.replay.apply(&step.StepOptions, opts.prGate)
	step.SetWith("persist-credentials", actions.Boolean(opts.persistCredentials))
	if repo := entry.RepositoryName(); repo != "" {
		step.SetWith("repository", actions.Literal(repo))
	}
	if entry.Ref != "" {
		step.SetWith("ref", actions.Literal(entry.Ref))
	}
	if entry.Path != "" {
		step.SetWith("path", actions.Literal(entry.Path))
	}
	if opts.token != "" {
		step.SetWith("token", actions.Literal(opts.token))
	}
	writeCheckoutDepthAndSparse(&step, entry, opts.sparseConeMode)
	if len(entry.SparsePatterns) > 0 {
		step.SetWith("filter", actions.Literal("blob:limit=1073741824"))
	}
	writeCheckoutSubmodulesAndLFS(&step, entry)
	return step
}

const checkoutCredentialsCleanupName = "Clean git credentials after checkout"
const checkoutCredentialsCleanupRun = `bash "${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials_checkout.sh"
bash "${RUNNER_TEMP}/gh-aw/actions/verify_git_credentials.sh"
`

func checkoutCleanupStep() actions.RunStep {
	return actions.RunStep{StepOptions: actions.StepOptions{Name: checkoutCredentialsCleanupName}, Run: checkoutCredentialsCleanupRun}
}

func (cm *CheckoutManager) generateSparseCheckoutPartialCloneResetStep(path string) string {
	gitPrefix := "git"
	if path != "" {
		gitPrefix = fmt.Sprintf(`git -C "${{ github.workspace }}/%s"`, path)
	}
	return fmt.Sprintf(`      - name: Clear partial clone markers after sparse checkout
%s        continue-on-error: true
        run: |
          %s config --local --unset-all remote.origin.promisor || true
          %s config --local --unset-all remote.origin.partialclonefilter || true
`, cm.prFields(), gitPrefix, gitPrefix)
}

// checkoutStepName returns a human-readable description for a checkout step.
func checkoutStepName(key checkoutKey) string {
	if key.Repository != "" && key.Path != "" {
		return fmt.Sprintf("%s into %s", key.Repository, key.Path)
	}
	if key.Repository != "" {
		return key.Repository
	}
	if key.Path != "" {
		return key.Path
	}
	return "repository"
}

// fetchRefToRefspec converts a user-facing fetch pattern to a git refspec.
//
// Special values:
//   - "*"            → "+refs/heads/*:refs/remotes/origin/*"
//   - "refs/pulls/open/*" → "+refs/pull/*/head:refs/remotes/origin/pull/*/head"
//
// All other values are treated as branch names or glob patterns and mapped to
// the canonical remote-tracking refspec form.
func fetchRefToRefspec(pattern string) string {
	switch pattern {
	case "*":
		checkoutManagerLog.Print("Fetch refspec: wildcard expanded to all branches")
		return "+refs/heads/*:refs/remotes/origin/*"
	case "refs/pulls/open/*":
		checkoutManagerLog.Print("Fetch refspec: open PRs pattern expanded")
		return "+refs/pull/*/head:refs/remotes/origin/pull/*/head"
	default:
		// Treat as branch name or glob: map to remote tracking ref
		return fmt.Sprintf("+refs/heads/%s:refs/remotes/origin/%s", pattern, pattern)
	}
}

func writeFetchRefspecEnv(sb *strings.Builder, refs []string) string {
	refspecs := make([]string, 0, len(refs))
	for i, ref := range refs {
		refspec := fetchRefToRefspec(ref)
		if conditions.ContainsExpression(ref) {
			key := fmt.Sprintf("GH_AW_FETCH_REFSPEC_%d", i)
			writeYAMLEnv(sb, "          ", key, refspec)
			refspecs = append(refspecs, `"$`+key+`"`)
		} else {
			refspecs = append(refspecs, shellEscapeArg(refspec))
		}
	}
	return strings.Join(refspecs, " ")
}

// generateFetchStepLines generates a "Fetch additional refs" YAML step for the given checkout
// entry when it has fetch refs configured. Returns an empty string when there are no fetch refs.
// The index parameter identifies the checkout's position in the ordered list, used to
// reference the correct app token minting step when app authentication is configured.
//
// Authentication: the token is passed as the GH_AW_FETCH_TOKEN environment variable and
// injected via git's http.extraheader config option at the command level (-c flag), which
// avoids writing credentials to disk and is consistent with the persist-credentials: false
// policy. Note that http.extraheader values are visible in the git process's environment
// (like all GitHub Actions environment variables containing secrets); GitHub Actions
// automatically masks secret values in logs.
func (cm *CheckoutManager) generateFetchStepLines(entry *resolvedCheckout, index int) string {
	if len(entry.FetchRefs) == 0 {
		return ""
	}

	checkoutManagerLog.Printf("Generating fetch step for index=%d, refs=%v", index, entry.FetchRefs)

	// Build step name
	name := "Fetch additional refs"
	if entry.Repository != "" {
		name = "Fetch additional refs for " + entry.Repository
	}

	// Build the git command, navigating to the checkout directory when needed
	gitPrefix := "git"
	if entry.Path != "" {
		gitPrefix = fmt.Sprintf(`git -C "${{ github.workspace }}/%s"`, entry.Path)
	}

	// Mirror the fetch-depth from the actions/checkout step so this fetch doesn't
	// expand a shallow clone into a full-history fetch.
	// - nil (unset) → actions/checkout defaults to depth=1; pass --depth=1
	// - 0           → full history explicitly requested; omit the flag
	// - N > 0       → pass --depth=N to match
	depthFlag := ""
	effectiveDepth := 1
	if entry.FetchDepth != nil {
		effectiveDepth = *entry.FetchDepth
	}
	if effectiveDepth > 0 {
		depthFlag = fmt.Sprintf(" --depth=%d", effectiveDepth)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "      - name: %s\n", name)
	sb.WriteString(cm.prFields())
	sb.WriteString("        env:\n")
	fmt.Fprintf(&sb, "          GH_AW_FETCH_TOKEN: %s\n", resolveCheckoutTokenExpression(entry, index, true))
	refspecs := writeFetchRefspecEnv(&sb, entry.FetchRefs)
	sb.WriteString("        run: |\n")
	sb.WriteString("          set -o pipefail\n")
	sb.WriteString("          header=$(printf \"x-access-token:%s\" \"${GH_AW_FETCH_TOKEN}\" | base64 -w 0)\n")
	sb.WriteString("          refspecs=(" + refspecs + ")\n")
	sb.WriteString("          for refspec in \"${refspecs[@]}\"; do\n")
	sb.WriteString("            source_ref=${refspec%%:*}\n")
	sb.WriteString("            source_ref=${source_ref#+}\n")
	sb.WriteString("            if matched=$(" + gitPrefix + " -c \"http.extraheader=Authorization: Basic ${header}\" ls-remote --exit-code origin \"$source_ref\" | {\n")
	sb.WriteString("              found=0\n")
	sb.WriteString("              while read -r _ remote_ref; do\n")
	sb.WriteString("                # Match the configured ref glob, not a literal string.\n")
	sb.WriteString("                # shellcheck disable=SC2254\n")
	sb.WriteString("                case \"$remote_ref\" in ($source_ref) found=1 ;; esac\n")
	sb.WriteString("              done\n")
	sb.WriteString("              printf '%s' \"$found\"\n")
	sb.WriteString("            }); then\n")
	sb.WriteString("              if [ \"$matched\" -eq 0 ]; then continue; fi\n")
	sb.WriteString("              " + gitPrefix + " -c \"http.extraheader=Authorization: Basic ${header}\" fetch origin" + depthFlag + " \"$refspec\"\n")
	sb.WriteString("            else\n")
	sb.WriteString("              status=$?\n")
	sb.WriteString("              if [ \"$status\" -ne 2 ]; then exit \"$status\"; fi\n")
	sb.WriteString("            fi\n")
	sb.WriteString("          done\n")
	return sb.String()
}

func resolveCheckoutTokenExpression(entry *resolvedCheckout, checkoutIndex int, defaultWhenEmpty bool) string {
	token := entry.Token
	if entry.GitHubApp != nil {
		// The token is minted in the agent job itself (same-job step reference).
		//nolint:gosec // G101: False positive - this is a GitHub Actions expression template placeholder, not a hardcoded credential
		token = fmt.Sprintf("${{ steps.checkout-app-token-%d.outputs.token }}", checkoutIndex)
		if entry.GitHubApp.ShouldIgnoreMissingKey() {
			token = combineTokenExpressions(token, resolveGitHubToken(entry.Token))
		}
	}
	if token == "" && defaultWhenEmpty {
		token = resolveGitHubToken("")
	}
	return token
}
