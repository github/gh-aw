//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCacheMemoryEntry_InvalidID(t *testing.T) {

	tests := []struct {
		name string
		id   string
	}{
		{"path traversal nested", "../../etc"},
		{"forward slash", "cache/sub"},
		{"backslash", `cache\sub`},
		{"dot separator", "cache.mem"},
		{"space", "cache mem"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := map[string]any{
				"cache-memory": []any{
					map[string]any{
						"id": tt.id,
					},
				},
			}

			_, err := testDecodeCacheMemory(tools)
			require.Error(t, err, "Should reject invalid cache ID %q", tt.id)
			require.ErrorContains(t, err, "invalid cache-memory id", "Error message should identify the problem")
		})
	}
}

func TestCacheMemoryDirFor_ValidIDs(t *testing.T) {
	assert.Equal(t, "/tmp/gh-aw/cache-memory", cacheMemoryDirFor("default"))
	assert.Equal(t, "/tmp/gh-aw/cache-memory", cacheMemoryDirFor(""))
	assert.Equal(t, "/tmp/gh-aw/cache-memory-session", cacheMemoryDirFor("session"))
	assert.Equal(t, "/tmp/gh-aw/cache-memory-my-cache", cacheMemoryDirFor("my-cache"))
}

func TestCacheMemoryDirFor_InvalidIDPanics(t *testing.T) {
	assert.Panics(t, func() {
		cacheMemoryDirFor("../../etc")
	}, "Should panic for path-traversal cache ID")

	assert.Panics(t, func() {
		cacheMemoryDirFor("bad/id")
	}, "Should panic for slash-containing cache ID")
}
