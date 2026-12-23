//go:build !js && !wasm

// This file provides repository feature detection and validation.
//
// # Repository Features Validation
//
// This file validates that required repository features (discussions, issues) are enabled
// when safe-outputs are configured that depend on them. It provides caching to minimize
// API calls when checking repository capabilities.
//
// # Validation Functions
//
//   - validateRepositoryFeatures() - Main orchestrator validating safe-outputs requirements
//   - getCurrentRepositoryDetails() - Gets current repository from git context (cached)
//   - getRepositoryFeaturesOnHost() - Gets repository features with caching (discussions, issues)
//   - checkRepositoryHasDiscussionsOnHost() - Checks if discussions are enabled (cached)
//   - checkRepositoryHasIssuesOnHost() - Checks if issues are enabled (cached)
//   - ClearRepositoryFeaturesCache() - Clears all repository feature caches
//
// # Validation Pattern: Feature Detection with Caching
//
// Repository feature validation uses a caching pattern to amortize expensive API calls:
//   - sync.Map for thread-safe, same-process cache storage
//   - sync.Once for single-fetch guarantee
//   - Atomic LoadOrStore for race-free caching
//   - Separate logged cache to avoid duplicate success messages
//   - go-gh's disk-backed HTTP response cache (EnableCache/CacheTTL) as a second layer,
//     persisting results across separate CLI invocations (e.g. repeated runs in the same
//     CI workflow), on top of the in-process sync.Map fast path
//
// # When to Add Validation Here
//
// Add validation to this file when:
//   - It checks repository capabilities (discussions, issues, projects, etc.)
//   - It validates safe-outputs dependencies on repository features
//   - It requires GitHub API calls to check repository settings
//   - It benefits from caching to reduce API usage
//
// For general validation, see validation.go.
// For detailed documentation, see scratchpad/validation-architecture.md

package workflow

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/syncutil"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

// repositoryFeaturesTimeout is the per-request timeout for repository feature API calls
// (mirrors the copilot-billing probe timeout).
const repositoryFeaturesTimeout = 3 * time.Second

// repositoryFeaturesCacheTTL controls how long go-gh's disk-backed HTTP response cache
// keeps repository feature lookups (discussions/issues enablement) valid. These settings
// rarely change, so persisting results across process invocations (not just within a
// single process's in-memory sync.Map cache below) meaningfully reduces redundant API
// calls when the CLI is invoked repeatedly, e.g. across steps in the same CI workflow.
const repositoryFeaturesCacheTTL = 5 * time.Minute

var repositoryFeaturesLog = logger.New("workflow:repository_features_validation")

// checkRepositoryHasDiscussionsQuery is a hardcoded static GraphQL query template used to check
// if discussions are enabled for a repository. Declared as a named constant to make clear
// it is not user-controlled input (CWE-89 / workflow-graphql-static-concat).
const checkRepositoryHasDiscussionsQuery = `query($owner: String!, $name: String!) {
	repository(owner: $owner, name: $name) {
		hasDiscussionsEnabled
	}
}`

// Global cache for repository features and current repository info
var (
	repositoryFeaturesCache       = sync.Map{} // sync.Map is thread-safe and efficient for read-heavy workloads
	repositoryFeaturesLoggedCache = sync.Map{} // Tracks which repositories have had their success messages logged
	currentRepositoryCache        syncutil.OnceLoader[currentRepository]
)

type currentRepository struct {
	name string
	host string
}

// validateRepositoryFeatures validates that required repository features are enabled
// when safe-outputs are configured that depend on them (discussions, issues)
func (c *compilation) validateRepositoryFeatures(workflowData *WorkflowData) error {
	if workflowData.SafeOutputs == nil {
		return nil
	}

	repositoryFeaturesLog.Print("Validating repository features for safe-outputs")

	// Get the repository from the current git context
	// This will work when running in a git repository
	repo, err := c.currentRepositoryDetails()
	if err != nil {
		repositoryFeaturesLog.Printf("Could not determine repository: %v", err)
		// Don't fail if we can't determine the repository (e.g., not in a git repo)
		// This allows validation to pass in non-git environments
		return nil
	}

	repositoryFeaturesLog.Printf("Checking repository features for: %s", repo.name)

	// Collect all validation errors using ErrorCollector
	collector := NewErrorCollector(c.settings.failFast)

	// Check if discussions are enabled when create-discussion is configured
	needsDiscussions := workflowData.SafeOutputs.CreateDiscussions != nil

	if needsDiscussions {
		hasDiscussions, err := checkRepositoryHasDiscussionsOnHost(c.settings.sink(), repo.name, repo.host, c.settings.verbose)

		if err != nil {
			// If we can't check, log but don't fail
			// This could happen due to network issues or auth problems
			repositoryFeaturesLog.Printf("Warning: Could not check if discussions are enabled: %v", err)
			if c.settings.verbose {
				c.settings.emitDiagnostic(console.FormatWarningMessage(
					fmt.Sprintf("Could not verify if discussions are enabled: %v", err)))
			}
			// Continue checking other features even if this check fails
		} else if !hasDiscussions {
			// Changed to warning instead of error per issue feedback
			// Strategy: Always try to create the discussion at runtime and investigate if it fails
			// The runtime create_discussion handler will provide better error messages if creation fails
			warningMsg := fmt.Sprintf("Repository %s may not have discussions enabled. The workflow will attempt to create discussions at runtime. If creation fails, enable discussions in repository settings.", repo.name)
			repositoryFeaturesLog.Printf("Warning: %s", warningMsg)
			if c.settings.verbose {
				c.settings.emitDiagnostic(console.FormatWarningMessage(warningMsg))
			}
			// Don't add to error collector - this is a warning, not an error
		}
	}

	// Check if issues are enabled when create-issue is configured
	if workflowData.SafeOutputs.CreateIssues != nil {
		hasIssues, err := checkRepositoryHasIssuesOnHost(c.settings.sink(), repo.name, repo.host, c.settings.verbose)

		if err != nil {
			// If we can't check, log but don't fail
			repositoryFeaturesLog.Printf("Warning: Could not check if issues are enabled: %v", err)
			if c.settings.verbose {
				c.settings.emitDiagnostic(console.FormatWarningMessage(
					fmt.Sprintf("Could not verify if issues are enabled: %v", err)))
			}
			// Continue to return aggregated errors even if this check fails
		} else if !hasIssues {
			issueErr := NewValidationError(
				"safe-outputs.create-issue",
				repo.name,
				"repository requires issues to be enabled when create-issue is configured",
				"Enable issues in repository settings or remove create-issue from safe-outputs. Example:\nsafe-outputs:\n  add-comment: {}",
			)
			if returnErr := collector.Add(issueErr); returnErr != nil {
				return returnErr // Fail-fast mode
			}
		}
	}

	repositoryFeaturesLog.Printf("Repository features validation completed: error_count=%d", collector.Count())

	// Return aggregated errors with formatted output
	return collector.FormattedError("repository features")
}

func (c *compilation) currentRepositoryDetails() (currentRepository, error) {
	host := ghcli.RequestHost(c.settings.requestContext())
	if host == "" {
		if lookupProcessEnv("GH_REPO") != "" {
			return getCurrentRepositoryUncached()
		}
		return getCurrentRepositoryDetails()
	}
	repo, err := getCurrentRepositoryUncached()
	if err != nil {
		return currentRepository{}, err
	}
	if strings.Count(lookupProcessEnv("GH_REPO"), "/") != 2 {
		repo.host = host
	}
	return repo, nil
}

func getCurrentRepositoryDetails() (currentRepository, error) {
	repo, err := currentRepositoryCache.Get(getCurrentRepositoryUncached)
	if err != nil {
		return currentRepository{}, err
	}

	repositoryFeaturesLog.Printf("Using cached current repository: %s", repo.name)
	return repo, nil
}

// getCurrentRepositoryUncached fetches the current repository from gh CLI (no caching)
func getCurrentRepositoryUncached() (currentRepository, error) {
	repositoryFeaturesLog.Print("Fetching current repository using repository.Current()")

	// Use native repository.Current() to get the current repository
	// This works when in a git repository with GitHub remote and respects GH_REPO
	repo, err := repository.Current()
	if err != nil {
		return currentRepository{}, NewValidationError(
			"repository",
			"",
			"current repository requires a GitHub remote or GH_REPO",
			fmt.Sprintf("Run from a GitHub repository checkout or set GH_REPO. Example: GH_REPO=github/gh-aw gh aw compile workflow.md. Underlying error: %v", err),
		)
	}

	// Validate that owner and name are not empty
	if repo.Owner == "" || repo.Name == "" {
		return currentRepository{}, NewValidationError(
			"repository",
			fmt.Sprintf("owner=%q name=%q", repo.Owner, repo.Name),
			"repository owner and name must be non-empty",
			"Use owner/repo format. Example: github/gh-aw",
		)
	}

	currentRepo := currentRepository{
		name: fmt.Sprintf("%s/%s", repo.Owner, repo.Name),
		host: repo.Host,
	}
	repositoryFeaturesLog.Printf("Cached current repository: %s", currentRepo.name)
	return currentRepo, nil
}

// getRepositoryFeaturesOnHost gets repository features with caching to amortize API calls
func getRepositoryFeaturesOnHost(sink diagnosticSink, repo, host string, verbose bool) (*RepositoryFeatures, error) {
	cacheKey := repositoryFeaturesCacheKey(repo, host)
	// Check cache first using sync.Map
	if cached, exists := repositoryFeaturesCache.Load(cacheKey); exists {
		features, ok := cached.(*RepositoryFeatures)
		if !ok {
			repositoryFeaturesCache.Delete(cacheKey)
			return nil, NewValidationError(
				"repository.features.cache",
				repo,
				"repository feature cache entry must contain *RepositoryFeatures",
				fmt.Sprintf("Restart the process to rebuild the repository feature cache and retry. Example: gh aw compile workflow.md. Actual cache type: %T", cached),
			)
		}
		repositoryFeaturesLog.Printf("Using cached repository features for: %s", repo)
		sink.reportRepositoryFeatures(cacheKey, repo, *features, verbose)
		return features, nil
	}

	repositoryFeaturesLog.Printf("Fetching repository features from API for: %s", repo)

	// Fetch from API
	features := &RepositoryFeatures{}

	// Check discussions
	hasDiscussions, err := checkRepositoryHasDiscussionsUncachedOnHost(repo, host)
	if err != nil {
		return nil, NewValidationError(
			"repository.discussions",
			repo,
			"repository discussions status requires a successful GitHub API lookup",
			fmt.Sprintf("Ensure the repository exists and the token can read repository metadata. Example: gh auth status. Underlying error: %v", err),
		)
	}
	features.HasDiscussions = hasDiscussions

	// Check issues
	hasIssues, err := checkRepositoryHasIssuesUncachedOnHost(repo, host)
	if err != nil {
		return nil, NewValidationError(
			"repository.issues",
			repo,
			"repository issues status requires a successful GitHub API lookup",
			fmt.Sprintf("Ensure the repository exists and the token can read repository metadata. Example: gh auth status. Underlying error: %v", err),
		)
	}
	features.HasIssues = hasIssues

	// Cache the result using sync.Map's LoadOrStore for atomic caching
	// This handles the race condition where multiple goroutines might fetch the same repo
	actual, _ := repositoryFeaturesCache.LoadOrStore(cacheKey, features)
	actualFeatures, ok := actual.(*RepositoryFeatures)
	if !ok {
		repositoryFeaturesCache.Delete(cacheKey)
		return nil, NewValidationError(
			"repository.features.cache",
			repo,
			"repository feature cache entry must contain *RepositoryFeatures",
			fmt.Sprintf("Restart the process to rebuild the repository feature cache and retry. Example: gh aw compile workflow.md. Actual cache type: %T", actual),
		)
	}

	repositoryFeaturesLog.Printf("Cached repository features for: %s (discussions: %v, issues: %v)", repo, actualFeatures.HasDiscussions, actualFeatures.HasIssues)

	sink.reportRepositoryFeatures(cacheKey, repo, *actualFeatures, verbose)
	return actualFeatures, nil
}

// A discarded worker can warm the feature cache, but only an accepted lookup
// can claim its notice, including when the first accepted lookup is quiet.
func (sink diagnosticSink) reportRepositoryFeatures(key, repo string, features RepositoryFeatures, verbose bool) {
	if out, ok := sink.Writer.(*deferredWorkflowOutput); ok {
		out.enqueue(func(parent *Compiler) {
			parent.sink().reportRepositoryFeatures(key, repo, features, verbose)
		})
		return
	}
	if _, logged := repositoryFeaturesLoggedCache.LoadOrStore(key, true); logged || !verbose {
		return
	}
	if features.HasDiscussions {
		sink.emitDiagnostic(console.FormatSuccessMessage(fmt.Sprintf("Repository %s has discussions enabled", repo)))
	}
	if features.HasIssues {
		sink.emitDiagnostic(console.FormatSuccessMessage(fmt.Sprintf("Repository %s has issues enabled", repo)))
	}
}

func repositoryFeaturesCacheKey(repo, host string) string {
	return host + "\x00" + repo
}

// checkRepositoryHasDiscussionsOnHost checks if a repository has discussions enabled (with caching)
func checkRepositoryHasDiscussionsOnHost(sink diagnosticSink, repo, host string, verbose bool) (bool, error) {
	features, err := getRepositoryFeaturesOnHost(sink, repo, host, verbose)
	if err != nil {
		return false, err
	}
	return features.HasDiscussions, nil
}

// checkRepositoryHasDiscussionsUncachedOnHost checks if a repository has discussions enabled, bypassing
// only the in-process repositoryFeaturesCache/repositoryFeaturesLoggedCache layers.
// The underlying go-gh client still uses disk-backed HTTP response caching when enabled.
func checkRepositoryHasDiscussionsUncachedOnHost(repo, host string) (bool, error) {
	if err := validateRepositoryName(repo); err != nil {
		return false, err
	}

	// Use native GraphQL client — no gh binary dependency, native context/cancel support.
	// EnableCache persists the (rarely-changing) discussions-enabled lookup to go-gh's
	// disk-backed HTTP cache so repeated CLI invocations don't re-query the API.
	client, err := api.NewGraphQLClient(repositoryFeaturesClientOptions(host))
	if err != nil {
		return false, NewValidationError(
			"repository.discussions.client",
			repo,
			"failed to create GraphQL client",
			fmt.Sprintf("Ensure GitHub authentication is configured before checking discussions. Example: gh auth login. Underlying error: %v", err),
		)
	}
	return checkRepositoryHasDiscussionsUncachedWithClient(repo, client)
}

// checkRepositoryHasDiscussionsUncachedWithClient is the testable core of
// checkRepositoryHasDiscussionsUncachedOnHost. It accepts an injectable GraphQL client so
// unit tests can assert cache behavior without live credentials.
func checkRepositoryHasDiscussionsUncachedWithClient(repo string, client *api.GraphQLClient) (bool, error) {
	owner, name, err := parseRepositoryName(repo)
	if err != nil {
		return false, err
	}

	var response struct {
		Repository struct {
			HasDiscussionsEnabled bool `json:"hasDiscussionsEnabled"`
		} `json:"repository"`
	}

	ctx, cancel := context.WithTimeout(context.Background(), repositoryFeaturesTimeout)
	defer cancel()

	if err := client.DoWithContext(ctx, checkRepositoryHasDiscussionsQuery, map[string]any{"owner": owner, "name": name}, &response); err != nil {
		return false, NewValidationError(
			"repository.discussions",
			repo,
			"failed to query discussions status",
			fmt.Sprintf("Ensure the repository exists and the token can read repository discussions metadata. Example: gh auth status. Underlying error: %v", err),
		)
	}

	return response.Repository.HasDiscussionsEnabled, nil
}

// checkRepositoryHasIssuesOnHost checks if a repository has issues enabled (with caching)
func checkRepositoryHasIssuesOnHost(sink diagnosticSink, repo, host string, verbose bool) (bool, error) {
	features, err := getRepositoryFeaturesOnHost(sink, repo, host, verbose)
	if err != nil {
		return false, err
	}
	return features.HasIssues, nil
}

// checkRepositoryHasIssuesUncachedOnHost checks if a repository has issues enabled, bypassing
// only the in-process repositoryFeaturesCache/repositoryFeaturesLoggedCache layers.
// The underlying go-gh client still uses disk-backed HTTP response caching when enabled.
func checkRepositoryHasIssuesUncachedOnHost(repo, host string) (bool, error) {
	if err := validateRepositoryName(repo); err != nil {
		return false, err
	}

	// Create REST client. EnableCache persists the (rarely-changing) has-issues lookup to
	// go-gh's disk-backed HTTP cache so repeated CLI invocations don't re-query the API.
	client, err := api.NewRESTClient(repositoryFeaturesClientOptions(host))
	if err != nil {
		return false, NewValidationError(
			"repository.issues.client",
			repo,
			"failed to create REST client",
			fmt.Sprintf("Ensure GitHub authentication is configured before checking issues. Example: gh auth login. Underlying error: %v", err),
		)
	}
	return checkRepositoryHasIssuesUncachedWithClient(repo, client)
}

func repositoryFeaturesClientOptions(host string) api.ClientOptions {
	return api.ClientOptions{
		Host:        host,
		EnableCache: true,
		CacheTTL:    repositoryFeaturesCacheTTL,
	}
}

// checkRepositoryHasIssuesUncachedWithClient is the testable core of checkRepositoryHasIssuesUncachedOnHost.
// It accepts an injectable REST client so unit tests can pass a stub without live credentials.
func checkRepositoryHasIssuesUncachedWithClient(repo string, client *api.RESTClient) (bool, error) {
	// Use GitHub REST API to check if issues are enabled
	// The has_issues field indicates if issues are enabled
	type RepositoryResponse struct {
		HasIssues bool `json:"has_issues"`
	}

	ctx, cancel := context.WithTimeout(context.Background(), repositoryFeaturesTimeout)
	defer cancel()

	// Fetch repository data using REST client with timeout context
	var response RepositoryResponse
	if err := client.DoWithContext(ctx, http.MethodGet, "repos/"+repo, nil, &response); err != nil {
		return false, NewValidationError(
			"repository.issues",
			repo,
			"failed to query repository",
			fmt.Sprintf("Ensure the repository exists and the token can read repository metadata. Example: gh auth status. Underlying error: %v", err),
		)
	}

	return response.HasIssues, nil
}

func validateRepositoryName(repo string) error {
	_, _, err := parseRepositoryName(repo)
	return err
}

func parseRepositoryName(repo string) (owner string, name string, err error) {
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", NewValidationError(
			"repository",
			repo,
			"invalid repository format. Expected format: owner/repo. Example: github/gh-aw",
			"Use an owner/repo repository name. Example: github/gh-aw",
		)
	}

	return parts[0], parts[1], nil
}
