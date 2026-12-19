package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var checkoutManagerLog = logger.New("workflow:checkout_manager")

// CheckoutConfig is an alias for checkout.Entry used across checkout builders and helpers.
type CheckoutConfig = checkout.Entry

// checkoutKey uniquely identifies a checkout target used for grouping/deduplication.
// Repository, path, wiki, and multi are key fields — ref and token are settings
// that can be merged across configs targeting the same target and checkout mode.
// Wiki is included because a wiki checkout and a regular checkout of the same repository
// at the same path must remain as separate steps.
type checkoutKey struct {
	repository string
	path       string
	wiki       bool
	multi      bool
}

// resolvedCheckout is an internal merged checkout entry used by CheckoutManager.
type resolvedCheckout struct {
	// detectionState supplies pre-agent checkout SHAs to runtime-list replay only.
	detectionState    string
	key               checkoutKey
	ref               string           // last non-empty ref wins
	dataOnly          bool             // every merged entry must explicitly acknowledge data-only use
	token             string           // last non-empty github-token wins
	githubApp         *GitHubAppConfig // GitHub App config (first non-nil wins)
	safeOutputApp     *GitHubAppConfig // safe_outputs-only GitHub App config (first non-nil wins)
	detectionToken    string           // detection-only auth (first token/app wins)
	detectionApp      *GitHubAppConfig
	fetchDepth        *int     // nil means use default (1)
	sparsePatterns    []string // merged sparse-checkout patterns
	sparseConeMode    *bool    // authored action override; nil preserves the action default
	submodules        string
	lfs               bool
	current           bool     // true if this checkout is the logical current repository
	fetchRefs         []string // merged fetch ref patterns (see CheckoutConfig.Fetch)
	cleanCreds        bool     // true enables persist-credentials + injected cleanup step
	allowedRepos      []string // first-seen runtime repository allowlist
	maxRepos          int      // smallest effective runtime repository limit
	allowPrivateRepos bool     // every merged entry must explicitly opt in
	// wiki is intentionally not stored here; use entry.key.wiki instead.
}

// CheckoutManager collects checkout requests and merges them to minimize
// the number of actions/checkout steps emitted.
//
// Merging rules:
//   - Checkouts with the same (repository, ref, path, token) are merged into one.
//   - The deepest fetch-depth wins: 0 (full history) overrides any shallower value.
//   - Sparse-checkout patterns are unioned across merged configs.
//   - LFS and submodules are OR-ed (if any request enables them, the result enables them).
type CheckoutManager struct {
	// ordered preserves insertion order for deterministic output
	ordered []*resolvedCheckout
	// index maps checkoutKey to the position in ordered
	index map[checkoutKey]int
	// crossRepoTargetRepo holds the platform (host) repository to use when performing
	// .github/.agents sparse checkout steps for cross-repo workflow_call invocations.
	//
	// In the activation job this is set to "${{ steps.resolve-host-repo.outputs.target_repo }}".
	// In the agent and safe_outputs jobs it is set to "${{ needs.activation.outputs.target_repo }}".
	// An empty string means the checkout targets the current repository (github.repository).
	crossRepoTargetRepo string
	// crossRepoTargetRef holds the platform (host) ref (branch/tag/SHA) to use when
	// performing .github/.agents sparse checkout steps for cross-repo workflow_call
	// invocations pinned to a non-default branch.
	//
	// Currently only set in the activation job to
	// "${{ steps.resolve-host-repo.outputs.target_checkout_ref }}" (the immutable SHA).
	// Downstream jobs (agent, safe_outputs) do not currently set this field — they rely
	// on the default-branch checkout behaviour.
	// An empty string means the checkout uses the repository's default branch.
	crossRepoTargetRef string
	// keepCredentialsForPush, when true, makes every generated checkout step retain its
	// credentials (persist-credentials: true) and suppresses the post-checkout credential
	// cleanup step. This is enabled for the safe_outputs job, which legitimately performs
	// git fetch/push against the checked-out repositories (e.g. push_to_pull_request_branch,
	// create_pull_request) and therefore needs the push-capable token left on disk.
	//
	// The agent job leaves this false: the untrusted agent must not be able to read
	// credentials from disk, so its checkouts use persist-credentials: false.
	keepCredentialsForPush bool
	// pushToken is the token expression persisted into .git/config by every generated
	// checkout step when keepCredentialsForPush is enabled and the checkout entry does
	// not carry its own explicit token/app auth. Setting this ensures the credential
	// retained on disk matches the token the safe_outputs handlers use to push, so a
	// single (correct) Authorization header is sent and no separate per-command
	// http.extraheader injection is required. Empty means "fall back to the
	// actions/checkout default token".
	pushToken string
	// defaultPushToken, when set, overrides pushToken for the default workspace checkout only.
	defaultPushToken string
	// dynamicPushToken may reference same-job app-token outputs. Runtime checkouts
	// retain it directly instead of relying on the static git-credential setup step.
	dynamicPushToken string
	// unsignedPushRepositories binds each elevated safe-output checkout token to one repository.
	unsignedPushRepositories map[int]string
	unsignedPushWorkflows    map[int]bool
	// defaultRefOverride forces the workspace-root checkout to a compiler-generated
	// ref, such as a branch allocated before agent execution.
	defaultRefOverride string
	// skipDefaultCheckout records that the caller does not emit the default
	// workspace-root checkout step (e.g. permissions.contents: none, checkout: false).
	// App-token minting steps for the default checkout entry are then suppressed as
	// well, since no generated step references the minted token.
	skipDefaultCheckout bool
}

// SetSkipDefaultCheckout records whether the caller emits the default workspace
// checkout step. When skip is true, GitHub App token minting steps for the default
// checkout entry are omitted because no step references those tokens.
func (cm *CheckoutManager) SetSkipDefaultCheckout(skip bool) {
	checkoutManagerLog.Printf("Setting skipDefaultCheckout: %t", skip)
	cm.skipDefaultCheckout = skip
}

// NewCheckoutManager creates a new CheckoutManager pre-loaded with user-supplied
// CheckoutConfig entries from the frontmatter.
func NewCheckoutManager(userCheckouts []*CheckoutConfig) *CheckoutManager {
	checkoutManagerLog.Printf("Creating checkout manager with %d user checkout config(s)", len(userCheckouts))
	cm := &CheckoutManager{
		index: make(map[checkoutKey]int),
	}
	for _, cfg := range userCheckouts {
		cm.add(cfg)
	}
	return cm
}

// SetCrossRepoTargetRepo stores the platform (host) repository expression used for
// .github/.agents sparse checkout steps. Call this when the workflow has a workflow_call
// trigger and the checkout should target the platform repo rather than github.repository.
//
// In the activation job pass "${{ steps.resolve-host-repo.outputs.target_repo }}".
// In downstream jobs (agent, safe_outputs) pass "${{ needs.activation.outputs.target_repo }}".
func (cm *CheckoutManager) SetCrossRepoTargetRepo(repo string) {
	checkoutManagerLog.Printf("Setting cross-repo target repo: %q", repo)
	cm.crossRepoTargetRepo = repo
}

// GetCrossRepoTargetRepo returns the platform repo expression previously set by
// SetCrossRepoTargetRepo, or an empty string if no cross-repo target was set
// (same-repo invocation or inlined imports).
func (cm *CheckoutManager) GetCrossRepoTargetRepo() string {
	return cm.crossRepoTargetRepo
}

// SetCrossRepoTargetRef stores the platform (host) ref expression used for
// .github/.agents sparse checkout steps. Call this when the workflow has a workflow_call
// trigger and the checkout should target a specific branch rather than the default branch.
//
// In the activation job pass "${{ steps.resolve-host-repo.outputs.target_checkout_ref }}"
// (the immutable SHA for exact-revision pinning).
func (cm *CheckoutManager) SetCrossRepoTargetRef(ref string) {
	checkoutManagerLog.Printf("Setting cross-repo target ref: %q", ref)
	cm.crossRepoTargetRef = ref
}

// GetCrossRepoTargetRef returns the platform ref expression previously set by
// SetCrossRepoTargetRef, or an empty string if no cross-repo ref was set.
func (cm *CheckoutManager) GetCrossRepoTargetRef() string {
	return cm.crossRepoTargetRef
}

// SetKeepCredentialsForPush enables credential retention on all generated checkout steps.
// Call this for the safe_outputs job so the push-capable token installed at checkout time
// remains in .git/config for subsequent git fetch/push operations. The agent job must not
// call this; its checkouts intentionally strip credentials (persist-credentials: false).
func (cm *CheckoutManager) SetKeepCredentialsForPush(keep bool) {
	checkoutManagerLog.Printf("Setting keepCredentialsForPush: %t", keep)
	cm.keepCredentialsForPush = keep
}

// SetPushToken sets the token expression persisted into .git/config by the generated
// checkout steps when keepCredentialsForPush is enabled. Call this for the safe_outputs
// job with the resolved PR push token so the retained credential matches the token the
// handlers use to fetch/push. Has no effect on entries that declare their own token/app.
func (cm *CheckoutManager) SetPushToken(token string) {
	checkoutManagerLog.Printf("Setting pushToken: present=%t", token != "")
	cm.pushToken = token
}

// SetDefaultPushToken overrides the persisted credential of the default workspace
// checkout without changing the credential of additional checkouts.
func (cm *CheckoutManager) SetDefaultPushToken(token string) {
	checkoutManagerLog.Printf("Setting defaultPushToken: present=%t", token != "")
	cm.defaultPushToken = token
}

// SetDynamicPushToken overrides the fallback push credential for runtime checkouts
// without changing the static checkout token or entries with their own auth.
func (cm *CheckoutManager) SetDynamicPushToken(token string) {
	checkoutManagerLog.Printf("Setting dynamicPushToken: present=%t", token != "")
	cm.dynamicPushToken = token
}

// add processes a single CheckoutConfig and either creates a new entry or merges
// it into an existing entry with the same key.
func (cm *CheckoutManager) add(cfg *CheckoutConfig) {
	if cfg == nil {
		return
	}

	// Normalize path: "." and "" both refer to the workspace root.
	normalizedPath := cfg.Path
	if normalizedPath == "." {
		normalizedPath = ""
	}
	// Normalize repository for wiki checkouts: strip a trailing ".wiki" suffix so that
	// "owner/repo" and "owner/repo.wiki" with Wiki:true resolve to the same deduplication key.
	normalizedRepo := cfg.Repository
	if cfg.Wiki && strings.HasSuffix(normalizedRepo, ".wiki") {
		normalizedRepo = strings.TrimSuffix(normalizedRepo, ".wiki")
	}
	key := checkoutKey{
		repository: normalizedRepo,
		path:       normalizedPath,
		wiki:       cfg.Wiki,
		multi:      cfg.Multi,
	}
	maxRepos := defaultCheckoutMaxRepos
	if cfg.MaxRepos != nil {
		maxRepos = *cfg.MaxRepos
	}
	allowPrivateRepos := cfg.AllowPrivateRepos != nil && *cfg.AllowPrivateRepos

	if idx, exists := cm.index[key]; exists {
		// Merge into existing entry; first-seen wins for ref and token/app (auth is mutually exclusive:
		// once either github-token or github-app is set for an entry, the other method is not added
		// even if a later config provides it — this preserves the main workflow's auth choice).
		entry := cm.ordered[idx]
		entry.dataOnly = entry.dataOnly && cfg.DataOnly
		entry.maxRepos = min(entry.maxRepos, maxRepos)
		entry.allowPrivateRepos = entry.allowPrivateRepos && allowPrivateRepos
		entry.fetchDepth = deeperFetchDepth(entry.fetchDepth, cfg.FetchDepth)
		if cfg.Ref != "" && entry.ref == "" {
			entry.ref = cfg.Ref // first-seen ref wins
		}
		if cfg.GitHubToken != "" && entry.token == "" && entry.githubApp == nil {
			entry.token = cfg.GitHubToken // first-seen auth wins (mutually exclusive with github-app)
		}
		if cfg.GitHubApp != nil && entry.githubApp == nil && entry.token == "" {
			entry.githubApp = cfg.GitHubApp // first-seen auth wins (mutually exclusive with github-token)
		}
		if cfg.SafeOutputGitHubApp != nil && entry.safeOutputApp == nil {
			entry.safeOutputApp = cfg.SafeOutputGitHubApp // first-seen safe_outputs auth wins
		}
		if entry.detectionToken == "" && entry.detectionApp == nil {
			entry.detectionToken = cfg.DetectionGitHubToken
			entry.detectionApp = cfg.DetectionGitHubApp
		}
		if cfg.SparseCheckout != "" {
			entry.sparsePatterns = mergeSparsePatterns(entry.sparsePatterns, cfg.SparseCheckout)
		}
		if cfg.LFS {
			entry.lfs = true
		}
		if cfg.Current {
			entry.current = true
		}
		if cfg.Submodules != "" && entry.submodules == "" {
			entry.submodules = cfg.Submodules
		}
		if len(cfg.Fetch) > 0 {
			entry.fetchRefs = mergeFetchRefs(entry.fetchRefs, cfg.Fetch)
		}
		if cfg.CleanGitCredentials {
			entry.cleanCreds = true
		}
		checkoutManagerLog.Printf("Merged checkout for path=%q repository=%q", key.path, key.repository)
	} else {
		entry := &resolvedCheckout{
			key:               key,
			ref:               cfg.Ref,
			dataOnly:          cfg.DataOnly,
			token:             cfg.GitHubToken,
			githubApp:         cfg.GitHubApp,
			safeOutputApp:     cfg.SafeOutputGitHubApp,
			detectionToken:    cfg.DetectionGitHubToken,
			detectionApp:      cfg.DetectionGitHubApp,
			fetchDepth:        cfg.FetchDepth,
			submodules:        cfg.Submodules,
			lfs:               cfg.LFS,
			current:           cfg.Current,
			cleanCreds:        cfg.CleanGitCredentials,
			allowedRepos:      cfg.AllowedRepos,
			maxRepos:          maxRepos,
			allowPrivateRepos: allowPrivateRepos,
		}
		if cfg.SparseCheckout != "" {
			entry.sparsePatterns = mergeSparsePatterns(nil, cfg.SparseCheckout)
		}
		if len(cfg.Fetch) > 0 {
			entry.fetchRefs = mergeFetchRefs(nil, cfg.Fetch)
		}
		cm.index[key] = len(cm.ordered)
		cm.ordered = append(cm.ordered, entry)
		checkoutManagerLog.Printf("Added checkout for path=%q repository=%q", key.path, key.repository)
	}
}

// GetDefaultCheckoutOverride returns the resolved checkout for the default workspace
// (empty path, empty repository). Returns nil if the user did not configure one.
// Checks both wiki=false and wiki=true variants so that a wiki default checkout
// is also returned when the user sets wiki: true at the root.
func (cm *CheckoutManager) GetDefaultCheckoutOverride() *resolvedCheckout {
	// Non-wiki default checkout takes precedence.
	key := checkoutKey{}
	if idx, ok := cm.index[key]; ok {
		return cm.ordered[idx]
	}
	// Fall back to wiki=true default checkout (empty path and empty repository).
	wikiKey := checkoutKey{wiki: true}
	if idx, ok := cm.index[wikiKey]; ok {
		return cm.ordered[idx]
	}
	return nil
}

// HasAppAuth returns true if any checkout entry uses GitHub App authentication.
func (cm *CheckoutManager) HasAppAuth() bool {
	for _, entry := range cm.ordered {
		if entry.githubApp != nil {
			return true
		}
	}
	return false
}

// HasSafeOutputAppAuth returns true if any checkout entry uses safe_outputs-only
// GitHub App authentication.
func (cm *CheckoutManager) HasSafeOutputAppAuth() bool {
	for _, entry := range cm.ordered {
		if entry.safeOutputApp != nil {
			return true
		}
	}
	return false
}

// ResolveSafeOutputCheckoutTokenExpression returns a safe_outputs checkout token
// expression derived from checkout.safe-outputs-github-app for the target repo.
// The selected checkout precedence is:
//  1. explicit matching checkout.repository == targetRepo (when targetRepo is non-empty)
//  2. checkout marked current: true
//  3. default checkout override (workspace root)
func (cm *CheckoutManager) ResolveSafeOutputCheckoutTokenExpression(targetRepo string) (string, bool) {
	findSafeOutputAppCheckoutIndex := func() int {
		targetRepo = strings.TrimSpace(targetRepo)
		if targetRepo != "" && targetRepo != "*" {
			for idx, entry := range cm.ordered {
				if entry.key.wiki || entry.safeOutputApp == nil {
					continue
				}
				if entry.key.repository == targetRepo {
					return idx
				}
			}
		}

		for idx, entry := range cm.ordered {
			if entry.key.wiki || entry.safeOutputApp == nil {
				continue
			}
			if entry.current {
				return idx
			}
		}

		if override := cm.GetDefaultCheckoutOverride(); override != nil && !override.key.wiki && override.safeOutputApp != nil {
			if idx, ok := cm.index[override.key]; ok {
				return idx
			}
		}
		return -1
	}

	idx := findSafeOutputAppCheckoutIndex()
	if idx < 0 {
		return "", false
	}

	//nolint:gosec // G101: False positive - this is a GitHub Actions expression template placeholder, not a hardcoded credential
	token := fmt.Sprintf("${{ steps.checkout-safe-output-app-token-%d.outputs.token }}", idx)
	app := cm.ordered[idx].safeOutputApp
	if app != nil && app.ShouldIgnoreMissingKey() {
		token = combineTokenExpressions(token, resolveSafeOutputGitHubToken(""))
	}
	return token, true
}

// resolveCheckoutAppTokenPermissions returns the permissions used when minting
// checkout GitHub App tokens. Explicit target checkouts still need repository contents
// access, even when permissions.contents is set to none to suppress the default
// workflow-repository checkout, so contents is raised to read for token minting only.
func (c *compilerInputs) resolveCheckoutAppTokenPermissions(data *WorkflowData) *Permissions {
	perms := data.Permissions
	if level, exists := perms.Get(PermissionContents); exists && level != PermissionNone {
		return perms
	}

	adjusted := permissions.New()
	adjusted.Merge(perms)
	adjusted.Set(PermissionContents, PermissionRead)
	return adjusted
}

// GetCurrentRepository returns the repository slug for the checkout marked
// current:true, including the .wiki suffix for wiki checkouts. Returns an empty
// string when no current checkout is configured or when a non-wiki current
// checkout targets the workflow repository.
func (cm *CheckoutManager) GetCurrentRepository() string {
	for _, entry := range cm.ordered {
		if entry.current {
			if entry.key.wiki {
				return wikiRepository(entry.key.repository)
			}
			return entry.key.repository
		}
	}
	return ""
}

// GetCurrentCheckoutPath returns the current checkout path after trimming
// leading "./" and surrounding whitespace. Returns an empty string when no
// current checkout is configured or when the current checkout is at workspace
// root.
func (cm *CheckoutManager) GetCurrentCheckoutPath() string {
	for _, entry := range cm.ordered {
		if !entry.current {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(entry.key.path, "./"))
		if path == "." || path == "" {
			return ""
		}
		return path
	}
	return ""
}

// HasExternalRootCheckout returns true if any checkout entry targets an external
// repository (non-empty repository field) and writes to the workspace root (empty path).
// When such a checkout exists, the workspace root is replaced with the external
// repository content, which removes any locally-checked-out actions/setup directory.
// In dev mode, a "Restore actions folder" step must be added after such checkouts so
// the runner's post-step for the Setup Scripts action can find action.yml.
//
// Note: the "." path is normalized to "" in add(), so both "" and "." are covered
// by the entry.key.path == "" check.
func (cm *CheckoutManager) HasExternalRootCheckout() bool {
	for _, entry := range cm.ordered {
		if entry.key.repository != "" && entry.key.path == "" {
			return true
		}
	}
	return false
}

// deeperFetchDepth returns the deeper of two fetch-depth values.
// 0 means full history and is always "deepest"; otherwise lower positive values
// are shallower. nil means "use default".
func deeperFetchDepth(a, b *int) *int {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	// 0 = full history = deepest
	if *a == 0 || *b == 0 {
		zero := 0
		return &zero
	}
	// For positive depths, larger value = more history = deeper
	if *a > *b {
		return a
	}
	return b
}

// mergeSparsePatterns parses and unions sparse-checkout patterns.
// Patterns can be newline-separated.
func mergeSparsePatterns(existing []string, newPatterns string) []string {
	seen := make(map[string]struct {
	}, len(existing))
	result := make([]string, 0, len(existing))

	for _, p := range existing {
		p = strings.TrimSpace(p)
		if p != "" && !setutil.Contains(seen, p) {
			seen[p] = struct {
			}{}
			result = append(result, p)
		}
	}

	for p := range strings.SplitSeq(newPatterns, "\n") {
		p = strings.TrimSpace(p)
		if p != "" && !setutil.Contains(seen, p) {
			seen[p] = struct {
			}{}
			result = append(result, p)
		}
	}

	return result
}

// mergeFetchRefs unions two sets of fetch ref patterns preserving insertion order.
func mergeFetchRefs(existing []string, newRefs []string) []string {
	seen := make(map[string]struct {
	}, len(existing))
	result := make([]string, 0)
	for _, r := range existing {
		r = strings.TrimSpace(r)
		if r != "" && !setutil.Contains(seen, r) {
			seen[r] = struct {
			}{}
			result = append(result, r)
		}
	}
	for _, r := range newRefs {
		r = strings.TrimSpace(r)
		if r != "" && !setutil.Contains(seen, r) {
			seen[r] = struct {
			}{}
			result = append(result, r)
		}
	}
	return result
}
