package workflow

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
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
	return cm.generateCheckoutAppTokenStepsForJob(c.standaloneSteps(), permissions, "agent")
}

// Register token scope exemptions against the job that actually mints the token.
func (cm *CheckoutManager) generateCheckoutAppTokenStepsForJob(c *compilation, permissions *Permissions, jobName string) []string {
	checkoutManagerLog.Printf("Building app token minting steps for %d checkout entries", len(cm.merged.Ordered))
	var steps []string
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
		steps = append(steps, collapseYAMLLinesIntoSteps(c.buildAppTokenMintForJob(jobName, entry.GitHubApp, permissions, appTokenMintOptions{
			ownerSourceRepository: repository, prGate: cm.prGate,
			name: fmt.Sprintf("Generate GitHub App token for checkout (%d)", checkoutIndex),
			id:   fmt.Sprintf("checkout-app-token-%d", checkoutIndex),
		}))...)
	}
	return steps
}

// GenerateSafeOutputCheckoutAppTokenSteps generates GitHub App token minting steps
// for checkout.safe-outputs-github-app entries. These steps are consumed only by the
// safe_outputs job when choosing the checkout/push token for PR operations.
func (cm *CheckoutManager) GenerateSafeOutputCheckoutAppTokenSteps(c *Compiler, permissions *Permissions) []string {
	return cm.generateSafeOutputCheckoutAppTokenSteps(c.standaloneSteps(), permissions)
}

func (c *Compiler) standaloneSteps() *compilation {
	// Standalone callers can supply different workflows, so don't cache
	// workflow-specific answers across calls.
	c.report.Totals()
	return &compilation{settings: operation{
		buildSettings: c.buildSettings, compilerServices: c.compilerServices, report: c.report, pinWarning: c.pinWarning,
		ctx: c.ctx, markdownPath: c.markdownPath, workflowIdentifier: c.workflowIdentifier, repositorySlug: c.repositorySlug,
		stringInput: c.stringInput, importCache: c.importCache,
	}, engines: c.engineBinding, allowedDomainsCache: make(map[string]allowedDomain), compileState: compileState{
		pins: &pinEvidence{},
	}}
}

func (cm *CheckoutManager) generateSafeOutputCheckoutAppTokenSteps(c *compilation, permissions *Permissions) []string {
	checkoutManagerLog.Printf("Building safe_outputs app token minting steps for %d checkout entries", len(cm.merged.Ordered))
	var steps []string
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
		steps = append(steps, collapseYAMLLinesIntoSteps(c.buildAppTokenMintForJob("safe_outputs", app, tokenPermissions, appTokenMintOptions{
			ownerSourceRepository: repository, prGate: cm.prGate,
			name: fmt.Sprintf("Generate safe_outputs GitHub App token for checkout (%d)", checkoutIndex),
			id:   fmt.Sprintf("checkout-safe-output-app-token-%d", checkoutIndex),
		}))...)
	}
	return steps
}

func collapseYAMLLinesIntoSteps(lines []string) []string {
	if len(lines) == 0 {
		return nil
	}

	var steps []string
	var current strings.Builder
	for _, line := range lines {
		if strings.HasPrefix(line, "      - ") && current.Len() > 0 {
			steps = append(steps, current.String())
			current.Reset()
		}
		current.WriteString(line)
	}
	if current.Len() > 0 {
		steps = append(steps, current.String())
	}
	return steps
}

// GenerateAdditionalCheckoutSteps generates YAML step lines for all non-default
// (additional) checkouts — those that target a specific path other than the root.
// The caller is responsible for emitting the default workspace checkout separately.
func (cm *CheckoutManager) GenerateAdditionalCheckoutSteps(getActionPin func(string) string) []string {
	checkoutManagerLog.Printf("Generating additional checkout steps from %d configured entries", len(cm.merged.Ordered))
	var lines []string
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
			lines = append(lines, generateDynamicCheckoutSteps(entry, checkoutIndex, opts, getActionPin)...)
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
	return cm.checkoutManifestStep(getActionPin, nil, jobsteps.TokenPosition{})
}

func (cm *CheckoutManager) checkoutManifestStep(getActionPin func(string) string, fields *tokenFields, start jobsteps.TokenPosition) []string {
	entries, dynamicIndexes := cm.checkoutManifestEntries()
	if len(entries) == 0 && len(dynamicIndexes) == 0 {
		return nil
	}

	checkoutManagerLog.Printf("Generating checkout manifest step for %d cross-repo entries", len(entries))

	var sb strings.Builder
	sb.WriteString("      - name: Build checkout manifest for safe-outputs handlers\n")
	sb.WriteString(cm.prFields())
	fmt.Fprintf(&sb, "        uses: %s\n", getActionPin("actions/github-script"))
	sb.WriteString("        env:\n")
	sb.WriteString("          GH_TOKEN: ")
	const fallback = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	if fields != nil {
		start.Offset += sb.Len()
		*fields = append(*fields, jobsteps.TokenField{TokenPosition: start, Fallback: fallback, Minted: combineTokenExpressions(mintedToken, fallback)})
	}
	sb.WriteString(fallback + "\n")
	writeYAMLEnv(&sb, "          ", "GH_AW_CHECKOUT_MANIFEST_COUNT", strconv.Itoa(len(entries)))
	if len(dynamicIndexes) > 0 {
		writeYAMLEnv(&sb, "          ", "GH_AW_DYNAMIC_CHECKOUT_INDEXES", strings.Join(dynamicIndexes, ","))
		for checkoutIndex, entry := range cm.merged.Ordered {
			if repo := cm.unsignedPushRepositories[checkoutIndex]; cm.keepCredentialsForPush && entry.Multi && repo != "" {
				writeYAMLEnv(&sb, "          ", "GH_AW_DYNAMIC_PUSH_REPO_"+strconv.Itoa(checkoutIndex), repo)
				fmt.Fprintf(&sb, "          GH_AW_DYNAMIC_PUSH_MINTED_%d: ${{ steps.checkout-safe-output-app-token-%d.outputs.token != '' }}\n", checkoutIndex, checkoutIndex)
			}
			if cm.keepCredentialsForPush && entry.Multi {
				if condition := explicitCheckoutCredentialCondition(entry, checkoutIndex, true); condition != "" {
					fmt.Fprintf(&sb, "          GH_AW_DYNAMIC_EXPLICIT_%d: %s\n", checkoutIndex, condition)
				}
				if entry.LFS {
					writeYAMLEnv(&sb, "          ", "GH_AW_DYNAMIC_LFS_"+strconv.Itoa(checkoutIndex), "true")
				}
			}
		}
	}
	for manifestIndex, e := range entries {
		repoKey := fmt.Sprintf("GH_AW_CHECKOUT_REPO_%d", manifestIndex)
		pathKey := fmt.Sprintf("GH_AW_CHECKOUT_PATH_%d", manifestIndex)
		if strings.Contains(e.repository, "${{") {
			fmt.Fprintf(&sb, "          %s: %s\n", repoKey, githubExpressionWhitespaceReplacer.Replace(e.repository))
			if cm.keepCredentialsForPush {
				writeYAMLEnv(&sb, "          ", fmt.Sprintf("GH_AW_CHECKOUT_RUNTIME_%d", manifestIndex), "true")
				if e.explicitCredential != "" {
					fmt.Fprintf(&sb, "          GH_AW_CHECKOUT_EXPLICIT_%d: %s\n", manifestIndex, e.explicitCredential)
				}
				if e.lfs {
					writeYAMLEnv(&sb, "          ", fmt.Sprintf("GH_AW_CHECKOUT_LFS_%d", manifestIndex), "true")
				}
			}
		} else {
			writeYAMLEnv(&sb, "          ", repoKey, e.repository)
		}
		if strings.Contains(e.path, "${{") {
			fmt.Fprintf(&sb, "          %s: %s\n", pathKey, githubExpressionWhitespaceReplacer.Replace(e.path))
		} else {
			writeYAMLEnv(&sb, "          ", pathKey, e.path)
		}
		if e.token != "" {
			tokenKey := fmt.Sprintf("GH_AW_CHECKOUT_TOKEN_%d", manifestIndex)
			if strings.Contains(e.token, "${{") {
				fmt.Fprintf(&sb, "          %s: %s\n", tokenKey, githubExpressionWhitespaceReplacer.Replace(e.token))
			} else {
				writeYAMLEnv(&sb, "          ", tokenKey, e.token)
			}
		}
	}
	sb.WriteString("        with:\n")
	sb.WriteString("          script: |\n")
	sb.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/build_checkout_manifest.cjs');\n")
	sb.WriteString("            await main();\n")
	return []string{sb.String()}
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
		return `"true"`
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
	return cm.generateActivationCheckoutStep(repository, ref, token, getActionPin, false, "", extraPaths...)
}

func (cm *CheckoutManager) generateActivationCheckoutStep(repository, ref, token string, getActionPin func(string) string, fullCheckout bool, condition string, extraPaths ...string) []string {
	checkoutManagerLog.Printf("Generating .github/.agents folder checkout: repository=%q ref=%q", repository, ref)
	var sb strings.Builder

	if fullCheckout {
		sb.WriteString("      - name: Checkout base repository snapshot\n")
	} else {
		sb.WriteString("      - name: Checkout .github and .agents folders\n")
	}
	if condition != "" {
		fmt.Fprintf(&sb, "        if: %s\n", condition)
	}
	fmt.Fprintf(&sb, "        uses: %s\n", getActionPin("actions/checkout"))
	sb.WriteString("        with:\n")
	sb.WriteString("          persist-credentials: false\n")
	if repository != "" {
		fmt.Fprintf(&sb, "          repository: %s\n", repository)
	}
	if ref != "" {
		fmt.Fprintf(&sb, "          ref: %s\n", ref)
	}
	if token != "" && token != "${{ secrets.GITHUB_TOKEN }}" {
		fmt.Fprintf(&sb, "          token: %s\n", token)
	}
	if !fullCheckout {
		sb.WriteString("          sparse-checkout: |\n")
		for _, p := range pruneNestedSparseCheckoutPaths(append([]string{".github", ".agents"}, extraPaths...)) {
			fmt.Fprintf(&sb, "            %s\n", p)
		}
		sb.WriteString("          sparse-checkout-cone-mode: true\n")
	}
	sb.WriteString("          fetch-depth: 1\n")

	return []string{sb.String()}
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

func (cm *CheckoutManager) generateConfigureGitCredentialsStepsForRoot(gitRemoteToken string, condition conditions.ConditionNode, rootRepo string) []string {
	conditionStr := RenderCondition(condition)
	persistedPaths := cm.unsignedPushCheckoutPaths()
	persistedPathEnv := formatYAMLEnv("          ", "GH_AW_GIT_PERSISTED_CREDENTIAL_PATHS", strings.Join(persistedPaths, "\n"))
	subRepos := cm.credentialSubrepositories()
	rootCandidates := runtimeRootCandidates(cm.merged)
	if len(subRepos) == 0 && len(rootCandidates) == 0 {
		steps := []string{
			"      - name: Configure Git credentials\n",
			fmt.Sprintf("        if: %s\n", conditionStr),
			"        env:\n",
			fmt.Sprintf("          GH_AW_GIT_REPOSITORY: %s\n", rootRepo),
			"          GITHUB_SERVER_URL: ${{ github.server_url }}\n",
			fmt.Sprintf("          GIT_TOKEN: %s\n", gitRemoteToken),
		}
		if len(persistedPaths) > 0 {
			steps = append(steps, persistedPathEnv)
		}
		return append(steps, "        run: bash \"${RUNNER_TEMP}/gh-aw/actions/configure_git_credentials.sh\"\n")
	}
	steps := []string{
		"      - name: Configure Git credentials\n",
		fmt.Sprintf("        if: %s\n", conditionStr),
	}
	steps = append(steps, credentialEnvironmentLines(rootRepo, gitRemoteToken, subRepos)...)
	if len(persistedPaths) > 0 {
		steps = append(steps, persistedPathEnv)
	}
	steps = append(steps, runtimeRootEnvironmentLines(rootCandidates)...)
	steps = append(steps, runtimeRootCredentialCommandLines(subRepos, rootCandidates)...)
	return steps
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
	override := cm.GetDefaultCheckoutOverride()
	checkoutManagerLog.Printf("Generating default checkout step: trialMode=%t, hasOverride=%t", trialMode, override != nil)

	var sb strings.Builder
	sb.WriteString("      - name: Checkout repository (gh-aw default)\n")
	sb.WriteString(cm.prFields())
	fmt.Fprintf(&sb, "        uses: %s\n", getActionPin("actions/checkout"))
	sb.WriteString("        with:\n")

	cleanCreds := override != nil && override.CleanCreds
	fmt.Fprintf(&sb, "          persist-credentials: %t\n", cm.keepCredentialsForPush || cleanCreds)
	tokenEmitted := cm.writeDefaultCheckoutInputs(&sb, override, trialMode, trialLogicalRepoSlug)
	if cm.defaultRefOverride != "" {
		fmt.Fprintf(&sb, "          ref: %s\n", cm.defaultRefOverride)
	}

	// safe_outputs job: when no explicit token was written above, persist the resolved
	// push token so the credential retained in .git/config matches the token the
	// safe-output handlers use to fetch/push (avoiding both a wrong-token push and the
	// duplicate Authorization header that a separate per-command extraheader would add).
	defaultToken := cm.pushToken
	if cm.defaultPushToken != "" {
		defaultToken = cm.defaultPushToken
	}
	if !trialMode && !tokenEmitted && cm.keepCredentialsForPush && defaultToken != "" {
		fmt.Fprintf(&sb, "          token: %s\n", defaultToken)
	}

	steps := []string{sb.String()}
	if override != nil && len(override.SparsePatterns) > 0 {
		steps = append(steps, cm.generateSparseCheckoutPartialCloneResetStep(""))
	}
	if cleanCreds && !cm.keepCredentialsForPush {
		steps = append(steps, generateCheckoutCredentialsCleanupStep())
	}

	// Emit a git fetch step if the user requested additional refs.
	// In trial mode the fetch step is still emitted so the behaviour
	// mirrors production as closely as possible.
	if override != nil && len(override.FetchRefs) > 0 {
		if fetchStep := cm.generateFetchStepLines(override, cm.merged.DefaultIndex); fetchStep != "" {
			steps = append(steps, fetchStep)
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
func (cm *CheckoutManager) generateCheckoutStepLines(entry *resolvedCheckout, index int, getActionPin func(string) string) []string {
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
	var steps []string
	if conditions.ContainsExpression(entry.Repository) {
		steps = append(steps, generateSingleCheckoutValidationStep(entry, index, cm.prFields(), getActionPin))
	}
	steps = append(steps, action)
	if len(entry.SparsePatterns) > 0 {
		steps = append(steps, cm.generateSparseCheckoutPartialCloneResetStep(entry.Path))
	}
	if entry.CleanCreds && !keepCredentialsForPush {
		steps = append(steps, generateCheckoutCredentialsCleanupStep())
	}
	if fetchStep := cm.generateFetchStepLines(entry, index); fetchStep != "" {
		steps = append(steps, fetchStep)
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

func renderCheckoutAction(entry *resolvedCheckout, opts checkoutActionOptions, getActionPin func(string) string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "      - name: %s\n", authorYAMLString(opts.name))
	sb.WriteString(opts.replay.fields(opts.prGate))
	fmt.Fprintf(&sb, "        uses: %s\n", getActionPin("actions/checkout"))
	sb.WriteString("        with:\n")

	fmt.Fprintf(&sb, "          persist-credentials: %t\n", opts.persistCredentials)

	if repo := entry.RepositoryName(); repo != "" {
		fmt.Fprintf(&sb, "          repository: %s\n", repo)
	}
	if entry.Ref != "" {
		writeCheckoutRef(&sb, entry.Ref)
	}
	if entry.Path != "" {
		fmt.Fprintf(&sb, "          path: %s\n", authorYAMLString(entry.Path))
	}
	if opts.token != "" {
		fmt.Fprintf(&sb, "          token: %s\n", opts.token)
	}
	writeCheckoutDepthAndSparse(&sb, entry, opts.sparseConeMode)
	if len(entry.SparsePatterns) > 0 {
		// Prevent actions/checkout from adding --filter=blob:none when sparse-checkout
		// is specified. Blobless clones require credentials for lazy blob fetches, but
		// agent jobs intentionally do not retain git credentials after checkout, making
		// offline git operations fail. Using blob:limit=1073741824 (1 GiB) effectively
		// fetches all blobs up front on GitHub-hosted repos (GitHub rejects blobs > 100 MiB),
		// while keeping the filter non-empty so actions/checkout won't substitute blob:none. The subsequent repair step then
		// clears partial-clone markers entirely.
		sb.WriteString("          filter: 'blob:limit=1073741824'\n")
	}
	writeCheckoutSubmodulesAndLFS(&sb, entry)

	return sb.String()
}

const checkoutCredentialsCleanupName = "Clean git credentials after checkout"
const checkoutCredentialsCleanupRun = `bash "${RUNNER_TEMP}/gh-aw/actions/clean_git_credentials_checkout.sh"
bash "${RUNNER_TEMP}/gh-aw/actions/verify_git_credentials.sh"
`

func generateCheckoutCredentialsCleanupStep() string {
	return "      - name: " + checkoutCredentialsCleanupName + "\n" + checkoutCredentialsRunBlock()
}

func checkoutCredentialsRunBlock() string {
	return "        run: |\n" +
		"          " + strings.ReplaceAll(strings.TrimSuffix(checkoutCredentialsCleanupRun, "\n"), "\n", "\n          ") + "\n"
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
