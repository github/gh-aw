package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/errorutil"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

// ghRoutingAPI implements routingAPI with gh api.
type ghRoutingAPI struct {
	repo string
}

func newGHRoutingAPI(repo string) (*ghRoutingAPI, error) {
	if repo == "" {
		current, err := GetCurrentRepoSlug()
		if err != nil {
			return nil, fmt.Errorf("could not determine the repository; pass --repo owner/repo: %w", err)
		}
		repo = current
	}
	return &ghRoutingAPI{repo: repo}, nil
}

func (g *ghRoutingAPI) BranchHead(ctx context.Context, branch string) (string, error) {
	args, err := repositoryAPIArgs(g.repo, "", "git/ref/heads/"+escapeEndpoint(branch), "--jq", ".object.sha")
	if err != nil {
		return "", err
	}
	out, err := ghcli.RunGHContext(ctx, "Reading the routing history...", args...)
	if err != nil {
		if errorutil.IsNotFoundError(err) {
			return "", nil
		}
		return "", fmt.Errorf("could not read %s: %w", branch, err)
	}
	return string(bytes.TrimSpace(out)), nil
}

func (g *ghRoutingAPI) ReadFile(ctx context.Context, ref, path string) ([]byte, error) {
	return readRemoteRepoBranchFileContext(ctx, g.repo, ref, path, "")
}

func (g *ghRoutingAPI) HistoryBranches(ctx context.Context) ([]string, error) {
	args, err := repositoryAPIArgs(g.repo, "", "git/matching-refs/heads/"+escapeEndpoint(workflow.RoutingHistoryBranchPrefix), "--paginate", "--jq", ".[].ref")
	if err != nil {
		return nil, err
	}
	out, err := ghcli.RunGHContext(ctx, "Listing routing histories...", args...)
	if err != nil {
		return nil, fmt.Errorf("could not list routing histories: %w", err)
	}
	var branches []string
	for ref := range strings.SplitSeq(string(bytes.TrimSpace(out)), "\n") {
		if branch, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/"); ok {
			branches = append(branches, branch)
		}
	}
	return branches, nil
}

func (g *ghRoutingAPI) LatestRunNumber(ctx context.Context, workflowFile string) (int64, error) {
	args, err := repositoryAPIArgs(g.repo, "", fmt.Sprintf("actions/workflows/%s/runs", escapeEndpoint(workflowFile)),
		"--method", "GET", "-f", "per_page=1", "--jq", ".workflow_runs[0].run_number // 0")
	if err != nil {
		return 0, err
	}
	out, err := ghcli.RunGHContext(ctx, "Reading the latest run...", args...)
	if err != nil {
		return 0, fmt.Errorf("could not read the latest run of %s: %w", workflowFile, err)
	}
	return strconv.ParseInt(string(bytes.TrimSpace(out)), 10, 64)
}

const routingCommitMutation = `mutation($input: CreateCommitOnBranchInput!) {
  createCommitOnBranch(input: $input) { commit { oid } }
}`

func (g *ghRoutingAPI) CommitState(ctx context.Context, branch, expectedHead string, content []byte, headline string) (string, error) {
	ownerRepo, host := repoutil.NormalizeRepoForAPI(g.repo)
	request, err := json.Marshal(map[string]any{
		"query": routingCommitMutation,
		"variables": map[string]any{"input": map[string]any{
			"branch":          map[string]string{"repositoryNameWithOwner": ownerRepo, "branchName": branch},
			"message":         map[string]string{"headline": headline},
			"expectedHeadOid": expectedHead,
			"fileChanges": map[string]any{"additions": []map[string]string{{
				"path":     "state.json",
				"contents": base64.StdEncoding.EncodeToString(content),
			}}},
		}},
	})
	if err != nil {
		return "", err
	}
	args := []string{"api", "graphql", "--input", "-", "--jq", ".data.createCommitOnBranch.commit.oid"}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	out, err := ghcli.RunGHInputContext(ctx, "Resetting the routing history...", bytes.NewReader(request), args...)
	if err != nil {
		return "", fmt.Errorf("the commit was refused (another run may have saved first; run the command again): %w", err)
	}
	return string(bytes.TrimSpace(out)), nil
}
