// Package actionrefs resolves references for generated workflow steps.
package actionrefs

import (
	"cmp"
	"fmt"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
)

var actionPinsLog = logger.New("workflow:action_pins")

// References holds the generated action policy for a single build.
type References struct {
	pins  actionpins.PinContext
	cache *actioncache.ActionCache
}

func New(pins actionpins.PinContext, cache *actioncache.ActionCache) References {
	return References{pins: pins, cache: cache}
}

func (p References) Context() *actionpins.PinContext {
	if p.pins.Ctx == nil || p.cache == nil || p.pins.Resolver == nil {
		panic("BUG: action references were not bound to a build")
	}
	return &p.pins
}

func (p References) Pin(repo string) string {
	return Resolve(repo, p.Context(), p.cache)
}

func (p References) StrictPin(repo string) string {
	settings := p.Context()
	// The resolver would look up a bundled branch, such as main, on GitHub.
	if bundled, ok := actionpins.GetLatestActionPinByRepo(repo); ok && semverutil.ParseVersion(bundled.Version) == nil {
		if _, cached := p.cache.GeneratedSHA(repo, bundled.Version); !cached {
			return actionpins.FormatPinnedActionReference(repo, bundled.SHA, bundled.Version)
		}
	}
	// Strict pinning makes an unusable cached version fall back to the bundled one.
	pinCtx := &actionpins.PinContext{
		Ctx: settings.Ctx, GHES: settings.GHES, StrictMode: true, EnforcePinned: true, Resolver: settings.Resolver,
	}
	return Resolve(repo, pinCtx, p.cache)
}

// SnapshotPin never fetches a missing maintenance pin from a live branch.
func SnapshotPin(repo string, shared *actioncache.ActionResolver) (string, error) {
	bundled, ok := actionpins.GetLatestActionPinByRepo(repo)
	if !ok {
		return "", nil
	}
	cache := shared.Cache()
	version := bundled.Version
	if entry, newer := newerCachedAction(repo, version, cache); newer {
		version = entry.Version
	}
	sha, cached := cache.GeneratedSHA(repo, version)
	if !cached {
		return "", nil
	}
	if !gitutil.IsValidFullSHA(sha) {
		return "", fmt.Errorf("maintenance action %s: invalid action pin for %s", repo, version)
	}
	shared.MarkCacheKeyAsUsed(actionpins.FormatCacheKey(repo, version))
	return actionpins.FormatPinnedActionReference(repo, sha, version), nil
}

func newerCachedAction(repo, version string, cache *actioncache.ActionCache) (actioncache.ActionCacheEntry, bool) {
	bundled := semverutil.ParseVersion(version)
	_, entry, found := cache.FindNewestEntryForRepo(repo)
	cached := semverutil.ParseVersion(entry.Version)
	return entry, found && bundled != nil && cached != nil && cached.IsNewer(bundled)
}

// Resolve picks the newest cached version when it is newer than the
// bundled one, otherwise the bundled version, and takes its commit from the cache
// first. The result is labeled with the picked version even when another bundled
// version has the same commit, because repository mappings are looked up by label.
func Resolve(repo string, pinCtx *actionpins.PinContext, cache *actioncache.ActionCache) string {
	bundled, ok := actionpins.GetLatestActionPinByRepo(repo)
	if !ok || pinCtx == nil || pinCtx.Resolver == nil || cache == nil {
		actionPinsLog.Printf("No action cache or bundled version for %s; resolving the latest action pin", repo)
		return actionpins.ResolveLatestActionPin(repo, pinCtx)
	}
	if pinCtx.GHES {
		if ref, ok := actionpins.ResolveGHESActionPin(repo); ok {
			return ref
		}
	}
	if resolver, ok := cache.FrozenPinResolver(pinCtx.Resolver); ok {
		frozen := *pinCtx
		frozen.Resolver = resolver
		pinCtx = &frozen
	}

	if entry, newer := newerCachedAction(repo, bundled.Version, cache); newer {
		ref, err := actionpins.ResolveActionPin(repo, entry.Version, pinCtx)
		if err == nil && ref != "" && actioncache.ExtractSHAFromPinnedRef(ref) == entry.SHA {
			actionPinsLog.Printf("Using newer cached action version for %s: cache=%s bundled=%s", repo, entry.Version, bundled.Version)
			return actionpins.FormatPinnedActionReference(repo, entry.SHA, entry.Version)
		}
		actionPinsLog.Printf("Failed to resolve cached action version for %s@%s; using bundled version: %v", repo, entry.Version, err)
	}

	ref := actionpins.ResolveLatestActionPin(repo, pinCtx)
	// The cache file is not validated on load, so ignore a malformed commit.
	sha := cmp.Or(actioncache.ExtractSHAFromPinnedRef(ref), bundled.SHA)
	return actionpins.FormatPinnedActionReference(repo, sha, bundled.Version)
}
