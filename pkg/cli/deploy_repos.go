package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/spf13/cobra"
)

var deployRepoHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

func deployToRepos(ctx context.Context, cmd *cobra.Command, targets, workflows []string, opts AddOptions, coolDown time.Duration) error {
	if split, _ := cmd.Flags().GetBool("split"); split {
		if err := validateStaticSplitDeployOptions(cmd, workflows); err != nil {
			return err
		}
	}
	defaultHost := ghcli.RequestHost(ctx)
	if defaultHost == "" {
		defaultHost = "github.com"
	}
	var sources []string
	if split, _ := cmd.Flags().GetBool("split"); split {
		for _, spec := range workflows {
			repo, _, _ := strings.Cut(spec, "/.github/workflows/")
			sources = append(sources, strings.ToLower(repo))
		}
	}
	repos, discoveryErr := resolveDeployRepos(ctx, targets, defaultHost, sources)
	failures := []error{discoveryErr}
	// Resolve mutable source refs only once per host, even for overlapping globs.
	type batch struct {
		plans []*splitDeployment
		err   error
	}
	batches := make(map[string]batch)
	for _, repo := range repos {
		if ctx.Err() != nil {
			break
		}
		_, host := repoutil.NormalizeRepoForAPI(repo)
		if host == "" {
			host = defaultHost
		}
		key := strings.ToLower(host)
		b, ok := batches[key]
		if !ok {
			b.plans, b.err = prepareSplitDeployments(cmd, workflows, repo)
			batches[key] = b
		}
		err := b.err
		if err == nil {
			opts.splitDeployments = b.plans
			repoCtx := withUpdateRepository(ghcli.WithHost(ctx, host), repo)
			err = runDeployFn(repoCtx, repo, workflows, opts, coolDown)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", repo, err))
		}
		if writeErr := reportUpdateRepositoryCompletion(ctx, repo, err); writeErr != nil {
			return errors.Join(append(failures, writeErr)...)
		}
	}
	return errors.Join(append(failures, ctx.Err())...)
}

func resolveDeployRepos(ctx context.Context, targets []string, defaultHost string, exclude []string) ([]string, error) {
	for _, target := range targets {
		slug, host := repoutil.NormalizeRepoForAPI(target)
		owner, pattern, err := repoutil.SplitRepoSlug(slug)
		if err != nil || strings.HasPrefix(target, "/") || (host != "" && !deployRepoHost.MatchString(host)) {
			return nil, fmt.Errorf("invalid --repo target %q: expected [HOST/]owner/repo or owner/repo*", target)
		}
		if strings.ContainsAny(pattern, "*?[") {
			if !isValidOrgSlug(owner) {
				return nil, fmt.Errorf("invalid --repo wildcard %q: expected a valid organization owner", target)
			}
			if host != "" {
				return nil, fmt.Errorf("--repo wildcard %q must use owner/repo* without a host; select the host with GH_HOST", target)
			}
			if _, err := path.Match(pattern, "repository"); err != nil {
				return nil, fmt.Errorf("invalid --repo wildcard %q: %w", target, err)
			}
		} else if !validSplitRepo(slug) {
			return nil, fmt.Errorf("invalid --repo target %q: expected [HOST/]owner/repo", target)
		}
	}
	var repos []string
	var failures []error
	inventories := make(map[string][]string)
	seen := make(map[string]bool)
	add := func(repo string) {
		slug, host := repoutil.NormalizeRepoForAPI(repo)
		if host == "" {
			host = defaultHost
		}
		key := strings.ToLower(host + "/" + slug)
		if !seen[key] {
			seen[key] = true
			repos = append(repos, repo)
		}
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		if !strings.ContainsAny(target, "*?[") {
			add(target)
			continue
		}
		owner, pattern, _ := strings.Cut(strings.ToLower(target), "/")
		inventory, ok := inventories[owner]
		if !ok {
			var err error
			inventory, err = listOrgRolloutReposForHost(ctx, owner, defaultHost)
			inventories[owner] = inventory
			if err != nil {
				failures = append(failures, fmt.Errorf("discovering repositories in %s: %w", owner, err))
				continue
			}
		}
		found := false
		for _, repo := range inventory {
			org, name, _ := strings.Cut(strings.ToLower(repo), "/")
			if matched, _ := path.Match(pattern, name); matched && org == owner && validSplitRepo(repo) && !slices.Contains(exclude, strings.ToLower(repo)) {
				found = true
				add(repo)
			}
		}
		if !found {
			fmt.Fprintf(os.Stderr, "%s: no matching repositories\n", target)
		}
	}
	return repos, errors.Join(failures...)
}
