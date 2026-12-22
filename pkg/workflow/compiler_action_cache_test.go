//go:build !integration

package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
)

func TestActionResolverConcurrentMisses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := actioncache.NewActionCache("")
		cache.Set("actions/checkout", "v1", "cached")
		resolver := actioncache.NewActionResolver(cache)
		release := make(chan struct{})
		calls := make(chan string, 32)
		missing := errors.New("missing version")
		resolver.SetLookupForTesting(func(_ context.Context, repo, version string) (string, error) {
			calls <- formatActionCacheKey(repo, version)
			<-release
			if version == "missing" {
				return "", missing
			}
			return "resolved-" + version, nil
		})

		for _, version := range []string{"v1", "v2", "missing"} {
			for range 8 {
				go func() {
					markCompilerGeneratedActionsAsUsed(resolver)
					sha, err := resolver.ResolveSHA(t.Context(), "owner/action", version)
					if version == "missing" {
						if !errors.Is(err, missing) {
							t.Errorf("concurrent lookup: got %v, want %v", err, missing)
						}
					} else if err != nil || sha != "resolved-"+version {
						t.Errorf("resolution of %s: %q, %v", version, sha, err)
					}
				}()
			}
		}
		// All callers are blocked. Distinct keys must have reached the
		// upstream lookup together, with only one leader per key.
		synctest.Wait()
		if len(calls) != 3 {
			t.Errorf("got %d simultaneous lookups, want 3", len(calls))
		}
		close(release)
		synctest.Wait()
		if _, err := resolver.ResolveSHA(t.Context(), "owner/action", "missing"); !errors.Is(err, missing) {
			t.Errorf("failure not remembered: %v", err)
		}
		close(calls)
		counts := make(map[string]int)
		for key := range calls {
			counts[key]++
		}
		used := resolver.GetUsedCacheKeys()
		for _, key := range []string{"owner/action@v1", "owner/action@v2", "owner/action@missing", "actions/checkout@v1"} {
			if _, ok := used[key]; !ok {
				t.Errorf("missing used key %q", key)
			}
			if key != "actions/checkout@v1" && counts[key] != 1 {
				t.Errorf("got %d lookups for %s, want 1", counts[key], key)
			}
		}
	})
}

func TestActionResolverRetainsBothAppTokenModes(t *testing.T) {
	cache := actioncache.NewActionCache(t.TempDir())
	cache.Set(appTokenAction, "v3.4.0", strings.Repeat("a", 40))
	cache.Set(appTokenAction, "v3.5.0", strings.Repeat("b", 40))
	resolver := actioncache.NewActionResolver(cache)
	markCompilerGeneratedActionsAsUsed(resolver)
	if pruned := PruneOrphanedEntries(cache, resolver.GetUsedCacheKeys()); pruned != 0 {
		t.Fatalf("pruned %d compiler-generated App token pins", pruned)
	}
}

func TestActionResolverMarksCompilerGeneratedDockerActionsAsUsed(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)
	resolver := actioncache.NewActionResolver(cache)

	cache.Set("docker/build-push-action", "v7.4.0", "build_push_sha")
	cache.Set("docker/setup-buildx-action", "v4.4.0", "setup_buildx_sha")

	markCompilerGeneratedActionsAsUsed(resolver)

	usedKeys := resolver.GetUsedCacheKeys()
	for _, key := range []string{
		"docker/build-push-action@v7.4.0",
		"docker/setup-buildx-action@v4.4.0",
	} {
		if _, ok := usedKeys[key]; !ok {
			t.Errorf("Expected compiler-generated Docker action %s to be marked used", key)
		}
	}
}

func TestActionCacheFrozenGeneratedPin(t *testing.T) {
	const repo = "actions/checkout"
	embedded, ok := getLatestActionPinByRepo(repo)
	if !ok {
		t.Fatal("expected an embedded checkout pin")
	}
	for _, version := range []string{"v999.0.0", embedded.Version} {
		cache := actioncache.NewActionCache("")
		compiler := newJobBuilderCompiler()
		compiler.settings.actionCache = cache
		compiler.settings.actionResolver = actioncache.NewActionResolver(cache)
		oldSHA, newSHA := strings.Repeat("a", 40), strings.Repeat("b", 40)
		cache.Set(repo, version, oldSHA)
		cache.FreezePinView()
		cache.Set(repo, version, newSHA)
		pin := compiler.getCachedActionPin(repo)
		if actioncache.ExtractSHAFromPinnedRef(pin) != oldSHA {
			t.Errorf("generated pin for %s used live SHA: %s", version, pin)
		}
		if _, used := compiler.settings.actionResolver.GetUsedCacheKeys()[formatActionCacheKey(repo, version)]; !used {
			t.Errorf("generated pin not recorded for %s", version)
		}
		if sha, err := compiler.settings.actionResolver.ResolveSHA(t.Context(), repo, version); err != nil || sha != newSHA {
			t.Errorf("explicit pin for %s: %s, %v", version, sha, err)
		}
	}
}

func TestGeneratedActionPinUsesNoLiveLookup(t *testing.T) {
	const repo = "actions/gh-drives-preview/checkout"
	branch, ok := getLatestActionPinByRepo(repo)
	if !ok {
		t.Fatal("expected a bundled branch pin")
	}
	compiler := newJobBuilderCompiler()
	compiler.settings.actionCache = actioncache.NewActionCache("")
	compiler.settings.actionResolver = actioncache.NewActionResolver(compiler.settings.actionCache)
	compiler.settings.actionResolver.SetLookupForTesting(func(context.Context, string, string) (string, error) {
		t.Error("generated pin was looked up on GitHub")
		return strings.Repeat("c", 40), nil
	})
	if got, want := compiler.getActionPin(repo), formatActionReference(repo, branch.SHA, branch.Version); got != want {
		t.Errorf("empty cache: got %s, want %s", got, want)
	}
	cached := strings.Repeat("a", 40)
	compiler.settings.actionCache.Set(repo, branch.Version, cached)
	if got, want := compiler.getActionPin(repo), formatActionReference(repo, cached, branch.Version); got != want {
		t.Errorf("cached branch: got %s, want %s", got, want)
	}
}

func TestGeneratedActionPinKeepsBundledVersionLabel(t *testing.T) {
	const repo = "actions/setup-node"
	pins := actionpins.GetActionPinsByRepo(repo)
	if len(pins) < 2 {
		t.Skip("needs two bundled versions")
	}
	compiler := newJobBuilderCompiler()
	compiler.settings.actionCache = actioncache.NewActionCache("")
	compiler.settings.actionResolver = actioncache.NewActionResolver(compiler.settings.actionCache)
	compiler.settings.actionCache.Set(repo, pins[0].Version, pins[1].SHA)
	if got, want := compiler.getActionPin(repo), formatActionReference(repo, pins[1].SHA, pins[0].Version); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestPruneOrphanedEntries verifies that PruneOrphanedEntries removes entries
// whose keys are absent from the referenced set, while preserving referenced ones.
func TestPruneOrphanedEntries(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)

	// Simulate a version bump: v1.7.2 was old, v1.9.1 is now used.
	cache.Set("microsoft/apm-action", "v1.7.2", "sha_old")
	cache.Set("microsoft/apm-action", "v1.9.1", "sha_new")
	cache.Set("actions/checkout", "v4", "sha_checkout")

	if len(cache.Entries) != 3 {
		t.Fatalf("Expected 3 entries before pruning, got %d", len(cache.Entries))
	}

	// Only v1.9.1 and checkout are referenced by compiled workflows.
	referenced := map[string]struct{}{
		"microsoft/apm-action@v1.9.1": {},
		"actions/checkout@v4":         {},
	}
	pruned := PruneOrphanedEntries(cache, referenced)

	if pruned != 1 {
		t.Errorf("Expected 1 pruned entry, got %d", pruned)
	}
	if len(cache.Entries) != 2 {
		t.Errorf("Expected 2 entries after pruning, got %d", len(cache.Entries))
	}
	if _, exists := cache.Entries["microsoft/apm-action@v1.7.2"]; exists {
		t.Error("Expected orphaned entry microsoft/apm-action@v1.7.2 to be removed")
	}
	if _, exists := cache.Entries["microsoft/apm-action@v1.9.1"]; !exists {
		t.Error("Expected referenced entry microsoft/apm-action@v1.9.1 to remain")
	}
	if _, exists := cache.Entries["actions/checkout@v4"]; !exists {
		t.Error("Expected referenced entry actions/checkout@v4 to remain")
	}
}

// TestPruneOrphanedEntries_EmptyReferenced verifies that passing an empty
// referenced set is a no-op (safe guard: an empty set most likely means no
// compilation happened, not that all entries are orphaned).
func TestPruneOrphanedEntries_EmptyReferenced(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)

	cache.Set("actions/checkout", "v4", "sha1")
	cache.Set("actions/setup-node", "v4", "sha2")

	pruned := PruneOrphanedEntries(cache, map[string]struct{}{})

	if pruned != 0 {
		t.Errorf("Expected 0 pruned entries (empty referenced set is a no-op), got %d", pruned)
	}
	if len(cache.Entries) != 2 {
		t.Errorf("Expected 2 entries (unchanged), got %d", len(cache.Entries))
	}
}

// TestPruneOrphanedEntries_NoneOrphaned verifies that no entries are removed
// when all cached entries are referenced.
func TestPruneOrphanedEntries_NoneOrphaned(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)

	cache.Set("actions/checkout", "v4", "sha1")
	cache.Set("actions/setup-node", "v4", "sha2")

	referenced := map[string]struct{}{
		"actions/checkout@v4":   {},
		"actions/setup-node@v4": {},
	}
	pruned := PruneOrphanedEntries(cache, referenced)

	if pruned != 0 {
		t.Errorf("Expected 0 pruned entries, got %d", pruned)
	}
	if len(cache.Entries) != 2 {
		t.Errorf("Expected 2 entries (unchanged), got %d", len(cache.Entries))
	}
}

// TestPruneOrphanedEntries_AllOrphaned verifies that all entries are removed
// when none are referenced (but referenced set is non-empty).
func TestPruneOrphanedEntries_AllOrphaned(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)

	// Use actions that are NOT runtime-managed or compiler-generated
	cache.Set("microsoft/apm-action", "v1.7.2", "sha1")
	cache.Set("cli/gh-extension-precompile", "v2.1.0", "sha2")

	// Referenced set is non-empty but contains neither of the cached entries.
	referenced := map[string]struct{}{
		"some/other-action@v1": {},
	}
	pruned := PruneOrphanedEntries(cache, referenced)

	// Both entries should be pruned (neither is compiler-generated or runtime-managed)
	if pruned != 2 {
		t.Errorf("Expected 2 pruned entries, got %d", pruned)
	}
	if len(cache.Entries) != 0 {
		t.Errorf("Expected 0 entries after pruning all orphans, got %d", len(cache.Entries))
	}
}

// TestPruneOrphanedEntries_PreservesCompilerGenerated verifies that compiler-generated
// actions are never pruned, even when not in the referenced set.
func TestPruneOrphanedEntries_PreservesCompilerGenerated(t *testing.T) {
	tmpDir := testutil.TempDir(t, "test-*")
	cache := actioncache.NewActionCache(tmpDir)

	// Add compiler-generated actions, runtime-managed actions, and a regular action
	cache.Set("actions/cache/save", "v4", "sha_cache_save")
	cache.Set("actions/checkout", "v4", "sha_checkout")
	cache.Set("github/codeql-action/upload-sarif", "v4", "sha_codeql")
	cache.Set("actions/setup-node", "v6", "sha_node")     // runtime-managed
	cache.Set("actions/setup-python", "v5", "sha_python") // runtime-managed
	cache.Set("ruby/setup-ruby", "v1", "sha_ruby")        // runtime-managed
	cache.Set("microsoft/apm-action", "v1.7.2", "sha_old")

	if len(cache.Entries) != 7 {
		t.Fatalf("Expected 7 entries before pruning, got %d", len(cache.Entries))
	}

	// Only reference microsoft/apm-action, but not the compiler-generated or runtime-managed ones
	referenced := map[string]struct{}{
		"microsoft/apm-action@v1.7.2": {},
	}
	pruned := PruneOrphanedEntries(cache, referenced)

	// Should not prune compiler-generated or runtime-managed actions
	if pruned != 0 {
		t.Errorf("Expected 0 pruned entries (compiler-generated and runtime-managed actions preserved), got %d", pruned)
	}
	if len(cache.Entries) != 7 {
		t.Errorf("Expected 7 entries after pruning (all preserved), got %d", len(cache.Entries))
	}

	// Verify compiler-generated actions are preserved
	if _, exists := cache.Entries["actions/cache/save@v4"]; !exists {
		t.Error("Expected compiler-generated actions/cache/save@v4 to be preserved")
	}
	if _, exists := cache.Entries["actions/checkout@v4"]; !exists {
		t.Error("Expected compiler-generated actions/checkout@v4 to be preserved")
	}
	if _, exists := cache.Entries["github/codeql-action/upload-sarif@v4"]; !exists {
		t.Error("Expected compiler-generated github/codeql-action/upload-sarif@v4 to be preserved")
	}

	// Verify runtime-managed actions are preserved
	if _, exists := cache.Entries["actions/setup-node@v6"]; !exists {
		t.Error("Expected runtime-managed actions/setup-node@v6 to be preserved")
	}
	if _, exists := cache.Entries["actions/setup-python@v5"]; !exists {
		t.Error("Expected runtime-managed actions/setup-python@v5 to be preserved")
	}
	if _, exists := cache.Entries["ruby/setup-ruby@v1"]; !exists {
		t.Error("Expected runtime-managed ruby/setup-ruby@v1 to be preserved")
	}
}
