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
type RepoMemoryConfig = memory.RepoConfig

// RepoMemoryEntry represents a single repo-memory configuration.
type RepoMemoryEntry = memory.RepoEntry

// RepoMemoryLedgerConfig enables the ledger projection for this memory.
type RepoMemoryLedgerConfig = memory.RepoLedgerConfig

// RepoMemoryLedgerCompactionConfig bounds deterministic ledger compaction.
type RepoMemoryLedgerCompactionConfig = memory.RepoLedgerCompactionConfig

// RepoMemoryToolConfig represents the configuration for repo-memory in tools.
type RepoMemoryToolConfig struct {
	// Can be boolean, object, or array - handled by pkg/workflow/feature/memory.
	Raw any `yaml:"-"`
}
