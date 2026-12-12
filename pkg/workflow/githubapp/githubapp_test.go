//go:build !integration

package githubapp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected *Config
	}{
		{
			name:     "nil map returns empty config",
			input:    nil,
			expected: &Config{},
		},
		{
			name: "full config with client-id and any slices/maps",
			input: map[string]any{
				"client-id":         "${{ vars.APP_CLIENT_ID }}",
				"private-key":       "${{ secrets.APP_PRIVATE_KEY }}",
				"ignore-if-missing": true,
				"owner":             "my-org",
				"repositories":      []any{"repo1", 42, "repo2"},
				"permissions": map[string]any{
					"issues":  "write",
					"invalid": 123,
				},
			},
			expected: &Config{
				AppID:           "${{ vars.APP_CLIENT_ID }}",
				PrivateKey:      "${{ secrets.APP_PRIVATE_KEY }}",
				IgnoreIfMissing: true,
				Owner:           "my-org",
				Repositories:    []string{"repo1", "repo2"},
				Permissions:     map[string]string{"issues": "write"},
			},
		},
		{
			name: "legacy app-id accepted when client-id absent",
			input: map[string]any{
				"app-id":      "${{ vars.LEGACY_APP_ID }}",
				"private-key": "${{ secrets.APP_PRIVATE_KEY }}",
			},
			expected: &Config{
				AppID:      "${{ vars.LEGACY_APP_ID }}",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
		},
		{
			name: "client-id takes precedence over app-id",
			input: map[string]any{
				"client-id":   "${{ vars.CLIENT_ID }}",
				"app-id":      "${{ vars.LEGACY_APP_ID }}",
				"private-key": "${{ secrets.APP_PRIVATE_KEY }}",
			},
			expected: &Config{
				AppID:      "${{ vars.CLIENT_ID }}",
				PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
			},
		},
		{
			name: "non-string client-id does not fall back to app-id",
			input: map[string]any{
				"client-id": 12345,
				"app-id":    "${{ vars.LEGACY_APP_ID }}",
			},
			expected: &Config{},
		},
		{
			name: "invalid field types are ignored",
			input: map[string]any{
				"client-id":         "${{ vars.APP_ID }}",
				"private-key":       123,
				"ignore-if-missing": "true",
				"owner":             false,
				"repositories":      "repo1",
				"permissions":       []string{"issues"},
			},
			expected: &Config{
				AppID: "${{ vars.APP_ID }}",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Parse(tt.input)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestParseClonesTypedCollections(t *testing.T) {
	repositories := []string{"gh-aw"}
	permissions := map[string]string{"members": "read"}

	app := Parse(map[string]any{
		"repositories": repositories,
		"permissions":  permissions,
	})
	require.NotNil(t, app)

	app.Repositories[0] = "other"
	app.Permissions["members"] = "write"

	assert.Equal(t, []string{"gh-aw"}, repositories)
	assert.Equal(t, map[string]string{"members": "read"}, permissions)
}

func TestShouldIgnoreMissingKey(t *testing.T) {
	var nilApp *Config
	assert.False(t, nilApp.ShouldIgnoreMissingKey())
	assert.False(t, (&Config{}).ShouldIgnoreMissingKey())
	assert.True(t, (&Config{IgnoreIfMissing: true}).ShouldIgnoreMissingKey())
}

func TestHasRequiredCredentials(t *testing.T) {
	var nilApp *Config
	assert.False(t, nilApp.HasRequiredCredentials())
	assert.False(t, (&Config{}).HasRequiredCredentials())
	assert.False(t, (&Config{AppID: "123"}).HasRequiredCredentials())
	assert.False(t, (&Config{PrivateKey: "key"}).HasRequiredCredentials())
	assert.False(t, (&Config{AppID: "   ", PrivateKey: "key"}).HasRequiredCredentials())
	assert.False(t, (&Config{AppID: "123", PrivateKey: "\t\n"}).HasRequiredCredentials())
	assert.True(t, (&Config{AppID: "123", PrivateKey: "key"}).HasRequiredCredentials())
}

func TestConfigJSONRoundTrip(t *testing.T) {
	original := &Config{
		AppID:           "client",
		PrivateKey:      "key",
		IgnoreIfMissing: true,
		Owner:           "octocat",
		Repositories:    []string{"repo-a"},
		Permissions:     map[string]string{"contents": "read"},
	}

	data, err := json.Marshal(original)
	require.NoError(t, err)
	assert.JSONEq(t, `{"client-id":"client","private-key":"key","ignore-if-missing":true,"owner":"octocat","repositories":["repo-a"],"permissions":{"contents":"read"}}`, string(data))

	var decoded Config
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, *original, decoded)
}

func TestDecode(t *testing.T) {
	t.Run("nil and typed-nil maps return nil without error", func(t *testing.T) {
		var nilAnyMap map[string]any
		var nilStringMap map[string]string

		for _, input := range []any{nil, nilAnyMap, nilStringMap} {
			got, err := Decode(input, "on.github-app")
			require.NoError(t, err)
			assert.Nil(t, got)
		}
	})

	t.Run("decodes map[string]any including partial credentials", func(t *testing.T) {
		got, err := Decode(map[string]any{
			"client-id": "${{ vars.APP_ID }}",
			"owner":     "octocat",
		}, "on.github-app")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, "${{ vars.APP_ID }}", got.AppID)
		assert.Equal(t, "octocat", got.Owner)
		assert.False(t, got.HasRequiredCredentials())
	})

	t.Run("decodes map[string]string", func(t *testing.T) {
		got, err := Decode(map[string]string{
			"app-id":      "${{ vars.APP_ID }}",
			"private-key": "${{ secrets.APP_KEY }}",
			"owner":       "octocat",
		}, "github-app")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, "${{ vars.APP_ID }}", got.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", got.PrivateKey)
		assert.Equal(t, "octocat", got.Owner)
		assert.True(t, got.HasRequiredCredentials())
	})

	t.Run("explicit empty map returns empty config", func(t *testing.T) {
		got, err := Decode(map[string]any{}, "checkout.github-app")
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.False(t, got.HasRequiredCredentials())
	})

	t.Run("rejects non-object types", func(t *testing.T) {
		for _, input := range []any{"app", 42, true, []any{"a"}} {
			got, err := Decode(input, "on.github-app")
			require.ErrorContains(t, err, "on.github-app must be an object")
			assert.Nil(t, got)
		}
	})
}

func TestClone(t *testing.T) {
	t.Run("nil receiver returns nil", func(t *testing.T) {
		var nilApp *Config
		assert.Nil(t, nilApp.Clone())
	})

	t.Run("deep-clones slices and maps without aliasing", func(t *testing.T) {
		original := &Config{
			AppID:           "client-id",
			PrivateKey:      "private-key",
			IgnoreIfMissing: true,
			Owner:           "octocat",
			Repositories:    []string{"repo-a", "repo-b"},
			Permissions:     map[string]string{"contents": "read", "issues": "write"},
		}

		cloned := original.Clone()
		require.NotNil(t, cloned)
		assert.Equal(t, original, cloned)
		assert.NotSame(t, original, cloned)

		cloned.AppID = "mutated-id"
		cloned.Repositories[0] = "mutated-repo"
		cloned.Permissions["contents"] = "write"
		cloned.Permissions["pull-requests"] = "read"

		assert.Equal(t, "client-id", original.AppID)
		assert.Equal(t, []string{"repo-a", "repo-b"}, original.Repositories)
		assert.Equal(t, map[string]string{"contents": "read", "issues": "write"}, original.Permissions)
	})

	t.Run("preserves nil collections", func(t *testing.T) {
		original := &Config{AppID: "client-id"}
		cloned := original.Clone()
		require.NotNil(t, cloned)
		assert.Nil(t, cloned.Repositories)
		assert.Nil(t, cloned.Permissions)
	})
}
