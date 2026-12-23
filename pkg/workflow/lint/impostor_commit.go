package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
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
		ID:           "impostor-commit",
		ThreatRuleID: "CTR-002",
		Description:  "Warn about action pins to commits not reachable from any branch or tag of the referenced repository",
		Severity:     Warning,
		Targets:      ActionsAST,
		Check:        checkImpostorCommits,
	}
}

func checkImpostorCommits(ctx context.Context, input Input) ([]Diagnostic, error) {
	if err := integrityInput(ctx, input); err != nil {
		return nil, err
	}
	if input.Workflow == nil || input.CommitVerifier == nil {
		return nil, ctx.Err()
	}
	var diagnostics []Diagnostic
	var references []impostorCommitReference
	check := func(uses, path, identity string) {
		action, sha, ok := impostorCommitCandidate(uses)
		if !ok {
			return
		}
		references = append(references, impostorCommitReference{action: action, sha: sha, path: path, identity: identity})
	}
	for _, job := range input.Workflow.Jobs {
		if err := ctx.Err(); err != nil {
			return diagnostics, err
		}
		path := "jobs." + string(job.ID)
		if job.Uses != "" {
			check(job.Uses, path+".uses", path)
		}
		for index, step := range job.Steps {
			if err := ctx.Err(); err != nil {
				return diagnostics, err
			}
			fields, err := actions.StepForInspection(step, job.ID, input.Workflow)
			if err != nil {
				continue
			}
			entry := aw.ExecutionStep{Path: fmt.Sprintf("%s.steps[%d]", path, index), Fields: fields}
			for step := range entry.WithParallel() {
				if uses, ok := step.Fields["uses"].(string); ok {
					id, _ := step.Fields["id"].(string)
					check(uses, step.Path+".uses", "step:"+id)
				}
			}
		}
	}
	sources, err := impostorCommitSources(ctx, input, references)
	if err != nil {
		return nil, err
	}
	for _, reference := range references {
		if err := ctx.Err(); err != nil {
			return diagnostics, err
		}
		action, sha := reference.action, reference.sha
		if input.CommitVerifier.CommitReachability(ctx, action, sha) != CommitReachabilityUnreachable {
			continue
		}
		diagnostic := Diagnostic{
			Path:    reference.path,
			Message: "Remote action or reusable-workflow reference is pinned to a commit that is not reachable from any branch or tag of the referenced repository (impostor commit); re-pin to a commit published by the upstream repository",
		}
		if path, ok := sources[reference.key()]; ok {
			diagnostic.Path, diagnostic.Source = path, AWAST
		}
		diagnostics = append(diagnostics, diagnostic)
	}
	return diagnostics, ctx.Err()
}

type impostorCommitReference struct {
	action, sha, path, identity string
}

func (r impostorCommitReference) key() string {
	return r.action + "@" + r.sha + ":" + r.identity
}

// Match only unique references in both ASTs. Explicit step IDs disambiguate
// repeated pins; ambiguous or generated references retain Actions ownership.
func impostorCommitSources(ctx context.Context, input Input, references []impostorCommitReference) (map[string]string, error) {
	if input.Document == nil {
		return nil, nil
	}
	blocks, err := aw.ExecutionBlocks(ctx, input.Document)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int)
	for _, reference := range references {
		counts[reference.key()]++
	}
	sources := make(map[string]string)
	authoredCounts := make(map[string]int)
	add := func(fields map[string]any, path, identity string) {
		uses, _ := fields["uses"].(string)
		action, sha, ok := impostorCommitCandidate(uses)
		if !ok {
			return
		}
		key := (impostorCommitReference{action: action, sha: sha, identity: identity}).key()
		authoredCounts[key]++
		if counts[key] == 1 && authoredCounts[key] == 1 {
			sources[key] = path
		} else {
			delete(sources, key)
		}
	}
	for _, block := range blocks {
		if block.Path != "" {
			add(block.Fields, block.FieldPath("uses"), block.Path)
		}
		for _, step := range block.Steps {
			id, _ := step.Fields["id"].(string)
			add(step.Fields, step.Path+".uses", "step:"+id)
		}
	}
	if on, ok := input.Document.Frontmatter["on"].(map[string]any); ok {
		steps, _ := on["steps"].([]any)
		for index, raw := range steps {
			fields, _ := raw.(map[string]any)
			id, _ := fields["id"].(string)
			add(fields, fmt.Sprintf("on.steps[%d].uses", index), "step:"+id)
		}
	}
	return sources, ctx.Err()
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
