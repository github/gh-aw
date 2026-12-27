package workflow

import (
	"context"
	"os"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/scanfindings"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

// SetContext sets the default for subsequent operations. An active file keeps
// its request, including the cancellation signal used by remote imports.
func (c *Compiler) SetContext(ctx context.Context) {
	if c.worker != nil {
		ctx = actioncache.WithActionPinUsage(ctx, &c.worker.actionUsage)
	}
	c.ctx = ctx
	if c.importCache != nil {
		c.importCache.SetContext(ctx)
	}
}

// requestContext returns the active request context for network operations,
// using the host captured in the build settings.
func (c *buildSettings) requestContext(ctx context.Context) context.Context {
	return ghcli.WithHost(ctx, c.defaultGHHost)
}

// IsNoEmit reports whether compilation skips generating lock files.
func (c *buildSettings) IsNoEmit() bool {
	return c.noEmit
}

// GetActionMode returns the current action mode
func (c *buildSettings) GetActionMode() ActionMode {
	return c.actionMode
}

func (c *buildSettings) effectiveStrictMode() bool {
	return c.strictMode
}

// GetActionTag returns the action tag override (empty if not set)
func (c *buildSettings) GetActionTag() string {
	return c.actionTag
}

// effectiveActionsRepo returns the actions repository to use for action mode references.
// Returns the override if set, otherwise returns the default GitHubActionsOrgRepo constant.
func (c *buildSettings) effectiveActionsRepo() string {
	if c.actionsRepo != "" {
		return c.actionsRepo
	}
	return GitHubActionsOrgRepo
}

// EffectiveActionsRepo returns the actions repository used for action mode references.
// Returns the override if set, otherwise returns the default GitHubActionsOrgRepo.
func (c *Compiler) EffectiveActionsRepo() string {
	return c.effectiveActionsRepo()
}

// GetVersion returns the version string used by the compiler
func (c *buildSettings) GetVersion() string {
	return c.version
}

func recordLowSeverityWarning(report *diagnostics.Reporter, path, message string) {
	report.RecordDiagnostic(CompilerDiagnostic{Path: path, Level: "warning", Message: message, Severity: scanfindings.SeverityLow})
	report.IncrementWarningCount()
	report.LowSeverityWarnings++
}

// SetWorkflowIdentifier sets the default schedule identity until replaced.
func (c *fileContext) SetWorkflowIdentifier(identifier string) {
	c.workflowIdentifier = identifier
}

// SetRepositorySlug sets the default for scheduling, repository checks and
// post-processing. Parsing and compiling do not clear or replace this default.
func (c *fileContext) SetRepositorySlug(slug string) {
	c.repositorySlug = slug
}

// IsRepositorySlugLocked reports whether the repository slug has been locked
// via the schedule seed and must not be overridden by per-file detection.
func (c *buildSettings) IsRepositorySlugLocked() bool {
	return c.repositorySlugLocked
}

// SetRepositorySlugIfUnlocked sets the repository slug only when it has not been
// locked via the schedule seed.  This is the method per-file git-remote detection
// should call so that an explicit --schedule-seed flag is never overridden.
func (c *Compiler) SetRepositorySlugIfUnlocked(slug string) {
	if !c.repositorySlugLocked {
		c.SetRepositorySlug(slug)
	}
}

// GetRepositorySlug returns the repository slug (owner/repo) set on this compiler instance.
func (c *fileContext) GetRepositorySlug() string {
	return c.repositorySlug
}

var newCompilerActionResolver = actioncache.NewActionResolverForHost

// ensureSharedActionCacheAndResolver lazily initializes (on first call) and returns the
// compiler's shared ActionCache and ActionResolver pair. The resolver always wraps the
// returned cache, so both values are initialized and returned together to keep that
// pairing explicit; all workflows compiled by this compiler instance share the same
// in-memory cache.
func (c *Compiler) ensureSharedActionCacheAndResolver() (*actioncache.ActionCache, *actioncache.ActionResolver) {
	if c.actionCache == nil {
		c.actionCache = c.loadActionCache(c.forceRefreshActionPins)
		c.actionResolver = newCompilerActionResolver(c.actionCache, c.defaultGHHost)
		logTypes.Print("Initialized shared action cache and resolver for compiler")
	} else if c.forceRefreshActionPins {
		logTypes.Print("Force refresh action pins: clearing existing cache once for this run")
		c.actionCache.ClearEntries()
		if c.actionResolver != nil {
			c.actionResolver.ResetResolutionMemo()
		}
	}
	c.forceRefreshActionPins = false
	return c.actionCache, c.actionResolver
}

func (c *buildSettings) loadActionCache(forceRefresh bool) *actioncache.ActionCache {
	// Use git root if provided, otherwise fall back to current working directory
	baseDir := c.gitRoot
	if baseDir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			cwd = "."
		}
		baseDir = cwd
	}
	cache := actioncache.NewActionCache(baseDir)

	// Load existing cache unless force refresh is enabled
	if !forceRefresh {
		_ = cache.Load() // Ignore errors if cache doesn't exist
	} else {
		logTypes.Print("Force refresh action pins enabled: skipping cache load and will resolve all actions dynamically")
	}
	return cache
}

// getSharedImportCache returns the shared import cache, initializing it on first use
// This ensures all workflows compiled by this compiler instance share the same import cache
func (c *Compiler) getSharedImportCache() *parser.ImportCache {
	if c.activeImports != nil {
		return c.activeImports
	}
	return c.operation.getSharedImportCache()
}

func (c *operation) getSharedImportCache() *parser.ImportCache {
	return c.sharedImports(c.gitRoot, c.readOnly, &c.report)
}

func (c *fileContext) sharedImports(root string, readOnly bool, report *diagnostics.Reporter) *parser.ImportCache {
	if c.importCache == nil {
		baseDir := root
		if baseDir == "" {
			cwd, err := os.Getwd()
			if err != nil {
				cwd = "."
			}
			baseDir = cwd
		}
		c.importCache = parser.NewImportCache(baseDir)
		c.importCache.SetContext(c.ctx)
		logTypes.Print("Initialized shared import cache for compiler")
	}
	c.importCache.SetReadOnly(readOnly)
	c.importCache.SetDiagnosticSink(report.Notice)
	return c.importCache
}

// GetSharedActionCache returns the shared action cache used by this compiler instance.
// The cache is lazily initialized on first access and shared across all workflows.
// This allows action SHA validation and other operations to reuse cached resolutions.
func (c *Compiler) GetSharedActionCache() *actioncache.ActionCache {
	cache, _ := c.ensureSharedActionCacheAndResolver()
	return cache
}

// GetSharedActionResolver returns the shared action resolver used by this compiler instance.
// The resolver is lazily initialized on first access and shared across all workflows.
// It tracks which cache keys were used during compilation, enabling orphaned-entry pruning.
func (c *Compiler) GetSharedActionResolver() *actioncache.ActionResolver {
	_, resolver := c.ensureSharedActionCacheAndResolver()
	return resolver
}

// GetSharedActionPinWarnings returns the shared action pin warning deduplication map
// used by this compiler instance across all workflows in a batch compile.
func (c *operation) GetSharedActionPinWarnings() map[string]struct{} {
	return actionPinWarnings(&c.report)
}

func actionPinWarnings(report *diagnostics.Reporter) map[string]struct{} {
	if report.ActionPinWarnings == nil {
		report.ActionPinWarnings = make(map[string]struct{})
	}
	return report.ActionPinWarnings
}

// pinServices returns the compiler's currently attached action-pinning services
// without triggering lazy disk loading of the action cache.
func (c *resolver) pinServices() actionPinServices {
	if c == nil {
		return actionPinServices{}
	}
	return c.pinServicesFor(c.engineBinding)
}

func (c *resolver) pinServicesFor(engines engineBinding) actionPinServices {
	return c.engineServices(engines, c.newActionReferences(nil))
}

func (c *operation) newActionReferences(evidence *pinEvidence) actionReferences {
	refs := actionReferences{
		actions: c.repositoryPins.actions, prefixes: c.repositoryPins.prefixes,
		actionMode: c.GetActionMode(), strict: c.effectiveStrictMode(),
		allowRefs: c.allowActionRefs, ghes: c.ghesArtifactCompat,
		ctx: c.requestContext(c.ctx), cache: c.actionCache, resolver: c.actionResolver,
		warnings: actionPinWarnings(&c.report), emitWarning: pinWarningServices(&c.report, c.pinWarning).emitWarning,
	}
	if evidence != nil {
		refs.recordGeneratedRef = evidence.recordGeneratedActionRef
		refs.recordResolutionFailure = evidence.recordActionResolutionFailure
	}
	refs.generated = actionrefs.New(*refs.context(), refs.cache)
	return refs
}

func (c *compilation) references() actionReferences {
	// Standalone builders without a supplied resolver must not start making
	// GitHub requests. Full compiles bind their resolver in beginCompilation.
	if c.refs.ctx == nil {
		if c.settings.actionResolver == nil {
			if c.settings.actionCache == nil {
				c.settings.actionCache = c.settings.loadActionCache(c.settings.forceRefreshActionPins)
			}
			c.settings.actionResolver = actioncache.NewOfflineActionResolver(c.settings.actionCache)
		}
		return c.settings.newActionReferences(c.compileState.pins)
	}
	return c.refs
}

func (c *compilation) getActionPin(repo string) string {
	return c.references().generated.StrictPin(repo)
}

func (c *operation) engineServices(engines engineBinding, refs actionReferences) actionPinServices {
	services := actionPinServices{diagnosticSink: diagnosticSink(c.report.Sink), actionReferences: refs, containers: c.repositoryPins.containers}
	services.validateAWF = !c.skipValidation
	services.useSamples = c.useSamples
	services.trial = c.effectiveTrial()
	services.compiledVersion = c.emittedVersion()
	build := c.compilerBuild
	services.build = &build
	services.engineRegistry = engines.engineRegistry
	return services
}

func (c *compilation) pinServices() actionPinServices {
	return c.pinServicesFor(c.engines)
}

func (c *compilation) pinServicesFor(engines engineBinding) actionPinServices {
	services := c.settings.engineServices(engines, c.references())
	services.installedVersion = engines.installedVersion
	services.recordDockerImages = c.compileState.pins.recordDockerImages
	if cache := c.compileState.cache; cache != nil {
		services.allowedDomains = cache.agentDomains
	}
	return services
}

func pinWarningServices(report *diagnostics.Reporter, pinWarning func(key, message string)) actionPinServices {
	services := actionPinServices{diagnosticSink: diagnosticSink(report.Sink)}
	if pinWarning != nil {
		services.warnings = report.ActionPinWarnings
		services.emitWarning = pinWarning
	} else if sink := diagnosticSink(report.Sink); sink.Writer != nil {
		services.emitWarning = func(_ string, line string) { sink.emitDiagnostic(line) }
	}
	return services
}
