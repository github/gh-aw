package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

var upgradeRepoName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
var upgradeRepoHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

func isUpgradeRepoGlob(target string) bool {
	return strings.ContainsAny(target, "*?[")
}

func defaultUpgradeRepoHost() string {
	if host := lookupEnv("GH_HOST"); host != "" {
		return host
	}
	return "github.com"
}

func listUpgradeWildcardRepos(ctx context.Context, org string) ([]string, error) {
	host := defaultUpgradeRepoHost()
	repos, err := listOrgRolloutReposForHost(ctx, org, host)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(host, "github.com") {
		for i, repo := range repos {
			repos[i] = host + "/" + repo
		}
	}
	return repos, nil
}

func validateUpgradeRepoTarget(target string) error {
	slug, host := repoutil.NormalizeRepoForAPI(target)
	owner, name, err := repoutil.SplitRepoSlug(slug)
	if err != nil || !isValidOrgSlug(owner) || strings.HasPrefix(target, "/") || (host != "" && !upgradeRepoHost.MatchString(host)) {
		return fmt.Errorf("invalid --repo target %q: expected [HOST/]owner/repo or owner/repo*", target)
	}
	if isUpgradeRepoGlob(target) {
		if host != "" {
			return fmt.Errorf("--repo wildcard %q must use owner/repo* without a host; select the host with GH_HOST", target)
		}
		if _, err := path.Match(name, "repository"); err != nil {
			return fmt.Errorf("invalid --repo wildcard %q: %w", target, err)
		}
	} else if !upgradeRepoName.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("invalid repository name in --repo target %q", target)
	}
	return nil
}

func resolveUpgradeRepos(ctx context.Context, targets []string, list func(context.Context, string) ([]string, error)) ([]string, error) {
	type inventory struct {
		repos []string
		err   error
	}
	inventories := make(map[string]inventory)
	seen := make(map[string]bool)
	var repos []string
	var failures []error
	add := func(repo string) {
		slug, host := repoutil.NormalizeRepoForAPI(repo)
		if host == "" {
			host = defaultUpgradeRepoHost()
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
		if !isUpgradeRepoGlob(target) {
			add(target)
			continue
		}
		owner, pattern, _ := strings.Cut(target, "/")
		key := strings.ToLower(owner)
		source, ok := inventories[key]
		if !ok {
			source.repos, source.err = list(ctx, owner)
			inventories[key] = source
			if source.err != nil {
				failures = append(failures, fmt.Errorf("discovering repositories in %s: %w", owner, source.err))
			}
		}
		if source.err != nil {
			continue
		}
		matched := false
		for _, repo := range source.repos {
			slug, _ := repoutil.NormalizeRepoForAPI(repo)
			repoOwner, name, err := repoutil.SplitRepoSlug(slug)
			if err != nil || !strings.EqualFold(owner, repoOwner) || isUpgradeRepoGlob(repo) || validateUpgradeRepoTarget(repo) != nil {
				continue
			}
			if ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(name)); ok {
				add(repo)
				matched = true
			}
		}
		if !matched {
			fmt.Fprintf(os.Stderr, "%s: no matching repositories\n", target)
		}
	}
	return repos, errors.Join(failures...)
}

func runUpgradeForRepos(ctx context.Context, targets []string, opts upgradeOptions, createPR bool,
	list func(context.Context, string) ([]string, error),
	upgrade func(context.Context, string, upgradeOptions, bool, bool) error,
) error {
	for _, target := range targets {
		if err := validateUpgradeRepoTarget(target); err != nil {
			return err
		}
	}
	repos, discoveryErr := resolveUpgradeRepos(ctx, targets, list)
	failures := []error{discoveryErr}
	// Like org rollout workers, use one compiler version for the entire batch.
	opts.skipExtensionUpgrade = true
	for _, repo := range repos {
		if ctx.Err() != nil {
			break
		}
		result := orgRolloutResult{Repo: repo, Status: "success"}
		opts.batchResult = &result
		repoHost := defaultUpgradeRepoHost()
		if _, host := repoutil.NormalizeRepoForAPI(repo); host != "" {
			repoHost = host
		}
		upgradeErr := runUpgradeForRepoWithHost(repoHost, func() error {
			return upgrade(ctx, repo, opts, createPR, opts.verbose)
		})
		if upgradeErr != nil {
			result.Status, result.Error = "failed", upgradeErr.Error()
			failures = append(failures, fmt.Errorf("%s: %w", repo, upgradeErr))
		}
		fmt.Fprintf(os.Stderr, "%s: %s\n", repo, strings.TrimSpace(result.Status+" "+result.URL))
		if err := reportUpdateRolloutResult(ctx, result); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if result.Stop {
			break
		}
	}
	return errors.Join(append(failures, ctx.Err())...)
}

func runUpgradeForRepoWithHost(host string, upgrade func() error) (err error) {
	// Both gh subprocesses and in-process host selection must use the target host.
	previousEnvHost, hadEnvHost := os.LookupEnv("GH_HOST") //nolint:osgetenvlibrary
	if err := os.Setenv("GH_HOST", host); err != nil {     //nolint:ossetenvlibrary
		return fmt.Errorf("setting GH_HOST to %s: %w", host, err)
	}
	previousDefaultHost := ghcli.DefaultHost()
	ghcli.SetDefaultGHHost(host)
	defer func() {
		ghcli.SetDefaultGHHost(previousDefaultHost)
		var restoreErr error
		if hadEnvHost {
			restoreErr = os.Setenv("GH_HOST", previousEnvHost) //nolint:ossetenvlibrary
		} else {
			restoreErr = os.Unsetenv("GH_HOST") //nolint:ossetenvlibrary
		}
		if restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restoring GH_HOST: %w", restoreErr))
		}
	}()
	return upgrade()
}

func hasUpgradeWorkflowSources(checkoutDir string) (bool, error) {
	dir := filepath.Join(checkoutDir, constants.WorkflowsDir)
	if err := fileutil.ValidatePathWithinBase(checkoutDir, dir); err != nil {
		return false, err
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	files, err := getMarkdownWorkflowFiles(dir)
	if err != nil {
		return false, err
	}
	for _, file := range files {
		if err := fileutil.ValidatePathWithinBase(checkoutDir, file); err != nil {
			return false, err
		}
	}
	files, err = filterMarkdownFilesWithFrontmatter(files)
	return len(files) > 0, err
}
