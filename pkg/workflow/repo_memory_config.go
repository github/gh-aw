// This file provides repository memory compatibility structures.
//
// Decoding, defaults, and validation live in pkg/workflow/feature/memory.
// See repo_memory_validation.go for runtime isolation and warning helpers.

package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

var repoMemoryLog = logger.New("workflow:repo_memory")

const (
	// defaultRepoMemoryMaxFileSize is the default maximum file size in bytes (100KB).
	defaultRepoMemoryMaxFileSize = memory.DefaultRepoMaxFileSize
	// defaultRepoMemoryMaxPatchSize is the default maximum total patch size in bytes (10KB).
	defaultRepoMemoryMaxPatchSize = memory.DefaultRepoMaxPatchSize
	// maxRepoMemoryPatchSize is the maximum allowed value for max-patch-size (1MB).
	maxRepoMemoryPatchSize = memory.MaxRepoPatchSize
)

// RepoMemoryConfig holds configuration for repo-memory functionality.
type RepoMemoryConfig struct {
	BranchPrefix string            `yaml:"branch-prefix,omitempty"` // branch prefix (default: "memory")
	Memories     []RepoMemoryEntry `yaml:"memories,omitempty"`      // repo-memory configurations
}

// RepoMemoryEntry represents a single repo-memory configuration.
type RepoMemoryEntry struct {
	ID                string                  `yaml:"id"`                           // memory identifier (required for array notation)
	TargetRepo        string                  `yaml:"target-repo,omitempty"`        // target repository (default: current repo)
	GitHubApp         *GitHubAppConfig        `yaml:"github-app,omitempty"`         // optional app credentials for memory storage
	GitHubAppRead     *GitHubAppConfig        `yaml:"github-app-read,omitempty"`    // optional app override for memory reads
	GitHubAppWrite    *GitHubAppConfig        `yaml:"github-app-write,omitempty"`   // optional app override for memory writes
	BranchName        string                  `yaml:"branch-name,omitempty"`        // branch name (default: memory/{memory-id})
	FileGlob          []string                `yaml:"file-glob,omitempty"`          // file glob patterns for allowed files
	MaxFileSize       int                     `yaml:"max-file-size,omitempty"`      // maximum size per file in bytes (default: 100KB)
	MaxFileCount      int                     `yaml:"max-file-count,omitempty"`     // maximum file count per commit (default: 100)
	MaxPatchSize      int                     `yaml:"max-patch-size,omitempty"`     // maximum total patch size in bytes (default: 10KB, max: 1MB)
	Description       string                  `yaml:"description,omitempty"`        // optional description for this memory
	CreateOrphan      bool                    `yaml:"create-orphan,omitempty"`      // create orphaned branch if missing (default: true)
	AllowedExtensions []string                `yaml:"allowed-extensions,omitempty"` // allowed file extensions (default: [".json", ".jsonl", ".txt", ".md", ".csv"])
	Wiki              bool                    `yaml:"wiki,omitempty"`               // use the GitHub Wiki git repository instead of the regular repo
	FormatJSON        bool                    `yaml:"format-json,omitempty"`        // pretty-print all .json files before committing (default: false)
	Validation        *MemoryValidationConfig `yaml:"validation,omitempty"`         // optional custom JavaScript validation hook
	Ledger            *RepoMemoryLedgerConfig `yaml:"ledger,omitempty"`             // optional ledger projection
}

// RepoMemoryLedgerConfig enables the ledger projection for this memory.
type RepoMemoryLedgerConfig = memory.RepoLedgerConfig

// RepoMemoryLedgerCompactionConfig bounds deterministic ledger compaction.
type RepoMemoryLedgerCompactionConfig = memory.RepoLedgerCompactionConfig

// RepoMemoryToolConfig represents the configuration for repo-memory in tools.
type RepoMemoryToolConfig struct {
	// Can be boolean, object, or array - handled by pkg/workflow/feature/memory.
	Raw any `yaml:"-"`
}

func (config *RepoMemoryConfig) ledgerEntry() *RepoMemoryEntry {
	if config == nil {
		return nil
	}
	for _, entry := range config.Memories {
		if entry.Ledger != nil {
			cp := entry
			return &cp
		}
	}
	return nil
}
