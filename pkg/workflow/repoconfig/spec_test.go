//go:build !integration

package repoconfig_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

// TestSpec_PublicAPI_LoadRepoConfig derives from the README contracts for the
// .github/workflows/aw.json location, missing-file defaults and in-memory Parse.
func TestSpec_PublicAPI_LoadRepoConfig(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	defaults, err := repoconfig.LoadRepoConfig(root)
	require.NoError(t, err, "a missing settings file should return defaults without an error")
	require.NotNil(t, defaults, "missing settings should return a usable default config")

	// SPEC_AMBIGUITY: The README does not enumerate default values or valid
	// setting keys, so compare loading paths without inventing setting values.
	data := []byte("{}")
	parsed, err := repoconfig.Parse(data)
	require.NoError(t, err, "an empty settings object should parse")
	require.NotNil(t, parsed, "Parse should return a config for an empty settings object")
	assert.Equal(t, defaults, parsed, "empty settings should agree with missing-file defaults")

	directory := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(directory, 0o755), "the documented settings directory should be created")
	require.NoError(t, os.WriteFile(filepath.Join(directory, "aw.json"), data, 0o600),
		"the documented settings file should be created")
	loaded, err := repoconfig.LoadRepoConfig(root)
	require.NoError(t, err, "loading the documented settings file should succeed")
	assert.Equal(t, parsed, loaded, "file loading and in-memory parsing should accept the same JSON")

	require.NoError(t, os.WriteFile(filepath.Join(directory, "aw.json"), []byte("{"), 0o600),
		"the malformed JSON fixture should replace the settings file")
	_, err = repoconfig.LoadRepoConfig(root)
	assert.Error(t, err, "LoadRepoConfig should read and reject malformed JSON at the documented path")
	// SPEC_AMBIGUITY: The README does not define unsupported filesystem errors
	// or a portable fixture that distinguishes them from other I/O errors.
}

// TestSpec_PublicAPI_Parse derives from the README contract that Parse accepts
// JSON in memory, rather than bypassing validation through json.Unmarshal.
func TestSpec_PublicAPI_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data string
	}{
		{name: "truncated object", data: "{"},
		{name: "non-JSON text", data: "repository settings"},
		{name: "unterminated string", data: `{"value":"unfinished}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := repoconfig.Parse([]byte(tt.data))
			assert.Error(t, err, "Parse should reject malformed JSON for %s", tt.name)
		})
	}
	// SPEC_AMBIGUITY: Validation order is documented, but the version-range
	// key, work-queue schema and invalid setting examples are not specified.
	// SPEC_AMBIGUITY: The README states json.Unmarshal skips validation without
	// documenting a syntactically valid config rejected by Parse.
}

// TestSpec_PublicAPI_LoadForVersion derives from the README entry point used
// at CLI startup; no configured range should preserve missing-file defaults.
func TestSpec_PublicAPI_LoadForVersion(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	defaults, err := repoconfig.LoadRepoConfig(root)
	require.NoError(t, err, "missing-file defaults should load")
	tests := []struct {
		name    string
		version string
	}{
		{name: "first release", version: "1.0.0"},
		{name: "later release", version: "2.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			loaded, err := repoconfig.LoadForVersion(root, tt.version)
			require.NoError(t, err, "without a configured range, startup should accept %s", tt.version)
			assert.Equal(t, defaults, loaded, "version-aware loading should preserve missing-file defaults")
		})
	}
	// SPEC_AMBIGUITY: The README does not specify the range key, grammar or
	// boundary behavior needed to test configured version rejection.
}
