//go:build !integration

package memory_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeEmptySection(t *testing.T) {
	cfg, err := memory.Decode(memory.Section{})
	require.NoError(t, err)
	assert.Zero(t, cfg)

	resolved, err := memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "wf"})
	require.NoError(t, err)
	assert.Zero(t, resolved)
}

func TestCacheMemoryDecodeAndValidation(t *testing.T) {
	t.Run("null and bool true enable default entry", func(t *testing.T) {
		for _, raw := range []any{nil, true} {
			cfg, err := memory.Decode(memory.Section{CacheMemory: raw, HasCacheMemory: true})
			require.NoError(t, err)
			require.NotNil(t, cfg.Cache)
			require.Len(t, cfg.Cache.Caches, 1)
			assert.Equal(t, "default", cfg.Cache.Caches[0].ID)
			assert.Equal(t, memory.DefaultCacheKey("default"), cfg.Cache.Caches[0].Key)
			assert.Equal(t, constants.DefaultAllowedMemoryExtensions, cfg.Cache.Caches[0].AllowedExtensions)
		}
	})

	t.Run("bool false disables caches", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{CacheMemory: false, HasCacheMemory: true})
		require.NoError(t, err)
		require.NotNil(t, cfg.Cache)
		assert.Empty(t, cfg.Cache.Caches)
	})

	t.Run("object and array entries apply defaults and suffix", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{
			HasCacheMemory: true,
			CacheMemory: []any{
				map[string]any{
					"id":             "session",
					"key":            "custom-session",
					"description":    "Session state",
					"retention-days": 14,
					"restore-only":   true,
					"scope":          "repo",
				},
				map[string]any{
					"id":                 "notes",
					"allowed-extensions": []any{".json", ".md"},
				},
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Cache.Caches, 2)
		assert.Equal(t, "custom-session-${{ github.run_id }}", cfg.Cache.Caches[0].Key)
		require.NotNil(t, cfg.Cache.Caches[0].RetentionDays)
		assert.Equal(t, 14, *cfg.Cache.Caches[0].RetentionDays)
		assert.Equal(t, "repo", cfg.Cache.Caches[0].Scope)
		assert.True(t, cfg.Cache.Caches[0].RestoreOnly)
		assert.Equal(t, "workflow", cfg.Cache.Caches[1].Scope)
		assert.Equal(t, []string{".json", ".md"}, cfg.Cache.Caches[1].AllowedExtensions)
	})

	t.Run("validation errors", func(t *testing.T) {
		tests := []struct {
			name    string
			raw     any
			wantErr string
		}{
			{
				name:    "invalid cache id",
				raw:     map[string]any{"id": "../../etc"},
				wantErr: "invalid cache-memory id",
			},
			{
				name: "duplicate cache ids",
				raw: []any{
					map[string]any{"id": "dup"},
					map[string]any{"id": "dup"},
				},
				wantErr: "duplicate cache-memory ID",
			},
			{
				name:    "key referencing github.run_id",
				raw:     map[string]any{"key": "my-${{ github.run_id }}"},
				wantErr: "cache key must not reference github.run_id",
			},
			{
				name:    "key referencing bracketed run_id",
				raw:     map[string]any{"key": "${{ github['run_id'] }}"},
				wantErr: "cache key must not reference github.run_id",
			},
			{
				name:    "retention-days out of range",
				raw:     map[string]any{"retention-days": 91},
				wantErr: "retention-days must be between 1 and 90",
			},
			{
				name:    "invalid scope",
				raw:     map[string]any{"scope": "global"},
				wantErr: "invalid cache-memory scope",
			},
			{
				name:    "invalid extension",
				raw:     map[string]any{"allowed-extensions": []any{"json"}},
				wantErr: "invalid allowed-extension",
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				_, err := memory.Decode(memory.Section{CacheMemory: tt.raw, HasCacheMemory: true})
				require.ErrorContains(t, err, tt.wantErr)
			})
		}
	})
}

func TestDriveMemoryDecodeAndValidation(t *testing.T) {
	cfg, err := memory.Decode(memory.Section{
		HasDriveMemory: true,
		DriveMemory: map[string]any{
			"drive-name": "agent-state",
			"disk-size":  "  20g ",
			"prefetch":   true,
		},
	})
	require.NoError(t, err)
	require.NotNil(t, cfg.Drive)
	require.Len(t, cfg.Drive.Drives, 1)
	assert.Equal(t, "default", cfg.Drive.Drives[0].ID)
	assert.Equal(t, "agent-state", cfg.Drive.Drives[0].DriveName)
	assert.Equal(t, "20G", cfg.Drive.Drives[0].DiskSize)
	assert.True(t, cfg.Drive.Drives[0].Prefetch)
	assert.Equal(t, constants.DefaultAllowedMemoryExtensions, cfg.Drive.Drives[0].AllowedExtensions)

	for _, tt := range []struct {
		name    string
		raw     any
		wantErr string
	}{
		{name: "non-object entry", raw: []any{"bad"}, wantErr: "array entries must be objects"},
		{name: "duplicate id", raw: []any{map[string]any{"id": "a"}, map[string]any{"id": "a"}}, wantErr: "duplicate drive-memory id"},
		{name: "unsafe id", raw: map[string]any{"id": "../x"}, wantErr: "invalid drive-memory id"},
		{name: "unsafe drive-name", raw: map[string]any{"drive-name": "../x"}, wantErr: "invalid drive-memory drive-name"},
		{name: "invalid disk-size", raw: map[string]any{"disk-size": "1GB"}, wantErr: "invalid drive-memory disk-size"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := memory.Decode(memory.Section{DriveMemory: tt.raw, HasDriveMemory: true})
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestCommentMemoryRejectsInvalidNestedSettings(t *testing.T) {
	for _, field := range []string{"allowed-repos", "github-app"} {
		t.Run(field, func(t *testing.T) {
			_, err := memory.Decode(memory.Section{
				HasCommentMemory: true,
				CommentMemory:    map[string]any{field: "invalid"},
			})
			require.ErrorContains(t, err, "tools.comment-memory."+field)
		})
	}
}

func TestCommentMemoryDecode(t *testing.T) {
	t.Run("nil and false disable comment-memory", func(t *testing.T) {
		for _, raw := range []any{nil, false} {
			cfg, err := memory.Decode(memory.Section{CommentMemory: raw, HasCommentMemory: true})
			require.NoError(t, err)
			assert.Nil(t, cfg.Comment)
		}
	})

	t.Run("true sets defaults", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{CommentMemory: true, HasCommentMemory: true})
		require.NoError(t, err)
		require.NotNil(t, cfg.Comment)
		require.NotNil(t, cfg.Comment.Max)
		assert.Equal(t, "1", *cfg.Comment.Max)
		assert.Equal(t, "default", cfg.Comment.MemoryID)
	})

	t.Run("object decodes fields without mutating input map", func(t *testing.T) {
		raw := map[string]any{
			"max":           3,
			"footer":        false,
			"staged":        true,
			"target":        "#42",
			"target-repo":   "github/docs",
			"allowed-repos": []any{"github/docs", "github/gh-aw"},
			"memory-id":     "triage",
			"github-app": map[string]any{
				"app-id":      "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
			},
		}
		cfg, err := memory.Decode(memory.Section{CommentMemory: raw, HasCommentMemory: true})
		require.NoError(t, err)
		require.NotNil(t, cfg.Comment)
		assert.Equal(t, "3", *cfg.Comment.Max)
		assert.Equal(t, "false", *cfg.Comment.Footer)
		assert.Equal(t, "true", *cfg.Comment.Staged)
		assert.Equal(t, "42", cfg.Comment.Target)
		assert.Equal(t, "github/docs", cfg.Comment.TargetRepoSlug)
		assert.Equal(t, []string{"github/docs", "github/gh-aw"}, cfg.Comment.AllowedRepos)
		assert.Equal(t, "triage", cfg.Comment.MemoryID)
		require.NotNil(t, cfg.Comment.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", cfg.Comment.GitHubApp.AppID)

		// Verify input map was not mutated in place.
		assert.Equal(t, 3, raw["max"])
		assert.Equal(t, false, raw["footer"])
		assert.Equal(t, "#42", raw["target"])
	})

	t.Run("invalid max or footer disables comment-memory", func(t *testing.T) {
		for _, raw := range []any{
			map[string]any{"max": "not-an-expr"},
			map[string]any{"footer": "not-a-bool"},
		} {
			cfg, err := memory.Decode(memory.Section{CommentMemory: raw, HasCommentMemory: true})
			require.NoError(t, err)
			assert.Nil(t, cfg.Comment)
		}
	})
}

func TestRepoMemoryDefaultsAndBranchValidation(t *testing.T) {
	t.Run("workflow-ID-derived default branch", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{RepoMemory: true, HasRepoMemory: true})
		require.NoError(t, err)
		resolved, err := memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "daily-triage"})
		require.NoError(t, err)
		require.NotNil(t, resolved.Repo)
		require.Len(t, resolved.Repo.Memories, 1)
		assert.Equal(t, "memory/daily-triage", resolved.Repo.Memories[0].BranchName)
		assert.True(t, resolved.Repo.Memories[0].CreateOrphan)

		// Empty workflowID falls back to "default".
		resolvedEmpty, err := memory.Resolve(cfg, memory.ResolveOptions{})
		require.NoError(t, err)
		assert.Equal(t, "memory/default", resolvedEmpty.Repo.Memories[0].BranchName)
		// Ensure Resolve did not mutate cfg.Repo.
		assert.Empty(t, cfg.Repo.Memories[0].BranchName)
	})

	t.Run("explicit empty branch-name falls back to workflow-ID default", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{
			HasRepoMemory: true,
			RepoMemory:    map[string]any{"branch-name": ""},
		})
		require.NoError(t, err)
		resolved, err := memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "daily-triage"})
		require.NoError(t, err)
		assert.Equal(t, "memory/daily-triage", resolved.Repo.Memories[0].BranchName)
	})

	t.Run("wiki defaults to master and disables create-orphan", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{
			HasRepoMemory: true,
			RepoMemory:    map[string]any{"wiki": true},
		})
		require.NoError(t, err)
		resolved, err := memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "docs-sync"})
		require.NoError(t, err)
		assert.Equal(t, "master", resolved.Repo.Memories[0].BranchName)
		assert.False(t, resolved.Repo.Memories[0].CreateOrphan)
	})

	t.Run("rejects bare branch names for non-wiki", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{
			HasRepoMemory: true,
			RepoMemory: []any{
				map[string]any{"id": "ok", "branch-name": "memory/ok"},
				map[string]any{"id": "bad", "branch-name": "main"},
			},
		})
		require.NoError(t, err)
		_, err = memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "wf"})
		var ve *memory.ValidationError
		require.ErrorAs(t, err, &ve)
		assert.Equal(t, "tools.repo-memory[1].branch-name", ve.Field)
		assert.Contains(t, ve.Reason, "bare branch names")
	})

	t.Run("rejects reserved adaptive-routing branches", func(t *testing.T) {
		for _, branch := range []string{"memory/adaptive-routing", "memory/adaptive-routing/my-wf"} {
			cfg, err := memory.Decode(memory.Section{
				HasRepoMemory: true,
				RepoMemory:    map[string]any{"branch-name": branch},
			})
			require.NoError(t, err)
			_, err = memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "wf"})
			var ve *memory.ValidationError
			require.ErrorAs(t, err, &ve)
			assert.Equal(t, "tools.repo-memory.branch-name", ve.Field)
			assert.Contains(t, ve.Reason, memory.RoutingHistoryBranchPrefix)
		}
	})

	t.Run("rejects legacy top-level repo-memory.ledger", func(t *testing.T) {
		_, err := memory.Decode(memory.Section{
			HasRepoMemory: true,
			RepoMemory:    map[string]any{"ledger": map[string]any{}},
		})
		require.ErrorContains(t, err, "tools.repo-memory.ledger is no longer supported; migrate to tools.ledger")
	})
}

func TestLedgerAndCommentCrossValidation(t *testing.T) {
	t.Run("single and named ledgers decode with defaults", func(t *testing.T) {
		cfg, err := memory.Decode(memory.Section{
			HasLedger: true,
			Ledger: map[string]any{
				"findings": map[string]any{"type": "log"},
				"counters": map[string]any{"type": "counter", "compaction": false},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.Ledger)
		require.Len(t, cfg.Ledger.Ledgers, 2)
		assert.Equal(t, "counters", cfg.Ledger.Ledgers[0].Name)
		assert.Nil(t, cfg.Ledger.Ledgers[0].Compaction)
		assert.Equal(t, "findings", cfg.Ledger.Ledgers[1].Name)
		assert.Equal(t, "ledgers/findings", cfg.Ledger.Ledgers[1].BranchName)
		require.NotNil(t, cfg.Ledger.Ledgers[1].Compaction)
		assert.Equal(t, "daily", cfg.Ledger.Ledgers[1].Compaction.Schedule)
	})

	t.Run("ledger validation errors", func(t *testing.T) {
		for _, tt := range []struct {
			name    string
			raw     any
			wantErr string
		}{
			{name: "non-object", raw: true, wantErr: "tools.ledger must be an object"},
			{name: "replay removed", raw: map[string]any{"replay": map[string]any{"script": "x"}}, wantErr: "replay is no longer supported"},
			{name: "table missing key", raw: map[string]any{"type": "table"}, wantErr: "key is required only for type: table"},
			{name: "counter with schema", raw: map[string]any{"type": "counter", "schema": "a.json"}, wantErr: "does not accept a value schema"},
			{name: "schema path traversal", raw: map[string]any{"schema": "../secret.json"}, wantErr: "repository-relative path"},
			{name: "invalid inline json schema", raw: map[string]any{"schema": map[string]any{"oneOf": true}}, wantErr: "invalid JSON Schema"},
			{name: "external file ref blocked without I/O", raw: map[string]any{"schema": map[string]any{"$ref": "file:///etc/hosts"}}, wantErr: "external schema reference"},
			{name: "expression in inline schema", raw: map[string]any{"schema": map[string]any{"description": "${{ secrets.X }}"}}, wantErr: "GitHub expressions"},
			{name: "comment-memory with compaction", raw: map[string]any{"storage": "comment-memory", "compaction": true}, wantErr: "does not support compaction"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				_, err := memory.Decode(memory.Section{Ledger: tt.raw, HasLedger: true})
				require.ErrorContains(t, err, tt.wantErr)
			})
		}
	})

	t.Run("comment-backed ledger requires comment-memory and valid target/target-repo", func(t *testing.T) {
		ledgerRaw := map[string]any{"storage": "comment-memory", "type": "map"}

		// Missing comment-memory fails.
		cfg, err := memory.Decode(memory.Section{Ledger: ledgerRaw, HasLedger: true})
		require.NoError(t, err)
		_, err = memory.Resolve(cfg, memory.ResolveOptions{})
		require.ErrorContains(t, err, "tools.ledger storage: comment-memory requires tools.comment-memory")

		// Invalid target fails.
		cfgBadTarget, err := memory.Decode(memory.Section{
			Ledger:           ledgerRaw,
			HasLedger:        true,
			CommentMemory:    map[string]any{"target": "not-a-number"},
			HasCommentMemory: true,
		})
		require.NoError(t, err)
		_, err = memory.Resolve(cfgBadTarget, memory.ResolveOptions{})
		require.ErrorContains(t, err, "tools.comment-memory.target")

		// Expression target-repo fails.
		cfgExprRepo, err := memory.Decode(memory.Section{
			Ledger:           ledgerRaw,
			HasLedger:        true,
			CommentMemory:    map[string]any{"target": "42", "target-repo": "${{ inputs.repo }}"},
			HasCommentMemory: true,
		})
		require.NoError(t, err)
		_, err = memory.Resolve(cfgExprRepo, memory.ResolveOptions{})
		require.ErrorContains(t, err, "tools.comment-memory.target-repo")

		// Leading-zero numeric target normalizes without mutating decoded cfg.
		cfgValid, err := memory.Decode(memory.Section{
			Ledger:           ledgerRaw,
			HasLedger:        true,
			CommentMemory:    map[string]any{"target": "0042", "target-repo": "github/gh-aw"},
			HasCommentMemory: true,
		})
		require.NoError(t, err)
		resolved, err := memory.Resolve(cfgValid, memory.ResolveOptions{})
		require.NoError(t, err)
		assert.Equal(t, "42", resolved.Comment.Target)
		assert.Equal(t, "0042", cfgValid.Comment.Target)
	})
}

func TestDryRunRules(t *testing.T) {
	cfg, err := memory.Decode(memory.Section{
		CacheMemory:      true,
		HasCacheMemory:   true,
		DriveMemory:      true,
		HasDriveMemory:   true,
		CommentMemory:    true,
		HasCommentMemory: true,
		RepoMemory:       true,
		HasRepoMemory:    true,
		Ledger:           map[string]any{"type": "log"},
		HasLedger:        true,
	})
	require.NoError(t, err)
	resolved, err := memory.Resolve(cfg, memory.ResolveOptions{WorkflowID: "wf"})
	require.NoError(t, err)

	dry := resolved.DryRun()

	// Cache and drive entries are forced restore-only without mutating resolved.
	require.True(t, dry.Cache.Caches[0].RestoreOnly)
	require.True(t, dry.Drive.Drives[0].RestoreOnly)
	assert.False(t, resolved.Cache.Caches[0].RestoreOnly)
	assert.False(t, resolved.Drive.Drives[0].RestoreOnly)

	// Comment, repo, and ledger remain intact.
	assert.NotNil(t, dry.Comment)
	assert.NotNil(t, dry.Repo)
	assert.NotNil(t, dry.Ledger)

	// DryRun is idempotent.
	assert.Equal(t, dry, dry.DryRun())

	// Zero config DryRun is a no-op.
	assert.Zero(t, (memory.Config{}).DryRun())
}

func TestValidationErrorUnwrapAndFormat(t *testing.T) {
	err := memory.ValidateNoCacheKeyRunID("${{ github.run_id }}")
	var ve *memory.ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "tools.cache-memory.key", ve.Field)
	assert.Contains(t, ve.Error(), "tools.cache-memory.key")
}

func TestSliceQueryHelpers(t *testing.T) {
	trueVal := "true"
	falseVal := "false"
	exprVal := "${{ inputs.staged }}"
	assert.False(t, (*memory.CommentConfig)(nil).IsStaged())
	assert.False(t, (&memory.CommentConfig{}).IsStaged())
	assert.False(t, (&memory.CommentConfig{Staged: &falseVal}).IsStaged())
	assert.False(t, (&memory.CommentConfig{Staged: &exprVal}).IsStaged())
	assert.True(t, (&memory.CommentConfig{Staged: &trueVal}).IsStaged())

	assert.Nil(t, (*memory.RepoConfig)(nil).LedgerEntry())
	assert.Nil(t, (&memory.RepoConfig{Memories: []memory.RepoEntry{{ID: "notes"}}}).LedgerEntry())
	repoCfg := &memory.RepoConfig{
		Memories: []memory.RepoEntry{
			{ID: "plain"},
			{ID: "ledgered", Ledger: &memory.RepoLedgerConfig{MaxShards: 4}},
		},
	}
	gotLedger := repoCfg.LedgerEntry()
	require.NotNil(t, gotLedger)
	assert.Equal(t, "ledgered", gotLedger.ID)
	gotLedger.ID = "mutated"
	assert.Equal(t, "ledgered", repoCfg.Memories[1].ID)

	assert.False(t, (*memory.LedgerToolConfig)(nil).HasGeneralAppendTool())
	assert.Empty(t, (*memory.LedgerToolConfig)(nil).CompactionEnabledLedgers())
	mapAndNotes := &memory.LedgerToolConfig{
		Ledgers: []memory.LedgerConfig{
			{Name: "kv", Type: "map"},
			{Name: "notes", Type: "notes", Compaction: &memory.LedgerCompactionConfig{Schedule: "daily"}},
		},
	}
	assert.False(t, mapAndNotes.HasGeneralAppendTool())
	compacted := mapAndNotes.CompactionEnabledLedgers()
	require.Len(t, compacted, 1)
	assert.Equal(t, "notes", compacted[0].Name)

	withLog := &memory.LedgerToolConfig{
		Ledgers: []memory.LedgerConfig{{Name: "events", Type: "log"}},
	}
	assert.True(t, withLog.HasGeneralAppendTool())
}
