package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

// CommitReachability classifies whether a pinned commit belongs to the
// referenced repository's own history.
type CommitReachability int

const (
	// CommitReachabilityUnknown means the verifier could not reach a conclusive
	// answer (offline, no credentials, rate limits, budget exhaustion, or a
	// commit that does not exist). Rules must not report unknown results.
	CommitReachabilityUnknown CommitReachability = iota
	// CommitReachabilityReachable means a branch or tag of the repository
	// contains the commit.
	CommitReachabilityReachable
	// CommitReachabilityUnreachable means the commit exists in the repository's
	// fork network but no branch or tag of the repository contains it.
	CommitReachabilityUnreachable
)

// CommitVerifier answers commit reachability questions for remote action and
// reusable-workflow references. Implementations may use the network; the lint
// package itself performs no I/O, so callers without a verifier (offline or
// WASM builds, standalone lint) leave Input.CommitVerifier nil.
type CommitVerifier interface {
	// CommitReachability reports whether sha is reachable from a branch or tag
	// of action, given as "owner/repo" or "owner/repo/path".
	CommitReachability(ctx context.Context, action, sha string) CommitReachability
}

// ImpostorCommitRule reports remote action and reusable-workflow references
// pinned to a commit that only exists in the repository's fork network. GitHub
// resolves such commits through the upstream name, so a full SHA pin alone does
// not prove the code was published by the referenced repository.
func ImpostorCommitRule() Rule {
	return Rule{
		ID:          "impostor-commit",
		Description: "Reject action pins to commits not reachable from any branch or tag of the referenced repository",
		Severity:    Error,
		Targets:     ActionsAST,
		Check:       checkImpostorCommits,
	}
}

func checkImpostorCommits(ctx context.Context, input Input) ([]Diagnostic, error) {
	if input.Workflow == nil || input.CommitVerifier == nil {
		return nil, ctx.Err()
	}
	var diagnostics []Diagnostic
	check := func(uses, path string) {
		action, sha, ok := impostorCommitCandidate(uses)
		if !ok {
			return
		}
		if input.CommitVerifier.CommitReachability(ctx, action, sha) != CommitReachabilityUnreachable {
			return
		}
		diagnostics = append(diagnostics, Diagnostic{
			Path:    path,
			Message: "Remote action or reusable-workflow reference is pinned to a commit that is not reachable from any branch or tag of the referenced repository (impostor commit); re-pin to a commit published by the upstream repository",
		})
	}
	for _, job := range input.Workflow.Jobs {
		if err := ctx.Err(); err != nil {
			return diagnostics, err
		}
		path := "jobs." + string(job.ID)
		if job.Uses != "" {
			check(job.Uses, path+".uses")
		}
		for index, step := range job.Steps {
			if err := ctx.Err(); err != nil {
				return diagnostics, err
			}
			// action-pin reports malformed steps; this rule only inspects valid pins.
			fields, err := actions.LowerStep(step, job.ID, input.Workflow)
			if err != nil {
				continue
			}
			if uses, ok := fields["uses"].(string); ok {
				check(uses, fmt.Sprintf("%s.steps[%d].uses", path, index))
			}
		}
	}
	return diagnostics, ctx.Err()
}

// impostorCommitCandidate returns the action path and lowercase SHA for remote
// references pinned to a full commit SHA. Local, Docker, expression and mutable
// references are out of scope.
func impostorCommitCandidate(uses string) (action, sha string, ok bool) {
	if strings.Contains(uses, "${{") || strings.HasPrefix(uses, "./") || strings.HasPrefix(uses, "docker://") {
		return "", "", false
	}
	at := strings.LastIndex(uses, "@")
	if at <= 0 {
		return "", "", false
	}
	action, sha = uses[:at], uses[at+1:]
	if !integrityRemotePattern.MatchString(action) || !integrityCommitPattern.MatchString(sha) {
		return "", "", false
	}
	return action, strings.ToLower(sha), true
}
