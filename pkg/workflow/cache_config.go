package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

var cacheLog = logger.New("workflow:cache")

// defaultCacheMemoryDir is the canonical runtime path for the default cache-memory.
// Backward-compatible: workflows that were compiled before multi-cache support was added
// continue to use this exact path.
const defaultCacheMemoryDir = "/tmp/gh-aw/cache-memory"

// cacheMemoryDirPrefix is the path prefix for non-default cache-memory directories.
// The full path is formed by appending the cache ID: cacheMemoryDirPrefix + cacheID.
const cacheMemoryDirPrefix = "/tmp/gh-aw/cache-memory-"

// cacheMemoryDirFor returns the canonical runtime directory for the given cache ID.
// Default cache → /tmp/gh-aw/cache-memory
// Named cache   → /tmp/gh-aw/cache-memory-{id}
//
// The returned path has no trailing slash. Callers that display the path as a directory
// (e.g. in LLM prompt context) should append "/" explicitly.
//
// An empty cacheID is treated the same as "default" as a safety net, though callers
// should always provide a non-empty ID.
//
// Non-default IDs must have already been validated by memory.IsValidCacheID before reaching
// this function. This function panics on invalid IDs as a defence-in-depth measure
// (the memory slice should have rejected them first).
func cacheMemoryDirFor(cacheID string) string {
	if cacheID == "default" || cacheID == "" {
		return defaultCacheMemoryDir
	}

	if !memory.IsValidCacheID(cacheID) {
		panic(fmt.Sprintf("cacheMemoryDirFor called with invalid cache ID %q; IDs must match [A-Za-z0-9_-]{1,64}", cacheID))
	}
	return cacheMemoryDirPrefix + cacheID
}

func cacheMemoryValidationStepID(cacheID string) string {
	return memoryValidationStepID("validate_cache_memory", cacheID)
}

func cacheHasValidationStep(cache CacheMemoryEntry) bool {
	return len(cache.AllowedExtensions) > 0 || cache.Validation != nil
}

// CacheMemoryConfig holds configuration for cache-memory functionality.
type CacheMemoryConfig = memory.CacheConfig

// CacheMemoryEntry represents a single cache-memory configuration.
type CacheMemoryEntry = memory.CacheEntry
