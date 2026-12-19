package actioncache

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"golang.org/x/sync/singleflight"
)

var resolverLog = logger.New("workflow:action_resolver")

// ActionResolver handles resolving action SHAs using GitHub CLI
type ActionResolver struct {
	offline           bool
	cache             *ActionCache
	lookup            func(context.Context, string, string) (string, error)
	inflight          singleflight.Group
	mu                sync.Mutex
	failedResolutions map[string]error    // reuse the lookup error whether or not callers shared a flight
	usedCacheKeys     map[string]struct{} // tracks cache keys that were hit or newly set during this run
	resolvedUpstream  map[string]string   // keeps upstream results when Save removes duplicate aliases

	// Impostor-commit verification state (see action_commit_reachability.go).
	ghAPI                   ghAPIFunc // nil uses the gh CLI; tests inject a stub
	reachabilityFlight      singleflight.Group
	reachabilityMu          sync.Mutex
	reachability            map[string]workflowlint.CommitReachability // key: "owner/repo@sha"
	reachabilityUnavailable bool                                       // set after the first transport/auth failure
	reachabilityGeneration  uint64                                     // prevents stale in-flight requests from updating a new batch
}

// NewActionResolver creates a new action resolver
func NewActionResolver(cache *ActionCache) *ActionResolver {
	return &ActionResolver{
		cache:             cache,
		lookup:            resolveFromGitHub,
		failedResolutions: make(map[string]error),
		usedCacheKeys:     make(map[string]struct{}),
		resolvedUpstream:  make(map[string]string),
	}
}

// NewActionResolverForHost binds upstream pin lookups to the request's default
// host, including an explicitly empty default for public GitHub.
func NewActionResolverForHost(cache *ActionCache, host string) *ActionResolver {
	r := NewActionResolver(cache)
	r.lookup = func(ctx context.Context, repo, version string) (string, error) {
		return resolveFromGitHub(ghcli.WithHost(ctx, host), repo, version)
	}
	return r
}

// NewOfflineActionResolver limits resolution to cached and embedded pins.
func NewOfflineActionResolver(cache *ActionCache) *ActionResolver {
	r := NewActionResolver(cache)
	r.offline = true
	return r
}

// Cache returns the resolver's shared cache.
func (r *ActionResolver) Cache() *ActionCache {
	if r == nil {
		return nil
	}
	return r.cache
}

// GetUsedCacheKeys returns the set of cache keys (in "repo@version" format) that
// were successfully resolved from the cache or written to the cache during this run.
// These represent the action pins actually referenced by the compiled workflows.
func (r *ActionResolver) GetUsedCacheKeys() map[string]struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.usedCacheKeys)
}

// MarkCacheKeyAsUsed explicitly marks a cache key as used during this compilation run.
// This is useful for compiler-generated actions that aren't resolved through ResolveSHA.
func (r *ActionResolver) MarkCacheKeyAsUsed(cacheKey string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usedCacheKeys[cacheKey] = struct{}{}
	resolverLog.Printf("Marked cache key as used: %s", cacheKey)
}

type actionUsageKey struct{}

// ActionPinUsage records pins for one attempt until the parent accepts it.
// The zero value is ready to use.
type ActionPinUsage struct {
	mu   sync.Mutex
	keys map[string]struct{}
}

// WithActionPinUsage directs usage from this request into the attempt.
func WithActionPinUsage(ctx context.Context, used *ActionPinUsage) context.Context {
	return context.WithValue(ctxutil.OrBackground(ctx), actionUsageKey{}, used)
}

// MarkCacheKeyForContext records a key for the attempt, or immediately for a serial request.
func (r *ActionResolver) MarkCacheKeyForContext(ctx context.Context, key string) {
	if ctx != nil {
		if used, _ := ctx.Value(actionUsageKey{}).(*ActionPinUsage); used != nil {
			used.mu.Lock()
			defer used.mu.Unlock()
			if used.keys == nil {
				used.keys = make(map[string]struct{})
			}
			used.keys[key] = struct{}{}
			return
		}
	}
	r.MarkCacheKeyAsUsed(key)
}

// MergeActionUsage accepts the pins used by a completed attempt.
func (r *ActionResolver) MergeActionUsage(used *ActionPinUsage) {
	used.mu.Lock()
	defer used.mu.Unlock()
	if len(used.keys) != 0 {
		r.mu.Lock()
		defer r.mu.Unlock()
		maps.Copy(r.usedCacheKeys, used.keys)
	}
}

func (r *ActionResolver) resolutionError(cacheKey string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failedResolutions[cacheKey]
}

func (r *ActionResolver) markFailed(cacheKey string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failedResolutions[cacheKey] = err
}

// ResetResolutionMemo drops successful aliases remembered for the previous batch.
func (r *ActionResolver) ResetResolutionMemo() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.resolvedUpstream)
}

func (r *ActionResolver) upstreamResolution(cacheKey string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resolvedUpstream[cacheKey]
}

func (r *ActionResolver) rememberUpstreamResolution(cacheKey, sha string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resolvedUpstream[cacheKey] = sha
}

// App token pins differ for federated and private-key authentication.
const (
	AppTokenAction            = "actions/create-github-app-token"
	PrivateKeyAppTokenVersion = "v3.4.0"
)

// MarkCompilerGeneratedActionsAsUsed scans the cache for any entries matching
// compiler-generated action repos and marks them as used. This ensures that actions
// embedded in generated YAML (e.g., actions/cache, actions/checkout) aren't pruned
// as orphaned entries even if they weren't resolved through ResolveSHA.
//
// This is called after workflow compilation to handle actions that are hardcoded
// in code generators (cache.go, checkout_step_generator.go, etc.) rather than
// resolved from markdown workflows.
func (r *ActionResolver) MarkCompilerGeneratedActionsAsUsed() {
	if r.cache == nil {
		return
	}

	// List of action repos that are commonly generated by the compiler
	compilerGeneratedRepos := []string{
		"actions/cache",
		"actions/cache/restore",
		"actions/cache/save",
		"actions/checkout",
		"actions/github-script",
		"actions/upload-artifact",
		"actions/download-artifact",
		"actions/gh-drives-preview/checkout",
		"actions/gh-drives-preview/commit",
		AppTokenAction,
		"docker/build-push-action",
		"docker/setup-buildx-action",
		"github/codeql-action/upload-sarif",
	}

	// Key-based mints use a separate pin from the latest federated action.
	if _, ok := r.cache.Get(AppTokenAction, PrivateKeyAppTokenVersion); ok {
		r.MarkCacheKeyAsUsed(actionpins.FormatCacheKey(AppTokenAction, PrivateKeyAppTokenVersion))
	}
	for _, repo := range compilerGeneratedRepos {
		if cacheKey, _, found := r.cache.FindAnyEntryForRepo(repo); found {
			r.MarkCacheKeyAsUsed(cacheKey)
		}
	}
}

// FrozenPinResolver keeps the second lookup of an implicitly selected version
// on the batch snapshot, including the embedded fallback.
func (c *ActionCache) FrozenPinResolver(resolver actionpins.SHAResolver) (actionpins.SHAResolver, bool) {
	r, ok := resolver.(*ActionResolver)
	if !ok || r == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.frozenPins == nil {
		return nil, false
	}
	return frozenPinResolver{pins: c.frozenPins, resolver: r}, true
}

type frozenPinResolver struct {
	pins     map[string]ActionCacheEntry
	resolver *ActionResolver
}

func (r frozenPinResolver) ResolveSHA(ctx context.Context, repo, version string) (string, error) {
	key := actionpins.FormatCacheKey(repo, version)
	r.resolver.MarkCacheKeyForContext(ctx, key)
	if entry, ok := r.pins[key]; ok {
		return entry.SHA, nil
	}
	if sha, ok := lookupEmbeddedActionPin(repo, version); ok {
		return sha, nil
	}
	return "", fmt.Errorf("no pre-batch pin for %s", key)
}

// ResolveSHA resolves a given action@version once per run. Concurrent callers
// sharing a resolver must share the batch's cancellation lifetime.
func (r *ActionResolver) ResolveSHA(ctx context.Context, repo, version string) (string, error) {
	cacheKey := actionpins.FormatCacheKey(repo, version)
	// All callers mark usage, even when resolution itself is coalesced.
	r.MarkCacheKeyForContext(ctx, cacheKey)
	// Check both successful and failed resolutions inside the flight so a late
	// caller cannot repeat a lookup that just finished.
	result, err, _ := r.inflight.Do(cacheKey, func() (any, error) {
		return r.resolveSHA(ctx, repo, version, cacheKey)
	})
	if err != nil {
		return "", err
	}
	sha, ok := result.(string)
	if !ok {
		return "", fmt.Errorf("unexpected resolution result for %s: %T", cacheKey, result)
	}
	return sha, nil
}

func (r *ActionResolver) resolveSHA(ctx context.Context, repo, version, cacheKey string) (string, error) {
	resolverLog.Printf("Resolving SHA for action: %s@%s", repo, version)
	start := time.Now()

	if err := r.resolutionError(cacheKey); err != nil {
		resolverLog.Printf("Skipping resolution for %s@%s: already failed in this run", repo, version)
		return "", err
	}

	// Check cache first using the pre-computed key to avoid a second key allocation.
	if sha, found := r.cache.GetByCacheKey(cacheKey); found {
		resolverLog.Printf("Resolved %s@%s from %s cache in %s: %s", repo, version, CacheFileName, time.Since(start), sha)
		return sha, nil
	}
	if memoizedSHA := r.upstreamResolution(cacheKey); memoizedSHA != "" {
		return r.cache.restoreResolvedAlias(cacheKey, repo, version, memoizedSHA), nil
	}

	resolverLog.Printf("%s cache miss for %s@%s, checking embedded action pins", CacheFileName, repo, version)

	// Check embedded action pins for a semver-compatible version before making
	// a network call. Note: we intentionally do NOT call r.cache.Set() for
	// embedded pins — they are always available in memory, and writing to the
	// on-disk cache would create root-owned files inside Docker containers
	// (e.g. the Alpine CI test), preventing cleanup by the host.
	if sha, found := lookupEmbeddedActionPin(repo, version); found {
		resolverLog.Printf("Resolved %s@%s from embedded action pins in %s", repo, version, time.Since(start))
		return sha, nil
	}

	resolverLog.Printf("No embedded pin for %s@%s, querying GitHub API", repo, version)
	if r.offline {
		return "", errors.New("protected verification cannot resolve an unpinned action dependency")
	}
	resolverLog.Printf("This may take a moment as we query GitHub API at /repos/%s/git/ref/tags/%s", gitutil.ExtractBaseRepo(repo), version)

	// Resolve using GitHub CLI
	sha, err := r.lookup(ctx, repo, version)
	if err != nil {
		resolverLog.Printf("Failed to resolve %s@%s via GitHub API after %s: %v", repo, version, time.Since(start), err)
		// A canceled gh subprocess may report only an exit error.
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		r.markFailed(cacheKey, err)
		resolverLog.Printf("Marked %s as failed, will not retry in this run", cacheKey)
		return "", err
	}

	resolverLog.Printf("Resolved %s@%s via GitHub API in %s: %s", repo, version, time.Since(start), sha)

	// Cache the result
	resolverLog.Printf("Caching result: %s@%s → %s", repo, version, sha)
	if r.cache.Set(repo, version, sha) {
		r.rememberUpstreamResolution(cacheKey, sha)
	}

	return sha, nil
}

// lookupEmbeddedActionPin returns the pinned SHA for repo@version from the
// embedded action pin set. It returns ("", false) if no matching pin is found.
// The embedded pins are the source-of-truth for known versions and are always
// available without network access, avoiding a ~1s gh-api subprocess for any
// action covered by the embedded pin set.
func lookupEmbeddedActionPin(repo, version string) (string, bool) {
	requested := semverutil.EnsureVPrefix(version)
	requestedVer := semverutil.ParseVersion(requested)
	requestedIsPrecise := requestedVer != nil && requestedVer.IsPreciseVersion()

	for _, pin := range actionpins.GetActionPinsByRepo(repo) {
		pinVersion := semverutil.EnsureVPrefix(pin.Version)
		if requestedIsPrecise {
			if pinVersion != requested {
				continue
			}
		} else if !semverutil.IsCompatible(pinVersion, requested) {
			continue
		}

		resolverLog.Printf("Embedded pin hit for %s@%s → %s (%s)", repo, version, pin.SHA, pin.Version)
		return pin.SHA, true
	}

	return "", false
}

// ParseTagRefTSV parses the tab-separated output from the GitHub API
// `[.object.sha, .object.type] | @tsv` jq expression.
// It returns the object SHA and type, or an error if the output is malformed.
// This is a standalone helper so that the parsing logic can be unit-tested
// independently of network calls.
func ParseTagRefTSV(line string) (sha, objType string, err error) {
	line = strings.TrimSpace(line)
	sha, objType, ok := strings.Cut(line, "\t")
	if !ok || sha == "" || objType == "" {
		return "", "", fmt.Errorf("unexpected format: %q", line)
	}
	if !gitutil.IsValidFullSHACaseInsensitive(sha) {
		return "", "", fmt.Errorf("invalid SHA format: expected 40 hex characters, got %d (%s)", len(sha), sha)
	}
	return sha, objType, nil
}

// resolveFromGitHub uses gh CLI to resolve the SHA for an action@version.
// It first attempts to resolve as a tag via the git/refs/tags endpoint (which
// also handles annotated-tag peeling). If the tag lookup fails — indicating the
// ref is a branch name or an arbitrary commit ref — it falls back to the commits
// endpoint, which accepts branch names, tag names, and SHAs.
func resolveFromGitHub(ctx context.Context, repo, version string) (string, error) {
	// Extract base repository (for actions like "github/codeql-action/upload-sarif")
	baseRepo := gitutil.ExtractBaseRepo(repo)
	resolverLog.Printf("Extracted base repository: %s from %s", baseRepo, repo)

	// Use gh api to get the git ref for the tag
	// API endpoint: GET /repos/{owner}/{repo}/git/ref/tags/{tag}
	apiPath := fmt.Sprintf("/repos/%s/git/ref/tags/%s", baseRepo, version)
	resolverLog.Printf("Querying GitHub API: %s", apiPath)

	// Derive a timeout context from the caller's context for the initial tag lookup.
	// The caller's ctx is preserved separately so that each annotated-tag peel
	// operation can also derive a fresh 30-second timeout from it (rather than from
	// the already-running callCtx, which may have far less than 30 seconds remaining).
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Fetch both SHA and object type to detect annotated tags.
	// Annotated tags have type "tag" and their SHA points to the tag object,
	// not the underlying commit. We must peel to get the commit SHA.
	cmd := ghcli.ExecGHContext(callCtx, "api", apiPath, "--jq", "[.object.sha, .object.type] | @tsv")
	ghcli.ForceGitHubComGHEnvContext(callCtx, cmd)
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("failed to resolve %s@%s: %w", repo, version, ctx.Err())
		}
		// Snapshot the tag deadline before the commits fallback gets its own budget.
		// A successful fallback is usable even if the tag request timed out.
		tagErr := callCtx.Err()
		resolverLog.Printf("Tag lookup for %s@%s failed (%v); falling back to commits endpoint", repo, version, err)
		sha, fallbackErr := resolveRefViaCommitsEndpoint(ctx, baseRepo, repo, version)
		if tagErr != nil && fallbackErr != nil {
			// Wrapping both errors would split one located JSON diagnostic into two.
			return "", fmt.Errorf("%s (tag lookup: %w)", fallbackErr.Error(), tagErr)
		}
		return sha, fallbackErr
	}

	sha, objType, err := ParseTagRefTSV(string(output))
	if err != nil {
		return "", fmt.Errorf("failed to parse API response for %s@%s: %w", repo, version, err)
	}

	// Annotated tags (and chained tag objects) point to a tag object rather than
	// directly to a commit. Iteratively peel until we reach a non-tag object so
	// that emitted action pins use the stable underlying commit SHA rather than a
	// mutable tag object SHA (which changes when the tag is re-created).
	const maxTagPeelDepth = 10
	for depth := 0; objType == "tag"; depth++ {
		if depth >= maxTagPeelDepth {
			return "", fmt.Errorf("failed to resolve %s@%s: exceeded max tag peel depth %d", repo, version, maxTagPeelDepth)
		}
		resolverLog.Printf("Detected annotated tag for %s@%s (depth %d, tag object SHA: %s), peeling to underlying object", repo, version, depth, sha)
		// Each peel gets its own fresh 30-second timeout derived from the original
		// caller context (ctx), not from callCtx, so we don't accidentally shrink
		// the budget for subsequent peels. peelTagObject defers cancel within its
		// own function scope to satisfy resource-lifecycle lint rules.
		sha, objType, err = peelTagObject(ctx, baseRepo, repo, version, sha)
		if err != nil {
			return "", err
		}
	}
	resolverLog.Printf("Resolved %s@%s to %s SHA: %s", repo, version, objType, sha)

	return sha, nil
}

// resolveRefViaCommitsEndpoint resolves a branch name, tag name, or arbitrary ref
// to its commit SHA using the GitHub API commits endpoint
// (GET /repos/{owner}/{repo}/commits/{ref}), which accepts all ref types.
// This is the fallback used when the tags-specific endpoint returns an error.
func resolveRefViaCommitsEndpoint(ctx context.Context, baseRepo, repo, version string) (string, error) {
	sha, err := resolveCommitRefSHA(ctx, baseRepo, version)
	if err != nil {
		var badSHA *notFullCommitSHAError
		if errors.As(err, &badSHA) {
			return "", fmt.Errorf("unexpected response resolving %s@%s: got %q (expected 40-char hex SHA)", repo, version, badSHA.response)
		}
		return "", fmt.Errorf("failed to resolve %s@%s: %w", repo, version, err)
	}
	resolverLog.Printf("Resolved %s@%s to commit SHA %s via commits endpoint", repo, version, sha)
	return sha, nil
}

// notFullCommitSHAError is returned by resolveCommitRefSHA when the GitHub API
// responded successfully but the payload was not a full 40-character commit SHA.
// It carries the raw response so callers can emit context-specific diagnostics.
type notFullCommitSHAError struct {
	response string
}

func (e *notFullCommitSHAError) Error() string {
	return fmt.Sprintf("got %q (expected 40-char hex SHA)", e.response)
}

// resolveCommitRefSHA resolves a branch name, tag name, or SHA in repoSlug
// (formatted as "owner/repo") to its full 40-character commit SHA using the
// GitHub API commits endpoint (GET /repos/{owner}/{repo}/commits/{ref}), which
// accepts all ref types. It centralizes timeout handling, gh invocation, host
// forcing, and SHA validation for all commit-ref resolution call sites.
//
// When the response is not a full SHA the returned error is a
// *notFullCommitSHAError carrying the raw response.
func resolveCommitRefSHA(ctx context.Context, repoSlug, ref string) (string, error) {
	commitsPath := fmt.Sprintf("/repos/%s/commits/%s", repoSlug, ref)
	resolverLog.Printf("Querying commits endpoint: %s", commitsPath)
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := ghcli.ExecGHContext(callCtx, "api", commitsPath, "--jq", ".sha")
	ghcli.ForceGitHubComGHEnvContext(callCtx, cmd)
	output, err := cmd.Output()
	if err != nil {
		if callCtx.Err() != nil {
			return "", callCtx.Err()
		}
		return "", ghcli.EnrichGHError(err)
	}
	sha := strings.TrimSpace(string(output))
	if !gitutil.IsValidFullSHA(sha) {
		return "", &notFullCommitSHAError{response: sha}
	}
	return sha, nil
}

// peelTagObject resolves a single annotated-tag object to its underlying object by
// querying the GitHub API. It is called iteratively for chained tag objects.
// The timeout context is created and immediately deferred within this function so
// that cancel is always called when the function returns (not deferred inside a loop).
func peelTagObject(ctx context.Context, baseRepo, repo, version, sha string) (newSHA, objType string, err error) {
	tagPath := fmt.Sprintf("/repos/%s/git/tags/%s", baseRepo, sha)
	// Each peel gets a fresh 30-second timeout derived from the original caller
	// context so we don't accidentally shrink the budget across iterations.
	peelCtx, peelCancel := context.WithTimeout(ctx, 30*time.Second)
	defer peelCancel()
	cmd := ghcli.ExecGHContext(peelCtx, "api", tagPath, "--jq", "[.object.sha, .object.type] | @tsv")
	ghcli.ForceGitHubComGHEnvContext(peelCtx, cmd)
	output, peelErr := cmd.Output()
	if peelErr != nil {
		if peelCtx.Err() != nil {
			peelErr = peelCtx.Err()
		}
		return "", "", fmt.Errorf("failed to peel annotated tag %s@%s: %w", repo, version, peelErr)
	}
	newSHA, objType, err = ParseTagRefTSV(string(output))
	if err != nil {
		return "", "", fmt.Errorf("failed to parse peeled tag API response for %s@%s: %w", repo, version, err)
	}
	return newSHA, objType, nil
}

// ResolveGhAwRef resolves a branch, tag, or SHA ref in the github/gh-aw
// repository to its full 40-character commit SHA.
// If ref is already a valid full SHA it is returned unchanged.
// Otherwise the GitHub API commits endpoint is queried, which accepts
// branch names, tag names, and SHAs.
func ResolveGhAwRef(ctx context.Context, ref string) (string, error) {
	if gitutil.IsValidFullSHA(ref) {
		resolverLog.Printf("--gh-aw-ref %q is already a full SHA, no resolution needed", ref)
		return ref, nil
	}
	resolverLog.Printf("Resolving --gh-aw-ref %q to commit SHA via GitHub API", ref)
	sha, err := resolveCommitRefSHA(ctx, "github/gh-aw", ref)
	if err != nil {
		var badSHA *notFullCommitSHAError
		if errors.As(err, &badSHA) {
			return "", fmt.Errorf("unexpected response resolving gh-aw ref %q: got %q (expected 40-char hex SHA)", ref, badSHA.response)
		}
		return "", fmt.Errorf("failed to resolve gh-aw ref %q to SHA: %w", ref, err)
	}
	resolverLog.Printf("Resolved --gh-aw-ref %q to commit SHA %s", ref, sha)
	return sha, nil
}
