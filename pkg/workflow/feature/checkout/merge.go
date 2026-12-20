package checkout

import (
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
)

const DefaultMaxRepos = 10

// Target identifies requests that can share a checkout, independent of ref or auth.
type Target struct {
	Repository string
	Path       string
	Wiki       bool
	Multi      bool
}

// IsDefault includes both root variants, even when only one is selected.
func (t Target) IsDefault() bool {
	return t.Path == "" && t.Repository == ""
}

// Effective combines the settings for one target before job-specific overrides.
type Effective struct {
	Target
	Ref               string
	DataOnly          bool
	Token             string
	GitHubApp         *githubapp.Config
	SafeOutputApp     *githubapp.Config
	DetectionToken    string
	DetectionApp      *githubapp.Config
	FetchDepth        *int
	SparsePatterns    []string
	Submodules        string
	LFS               bool
	Current           bool
	FetchRefs         []string
	CleanCreds        bool
	AllowedRepos      []string
	MaxRepos          int
	AllowPrivateRepos bool
}

// Merged preserves first-seen positions for checkout IDs. DefaultIndex is -1
// when neither a regular nor a wiki workspace override was requested.
type Merged struct {
	Ordered      []*Effective
	DefaultIndex int
}

// Merge runs after the compiler applies per-request app and path defaults.
// Resolve keeps the original declaration order for validation and trust checks.
func Merge(entries []*Entry) Merged {
	result := Merged{DefaultIndex: -1}
	byTarget := make(map[Target]*Effective)
	for _, cfg := range entries {
		if cfg == nil {
			continue
		}
		target := Target{Repository: cfg.Repository, Path: cfg.Path, Wiki: cfg.Wiki, Multi: cfg.Multi}
		if target.Path == "." {
			target.Path = ""
		}
		if target.Wiki {
			target.Repository = strings.TrimSuffix(target.Repository, ".wiki")
		}
		limit := DefaultMaxRepos
		if cfg.MaxRepos != nil {
			limit = *cfg.MaxRepos
		}
		private := cfg.AllowPrivateRepos != nil && *cfg.AllowPrivateRepos
		entry := byTarget[target]
		if entry == nil {
			if target.IsDefault() && !target.Multi && (!target.Wiki || result.DefaultIndex < 0) {
				result.DefaultIndex = len(result.Ordered)
			}
			entry = &Effective{
				Target: target, AllowedRepos: cfg.AllowedRepos, MaxRepos: limit,
				DataOnly: cfg.DataOnly, AllowPrivateRepos: private,
				Token: cfg.GitHubToken, GitHubApp: cfg.GitHubApp,
			}
			byTarget[target] = entry
			result.Ordered = append(result.Ordered, entry)
		} else {
			entry.DataOnly = entry.DataOnly && cfg.DataOnly
			entry.AllowPrivateRepos = entry.AllowPrivateRepos && private
			entry.MaxRepos = min(entry.MaxRepos, limit)
			if entry.Token == "" && entry.GitHubApp == nil {
				entry.Token = cfg.GitHubToken
				if entry.Token == "" {
					entry.GitHubApp = cfg.GitHubApp
				}
			}
		}
		entry.combine(cfg)
	}
	return result
}

func (e *Effective) combine(cfg *Entry) {
	if e.Ref == "" {
		e.Ref = cfg.Ref
	}
	if e.SafeOutputApp == nil {
		e.SafeOutputApp = cfg.SafeOutputGitHubApp
	}
	if e.DetectionToken == "" && e.DetectionApp == nil {
		e.DetectionToken, e.DetectionApp = cfg.DetectionGitHubToken, cfg.DetectionGitHubApp
	}
	if e.Submodules == "" {
		e.Submodules = cfg.Submodules
	}
	e.LFS = e.LFS || cfg.LFS
	e.Current = e.Current || cfg.Current
	e.CleanCreds = e.CleanCreds || cfg.CleanGitCredentials
	e.FetchDepth = deeperFetchDepth(e.FetchDepth, cfg.FetchDepth)
	if cfg.SparseCheckout != "" {
		e.SparsePatterns = mergePatterns(e.SparsePatterns, strings.Split(cfg.SparseCheckout, "\n"))
	}
	if len(cfg.Fetch) > 0 {
		e.FetchRefs = mergePatterns(e.FetchRefs, cfg.Fetch)
	}
}

func deeperFetchDepth(a, b *int) *int {
	// Zero requests full history; nil defers to the other declaration.
	if a == nil || (b != nil && *a != 0 && (*b == 0 || *b > *a)) {
		return b
	}
	return a
}

func mergePatterns(existing, patterns []string) []string {
	for _, pattern := range patterns {
		if trimmed := strings.TrimSpace(pattern); trimmed != "" {
			existing = append(existing, trimmed)
		}
	}
	return sliceutil.Deduplicate(existing)
}
