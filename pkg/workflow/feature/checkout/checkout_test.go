//go:build !integration

package checkout

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Run("nil section returns zero config", func(t *testing.T) {
		cfg, err := Decode(nil)
		require.NoError(t, err)
		assert.Equal(t, Config{}, cfg)
	})

	t.Run("false disables checkout", func(t *testing.T) {
		cfg, err := Decode(false)
		require.NoError(t, err)
		assert.True(t, cfg.Present)
		assert.True(t, cfg.Disabled)
		assert.Empty(t, cfg.Entries)
	})

	t.Run("true is rejected", func(t *testing.T) {
		_, err := Decode(true)
		require.ErrorContains(t, err, "checkout must be an object or an array of objects")
	})

	t.Run("single object decodes fields and github-app", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"repository":  "owner/repo",
			"ref":         "main",
			"path":        ".",
			"fetch-depth": 0,
			"github-app": map[string]any{
				"client-id":   "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
			},
		})
		require.NoError(t, err)
		assert.True(t, cfg.Present)
		assert.False(t, cfg.Disabled)
		require.Len(t, cfg.Entries, 1)
		entry := cfg.Entries[0]
		assert.Equal(t, "owner/repo", entry.Repository)
		assert.Equal(t, "main", entry.Ref)
		assert.Empty(t, entry.Path)
		assert.True(t, entry.PathExplicit)
		require.NotNil(t, entry.FetchDepth)
		assert.Equal(t, 0, *entry.FetchDepth)
		require.NotNil(t, entry.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", entry.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", entry.GitHubApp.PrivateKey)
	})

	t.Run("array of objects preserves order", func(t *testing.T) {
		cfg, err := Decode([]any{
			map[string]any{"repository": "owner/one", "path": "one", "current": true},
			map[string]any{"repository": "owner/two", "path": "two"},
		})
		require.NoError(t, err)
		assert.True(t, cfg.Present)
		require.Len(t, cfg.Entries, 2)
		assert.Equal(t, "owner/one", cfg.Entries[0].Repository)
		assert.True(t, cfg.Entries[0].Current)
		assert.Equal(t, "owner/two", cfg.Entries[1].Repository)
	})

	t.Run("rejects multiple distinct current targets", func(t *testing.T) {
		_, err := Decode([]any{
			map[string]any{"repository": "owner/one", "current": true},
			map[string]any{"repository": "owner/two", "current": true},
		})
		require.ErrorContains(t, err, "only one checkout target may have current: true")
	})

	t.Run("rejects mutually exclusive github-token and github-app", func(t *testing.T) {
		_, err := Decode(map[string]any{
			"github-token": "${{ secrets.MY_TOKEN }}",
			"github-app": map[string]any{
				"client-id":   "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
			},
		})
		require.ErrorContains(t, err, "github-token and github-app are mutually exclusive")
	})

	t.Run("rejects path escaping workspace", func(t *testing.T) {
		_, err := Decode(map[string]any{"path": "../outside"})
		require.ErrorContains(t, err, "checkout.path must not contain \"..\" segments")
	})

	t.Run("rejects fractional and out-of-range fetch-depth values", func(t *testing.T) {
		for _, value := range []any{1.5, ^uint64(0), float64(1 << 54), math.NaN()} {
			_, err := Decode(map[string]any{"fetch-depth": value})
			require.ErrorContains(t, err, "checkout.fetch-depth must be an integer")
		}
	})
}

func TestResolve(t *testing.T) {
	t.Run("main entries precede imported entries in order", func(t *testing.T) {
		mainCfg, err := Decode(map[string]any{"repository": "org/main", "ref": "feature", "path": "target"})
		require.NoError(t, err)
		imp1, err := Decode(map[string]any{"repository": "org/main", "ref": "main", "path": "target"})
		require.NoError(t, err)
		imp2, err := Decode(map[string]any{"repository": "org/second", "path": "second"})
		require.NoError(t, err)

		resolved := Resolve(mainCfg, []Config{imp1, imp2}, Options{})
		assert.False(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
		assert.False(t, resolved.SkipDefault)
		assert.False(t, resolved.WarnSkipDefaultWithoutCheckouts)
		require.Len(t, resolved.Entries, 3)
		assert.Equal(t, "feature", resolved.Entries[0].Ref)
		assert.Equal(t, "main", resolved.Entries[1].Ref)
		assert.Equal(t, "org/second", resolved.Entries[2].Repository)
	})

	t.Run("explicit main checkout false disables all checkouts including imports", func(t *testing.T) {
		mainCfg, err := Decode(false)
		require.NoError(t, err)
		impCfg, err := Decode(map[string]any{"repository": "org/imported", "path": "imported"})
		require.NoError(t, err)

		resolved := Resolve(mainCfg, []Config{impCfg}, Options{ContentsIsNone: true})
		assert.True(t, resolved.Disabled)
		assert.True(t, resolved.ExplicitlyDisabled)
		assert.True(t, resolved.SkipDefault)
		assert.False(t, resolved.WarnSkipDefaultWithoutCheckouts)
		assert.Empty(t, resolved.Entries)
	})

	t.Run("imported checkout false does not disable checkout", func(t *testing.T) {
		impDisabled, err := Decode(false)
		require.NoError(t, err)
		impEnabled, err := Decode(map[string]any{"repository": "org/imported", "path": "imported"})
		require.NoError(t, err)

		resolved := Resolve(Config{}, []Config{impDisabled, impEnabled}, Options{})
		assert.False(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
		require.Len(t, resolved.Entries, 1)
		assert.Equal(t, "org/imported", resolved.Entries[0].Repository)
	})

	t.Run("permissions.contents none skips default checkout and warns when no entries exist", func(t *testing.T) {
		resolved := Resolve(Config{}, nil, Options{ContentsIsNone: true})
		assert.True(t, resolved.SkipDefault)
		assert.False(t, resolved.Disabled)
		assert.True(t, resolved.WarnSkipDefaultWithoutCheckouts)

		impCfg, err := Decode(map[string]any{"repository": "org/target", "path": "target"})
		require.NoError(t, err)
		withImport := Resolve(Config{}, []Config{impCfg}, Options{ContentsIsNone: true})
		assert.True(t, withImport.SkipDefault)
		assert.False(t, withImport.Disabled)
		assert.False(t, withImport.WarnSkipDefaultWithoutCheckouts)
		require.Len(t, withImport.Entries, 1)
	})

	t.Run("pull_request_target-only auto-disables when neither main nor imports declare checkout", func(t *testing.T) {
		resolved := Resolve(Config{}, nil, Options{PullRequestTargetOnly: true})
		assert.True(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
		assert.Empty(t, resolved.Entries)
	})

	t.Run("pull_request_target-only keeps imported checkout instead of auto-disabling", func(t *testing.T) {
		impCfg, err := Decode(map[string]any{"repository": "org/imported", "path": "imported"})
		require.NoError(t, err)

		resolved := Resolve(Config{}, []Config{impCfg}, Options{PullRequestTargetOnly: true})
		assert.False(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
		require.Len(t, resolved.Entries, 1)
		assert.Equal(t, "org/imported", resolved.Entries[0].Repository)
	})

	t.Run("pull_request_target-only with explicit empty checkout array does not auto-disable", func(t *testing.T) {
		mainCfg, err := Decode([]any{})
		require.NoError(t, err)

		resolved := Resolve(mainCfg, nil, Options{PullRequestTargetOnly: true})
		assert.False(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
	})

	t.Run("pull_request_target-only with permissions.contents none warns and auto-disables", func(t *testing.T) {
		resolved := Resolve(Config{}, nil, Options{
			ContentsIsNone:        true,
			PullRequestTargetOnly: true,
		})
		assert.True(t, resolved.SkipDefault)
		assert.True(t, resolved.WarnSkipDefaultWithoutCheckouts)
		assert.True(t, resolved.Disabled)
		assert.False(t, resolved.ExplicitlyDisabled)
	})
}
