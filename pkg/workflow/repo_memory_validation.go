// This file provides validation for repo-memory configuration.
//
// # Repo Memory Validation
//
// This file validates that repo-memory entries have unique IDs and that
// branch prefix configuration meets naming requirements.
//
// # Validation Functions
//
//   - validateBranchPrefix() - Validates branch prefix length, format, and reserved names
//   - validateNoDuplicateMemoryIDs() - Ensures each memory entry has a unique ID
//   - validateFileGlobPatterns() - Validates file-glob patterns for unsupported forms
//
// # When to Add Validation Here
//
// Add validation to this file when:
//   - Adding new repo-memory configuration constraints
//   - Adding new branch naming rules

package workflow

import (
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var repoMemoryLedgerSchemaPathPattern = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)
var repoMemoryLedgerIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
var repoMemoryBranchNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+/.+`)

func validateRepoMemoryBranchName(entry RepoMemoryEntry) error {
	if strings.Contains(entry.BranchName, "${{") {
		return nil // Resolved names are validated by push_repo_memory.cjs.
	}
	switch entry.BranchName {
	case "master", "main", "gh-pages":
		if entry.Wiki || strings.HasSuffix(entry.TargetRepo, ".wiki") || strings.Contains(entry.TargetRepo, "${{") {
			return nil
		}
		return NewValidationError("tools.repo-memory.branch-name", entry.BranchName,
			"bare branch names master, main, and gh-pages are only valid for wiki repositories",
			"Use a namespaced branch, for example branch-name: memory/default, or set wiki: true for wiki storage.")
	}
	if !repoMemoryBranchNamePattern.MatchString(entry.BranchName) {
		return NewValidationError("tools.repo-memory.branch-name", entry.BranchName,
			"branch name must be namespaced with an alphanumeric, hyphen, or underscore prefix and a nonempty suffix",
			"Use a namespaced branch, for example branch-name: memory/default. Bare master, main, and gh-pages are allowed only for wiki repositories.")
	}
	return nil
}

const (
	maxRepoMemoryLedgerShards      = 1024
	defaultRepoMemoryLedgerSegment = defaultRepoMemoryMaxFileSize / 1024
	defaultRepoMemoryLedgerRecord  = 32
	defaultRepoMemoryLedgerPatch   = defaultRepoMemoryMaxPatchSize / 1024
	defaultRepoMemoryLedgerCompact = 32
	maxRepoMemoryLedgerSegmentKB   = 10 * 1024
	maxRepoMemoryLedgerRecordKB    = 32
	maxRepoMemoryLedgerPatchKB     = maxRepoMemoryPatchSize / 1024
)

func parseRepoMemoryLedgerConfig(raw any) (*RepoMemoryLedgerConfig, error) {
	if raw == nil {
		return &RepoMemoryLedgerConfig{}, nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.repo-memory.ledger must be an object (use ledger: {} to enable defaults)")
	}
	config := &RepoMemoryLedgerConfig{}
	for key, value := range fields {
		if key == "compaction" {
			compaction, err := parseRepoMemoryLedgerCompaction(value)
			if err != nil {
				return nil, err
			}
			config.Compaction = compaction
			continue
		}
		if key == "max-shards" {
			maxShards, ok := value.(int)
			if !ok || maxShards < 1 || maxShards > maxRepoMemoryLedgerShards {
				return nil, fmt.Errorf("tools.repo-memory.ledger.max-shards must be between 1 and %d, got %v", maxRepoMemoryLedgerShards, value)
			}
			config.MaxShards = maxShards
			continue
		}
		if handled, err := applyRepoMemoryLedgerLimit(config, key, value); err != nil {
			return nil, err
		} else if handled {
			continue
		}
		if key != "schema" {
			return nil, fmt.Errorf("tools.repo-memory.ledger has unknown property %q (only schema, max-shards, max-segment-kb, max-record-kb, max-patch-kb, and compaction are supported)", key)
		}
		schema, ok := value.(string)
		if !ok {
			return nil, errors.New("tools.repo-memory.ledger.schema must be a repository-relative path")
		}
		if err := validateRepoMemoryLedgerSchemaPath(schema); err != nil {
			return nil, err
		}
		config.Schema = schema
	}
	maxSegmentKB := config.MaxSegmentKB
	if maxSegmentKB == 0 {
		maxSegmentKB = defaultRepoMemoryLedgerSegment
	}
	maxRecordKB := config.MaxRecordKB
	if maxRecordKB == 0 {
		maxRecordKB = defaultRepoMemoryLedgerRecord
	}
	if maxRecordKB > maxSegmentKB {
		return nil, errors.New("tools.repo-memory.ledger.max-record-kb cannot exceed max-segment-kb")
	}
	return config, nil
}

func parseRepoMemoryLedgerCompaction(raw any) (*RepoMemoryLedgerCompactionConfig, error) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.repo-memory.ledger.compaction must be an object")
	}
	config := &RepoMemoryLedgerCompactionConfig{
		MinSegments: defaultRepoMemoryLedgerCompact,
		MaxSegments: defaultRepoMemoryLedgerCompact,
	}
	for key, value := range fields {
		if key != "min-segments" && key != "max-segments" {
			return nil, fmt.Errorf("tools.repo-memory.ledger.compaction has unknown property %q (only min-segments and max-segments are supported)", key)
		}
		parsed, ok := parseLedgerCompactionBound(value)
		if !ok {
			return nil, fmt.Errorf("tools.repo-memory.ledger.compaction.%s must be an integer between 2 and %d", key, maxRepoMemoryLedgerShards)
		}
		switch key {
		case "min-segments":
			config.MinSegments = parsed
		case "max-segments":
			config.MaxSegments = parsed
		}
	}
	if config.MaxSegments < config.MinSegments {
		return nil, errors.New("tools.repo-memory.ledger.compaction.max-segments cannot be smaller than min-segments")
	}
	return config, nil
}

func parseLedgerCompactionBound(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, number >= 2 && number <= maxRepoMemoryLedgerShards
	case int64:
		if number < 2 || number > maxRepoMemoryLedgerShards {
			return 0, false
		}
		return int(number), true
	case uint64:
		if number < 2 || number > maxRepoMemoryLedgerShards {
			return 0, false
		}
		return int(number), true
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) ||
			number < 2 || number > maxRepoMemoryLedgerShards {
			return 0, false
		}
		return int(number), true
	default:
		return 0, false
	}
}

func applyRepoMemoryLedgerLimit(config *RepoMemoryLedgerConfig, key string, raw any) (bool, error) {
	limits := map[string]struct {
		target *int
		max    int
	}{
		"max-segment-kb": {&config.MaxSegmentKB, maxRepoMemoryLedgerSegmentKB},
		"max-record-kb":  {&config.MaxRecordKB, maxRepoMemoryLedgerRecordKB},
		"max-patch-kb":   {&config.MaxPatchKB, maxRepoMemoryLedgerPatchKB},
	}
	limit, ok := limits[key]
	if !ok {
		return false, nil
	}
	value, ok := raw.(int)
	if !ok || value < 1 || value > limit.max {
		return true, fmt.Errorf("tools.repo-memory.ledger.%s must be between 1 and %d, got %v", key, limit.max, raw)
	}
	*limit.target = value
	return true, nil
}

func validateRepoMemoryLedgerSchemaPath(schema string) error {
	if schema == "" || !repoMemoryLedgerSchemaPathPattern.MatchString(schema) ||
		strings.HasPrefix(schema, "/") || path.Clean(schema) != schema ||
		schema == "." || schema == ".." || strings.HasPrefix(schema, "../") {
		return fmt.Errorf("tools.repo-memory.ledger.schema must be a repository-relative path without traversal or expressions, got %q", schema)
	}
	return nil
}

func validateRepoMemoryLedgerIsolation(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.RepoMemoryConfig == nil {
		return nil
	}
	memory := workflowData.RepoMemoryConfig.ledgerEntry()
	if memory == nil {
		return nil
	}
	if !isCloudHypervisorRuntime(workflowData) {
		return errors.New("tools.repo-memory.ledger requires sandbox.agent.runtime: cloud-hypervisor so AWF can deny the agent write access to ledger storage")
	}
	if workflowData.SandboxConfig == nil || workflowData.SandboxConfig.Agent == nil ||
		workflowData.SandboxConfig.Agent.Config == nil || workflowData.SandboxConfig.Agent.Config.Filesystem == nil {
		return nil
	}
	ledgerPath := path.Join(constants.TmpRepoMemoryDir, memory.ID, "ledger")
	for _, allowed := range workflowData.SandboxConfig.Agent.Config.Filesystem.AllowWrite {
		allowedPath := path.Clean(allowed)
		if pathContains(ledgerPath, allowedPath) || pathContains(allowedPath, ledgerPath) {
			return fmt.Errorf("sandbox.agent.config.filesystem.allowWrite path %q overlaps repo-memory ledger storage; keep ledger/shards read-only and write records through ledger MCP tools", allowed)
		}
	}
	return nil
}

func pathContains(child, parent string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

func repoMemoryLedgerLimitWarnings(config *RepoMemoryConfig) []string {
	memory := config.ledgerEntry()
	if memory == nil {
		return nil
	}
	maxFileSize := memory.MaxFileSize
	if maxFileSize <= 0 {
		maxFileSize = defaultRepoMemoryMaxFileSize
	}
	maxPatchSize := memory.MaxPatchSize
	if maxPatchSize <= 0 {
		maxPatchSize = defaultRepoMemoryMaxPatchSize
	}
	maxSegmentKB := memory.Ledger.MaxSegmentKB
	if maxSegmentKB <= 0 {
		maxSegmentKB = defaultRepoMemoryLedgerSegment
	}
	maxRecordKB := memory.Ledger.MaxRecordKB
	if maxRecordKB <= 0 {
		maxRecordKB = defaultRepoMemoryLedgerRecord
	}
	maxPatchKB := memory.Ledger.MaxPatchKB
	if maxPatchKB <= 0 {
		maxPatchKB = defaultRepoMemoryLedgerPatch
	}

	var warnings []string
	if maxSegmentKB*1024 > maxFileSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-segment-kb (%d KiB) exceeds repo-memory max-file-size (%d bytes); larger ledger segments may not persist", maxSegmentKB, maxFileSize))
	}
	if maxRecordKB*1024 > maxFileSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-record-kb (%d KiB) exceeds repo-memory max-file-size (%d bytes); larger ledger records may not persist", maxRecordKB, maxFileSize))
	}
	if maxPatchKB*1024 > maxPatchSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-patch-kb (%d KiB) exceeds repo-memory max-patch-size (%d bytes); the persistence job may reject larger patches", maxPatchKB, maxPatchSize))
	}
	return warnings
}

var repoMemValidationLog = logger.New("workflow:repo_memory_validation")

// validateBranchPrefix validates that the branch prefix meets requirements
func validateBranchPrefix(prefix string) error {
	if prefix == "" {
		return nil // Empty means use default
	}

	repoMemValidationLog.Printf("Validating branch prefix: %q", prefix)

	// Check length (4-32 characters)
	if len(prefix) < 4 {
		return fmt.Errorf("branch-prefix must be at least 4 characters long, got %d. Example: branch-prefix: my-bot", len(prefix))
	}
	if len(prefix) > 32 {
		return fmt.Errorf("branch-prefix must be at most 32 characters long, got %d. Example: branch-prefix: my-bot", len(prefix))
	}

	// Check for alphanumeric and branch-friendly characters (alphanumeric, hyphens, underscores)
	// Use pre-compiled regex from package level for performance
	if !branchPrefixValidPattern.MatchString(prefix) {
		return fmt.Errorf("branch-prefix must contain only alphanumeric characters, hyphens, and underscores, got '%s'. Example: branch-prefix: my-bot", prefix)
	}

	// Cannot be "copilot"
	if strings.EqualFold(prefix, "copilot") {
		return errors.New("branch-prefix cannot be 'copilot' (reserved). Example: branch-prefix: my-bot")
	}

	repoMemValidationLog.Printf("Branch prefix %q passed validation", prefix)
	return nil
}

// validateNoDuplicateMemoryIDs checks for duplicate memory IDs and returns an error if found.
// Uses the generic validateNoDuplicateIDs helper for consistent duplicate detection.
func validateNoDuplicateMemoryIDs(memories []RepoMemoryEntry) error {
	repoMemValidationLog.Printf("Validating %d memory entries for duplicate IDs", len(memories))
	return validateNoDuplicateIDs(memories, func(m RepoMemoryEntry) string { return m.ID }, func(id string) error {
		return fmt.Errorf("duplicate memory ID found: '%s'. Each memory must have a unique ID. Example: id: my-memory", id)
	})
}

// validateFileGlobPatterns validates file-glob patterns for a repo-memory entry.
//
// Patterns are evaluated against the full relative path from the artifact root.
// Slashless patterns such as "*.json" match only files at the artifact root (depth 0),
// since a single "*" does not cross "/"; use "**/*.json" to also match nested files.
// Patterns containing "/" match against the full relative path from the artifact root.
//
// Rejected patterns:
//   - Patterns starting with "/" — absolute paths are not supported.
func validateFileGlobPatterns(patterns []string) error {
	for _, pat := range patterns {
		repoMemValidationLog.Printf("Validating file-glob pattern: %q", pat)
		if strings.HasPrefix(pat, "/") {
			return fmt.Errorf("file-glob pattern %q is not supported: patterns must not start with '/' (absolute paths are not allowed). Example: file-glob: [\"*.json\", \"*.md\"]", pat)
		}
	}
	return nil
}
