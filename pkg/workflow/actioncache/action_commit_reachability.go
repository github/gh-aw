package actioncache

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
)

var commitReachabilityLog = logger.New("workflow:action_commit_reachability")

var commitReachabilityAPI ghAPIFunc = defaultGHAPI

const (
	commitReachabilityCallTimeout = 30 * time.Second
)

// ghAPIFunc performs `gh api <path> --jq <jq>` and returns trimmed output.
type ghAPIFunc func(ctx context.Context, path, jq string) (string, error)

func defaultGHAPI(ctx context.Context, path, jq string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, commitReachabilityCallTimeout)
	defer cancel()
	args := []string{"api", path, "--jq", jq}
	if strings.HasPrefix(path, "https://github.com/") {
		args = append(args, "-H", "Accept: application/json")
	}
	commitReachabilityLog.Printf("gh api %s", path)
	cmd := ghcli.ExecGHContext(callCtx, args...)
	ghcli.ForceGitHubComGHEnvContext(callCtx, cmd)
	output, err := cmd.Output()
	if err != nil {
		return "", ghcli.EnrichGHError(err)
	}
	return strings.TrimSpace(string(output)), nil
}

// isGHNotFound reports API responses that mean "no such object" rather than a
// transport, authentication, or rate-limit failure.
func isGHNotFound(err error) bool {
	message := err.Error()
	return strings.Contains(message, "HTTP 404") || strings.Contains(message, "HTTP 422")
}

// CommitReachability implements workflowlint.CommitVerifier. It reports whether
// sha is reachable from a branch or tag of the repository that owns action
// ("owner/repo" or "owner/repo/path"). GitHub serves commits from the whole fork
// network through any member, so a SHA pin may name code that the upstream
// repository never published (an impostor commit).
//
// Only embedded pins are trusted without network access. Workspace cache entries
// do not establish upstream provenance. Results are memoized per
// run. Without credentials, offline, under WASM, or on any inconclusive check
// the result is Unknown so compilation is never blocked by availability.
func (r *ActionResolver) CommitReachability(ctx context.Context, action, sha string) workflowlint.CommitReachability {
	if r == nil || !gitutil.IsValidFullSHACaseInsensitive(sha) {
		return workflowlint.CommitReachabilityUnknown
	}
	sha = strings.ToLower(sha)
	baseRepo := gitutil.ExtractBaseRepo(action)
	if r.isTrustedCommit(action, baseRepo, sha) {
		commitReachabilityLog.Printf("Trusted pin for %s@%s", baseRepo, sha[:8])
		return workflowlint.CommitReachabilityReachable
	}

	key := baseRepo + "@" + sha
	result, done, generation := r.cachedReachability(key)
	if done {
		return result
	}

	flightKey := fmt.Sprintf("%d:%s", generation, key)
	value, _, _ := r.reachabilityFlight.Do(flightKey, func() (any, error) {
		if cached, ok, curGen := r.cachedReachability(key); ok || curGen != generation {
			return cached, nil
		}
		api := r.ghAPI
		if api == nil {
			api = commitReachabilityAPI
		}
		res, unavailable := verifyCommitReachability(ctx, api, baseRepo, sha)
		commitReachabilityLog.Printf("Commit reachability for %s@%s: result=%d, unavailable=%t", baseRepo, sha[:8], res, unavailable)

		r.reachabilityMu.Lock()
		defer r.reachabilityMu.Unlock()
		if generation != r.reachabilityGeneration {
			return res, nil
		}
		if unavailable {
			// Stop querying after the first transport, auth, or rate-limit failure
			// so later references do not each wait for the same failure.
			r.reachabilityUnavailable = true
		}
		if r.reachability == nil {
			r.reachability = make(map[string]workflowlint.CommitReachability)
		}
		if existing, ok := r.reachability[key]; !ok || existing == workflowlint.CommitReachabilityUnknown {
			r.reachability[key] = res
		}
		return r.reachability[key], nil
	})
	if got, ok := value.(workflowlint.CommitReachability); ok {
		return got
	}
	return workflowlint.CommitReachabilityUnknown
}

// ResetCommitReachability starts a new verification batch. Call between watch
// compilation cycles, not between workflows sharing the same batch.
func (r *ActionResolver) ResetCommitReachability() {
	r.reachabilityMu.Lock()
	defer r.reachabilityMu.Unlock()
	r.reachability = nil
	r.reachabilityUnavailable = false
	r.reachabilityGeneration++
}

// cachedReachability returns a memoized result, or Unknown when network checks
// are disabled. done is false when the caller must query the network.
func (r *ActionResolver) cachedReachability(key string) (result workflowlint.CommitReachability, done bool, generation uint64) {
	r.reachabilityMu.Lock()
	defer r.reachabilityMu.Unlock()
	generation = r.reachabilityGeneration
	if result, ok := r.reachability[key]; ok {
		return result, true, generation
	}
	if r.offline || r.reachabilityUnavailable {
		return workflowlint.CommitReachabilityUnknown, true, generation
	}
	return workflowlint.CommitReachabilityUnknown, false, generation
}

func (r *ActionResolver) isTrustedCommit(action, baseRepo, sha string) bool {
	for _, repo := range []string{action, baseRepo} {
		for _, pin := range actionpins.GetActionPinsByRepo(repo) {
			if strings.EqualFold(pin.SHA, sha) {
				return true
			}
		}
	}
	return false
}

// verifyCommitReachability returns Unreachable only when github.com reports
// that no branch or tag of baseRepo contains an existing commit. unavailable
// reports failures that should disable further network checks for this run.
//
// Most pins sit on the default branch, so one compare request usually settles
// the result. The existence check runs only when compare cannot find the
// commit, and the branch and tag lookup only for commits off the default branch.
func verifyCommitReachability(ctx context.Context, api ghAPIFunc, baseRepo, sha string) (result workflowlint.CommitReachability, unavailable bool) {
	unknown := workflowlint.CommitReachabilityUnknown
	failed := func(step string, err error) (workflowlint.CommitReachability, bool) {
		commitReachabilityLog.Printf("Reachability %s failed for %s: %v", step, baseRepo, err)
		return unknown, !isGHNotFound(err)
	}
	if !isQueryableCommit(baseRepo, sha) {
		// A malformed reference must not reach the API or disable checks for
		// valid references.
		commitReachabilityLog.Printf("Skipping reachability check for malformed reference %q@%q", baseRepo, sha)
		return unknown, false
	}

	// HEAD resolves to the default branch, including for renamed repositories.
	status, err := api(ctx, fmt.Sprintf("/repos/%s/compare/HEAD...%s", baseRepo, sha), ".status")
	switch {
	case err == nil:
		switch status {
		case "behind", "identical":
			return workflowlint.CommitReachabilityReachable, false
		case "ahead", "diverged":
		default:
			// Unexpected output (for example the WASM gh stub) is not evidence.
			return failed("default branch compare", fmt.Errorf("unexpected compare status %q", status))
		}
	case isGHNotFound(err):
		// Either the commit does not exist or it shares no history with the
		// default branch. Commits absent from the whole fork network are not
		// impostors; leave them to action resolution and runtime failures.
		found, err := api(ctx, fmt.Sprintf("/repos/%s/commits/%s", baseRepo, sha), ".sha")
		if err != nil {
			return failed("commit lookup", err)
		}
		if !strings.EqualFold(found, sha) {
			return failed("commit lookup", fmt.Errorf("unexpected commit lookup output %q", found))
		}
	default:
		return failed("default branch compare", err)
	}

	// The REST API cannot list the refs containing a commit, and walking every
	// branch and tag is too slow for popular repositories. github.com answers
	// the same question in one request (the endpoint zizmor uses); it lists
	// only refs of this repository, never other fork-network members.
	count, err := api(ctx, fmt.Sprintf("https://github.com/%s/branch_commits/%s", baseRepo, sha), branchCommitsJQ)
	if err != nil {
		return failed("branch_commits lookup", err)
	}
	switch count {
	case "invalid", "":
		return failed("branch_commits lookup", fmt.Errorf("unexpected response shape %q", count))
	case "0":
		return workflowlint.CommitReachabilityUnreachable, false
	default:
		return workflowlint.CommitReachabilityReachable, false
	}
}

// isQueryableCommit reports whether baseRepo is exactly "owner/repo" and sha is a
// full commit SHA, so both are safe to interpolate into API paths.
func isQueryableCommit(baseRepo, sha string) bool {
	owner, repo, ok := strings.Cut(baseRepo, "/")
	return ok && parser.IsValidGitHubIdentifier(owner) && parser.IsValidGitHubRepositoryName(repo) &&
		gitutil.IsValidFullSHACaseInsensitive(sha)
}

// branchCommitsJQ counts containing refs and rejects unexpected shapes so a
// format change never turns into a false impostor finding.
const branchCommitsJQ = `if (.branches|type) == "array" and (.tags|type) == "array" then ((.branches|length) + (.tags|length)) else "invalid" end`
