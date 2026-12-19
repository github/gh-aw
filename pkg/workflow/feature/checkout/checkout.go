// Package checkout owns decoding, validation, import merging, and
// trigger/permission resolution rules for the top-level checkout setting.
package checkout

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var log = logger.New("workflow:checkout")

// FieldName is the frontmatter key for checkout configuration.
const FieldName = "checkout"

var expressionPattern = actionslanguageservice.Pattern{}

// Only direct configuration-variable references establish trusted policy provenance.
var allowedReposVariablePattern = actionslanguageservice.ReferencePattern(true, false, func(path []string) []string {
	if len(path) == 2 && strings.EqualFold(path[0], "vars") && actionslanguageservice.ActionsIdentifier(path[1], false) {
		return []string{}
	}
	return nil
})

// Entry represents a single checkout configuration from workflow frontmatter.
// It controls how actions/checkout is invoked in the agent job.
type Entry struct {
	// PullRequest controls generation of the compiler-generated PR branch checkout
	// and its paired agent-config snapshot/restore steps. False disables those steps.
	PullRequest *bool `json:"-"`

	// PullRequestFloatingHead selects the current API head instead of event/review revision evidence.
	PullRequestFloatingHead bool `json:"-"`

	// Repository to checkout in owner/repo format. Defaults to the current repository.
	Repository string `json:"repository,omitempty"`

	// Multi explicitly enables runtime repository-list expansion.
	Multi bool `json:"multi,omitempty"`

	// AllowedRepos constrains repository-list expansion when Multi is enabled.
	AllowedRepos []string `json:"allowed-repos,omitempty"`

	// MaxRepos limits the number of unique repositories in a runtime checkout list.
	MaxRepos *int `json:"max-repos,omitempty"`

	// AllowPrivateRepos opts runtime lists into non-public targets on non-public hosts.
	AllowPrivateRepos *bool `json:"allow-private-repos,omitempty"`

	// Ref (branch, tag, or SHA) to checkout. Defaults to the ref that triggered the workflow.
	Ref string `json:"ref,omitempty"`

	// DataOnly acknowledges that host steps consume this checkout only as data.
	// It suppresses the checkout-ref warning without changing runtime behavior.
	DataOnly bool `json:"-"`

	// Path within GITHUB_WORKSPACE to place the checkout. Defaults to the workspace root.
	Path string `json:"path,omitempty"`

	// PathExplicit tracks whether the workflow frontmatter explicitly provided a
	// path: field. This preserves the distinction between an omitted path and an
	// explicit root checkout (path: .), which is normalized to Path == "".
	PathExplicit bool `json:"-"`

	// GitHubToken overrides the default GITHUB_TOKEN for authentication.
	// Use ${{ secrets.MY_TOKEN }} to reference a repository secret.
	// Maps to the "token" input of actions/checkout.
	// Mutually exclusive with GitHubApp.
	GitHubToken string `json:"github-token,omitempty"`

	// GitHubApp configures GitHub App-based authentication for this checkout.
	// When set, a token minting step is generated before checkout using
	// actions/create-github-app-token, and the minted token is passed
	// to actions/checkout as the "token" input.
	// Mutually exclusive with GitHubToken.
	GitHubApp *githubapp.Config `json:"github-app,omitempty"`

	// SafeOutputGitHubApp configures GitHub App-based authentication used only by
	// safe_outputs git checkout/fetch/push operations for this checkout target.
	// This does not change activation/agent checkout authentication.
	SafeOutputGitHubApp *githubapp.Config `json:"safe-outputs-github-app,omitempty"`

	// Detection credentials replace agent checkout auth only when replaying this
	// checkout in the detection job. The two overrides are mutually exclusive.
	DetectionGitHubToken string            `json:"detection-github-token,omitempty"`
	DetectionGitHubApp   *githubapp.Config `json:"detection-github-app,omitempty"`

	// FetchDepth controls the number of commits to fetch.
	// 0 fetches all history (full clone). 1 is a shallow clone (default).
	FetchDepth *int `json:"fetch-depth,omitempty"`

	// SparseCheckout enables sparse-checkout mode. Provide newline-separated patterns
	// (e.g., ".github/\nsrc/"). When multiple configs target the same path, patterns
	// are merged into a single checkout.
	SparseCheckout string `json:"sparse-checkout,omitempty"`

	// Submodules controls submodule checkout behavior: "recursive", "true", or "false".
	Submodules string `json:"submodules,omitempty"`

	// LFS enables checkout of Git LFS objects.
	LFS bool `json:"lfs,omitempty"`

	// Current marks this checkout as the logical "current" repository for the workflow.
	// When set, the AI agent will treat this repository as its primary working target.
	// Only one checkout may have Current set to true.
	Current bool `json:"current,omitempty"`

	// Fetch specifies additional Git refs to fetch after checkout.
	// A git fetch step is emitted after the actions/checkout step.
	Fetch []string `json:"fetch,omitempty"`

	// Wiki clones the repository's wiki git instead of the regular repository.
	// When true, the effective repository becomes "{repository}.wiki".
	Wiki bool `json:"wiki,omitempty"`

	// CleanGitCredentials keeps actions/checkout credential persistence enabled and
	// injects a follow-up cleanup step that removes credentials from git config files
	// (including submodule configs) without using git submodule foreach.
	CleanGitCredentials bool `json:"force-clean-git-credentials,omitempty"`
}

// Config holds decoded per-document checkout settings before import merging
// and trigger/permission rules. Its zero value means absent or null.
type Config struct {
	Present  bool
	Disabled bool
	Entries  []*Entry
}

// Options supplies external workflow facts needed to resolve effective
// checkout behavior without reading other features' settings.
type Options struct {
	// ContentsIsNone reports whether permissions.contents is set to none,
	// which skips only the default workflow-repository checkout.
	ContentsIsNone bool
	// PullRequestTargetOnly reports whether the workflow triggers on
	// pull_request_target without a co-existing pull_request trigger.
	PullRequestTargetOnly bool
}

// Resolved holds effective checkout settings for compilation.
// Its zero value represents default checkout behavior (enabled, no extra entries).
type Resolved struct {
	Entries                         []*Entry
	Disabled                        bool
	ExplicitlyDisabled              bool
	SkipDefault                     bool
	WarnSkipDefaultWithoutCheckouts bool
}

// Decode decodes a workflow's checkout section (false, single object, or array
// of objects). Absent or nil sections return the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	if b, ok := section.(bool); ok && !b {
		log.Print("Checkout disabled via checkout: false")
		return Config{
			Present:  true,
			Disabled: true,
		}, nil
	}
	entries, err := DecodeEntries(section)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Present: true,
		Entries: entries,
	}, nil
}

// DecodeEntries converts a raw checkout value (single map or array of maps)
// into a slice of Entry values. Returns (nil, nil) when raw is nil.
func DecodeEntries(raw any) ([]*Entry, error) {
	if raw == nil {
		return nil, nil
	}
	log.Printf("Parsing checkout configuration: type=%T", raw)

	var entries []*Entry
	switch value := raw.(type) {
	case map[string]any:
		cfg, err := DecodeEntry(value)
		if err != nil {
			return nil, fmt.Errorf("invalid checkout configuration, expected an object with checkout fields such as repository, ref, or path: %w", err)
		}
		entries = []*Entry{cfg}
	case []any:
		entries = make([]*Entry, 0, len(value))
		for i, item := range value {
			itemMap, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("checkout[%d]: expected object, got %T", i, item)
			}
			cfg, err := DecodeEntry(itemMap)
			if err != nil {
				return nil, fmt.Errorf("checkout[%d]: %w", i, err)
			}
			entries = append(entries, cfg)
		}
	default:
		return nil, fmt.Errorf("checkout must be an object or an array of objects, got %T. Expected a single checkout object or a list of checkout objects. Example:\ncheckout:\n  repository: owner/repo", raw)
	}

	if err := validateUniqueCurrentTarget(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// Resolve merges decoded main and ordered imported checkout configurations and
// applies permissions.contents: none and pull_request_target auto-disable rules.
//
// Precedence and rules match existing compiler behavior:
//   - Main workflow entries come before imported entries so main wins on
//     deduplication by (repository, path, wiki, multi).
//   - Explicit checkout: false in the main workflow disables all checkouts
//     including imports; an imported checkout: false does not disable checkouts
//     in the importing workflow.
//   - permissions.contents: none skips only the default workflow-repository
//     checkout and sets WarnSkipDefaultWithoutCheckouts when no checkout entries
//     exist and checkout was not explicitly disabled.
//   - pull_request_target-only workflows auto-disable checkout when neither main
//     nor imports declare a checkout and main did not explicitly set checkout:.
func Resolve(main Config, imports []Config, opts Options) Resolved {
	resolved := Resolved{
		SkipDefault: opts.ContentsIsNone,
	}
	if main.Disabled {
		resolved.Disabled = true
		resolved.ExplicitlyDisabled = true
		return resolved
	}

	var entries []*Entry
	if len(main.Entries) > 0 {
		entries = append(entries, main.Entries...)
	}
	for _, imp := range imports {
		if !imp.Disabled && len(imp.Entries) > 0 {
			entries = append(entries, imp.Entries...)
		}
	}
	resolved.Entries = entries

	// Preserve existing warning precedence: evaluate before pull_request_target
	// auto-disable flips Disabled to true.
	if opts.ContentsIsNone && len(resolved.Entries) == 0 {
		resolved.WarnSkipDefaultWithoutCheckouts = true
	}

	if opts.PullRequestTargetOnly && len(resolved.Entries) == 0 && !main.Present {
		log.Print("Auto-disabling checkout for pull_request_target workflow")
		resolved.Disabled = true
	}

	return resolved
}

// ValidateRuntimeEntries validates runtime repository-list and repository
// expression constraints across a slice of checkout entries.
func ValidateRuntimeEntries(entries []*Entry) error {
	for _, cfg := range entries {
		if cfg == nil {
			continue
		}
		if err := validateRuntimeEntry(cfg); err != nil {
			return err
		}
	}
	return nil
}

// ValidatePath rejects checkout paths that escape the workspace root.
// actions/checkout requires the path to be located under $GITHUB_WORKSPACE, and
// paths containing ".." segments would also render misleadingly in the agent prompt.
func ValidatePath(p string) error {
	if p == "" {
		return nil
	}
	normalized := strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("checkout.path must be a relative path under the workspace, got %q. Example:\ncheckout:\n  path: external/repo", p)
	}
	if slices.Contains(strings.Split(normalized, "/"), "..") {
		return fmt.Errorf("checkout.path must not contain \"..\" segments, got %q. Use a path under the workspace. Example:\ncheckout:\n  path: external/repo", p)
	}
	return nil
}

func validateUniqueCurrentTarget(entries []*Entry) error {
	currentTargets := make(map[string]struct{})
	for _, cfg := range entries {
		if !cfg.Current {
			continue
		}
		repo := strings.TrimSpace(cfg.Repository)
		p := strings.TrimSpace(cfg.Path)
		wiki := "false"
		if cfg.Wiki {
			wiki = "true"
		}
		currentTargets[repo+"\x00"+p+"\x00"+wiki] = struct{}{}
	}
	if len(currentTargets) > 1 {
		log.Printf("Rejecting checkout config: %d distinct current targets, only one allowed", len(currentTargets))
		return fmt.Errorf("only one checkout target may have current: true, found %d", len(currentTargets))
	}
	log.Printf("Parsed %d checkout configuration(s), current-targets=%d", len(entries), len(currentTargets))
	return nil
}

// DecodeEntry decodes and validates a single checkout object map into an Entry.
func DecodeEntry(m map[string]any) (*Entry, error) {
	cfg := &Entry{}
	if err := decodeEntryTargets(m, cfg); err != nil {
		return nil, err
	}
	if err := decodeEntryAuth(m, cfg); err != nil {
		return nil, err
	}
	if err := decodeEntryFetchOptions(m, cfg); err != nil {
		return nil, err
	}
	if err := validateRuntimeEntry(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func decodeEntryTargets(m map[string]any, cfg *Entry) error {
	if v, ok := m["multi"]; ok {
		value, ok := v.(bool)
		if !ok {
			return errors.New("checkout.multi must be a literal boolean; use true or false")
		}
		cfg.Multi = value
	}
	if v, ok := m["allow-private-repos"]; ok {
		value, ok := v.(bool)
		if !ok {
			return errors.New("checkout.allow-private-repos must be a literal boolean; use true or false")
		}
		cfg.AllowPrivateRepos = &value
	}
	if v, ok := m["max-repos"]; ok {
		maxRepos, err := slicedecode.Int(v, "checkout.max-repos")
		if err != nil {
			return errors.New("checkout.max-repos must be a positive integer no greater than 9007199254740991")
		}
		cfg.MaxRepos = &maxRepos
	}
	if v, ok := m["pull-request"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.pull-request must be a boolean. Example:\ncheckout:\n  pull-request: false")
		}
		cfg.PullRequest = &b
	}
	if v, ok := m["pull-request-floating-head"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.pull-request-floating-head must be a literal boolean; use true or false")
		}
		cfg.PullRequestFloatingHead = b
	}
	if v, ok := m["repository"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.repository must be a string. Example:\ncheckout:\n  repository: owner/repo")
		}
		cfg.Repository = s
	}
	if v, ok := m["repo"]; ok {
		if _, exists := m["repository"]; exists {
			return errors.New("checkout.repo and checkout.repository are aliases; specify only one")
		}
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.repo must be a string")
		}
		cfg.Repository = s
	}
	if _, ok := m["allow-repos"]; ok {
		return errors.New("checkout.allow-repos is not supported; use checkout.allowed-repos")
	}
	if v, ok := m["allowed-repos"]; ok {
		if err := decodeAllowedRepos(v, cfg); err != nil {
			return err
		}
	}
	if v, ok := m["ref"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.ref must be a string. Example:\ncheckout:\n  ref: main")
		}
		cfg.Ref = s
	}
	if v, ok := m["data-only"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.data-only must be a literal boolean; use true or false")
		}
		cfg.DataOnly = b
	}
	if v, ok := m["path"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.path must be a string. Example:\ncheckout:\n  path: external/repo")
		}
		cfg.PathExplicit = true
		// Normalize "." to empty string: both mean the workspace root.
		if s == "." {
			s = ""
		}
		if err := ValidatePath(s); err != nil {
			return err
		}
		cfg.Path = s
	}
	return nil
}

func decodeAllowedRepos(v any, cfg *Entry) error {
	switch value := v.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			cfg.AllowedRepos = []string{value}
		}
	case []any:
		for _, item := range value {
			s, ok := item.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return errors.New("checkout.allowed-repos entries must be non-empty strings")
			}
			cfg.AllowedRepos = append(cfg.AllowedRepos, s)
		}
	default:
		return errors.New("checkout.allowed-repos must be a string expression or an array of repository patterns")
	}
	if len(cfg.AllowedRepos) == 0 {
		return errors.New("checkout.allowed-repos must not be empty; specify allowed repository patterns such as owner/*")
	}
	return nil
}

func decodeEntryAuth(m map[string]any, cfg *Entry) error {
	// Support both "github-token" (preferred) and "token" (backward compat).
	if v, ok := m["github-token"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.github-token must be a string. Example:\ncheckout:\n  github-token: ${{ secrets.MY_TOKEN }}")
		}
		cfg.GitHubToken = s
	} else if v, ok := m["token"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.token must be a string. Example:\ncheckout:\n  github-token: ${{ secrets.MY_TOKEN }}")
		}
		cfg.GitHubToken = s
	}

	if v, ok := m["github-app"]; ok {
		appConfig, err := decodeAppConfig("github-app", v)
		if err != nil {
			return err
		}
		cfg.GitHubApp = appConfig
	}

	if v, ok := m["safe-outputs-github-app"]; ok {
		appConfig, err := decodeAppConfig("safe-outputs-github-app", v)
		if err != nil {
			return err
		}
		cfg.SafeOutputGitHubApp = appConfig
	}
	if _, ok := m["safe-output-github-app"]; ok {
		return errors.New("checkout.safe-output-github-app is not supported; use checkout.safe-outputs-github-app")
	}

	if cfg.GitHubToken != "" && cfg.GitHubApp != nil {
		log.Print("Rejecting checkout config: github-token and github-app are mutually exclusive")
		return errors.New("checkout: github-token and github-app are mutually exclusive; use one or the other")
	}
	if v, ok := m["detection-github-token"]; ok {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return errors.New("checkout.detection-github-token must be a non-empty string")
		}
		cfg.DetectionGitHubToken = s
	}
	if v, ok := m["detection-github-app"]; ok {
		app, err := decodeAppConfig("detection-github-app", v)
		if err != nil {
			return err
		}
		cfg.DetectionGitHubApp = app
	}
	if cfg.DetectionGitHubToken != "" && cfg.DetectionGitHubApp != nil {
		return errors.New("checkout: detection-github-token and detection-github-app are mutually exclusive; use one or the other")
	}

	log.Printf("Parsed checkout config: repo=%q, ref=%q, path=%q, current=%v, hasToken=%v, hasApp=%v",
		cfg.Repository, cfg.Ref, cfg.Path, cfg.Current, cfg.GitHubToken != "", cfg.GitHubApp != nil)
	return nil
}

func decodeAppConfig(fieldName string, value any) (*githubapp.Config, error) {
	appConfig, err := githubapp.Decode(value, "checkout."+fieldName)
	if err != nil || appConfig == nil {
		return nil, fmt.Errorf("checkout.%s must be an object. Example:\ncheckout:\n  %s:\n    app-id: ${{ vars.APP_ID }}\n    private-key: ${{ secrets.APP_PRIVATE_KEY }}", fieldName, fieldName)
	}
	if !appConfig.HasRequiredCredentials() {
		return nil, fmt.Errorf("checkout.%s requires client-id (or app-id) and private-key, or client-id and workload-federation: true", fieldName)
	}
	return appConfig, nil
}

func decodeEntryFetchOptions(m map[string]any, cfg *Entry) error {
	if v, ok := m["fetch-depth"]; ok {
		depth, err := decodeFetchDepth(v)
		if err != nil {
			return err
		}
		cfg.FetchDepth = &depth
	}
	if v, ok := m["sparse-checkout"]; ok {
		s, ok := v.(string)
		if !ok {
			return errors.New("checkout.sparse-checkout must be a string listing the paths to check out. Example:\ncheckout:\n  sparse-checkout: docs")
		}
		cfg.SparseCheckout = s
	}
	if v, ok := m["submodules"]; ok {
		switch sv := v.(type) {
		case string:
			cfg.Submodules = sv
		case bool:
			if sv {
				cfg.Submodules = "true"
			} else {
				cfg.Submodules = "false"
			}
		default:
			return errors.New("checkout.submodules must be a string or boolean. Example:\ncheckout:\n  submodules: recursive")
		}
	}
	if v, ok := m["lfs"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.lfs must be a boolean. Example:\ncheckout:\n  lfs: true")
		}
		cfg.LFS = b
	}
	if v, ok := m["current"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.current must be a boolean. Example:\ncheckout:\n  current: true")
		}
		cfg.Current = b
	}
	if v, ok := m["fetch"]; ok {
		if err := decodeFetchRefs(v, cfg); err != nil {
			return err
		}
	}
	if v, ok := m["wiki"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.wiki must be a boolean. Example:\ncheckout:\n  wiki: true")
		}
		cfg.Wiki = b
	}
	if v, ok := m["force-clean-git-credentials"]; ok {
		b, ok := v.(bool)
		if !ok {
			return errors.New("checkout.force-clean-git-credentials must be a boolean. Example:\ncheckout:\n  force-clean-git-credentials: true")
		}
		cfg.CleanGitCredentials = b
	}
	return nil
}

func decodeFetchDepth(v any) (int, error) {
	depth, err := slicedecode.Int(v, "checkout.fetch-depth")
	if err != nil {
		return 0, errors.New("checkout.fetch-depth must be an integer. Example:\ncheckout:\n  fetch-depth: 0")
	}
	if depth < 0 {
		return 0, errors.New("checkout.fetch-depth must be >= 0, where 0 fetches the full history. Example:\ncheckout:\n  fetch-depth: 1")
	}
	return depth, nil
}

func decodeFetchRefs(v any, cfg *Entry) error {
	switch fv := v.(type) {
	case string:
		if strings.TrimSpace(fv) == "" {
			return errors.New("checkout.fetch string value must not be empty, it should name a git ref to fetch. Example:\ncheckout:\n  fetch: main")
		}
		cfg.Fetch = []string{fv}
	case []any:
		refs := make([]string, 0, len(fv))
		for i, item := range fv {
			s, ok := item.(string)
			if !ok {
				return fmt.Errorf("checkout.fetch[%d] must be a string, got %T. Example:\ncheckout:\n  fetch: [\"main\", \"refs/pull/*/head\"]", i, item)
			}
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("checkout.fetch[%d] must not be empty, every entry should name a git ref. Example:\ncheckout:\n  fetch: [\"main\"]", i)
			}
			refs = append(refs, s)
		}
		cfg.Fetch = refs
	default:
		return errors.New("checkout.fetch must be a string or an array of strings. Example:\ncheckout:\n  fetch: [\"main\"]")
	}
	return nil
}

func validateRuntimeEntry(cfg *Entry) error {
	if strings.ContainsAny(expressionPattern.ReplaceAllString(cfg.Repository, ""), "*?[]") {
		return errors.New("checkout.repository (or repo) must specify explicit owner/repo names; wildcards are only supported in checkout.allowed-repos")
	}
	if !cfg.Multi {
		if strings.ContainsAny(strings.TrimSpace(expressionPattern.ReplaceAllString(cfg.Repository, "expression")), "\r\n") {
			return errors.New("checkout.repository (or repo) must select a single repository unless checkout.multi is true")
		}
		return nil
	}
	if cfg.AllowPrivateRepos != nil && len(cfg.AllowedRepos) == 0 {
		return errors.New("checkout.allow-private-repos requires checkout.allowed-repos for runtime repository-list expansion")
	}
	if cfg.MaxRepos != nil {
		if *cfg.MaxRepos <= 0 || uint64(*cfg.MaxRepos) > 9007199254740991 {
			return errors.New("checkout.max-repos must be a positive integer no greater than 9007199254740991")
		}
		if len(cfg.AllowedRepos) == 0 {
			return errors.New("checkout.max-repos requires checkout.allowed-repos for runtime repository-list expansion")
		}
	}
	if len(cfg.AllowedRepos) == 0 {
		return errors.New("checkout.multi: true requires checkout.allowed-repos; specify allowed repository patterns such as owner/*")
	}
	if err := validateAllowedRepos(cfg.AllowedRepos); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.Repository) == "" {
		return errors.New("checkout.allowed-repos requires repository (or repo) containing the runtime repository list")
	}
	if !cfg.PathExplicit || path.Clean(cfg.Path) == "." || strings.Contains(cfg.Path, "${{") {
		return errors.New("runtime repository-list checkout requires a literal, non-root path prefix. Example:\ncheckout:\n  multi: true\n  repository: ${{ inputs.repos }}\n  path: repos\n  allowed-repos: [owner/*]")
	}
	if cfg.Current || cfg.Wiki {
		return errors.New("runtime repository-list checkout does not support current: true or wiki: true")
	}
	if cfg.LFS {
		return errors.New("runtime repository-list checkout does not support lfs: true because LFS endpoints can bypass allowed-repos; disable checkout.lfs")
	}
	if cfg.Submodules != "" && cfg.Submodules != "false" {
		return errors.New("runtime repository-list checkout does not support enabled submodules because submodule URLs can bypass allowed-repos; set checkout.submodules to false")
	}
	for _, app := range []*githubapp.Config{cfg.GitHubApp, cfg.SafeOutputGitHubApp, cfg.DetectionGitHubApp} {
		if app != nil && (app.Owner == "" || len(app.Repositories) == 0) {
			return errors.New("runtime repository-list checkout GitHub App authentication requires explicit owner and repositories")
		}
	}
	return nil
}

func validateAllowedRepos(values []string) error {
	for _, value := range values {
		if strings.Contains(value, "${{") {
			if !allowedReposVariablePattern.MatchString(strings.TrimSpace(value)) {
				return errors.New("checkout.allowed-repos expressions must be a direct repository or organization variable reference such as ${{ vars.ALLOWED_REPOS }}; use literal scoped patterns or a trusted configuration variable instead of caller-controlled or composite expressions")
			}
			continue
		}
		for _, pattern := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
			pattern = strings.TrimSpace(pattern)
			if pattern != "" && strings.Trim(pattern, "*/") == "" {
				return errors.New("checkout.allowed-repos must not allow every repository; use scoped patterns such as owner/* or */repo instead of *")
			}
		}
	}
	return nil
}
