package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var checkoutManagerLog = logger.New("workflow:checkout_manager")

// CheckoutConfig is an alias for checkout.Entry used across checkout builders and helpers.
type CheckoutConfig = checkout.Entry

type checkoutKey = checkout.Target
type resolvedCheckout = checkout.Effective

// CheckoutManager renders effective checkouts with job-specific settings.
type CheckoutManager struct {
	merged checkout.Merged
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
	return &CheckoutManager{merged: checkout.Merge(userCheckouts)}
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

// GetDefaultCheckoutOverride returns the selected workspace override, if any.
func (cm *CheckoutManager) GetDefaultCheckoutOverride() *resolvedCheckout {
	if len(cm.merged.Ordered) == 0 || cm.merged.DefaultIndex < 0 {
		return nil
	}
	return cm.merged.Ordered[cm.merged.DefaultIndex]
}

// HasAppAuth returns true if any checkout entry uses GitHub App authentication.
func (cm *CheckoutManager) HasAppAuth() bool {
	for _, entry := range cm.merged.Ordered {
		if entry.GitHubApp != nil {
			return true
		}
	}
	return false
}

// HasSafeOutputAppAuth returns true if any checkout entry uses safe_outputs-only
// GitHub App authentication.
func (cm *CheckoutManager) HasSafeOutputAppAuth() bool {
	for _, entry := range cm.merged.Ordered {
		if entry.SafeOutputApp != nil {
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
			for idx, entry := range cm.merged.Ordered {
				if entry.Wiki || entry.SafeOutputApp == nil {
					continue
				}
				if entry.Repository == targetRepo {
					return idx
				}
			}
		}

		for idx, entry := range cm.merged.Ordered {
			if entry.Wiki || entry.SafeOutputApp == nil {
				continue
			}
			if entry.Current {
				return idx
			}
		}

		if override := cm.GetDefaultCheckoutOverride(); override != nil && !override.Wiki && override.SafeOutputApp != nil {
			return cm.merged.DefaultIndex
		}
		return -1
	}

	idx := findSafeOutputAppCheckoutIndex()
	if idx < 0 {
		return "", false
	}

	//nolint:gosec // G101: False positive - this is a GitHub Actions expression template placeholder, not a hardcoded credential
	token := fmt.Sprintf("${{ steps.checkout-safe-output-app-token-%d.outputs.token }}", idx)
	app := cm.merged.Ordered[idx].SafeOutputApp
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
	for _, entry := range cm.merged.Ordered {
		if entry.Current {
			if entry.Wiki {
				return wikiRepository(entry.Repository)
			}
			return entry.Repository
		}
	}
	return ""
}

// GetCurrentCheckoutPath returns the current checkout path after trimming
// leading "./" and surrounding whitespace. Returns an empty string when no
// current checkout is configured or when the current checkout is at workspace
// root.
func (cm *CheckoutManager) GetCurrentCheckoutPath() string {
	for _, entry := range cm.merged.Ordered {
		if !entry.Current {
			continue
		}
		path := strings.TrimSpace(strings.TrimPrefix(entry.Path, "./"))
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
func (cm *CheckoutManager) HasExternalRootCheckout() bool {
	for _, entry := range cm.merged.Ordered {
		if entry.Repository != "" && entry.Path == "" {
			return true
		}
	}
	return false
}
