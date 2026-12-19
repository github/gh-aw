package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
)

// SplitDependencies describes deployment constraints, not the compatibility signature.
type SplitDependencies struct {
	GatewayWorkflowPath string
	ActionRepositories  []string
	UnverifiedActions   bool
}

func (d *SplitDependencies) add(job, uses string, env map[string]string) {
	if job == gatewayAdmissionJobName && env["GH_AW_GATEWAY_WORKFLOW_PATH"] != "" {
		d.GatewayWorkflowPath = env["GH_AW_GATEWAY_WORKFLOW_PATH"]
	}
	if uses == "" {
		return
	}
	action, err := parseActionUsesField(uses)
	if err != nil || action.IsLocal {
		d.UnverifiedActions = true
		return
	}
	owner, repo, _ := strings.Cut(action.Repo, "/")
	if !parser.IsValidGitHubIdentifier(owner) || !parser.IsValidGitHubRepositoryName(repo) {
		d.UnverifiedActions = true
		return
	}
	if i, found := slices.BinarySearch(d.ActionRepositories, action.Repo); !found {
		d.ActionRepositories = slices.Insert(d.ActionRepositories, i, action.Repo)
	}
}
