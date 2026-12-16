package workflow

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	actionpins "github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
)

var actionPinsLog = logger.New("workflow:action_pins")
var pinnedUsesLine = regexp.MustCompile(`(?m)^( {8}uses: | {6}- uses: )(['"]?)([A-Za-z0-9._-]+/[A-Za-z0-9._/-]+@[a-fA-F0-9]{40})(['"]?)([ \t]*#[ \t]*[^\r\n]*)?$`)
var plainActionPinReference = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._/-]+@[a-fA-F0-9]{40}$`)

// Keep exact mappings distinct from ordinary uses of the same target until prefix rewriting finishes.
const exactPinMappingMarker = "__gh_aw_exact_pin__"

// Type aliases — callers within pkg/workflow use these names directly.

// ActionYAMLInput is defined in pkg/actionpins; aliased here so all files in
// pkg/workflow (action_cache.go, safe_outputs_actions.go, …) can reference
// the type without an explicit import.
type ActionYAMLInput = actionpins.ActionYAMLInput

// ActionPin is the pinned GitHub Action type from pkg/actionpins.
type ActionPin = actionpins.ActionPin

// ActionPinsData is the embedded JSON structure from pkg/actionpins.
type ActionPinsData = actionpins.ActionPinsData

// ContainerPin is the pinned container image type from pkg/actionpins.
type ContainerPin = actionpins.ContainerPin

// SHAResolver is the interface for resolving a GitHub Action's commit SHA for a given version tag.
// It aliases actionpins.SHAResolver so pkg/workflow files can reference it without a separate import.
type SHAResolver = actionpins.SHAResolver

// --------------------------------------------------------------------------
// Package-private helpers used throughout pkg/workflow
// --------------------------------------------------------------------------

// formatActionReference formats an action reference with repo, SHA, and version.
func formatActionReference(repo, sha, version string) string {
	return actionpins.FormatPinnedActionReference(repo, sha, version)
}

// formatActionCacheKey generates a cache key for action resolution.
func formatActionCacheKey(repo, version string) string {
	return actionpins.FormatCacheKey(repo, version)
}

// extractActionRepo extracts the action repository from a uses string.
func extractActionRepo(uses string) string {
	return actionpins.ExtractRepo(uses)
}

// extractActionVersion extracts the version from a uses string.
func extractActionVersion(uses string) string {
	return actionpins.ExtractVersion(uses)
}

// getActionPin returns the pinned reference for the latest version of the repo
// using only the embedded pins (no WorkflowData required).
func getActionPin(repo string) string {
	pins := actionpins.GetActionPinsByRepo(repo)
	if len(pins) == 0 {
		actionPinsLog.Printf("No embedded pins found for repo: %s", repo)
		return ""
	}
	pin := pins[0] //nolint:uncheckedsliceindex // The empty case returns above.
	return actionpins.FormatPinnedActionReference(repo, pin.SHA, pin.Version)
}

// actionPinServices carries the compiler's shared action-pinning runtime services
// (cache, resolver, and warning deduplication map) without storing them on WorkflowData.
type actionPinServices struct {
	diagnosticSink
	repositoryPins
	actionMode                           ActionMode
	strict, allowRefs, ghes, validateAWF bool
	useSamples                           bool
	trial                                trialPolicy
	ctx                                  context.Context
	cache                                *ActionCache
	resolver                             *ActionResolver
	warnings                             map[string]bool
	emitWarning                          func(key, line string)
	recordGeneratedRef                   func(string)
	recordResolutionFailure              func(GHAWManifestResolutionFailure)
	recordDockerImages                   func([]string, []GHAWManifestContainer)
	safeOutputsInputEnvVars              map[string]string
	compiledVersion                      string
	build                                *compilerBuild
	allowedDomains                       func(*WorkflowData) (string, bool)
	engineRegistry                       *EngineRegistry
}

func (p actionPinServices) effectiveCache() *ActionCache {
	if p.cache != nil {
		return p.cache
	}
	if p.resolver != nil {
		return p.resolver.cache
	}
	return nil
}

func (d *EngineRun) pinContext(pins actionPinServices) *actionpins.PinContext {
	if d == nil {
		return nil
	}
	warnings := pins.warnings
	if warnings == nil {
		warnings = make(map[string]bool)
	}
	pinCtx := &actionpins.PinContext{
		StrictMode:        d.StrictMode,
		EnforcePinned:     true,
		AllowActionRefs:   d.AllowActionRefs,
		GHES:              d.GHES,
		Warnings:          warnings,
		EmitWarning:       pins.emitWarning,
		Mappings:          d.ActionPinMappings,
		SourceVersions:    d.ActionPinSourceVersions,
		ContainerMappings: d.ContainerPinMappings,
	}
	if pins.recordResolutionFailure != nil {
		pinCtx.RecordResolutionFailure = func(f actionpins.ResolutionFailure) {
			pins.recordResolutionFailure(GHAWManifestResolutionFailure{
				Repo:      f.Repo,
				Ref:       f.Ref,
				ErrorType: string(f.ErrorType),
			})
		}
	}
	pinCtx.PrefixMappings = d.ActionPinPrefixes
	// Only set Resolver if non-nil to avoid passing a typed nil interface value
	// (which would be non-nil in actionpins but crash on method call).
	if pins.resolver != nil {
		pinCtx.Resolver = pins.resolver
	}
	// When GH_HOST is set to a non-github.com host (GHES/GHEC), the action
	// resolver targets that host and fails to resolve actions/* repos which live
	// on github.com.  Silently falling back to bundled hardcoded pins in that
	// case produces unverified SHA pins, so disable the fallback.
	// When GH_HOST is unset, fall back to the programmatic default host (set
	// for example from auto-detected git remotes).  Mirror setupGHCommand's
	// (github_cli.go) precedence: GH_HOST wins when present; default host is
	// only consulted when GH_HOST is absent.
	if host := requestGHHost(pins.ctx); host != "" && host != "github.com" {
		actionPinsLog.Print("Non-github.com host detected; disabling hardcoded action pin fallback")
		pinCtx.SkipHardcodedFallback = true
	}
	actionPinsLog.Printf("Built pin context: strictMode=%t, skipHardcodedFallback=%t", pinCtx.StrictMode, pinCtx.SkipHardcodedFallback)
	return pinCtx
}

// Only workflow projections inherit main-agent policy. A concrete role already
// owns its grants; in particular, a detector inherits only container redirects.
func (p actionPinServices) settings(input engineInput) *EngineRun {
	run := engineSettings(input)
	if _, workflow := input.(*WorkflowData); workflow && run != nil {
		run.engineRegistry = p.engineRegistry
		run.ActionPinMappings, run.ActionPinPrefixes = p.actions, p.prefixes
		run.ContainerPinMappings = p.containers
		run.StrictMode, run.AllowActionRefs, run.GHES = p.strict, p.allowRefs, p.ghes
		run.ValidateAWFConfig = p.validateAWF
	}
	return run
}

func (p actionPinServices) pinContext(data engineInput) *actionpins.PinContext {
	pinCtx := p.settings(data).pinContext(p)
	if pinCtx != nil {
		pinCtx.Ctx = ctxutil.OrBackground(p.ctx)
	}
	return pinCtx
}

func getActionPinForDataWithPins(repo string, input engineInput, pins actionPinServices) string {
	data := pins.settings(input)
	if data != nil {
		return getCachedActionPinWithPins(repo, data, pins)
	}
	return getActionPin(repo)
}

// getActionPin returns the pinned reference for the given repo.
//
// This is the preferred call site for code running inside a Compiler method because it
// reuses the compiler's shared cache/resolver and marks cached pins as used for pruning.
//
// If the compiler has an action cache and resolver, this method will check the cache for
// any existing entry and mark it as "used" for orphan pruning. This ensures compiler-generated
// action references (e.g., actions/cache/save in notify steps) are tracked.
func (c *Compiler) getActionPin(repo string) string {
	if c.ghesArtifactCompat {
		if pin, ok := actionpins.ResolveGHESActionPin(repo); ok {
			return pin
		}
	}

	// Check the cache for any existing entry for this repo (regardless of version).
	// Compiler-generated actions don't specify versions, so prefer a cached entry only
	// when it is at least as new as the latest embedded pin.
	cache := c.GetSharedActionCache()
	resolver := c.GetSharedActionResolver()
	latestEmbedded, hasEmbedded := getLatestActionPinByRepo(repo)
	if cache != nil {
		if cacheKey, entry, found := cache.FindAnyEntryForRepo(repo); found {
			if hasEmbedded {
				cachedVersion := semverutil.ParseVersion(entry.Version)
				embeddedVersion := semverutil.ParseVersion(latestEmbedded.Version)
				if cachedVersion == nil {
					actionPinsLog.Printf("Ignoring cache entry with unparseable cached version for compiler-generated action %s: cache=%s embedded=%s",
						repo, entry.Version, latestEmbedded.Version)
					return actionpins.FormatPinnedActionReference(repo, latestEmbedded.SHA, latestEmbedded.Version)
				}
				if embeddedVersion == nil {
					actionPinsLog.Printf("Using cached version for compiler-generated action %s because embedded version is unparseable: cache=%s embedded=%s",
						repo, entry.Version, latestEmbedded.Version)
					if resolver != nil {
						resolver.markCacheKeyForContext(c.ctx, cacheKey)
					}
					return actionpins.FormatPinnedActionReference(repo, entry.SHA, entry.Version)
				}
				if embeddedVersion.IsNewer(cachedVersion) {
					actionPinsLog.Printf("Ignoring stale cache entry for compiler-generated action %s: cache=%s embedded=%s",
						repo, entry.Version, latestEmbedded.Version)
					return actionpins.FormatPinnedActionReference(repo, latestEmbedded.SHA, latestEmbedded.Version)
				}
				// Equal or newer cached versions intentionally fall through to the cache entry below.
			}
			// Mark this cache key as used so it won't be pruned as orphaned
			if resolver != nil {
				resolver.markCacheKeyForContext(c.ctx, cacheKey)
			}
			return actionpins.FormatPinnedActionReference(repo, entry.SHA, entry.Version)
		}
	}

	// Fall back to embedded pins if no suitable cache entry exists
	return getActionPin(repo)
}

// mapPinnedUsesInYAML covers standalone generators which build action steps
// without a Compiler or WorkflowData. Only resolved uses references are changed.
func mapPinnedUsesInYAML(content string, mappings, prefixes map[string]string, warnings map[string]bool, resolver SHAResolver) (string, error) {
	return mapPinnedUsesWithContext(content, &actionpins.PinContext{Mappings: mappings, PrefixMappings: prefixes, Warnings: warnings, Resolver: resolver})
}

func mapPinnedUsesWithContext(content string, ctx *actionpins.PinContext) (string, error) {
	if len(ctx.Mappings) == 0 && len(ctx.PrefixMappings) == 0 {
		return content, nil
	}
	var mappingErr error
	exactMappedStep := false
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "      - ") {
			exactMappedStep = false
		}
		if markerIndex := strings.Index(line, exactPinMappingMarker); markerIndex >= 0 {
			exactMappedStep = true
			line = strings.Replace(line, " "+exactPinMappingMarker, "", 1)
			line = strings.Replace(line, exactPinMappingMarker, "", 1)
			if strings.HasPrefix(strings.TrimSpace(line), "uses:") {
				line = strings.TrimRight(line, " \t")
				if withoutCommentMarker, ok := strings.CutSuffix(line, "#"); ok {
					line = strings.TrimRight(withoutCommentMarker, " \t")
				}
			}
			if strings.TrimSpace(strings.TrimPrefix(line, "name:")) == "" ||
				strings.TrimSpace(strings.TrimPrefix(line, "      - name:")) == "" ||
				strings.TrimSpace(strings.TrimPrefix(line, "        name:")) == "" {
				if strings.HasPrefix(line, "      - name:") {
					line = "      - name: \"\""
				} else if strings.HasPrefix(line, "        name:") {
					line = "        name: \"\""
				} else {
					line = "name: \"\""
				}
			}
		}
		if exactMappedStep {
			lines[i] = line
			continue
		}
		mappedLine, err := mapPinnedUsesLine(line, ctx)
		if err != nil {
			mappingErr = err
			continue
		}
		lines[i] = mappedLine
	}
	return strings.Join(lines, "\n"), mappingErr
}

func mapPinnedUsesLine(line string, ctx *actionpins.PinContext) (string, error) {
	matches := pinnedUsesLine.FindStringSubmatch(line)
	if len(matches) >= 6 {
		captures := [6]string(matches)
		if captures[2] != captures[4] {
			return line, nil
		}
		indentation := captures[1]
		reference := captures[3] + captures[5]
		comment := captures[5]
		repo, version := pinnedUsesRepoAndSourceVersion(reference)
		if _, ok := ctx.Mappings[actionpins.FormatCacheKey(repo, version)]; ok {
			ref, err := actionpins.ResolveActionPin(repo, version, ctx)
			// A canceled lookup can still return a bundled fallback pin.
			if ctxErr := ctxutil.OrBackground(ctx.Ctx).Err(); ctxErr != nil {
				return line, ctxErr
			}
			if err != nil || ref == "" {
				if err == nil {
					err = errors.New("mapped target has no resolvable pin")
				}
				return line, fmt.Errorf("unable to resolve action pin mapping for %s@%s: %w", repo, version, err)
			}
			var hasComment bool
			reference, comment, hasComment = strings.Cut(ref, " # ")
			if hasComment {
				comment = " # " + comment
			}
		} else {
			reference = actionpins.ApplyResolvedActionPinPrefix(repo, captures[3], ctx)
		}
		if err := validateYAMLActionPin(reference); err != nil {
			return line, fmt.Errorf("invalid action pin reference for %s@%s: %w", repo, version, err)
		}
		if err := validateYAMLActionPin(comment); err != nil {
			return line, fmt.Errorf("invalid action pin comment for %s@%s: %w", repo, version, err)
		}
		if captures[2] != "" || !plainActionPinReference.MatchString(reference) {
			return indentation + "'" + escapeYAMLSingleQuoted(reference) + "'" + comment, nil
		}
		return indentation + reference + comment, nil
	}
	return line, nil
}

func pinnedUsesRepoAndSourceVersion(reference string) (string, string) {
	repo, suffix, _ := strings.Cut(reference, "@")
	_, version, _ := strings.Cut(suffix, " # ")
	version = strings.TrimSpace(version)
	if _, sourceVersion, found := strings.Cut(version, " (source "); found && strings.HasSuffix(sourceVersion, ")") {
		version = strings.TrimSuffix(sourceVersion, ")")
	}
	return repo, version
}

// getCachedActionPinFromResolver returns the pinned action reference for repo,
// preferring dynamic resolution via resolver over the embedded pins.
// For use within pkg/workflow when only a resolver is available (no WorkflowData).
func getCachedActionPinFromResolver(repo string, resolver SHAResolver) string {
	ctx := &actionpins.PinContext{}
	if resolver != nil {
		ctx.Resolver = resolver
	}
	return actionpins.ResolveLatestActionPin(repo, ctx)
}

// --------------------------------------------------------------------------
// Package-private API — delegates to pkg/actionpins with a host-bound PinContext
// --------------------------------------------------------------------------

// getLatestActionPinByRepo returns the latest ActionPin for a given repository, if any.
func getLatestActionPinByRepo(repo string) (ActionPin, bool) {
	return actionpins.GetLatestActionPinByRepo(repo)
}

// getEmbeddedContainerPin returns the pinned container image for a given image reference.
func getEmbeddedContainerPin(image string) (actionpins.ContainerPin, bool) {
	return actionpins.GetContainerPin(image)
}

// lookupContainerPin returns the ContainerPin for the given image, checking cache first
// then falling back to embedded pins. Returns false if the image is not pinned.
func lookupContainerPin(image string, cache *ActionCache) (ContainerPin, bool) {
	if cache != nil {
		if pin, ok := cache.GetContainerPin(image); ok {
			return pin, true
		}
	}
	if pin, ok := getEmbeddedContainerPin(image); ok {
		return pin, true
	}
	return ContainerPin{}, false
}

// resolveContainerImage returns the digest-pinned image reference when a cache or
// embedded container pin exists for image; otherwise it returns the original image.
// When data has ContainerPinMappings set (from aw.json container_pins), the source
// image is first redirected to the mapped replacement before pin resolution.
func resolveContainerImage(image string, data *WorkflowData) string {
	return resolveContainerImageWithPins(image, data, actionPinServices{})
}

func resolveContainerImageWithPins(image string, input engineInput, pins actionPinServices) string {
	data := pins.settings(input)
	if data != nil && len(data.ContainerPinMappings) > 0 {
		pinCtx := pins.pinContext(data)
		image = actionpins.ApplyContainerPinMapping(image, pinCtx)
	}
	if pin, ok := lookupContainerPin(image, pins.effectiveCache()); ok && pin.PinnedImage != "" {
		return pin.PinnedImage
	}
	return image
}

// resolveMCPGatewayContainerImage resolves container mappings and digest pins
// for MCP Gateway server images.
func resolveMCPGatewayContainerImage(image string, data *WorkflowData) string {
	return resolveContainerImageWithPins(image, data, actionPinServices{})
}

func resolveMCPGatewayContainerImageWithPins(image string, data *WorkflowData, pins actionPinServices) string {
	return resolveContainerImageWithPins(image, data, pins)
}

// resolveGatewayContainerFromMappings applies the container_pins redirect from
// the provided mappings map, preserving the replacement's digest.
// When mappings is nil or the image is not present in the map, the original
// image is returned unchanged.
func (pins actionPinServices) resolveGatewayContainerFromMappings(image string, mappings map[string]string) string {
	if len(mappings) == 0 {
		return image
	}
	return actionpins.ApplyContainerPinMapping(image, &actionpins.PinContext{
		ContainerMappings: mappings,
		Warnings:          pins.warnings,
		EmitWarning:       pins.emitWarning,
	})
}

// applyContainerPinMappingWithPins applies the container_pins redirect from aw.json
// if data has ContainerPinMappings set; otherwise returns image unchanged.
// Unlike resolveContainerImage this does not perform a digest lookup, making it
// suitable for runtime command generation where only the registry redirect is needed.
func applyContainerPinMappingWithPins(image string, input engineInput, pins actionPinServices) string {
	data := pins.settings(input)
	if data == nil || len(data.ContainerPinMappings) == 0 {
		return image
	}
	return actionpins.ApplyContainerPinMapping(image, pins.pinContext(data))
}

// getActionPinWithData returns the pinned action reference for a given action@version,
// delegating to pkg/actionpins with a host-bound PinContext.
func getActionPinWithData(actionRepo, version string, data *WorkflowData) (string, error) {
	return resolveActionPinWithPins(actionRepo, version, data, false, actionPinServices{})
}

func (c *Compiler) getActionPinWithData(actionRepo, version string, data *WorkflowData) (string, error) {
	return resolveActionPinWithPins(actionRepo, version, data, false, c.pinServices())
}

func (c *Compiler) getGeneratedActionPinWithData(actionRepo, version string, data *WorkflowData) (string, error) {
	return resolveActionPinWithPins(actionRepo, version, data, true, c.pinServices())
}

func resolveActionPinWithPins(actionRepo, version string, input engineInput, generated bool, pins actionPinServices) (string, error) {
	data := pins.settings(input)
	pinCtx := pinContextWithoutActionMappings(data, pins)
	if pinCtx != nil {
		if generated && pins.recordResolutionFailure != nil {
			pinCtx.RecordResolutionFailure = func(f actionpins.ResolutionFailure) {
				pins.recordResolutionFailure(GHAWManifestResolutionFailure{
					Repo: f.Repo, Ref: f.Ref, ErrorType: string(f.ErrorType), compilerGenerated: true,
				})
			}
		}
		if _, mapped := data.ActionPinMappings[actionpins.FormatCacheKey(actionRepo, version)]; mapped {
			pinCtx.GHES = false
			pinCtx.Mappings = data.ActionPinMappings
		}
	}
	ref, err := actionpins.ResolveActionPin(actionRepo, version, pinCtx)
	if err == nil && ref != "" && pins.hasExactActionPinMapping(actionRepo, version, data) {
		if !strings.Contains(ref, " # ") {
			ref += " #"
		}
		ref += " " + exactPinMappingMarker
	}
	return ref, err
}

func pinContextWithoutActionMappings(data *EngineRun, pins actionPinServices) *actionpins.PinContext {
	ctx := pins.pinContext(data)
	if ctx != nil {
		ctx.Mappings = nil
		ctx.PrefixMappings = nil
	}
	return ctx
}

// getCachedActionPin returns the pinned action reference for a given repository
// using workflow-level settings without compiler pin services.
func getCachedActionPin(repo string, input engineInput) string {
	return getCachedActionPinWithPins(repo, input, actionPinServices{})
}

func (c *Compiler) getCachedActionPin(repo string, input engineInput) string {
	return getCachedActionPinWithPins(repo, input, c.pinServices())
}

// getCachedActionPinWithPins returns the pinned action reference for a given repository,
// preferring the compiler's shared cache and resolver over embedded pins.
func getCachedActionPinWithPins(repo string, input engineInput, pins actionPinServices) string {
	data := pins.settings(input)
	pinCtx := pinContextWithoutActionMappings(data, pins)
	return resolveCachedActionPin(repo, pinCtx, pins.effectiveCache())
}

// The implicit version selected below is resolved a second time by actionpins.
// Keep that lookup on the same snapshot, including the embedded version fallback.
type frozenPinResolver struct {
	pins     map[string]ActionCacheEntry
	resolver *ActionResolver
}

func (r frozenPinResolver) ResolveSHA(ctx context.Context, repo, version string) (string, error) {
	key := formatActionCacheKey(repo, version)
	r.resolver.markCacheKeyForContext(ctx, key)
	if entry, ok := r.pins[key]; ok {
		return entry.SHA, nil
	}
	if sha, ok := lookupEmbeddedActionPin(repo, version); ok {
		return sha, nil
	}
	return "", fmt.Errorf("no pre-batch pin for %s", key)
}

func resolveCachedActionPin(repo string, pinCtx *actionpins.PinContext, cache *ActionCache) string {
	if pinCtx != nil && pinCtx.Resolver != nil && cache != nil {
		if pins := cache.frozenPinView(); pins != nil {
			if resolver, ok := pinCtx.Resolver.(*ActionResolver); ok {
				frozen := *pinCtx
				frozen.Resolver = frozenPinResolver{pins: pins, resolver: resolver}
				pinCtx = &frozen
			}
		}
		latestEmbedded, hasEmbedded := getLatestActionPinByRepo(repo)
		newestVersion := semverutil.ParseVersion(latestEmbedded.Version)
		version := latestEmbedded.Version
		if !hasEmbedded || newestVersion == nil {
			actionPinsLog.Printf("No valid embedded version baseline for cached action pin selection for %s", repo)
		} else {
			actionPinsLog.Printf("Comparing cached action pins for %s against embedded version %s", repo, latestEmbedded.Version)
			if _, entry, found := cache.FindNewestEntryForRepo(repo); found {
				cachedVersion := semverutil.ParseVersion(entry.Version)
				if cachedVersion == nil {
					actionPinsLog.Printf("Ignoring cached action pin with unparseable version for %s: cache=%s", repo, entry.Version)
				} else if cachedVersion.IsNewer(newestVersion) {
					actionPinsLog.Printf("Using newer cached action version for %s: cache=%s embedded=%s", repo, entry.Version, latestEmbedded.Version)
					version = entry.Version
				} else {
					actionPinsLog.Printf("Ignoring cached action version that is not newer for %s: cache=%s embedded=%s", repo, entry.Version, latestEmbedded.Version)
				}
			} else {
				actionPinsLog.Printf("No cached action pin found for %s", repo)
			}
			if version != latestEmbedded.Version {
				actionPinsLog.Printf("Resolving selected cached action version for %s: %s", repo, version)
				if ref, err := actionpins.ResolveActionPin(repo, version, pinCtx); err == nil && ref != "" {
					actionPinsLog.Printf("Resolved cached action pin for %s@%s: %s", repo, version, ref)
					return ref
				} else if err != nil {
					actionPinsLog.Printf("Failed to resolve cached action version for %s@%s; falling back: %v", repo, version, err)
				} else {
					actionPinsLog.Printf("Resolved cached action version for %s@%s to an empty pin; falling back", repo, version)
				}
			}
		}
	} else {
		actionPinsLog.Printf("No workflow action cache available for %s; resolving the latest action pin", repo)
	}
	ref := actionpins.ResolveLatestActionPin(repo, pinCtx)
	actionPinsLog.Printf("Using latest action pin for %s: %s", repo, ref)
	return ref
}

// --------------------------------------------------------------------------
// Step-level helpers that depend on WorkflowStep (stay in pkg/workflow)
// --------------------------------------------------------------------------

// warnIfOutdatedActionVersion emits a warning to stderr when rawVersion is a semver
// action-version tag (e.g. "v3", "v4.0.0") and a strictly newer version exists in the
// embedded action pins. The check is skipped when rawVersion is already a full SHA or a
// non-semver ref (branch name, etc.), and when the latest available version is not newer.
//
// Warnings are deduplicated per repo@version pair via the shared warnings map so that the
// same step appearing in multiple places (pre-steps, steps, post-steps) or across workflows
// in a batch compile only produces one diagnostic.
//
// Partial version tags (e.g. "v4" without minor/patch) are only flagged when the latest
// available major version is higher than the requested one; within the same major the tag
// is treated as a floating reference and no warning is emitted.
func warnIfOutdatedActionVersion(actionRepo, rawVersion, latestVersion string, data *WorkflowData) {
	warnIfOutdatedActionVersionWithPins(actionRepo, rawVersion, latestVersion, data, actionPinServices{})
}

func warnIfOutdatedActionVersionWithPins(actionRepo, rawVersion, latestVersion string, data *WorkflowData, pins actionPinServices) {
	if data == nil {
		return
	}

	// SHAs are already pinned to a specific commit — no version to compare.
	if gitutil.IsValidFullSHA(rawVersion) {
		return
	}
	// Only check recognised action version tags (vN, vN.M, vN.M.P).
	if !semverutil.IsActionVersionTag(rawVersion) {
		return
	}

	latestSemver := semverutil.ParseVersion(latestVersion)
	requestedSemver := semverutil.ParseVersion(rawVersion)
	if latestSemver == nil || requestedSemver == nil {
		return
	}

	// For tags without a patch component (e.g. "@v4", "@v4.1"), treat them as
	// floating references that resolve to the latest compatible patch within that
	// major version line (for major-only tags) or minor version line (for
	// major.minor tags). Only warn when the latest available major version is
	// higher — same-major newer minors/patches are not "outdated" for a floating tag.
	isPartialTag := strings.Count(strings.TrimPrefix(rawVersion, "v"), ".") < 2
	if isPartialTag {
		if latestSemver.Major <= requestedSemver.Major {
			return
		}
	} else if !latestSemver.IsNewer(requestedSemver) {
		return
	}

	cacheKey := "outdated:" + actionpins.FormatCacheKey(actionRepo, rawVersion)
	warningMsg := fmt.Sprintf("Action %s@%s is outdated; latest available version is %s.\n  Consider upgrading (update the version tag in your workflow file).",
		actionRepo, rawVersion, latestVersion)
	ctx := actionpins.PinContext{Warnings: pins.warnings, EmitWarning: pins.emitWarning}
	ctx.WarnOnce(cacheKey, warningMsg)
	actionPinsLog.Printf("Outdated action version detected: %s@%s (latest: %s)", actionRepo, rawVersion, latestVersion)
}

// applyActionPinToTypedStep applies SHA pinning to a WorkflowStep if it uses an action.
// Returns a modified copy of the step with pinned references.
// If the step doesn't use an action or the action is not pinned, returns the original step.
// Returns an error if the step uses an unversioned action reference with no available pin,
// because emitting such a reference would produce invalid GitHub Actions workflow syntax.
// Local (./...), self-repository ($/...), and Docker image (docker://...) refs are passed through as-is.
func applyActionPinToTypedStep(step *WorkflowStep, data *WorkflowData) (*WorkflowStep, error) {
	return applyActionPinToTypedStepWithPins(step, data, actionPinServices{})
}

func (c *Compiler) applyActionPinToTypedStep(step *WorkflowStep, data *WorkflowData) (*WorkflowStep, error) {
	return applyActionPinToTypedStepWithPins(step, data, c.pinServices())
}

func applyActionPinToTypedStepWithPins(step *WorkflowStep, data *WorkflowData, pins actionPinServices) (*WorkflowStep, error) {
	if step == nil || !step.IsUsesStep() {
		return step, nil
	}

	// Local (./...), self-repository ($/...), and Docker image (docker://...) references
	// are valid GitHub Actions syntax that cannot and should not be pinned — emit as-is.
	if strings.HasPrefix(step.Uses, "./") || strings.HasPrefix(step.Uses, "$/") || strings.HasPrefix(step.Uses, "docker://") {
		return step, nil
	}

	actionRepo := extractActionRepo(step.Uses)
	if actionRepo == "" {
		return step, nil
	}

	version := extractActionVersion(step.Uses)
	if version == "" {
		pin := getCachedActionPinWithPins(actionRepo, data, pins)
		if pin == "" {
			return nil, fmt.Errorf("unversioned action %q has no available pin; add a @ref (e.g. @v1) or include it in action-pins.json", actionRepo)
		}

		actionPinsLog.Printf("Pinned action: %s (no ref) -> %s", actionRepo, pin)
		result := step.Clone()
		result.Uses = pin
		return result, nil
	}

	// Strip the comment suffix before checking if it's already a SHA.
	// Uses strings like "repo@sha # version" are treated as already-pinned.
	rawVersion, _, _ := strings.Cut(version, " ")

	// Warn if the requested version is older than the latest available in embedded pins.
	if latestPin, hasLatest := getLatestActionPinByRepo(actionRepo); hasLatest {
		warnIfOutdatedActionVersionWithPins(actionRepo, rawVersion, latestPin.Version, data, pins)
	}

	pinnedRef, err := resolveActionPinWithPins(actionRepo, rawVersion, data, false, pins)
	if err != nil || pinnedRef == "" {
		if pins.hasExactActionPinMapping(actionRepo, rawVersion, data) {
			if err == nil {
				err = errors.New("mapped target has no resolvable pin")
			}
			return nil, fmt.Errorf("unable to resolve action pin mapping for %s@%s: %w", actionRepo, rawVersion, err)
		}
		actionPinsLog.Printf("Skipping pin for %s@%s: no pin available", actionRepo, rawVersion)
		return step, nil
	}

	actionPinsLog.Printf("Pinned action: %s@%s -> %s", actionRepo, rawVersion, pinnedRef)
	result := step.Clone()
	result.Uses = pinnedRef
	result.exactActionPinMapping = pins.hasExactActionPinMapping(actionRepo, rawVersion, data)
	return result, nil
}

func (pins actionPinServices) hasExactActionPinMapping(actionRepo, version string, input engineInput) bool {
	data := pins.settings(input)
	if data == nil {
		return false
	}
	_, ok := data.ActionPinMappings[actionpins.FormatCacheKey(actionRepo, version)]
	return ok
}

// applyActionPinsToTypedSteps applies SHA pinning to a slice of typed WorkflowStep pointers.
// Returns a new slice with pinned references, or an error if any step has an unversioned
// action reference with no available pin.
func applyActionPinsToTypedSteps(steps []*WorkflowStep, data *WorkflowData) ([]*WorkflowStep, error) {
	return applyActionPinsToTypedStepsWithPins(steps, data, actionPinServices{})
}

func (c *Compiler) applyActionPinsToTypedSteps(steps []*WorkflowStep, data *WorkflowData) ([]*WorkflowStep, error) {
	pins := c.pinServices()
	if !c.compileState.active && data != nil {
		pins.recordResolutionFailure = func(f GHAWManifestResolutionFailure) {
			data.Document.UnresolvedActions = append(data.Document.UnresolvedActions, actionpins.ResolutionFailure{
				Repo: f.Repo, Ref: f.Ref, ErrorType: actionpins.ResolutionErrorType(f.ErrorType),
			})
		}
	}
	return applyActionPinsToTypedStepsWithPins(steps, data, pins)
}

func applyActionPinsToTypedStepsWithPins(steps []*WorkflowStep, data *WorkflowData, pins actionPinServices) ([]*WorkflowStep, error) {
	if steps == nil {
		return nil, nil
	}

	result := make([]*WorkflowStep, 0, len(steps))
	for _, step := range steps {
		if step == nil {
			result = append(result, nil)
			continue
		}
		pinned, err := applyActionPinToTypedStepWithPins(step, data, pins)
		if err != nil {
			return nil, err
		}
		result = append(result, pinned)
	}
	return result, nil
}
