// Package memory owns decoding, defaults, validation, and dry-run rules for
// the five persistent agent storage tools under tools: cache-memory,
// drive-memory, comment-memory, repo-memory, and ledger.
package memory

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/validationerror"
)

const (
	// CacheFieldName is the tools key for cache-memory configuration.
	CacheFieldName = "cache-memory"
	// DriveFieldName is the tools key for drive-memory configuration.
	DriveFieldName = "drive-memory"
	// CommentFieldName is the tools key for comment-memory configuration.
	CommentFieldName = "comment-memory"
	// RepoFieldName is the tools key for repo-memory configuration.
	RepoFieldName = "repo-memory"
	// LedgerFieldName is the tools key for standalone ledger configuration.
	LedgerFieldName = "ledger"

	// RoutingHistoryBranchRoot is reserved for adaptive routing histories; no
	// repo-memory entry may target it so the agent cannot edit its own record.
	RoutingHistoryBranchRoot = "memory/adaptive-routing"
	// RoutingHistoryBranchPrefix is the prefix of per-workflow adaptive routing
	// history branches.
	RoutingHistoryBranchPrefix = RoutingHistoryBranchRoot + "/"
)

// Section carries only the five memory and ledger subsections extracted from a
// workflow's merged tools map. Has* flags distinguish explicit null entries
// (such as `cache-memory:` with no value, which enables defaults) from omitted
// keys.
type Section struct {
	CacheMemory      any
	HasCacheMemory   bool
	DriveMemory      any
	HasDriveMemory   bool
	CommentMemory    any
	HasCommentMemory bool
	RepoMemory       any
	HasRepoMemory    bool
	Ledger           any
	HasLedger        bool
}

// Config holds decoded or resolved settings for all five persistent storage
// tools. Its zero value represents no storage tools configured.
type Config struct {
	Cache   *CacheConfig
	Drive   *DriveConfig
	Comment *CommentConfig
	Repo    *RepoConfig
	Ledger  *LedgerToolConfig
}

// ResolveOptions supplies workflow-level facts needed to compute defaults and
// validate cross-storage rules.
type ResolveOptions struct {
	WorkflowID string
}

// ValidationError is a structured validation error produced by the memory slice.
// It embeds validationerror.Payload so compiler adapters can preserve
// *WorkflowValidationError compatibility and YAML field position lookup.
type ValidationError struct {
	validationerror.Payload
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	return validationerror.Format(fmt.Sprintf("Validation failed for field '%s'", e.Field), e.Payload, true)
}

func newValidationError(field, value, reason, suggestion string) *ValidationError {
	return &ValidationError{
		Payload: validationerror.Payload{
			Field:      field,
			Value:      value,
			Reason:     reason,
			Suggestion: suggestion,
		},
	}
}

// Decode decodes cache-memory, drive-memory, comment-memory, repo-memory, and
// ledger from the five tool subsections in section.
func Decode(section Section) (Config, error) {
	if section.HasRepoMemory && ContainsLegacyRepoMemoryLedger(section.RepoMemory) {
		return Config{}, errors.New("tools.repo-memory.ledger is no longer supported; migrate to tools.ledger")
	}

	var cfg Config
	if section.HasCacheMemory {
		cacheCfg, err := decodeCache(section.CacheMemory)
		if err != nil {
			return Config{}, err
		}
		cfg.Cache = cacheCfg
	}
	if section.HasDriveMemory {
		driveCfg, err := decodeDrive(section.DriveMemory)
		if err != nil {
			return Config{}, err
		}
		cfg.Drive = driveCfg
	}
	if section.HasCommentMemory {
		commentCfg, err := decodeComment(section.CommentMemory)
		if err != nil {
			return Config{}, err
		}
		cfg.Comment = commentCfg
	}
	if section.HasRepoMemory {
		repoCfg, err := decodeRepo(section.RepoMemory)
		if err != nil {
			return Config{}, err
		}
		cfg.Repo = repoCfg
	}
	if section.HasLedger {
		ledgerCfg, err := DecodeLedger(section.Ledger)
		if err != nil {
			return Config{}, err
		}
		cfg.Ledger = ledgerCfg
	}
	return cfg, nil
}

// Resolve applies workflow-ID-derived repo-memory defaults, validates branch
// naming and reserved namespaces, and enforces ledger-to-comment-memory rules.
func Resolve(cfg Config, opts ResolveOptions) (Config, error) {
	resolved := cfg

	if cfg.Repo != nil {
		repo, err := resolveRepo(cfg.Repo, opts.WorkflowID)
		if err != nil {
			return Config{}, err
		}
		resolved.Repo = repo
	}

	if resolved.Ledger.HasCommentStorage() {
		comment, err := resolveCommentBackedLedger(resolved.Comment)
		if err != nil {
			return Config{}, err
		}
		resolved.Comment = comment
	}

	return resolved, nil
}

func resolveCommentBackedLedger(comment *CommentConfig) (*CommentConfig, error) {
	if comment == nil {
		return nil, errors.New("tools.ledger storage: comment-memory requires tools.comment-memory")
	}
	cloned := comment.Clone()
	target := cloned.Target
	if target != "" && target != "triggering" && target != "*" {
		number, err := strconv.Atoi(target)
		if err != nil || number <= 0 {
			return nil, fmt.Errorf("tools.comment-memory.target value %q is not supported for comment-backed ledgers. Expected triggering, '*', or a literal positive issue/PR number. Example:\ntools:\n  comment-memory:\n    target: 42", target)
		}
		cloned.Target = strconv.Itoa(number)
	}
	if strings.Contains(cloned.TargetRepoSlug, "${{") {
		return nil, fmt.Errorf("tools.comment-memory.target-repo value %q uses an expression. Expected a literal owner/repo for comment-backed ledgers. Example:\ntools:\n  comment-memory:\n    target-repo: github/gh-aw", cloned.TargetRepoSlug)
	}
	return cloned, nil
}

// DryRun returns a copy of c with cache-memory and drive-memory entries set to
// restore-only so dry runs do not write to persistent caches or drives.
func (c Config) DryRun() Config {
	if c.Cache != nil {
		cache := *c.Cache
		cache.Caches = sliceutil.Map(cache.Caches, func(entry CacheEntry) CacheEntry {
			entry.RestoreOnly = true
			return entry
		})
		c.Cache = &cache
	}
	if c.Drive != nil {
		drive := *c.Drive
		drive.Drives = sliceutil.Map(drive.Drives, func(entry DriveEntry) DriveEntry {
			entry.RestoreOnly = true
			return entry
		})
		c.Drive = &drive
	}
	return c
}
