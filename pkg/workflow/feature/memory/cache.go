package memory

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

var cacheLog = logger.New("workflow:cache")

var validCacheScopes = []string{"workflow", "repo"}

// CacheConfig holds configuration for tools.cache-memory.
type CacheConfig struct {
	Caches []CacheEntry `yaml:"caches,omitempty"`

	implicitDefault bool
}

// DeclaredCacheEntries excludes the default enabled by a bare cache-memory
// key from authored cache checks.
func (c *CacheConfig) DeclaredCacheEntries() []CacheEntry {
	if c == nil || c.implicitDefault {
		return nil
	}
	return c.Caches
}

// CacheEntry represents a single cache-memory configuration.
type CacheEntry struct {
	ID                string            `yaml:"id"`
	Key               string            `yaml:"key,omitempty"`
	Description       string            `yaml:"description,omitempty"`
	RetentionDays     *int              `yaml:"retention-days,omitempty"`
	RestoreOnly       bool              `yaml:"restore-only,omitempty"`
	Scope             string            `yaml:"scope,omitempty"`
	AllowedExtensions []string          `yaml:"allowed-extensions,omitempty"`
	Validation        *ValidationConfig `yaml:"validation,omitempty"`
}

// DefaultCacheKey returns the default cache key for a given cache ID.
func DefaultCacheKey(cacheID string) string {
	if cacheID == "default" {
		return "memory-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}"
	}
	return fmt.Sprintf("memory-%s-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}", cacheID)
}

// DefaultCacheEntries returns the single default cache-memory entry.
func DefaultCacheEntries() []CacheEntry {
	return []CacheEntry{
		{
			ID:                "default",
			Key:               DefaultCacheKey("default"),
			AllowedExtensions: constants.DefaultAllowedMemoryExtensions,
		},
	}
}

// ValidateNoCacheKeyRunID rejects user-supplied cache keys that reference
// github.run_id because the compiler appends run_id automatically.
func ValidateNoCacheKeyRunID(key string) error {
	if slices.ContainsFunc(conditions.InterpolationReferences(key), func(pathParts []string) bool {
		return conditions.ReferenceHasPrefix(pathParts, []string{"github", "run_id"})
	}) {
		return newValidationError(
			"tools.cache-memory.key",
			key,
			"cache key must not reference github.run_id — every run would write to a unique cache slot, preventing cross-run cache restoration",
			"Remove github.run_id from the key. The compiler appends it automatically to the save key and generates a stable restore-keys prefix.\n\nExample:\n\ntools:\n  cache-memory:\n    key: my-data-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}\n    # ✓ compiler adds run_id to the save key; restore-keys prefix enables cross-run restoration",
		)
	}
	return nil
}

func validateNoDuplicateCacheIDs(caches []CacheEntry) error {
	cacheLog.Printf("Validating cache IDs: checking %d caches for duplicates", len(caches))
	err := validateNoDuplicateIDs(caches, func(c CacheEntry) string { return c.ID }, func(id string) error {
		cacheLog.Printf("Duplicate cache ID found: %s", id)
		return newValidationError(
			"sandbox.cache-memory",
			id,
			"duplicate cache-memory ID found - each cache must have a unique ID",
			"Change the cache ID to a unique value. Example:\n\nsandbox:\n  cache-memory:\n    - id: cache-1\n      size: 100MB\n    - id: cache-2  # Use unique IDs\n      size: 50MB",
		)
	})
	if err != nil {
		return err
	}
	cacheLog.Print("Cache ID validation passed: no duplicates found")
	return nil
}

func decodeCache(raw any) (*CacheConfig, error) {
	cacheLog.Print("Extracting cache-memory configuration")
	config := &CacheConfig{}
	if raw == nil {
		config.implicitDefault = true
		config.Caches = DefaultCacheEntries()
		return config, nil
	}
	if boolValue, ok := raw.(bool); ok {
		if boolValue {
			config.Caches = DefaultCacheEntries()
		}
		return config, nil
	}
	if cacheArray, ok := raw.([]any); ok {
		entries, err := parseCacheEntries(cacheArray)
		if err != nil {
			return nil, err
		}
		config.Caches = entries
		return config, nil
	}
	if configMap, ok := raw.(map[string]any); ok {
		entry, err := parseCacheEntry(configMap, "default")
		if err != nil {
			return nil, err
		}
		config.Caches = []CacheEntry{entry}
		return config, nil
	}
	return nil, nil
}

func parseCacheEntries(cacheArray []any) ([]CacheEntry, error) {
	cacheLog.Printf("Processing cache array with %d entries", len(cacheArray))
	entries := make([]CacheEntry, 0, len(cacheArray))
	for _, item := range cacheArray {
		cacheMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry, err := parseCacheEntry(cacheMap, "default")
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err := validateNoDuplicateCacheIDs(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func parseCacheEntry(cacheMap map[string]any, defaultID string) (CacheEntry, error) {
	cacheLog.Printf("Parsing cache-memory entry: defaultID=%s", defaultID)
	entry := CacheEntry{
		ID:  defaultID,
		Key: DefaultCacheKey(defaultID),
	}
	if err := parseCacheIdentity(cacheMap, defaultID, &entry); err != nil {
		return entry, err
	}
	if descStr, ok := cacheMap["description"].(string); ok {
		entry.Description = descStr
	}
	if err := parseCacheRetentionDays(cacheMap, &entry); err != nil {
		return entry, err
	}
	if restoreOnlyBool, ok := cacheMap["restore-only"].(bool); ok {
		entry.RestoreOnly = restoreOnlyBool
	}
	if err := parseCacheScope(cacheMap, &entry); err != nil {
		return entry, err
	}
	allowedExtensions, err := ParseAllowedExtensions(cacheMap)
	if err != nil {
		return entry, err
	}
	entry.AllowedExtensions = allowedExtensions
	validation, err := ParseValidationConfig(cacheMap, "tools.cache-memory.validation")
	if err != nil {
		return entry, err
	}
	entry.Validation = validation
	if len(entry.AllowedExtensions) == 0 {
		entry.AllowedExtensions = constants.DefaultAllowedMemoryExtensions
	}
	if err := ValidateSchemaTargets(entry.Validation, entry.AllowedExtensions, nil, "tools.cache-memory.validation"); err != nil {
		return entry, err
	}
	cacheLog.Printf("Parsed cache-memory entry: id=%s, scope=%s, restore-only=%v, retention-days=%v", entry.ID, entry.Scope, entry.RestoreOnly, entry.RetentionDays)
	return entry, nil
}

func parseCacheIdentity(cacheMap map[string]any, defaultID string, entry *CacheEntry) error {
	if idStr, ok := cacheMap["id"].(string); ok {
		if idStr != "default" && !IsValidCacheID(idStr) {
			return fmt.Errorf("invalid cache-memory id %q: must contain only letters, digits, underscores, or hyphens (1-64 characters)", idStr)
		}
		entry.ID = idStr
	}
	if entry.ID != defaultID {
		entry.Key = DefaultCacheKey(entry.ID)
	}
	keyStr, ok := cacheMap["key"].(string)
	if !ok {
		return nil
	}
	if err := ValidateNoCacheKeyRunID(keyStr); err != nil {
		return err
	}
	runIDSuffix := "-${{ github.run_id }}"
	if strings.HasSuffix(keyStr, runIDSuffix) {
		entry.Key = keyStr
	} else {
		entry.Key = keyStr + runIDSuffix
	}
	return nil
}

func parseCacheRetentionDays(cacheMap map[string]any, entry *CacheEntry) error {
	retentionDays, exists := cacheMap["retention-days"]
	if !exists {
		return nil
	}
	parsed, err := slicedecode.Int(retentionDays, "retention-days")
	if err != nil {
		return nil
	}
	entry.RetentionDays = &parsed
	return validationerror.ValidateIntRange(parsed, 1, 90, "retention-days")
}

func parseCacheScope(cacheMap map[string]any, entry *CacheEntry) error {
	if scopeStr, ok := cacheMap["scope"].(string); ok {
		entry.Scope = scopeStr
	}
	if entry.Scope == "" {
		entry.Scope = "workflow"
	}
	if slices.Contains(validCacheScopes, entry.Scope) {
		return nil
	}
	return fmt.Errorf("invalid cache-memory scope %q: must be one of %v", entry.Scope, validCacheScopes)
}
