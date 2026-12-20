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

// Merge uses the entries as they stand after compile-local defaults.
func (r Resolved) Merge() Merged { return Merge(r.Entries) }

// Default returns the selected workspace override, not necessarily the current checkout.
func (m Merged) Default() *Effective {
	if m.DefaultIndex < 0 || m.DefaultIndex >= len(m.Ordered) {
		return nil
	}
	return m.Ordered[m.DefaultIndex]
}

// Workspace distinguishes an explicit current checkout at root from no selection.
type Workspace struct {
	HasCurrent        bool
	CurrentPath       string
	CurrentRepository string
	RootRepository    string
	HasExternalRoot   bool
}

// Workspace reports the first current selection and the last external root in step order.
func (m Merged) Workspace() Workspace {
	w := Workspace{RootRepository: "${{ github.repository }}"}
	if override := m.Default(); override != nil && override.Wiki {
		w.RootRepository = override.RepositoryName()
	}
	for _, entry := range m.Ordered {
		if entry.Repository != "" && entry.Path == "" {
			w.RootRepository = entry.RepositoryName()
			w.HasExternalRoot = true
		}
		if entry.Current && !w.HasCurrent {
			w.HasCurrent = true
			w.CurrentRepository = entry.RepositoryName()
			w.CurrentPath = strings.TrimSpace(strings.TrimPrefix(entry.Path, "./"))
			if w.CurrentPath == "." {
				w.CurrentPath = ""
			}
		}
	}
	return w
}

// RepositoryName preserves an implicit workflow repository except when naming its wiki.
func (t Target) RepositoryName() string {
	if !t.Wiki || strings.HasSuffix(t.Repository, ".wiki") {
		return t.Repository
	}
	if t.Repository == "" {
		return "${{ github.repository }}.wiki"
	}
	return t.Repository + ".wiki"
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
