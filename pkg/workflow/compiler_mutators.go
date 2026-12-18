package workflow

import (
	"context"
	"os"

	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/scanfindings"
)

// SetContext sets the default for subsequent operations. An active file keeps
// its request, including the cancellation signal used by remote imports.
func (c *Compiler) SetContext(ctx context.Context) {
	if c.worker != nil {
		ctx = context.WithValue(ctxutil.OrBackground(ctx), actionUsageKey{}, &c.worker.actionUsage)
	}
	c.ctx = ctx
	if c.importCache != nil && !c.importRequestBound {
		c.importCache.SetContext(ctx)
	}
}

// The empty default is meaningful: a public-host request must not inherit a
// later CLI default when a resolver creates its gh subprocess.
type defaultGHHostKey struct{}

func requestDefaultGHHost(ctx context.Context) string {
	if ctx != nil {
		if host, ok := ctx.Value(defaultGHHostKey{}).(string); ok {
			return host
		}
	}
	return getDefaultGHHost()
}

func requestGHHost(ctx context.Context) string {
	if host := lookupProcessEnv("GH_HOST"); host != "" {
		return host
	}
	return requestDefaultGHHost(ctx)
}

// requestContext returns the active request context for network operations,
// defaulting to context.Background() when the compiler or its context is nil.
func (c *compilerInputs) requestContext() context.Context {
	if c == nil {
		return context.Background()
	}
	return context.WithValue(ctxutil.OrBackground(c.currentInputs().ctx), defaultGHHostKey{}, c.defaultGHHost)
}

// IsNoEmit reports whether compilation skips generating lock files.
func (c *Compiler) IsNoEmit() bool {
	return c.noEmit
}

// UseSplitMode preserves the mode of an existing central lock for just one
// compile, without changing the batch default for subsequent workflows.
func (c *Compiler) UseSplitMode() func() {
	previous := c.split
	c.split = true
	return func() { c.split = previous }
}

// GetActionMode returns the current action mode
func (c *compilerInputs) GetActionMode() ActionMode {
	return c.actionMode
}

func (c *compilerInputs) effectiveStrictMode() bool {
	return c.strictMode
}

// GetActionTag returns the action tag override (empty if not set)
func (c *compilerInputs) GetActionTag() string {
	return c.actionTag
}

// effectiveActionsRepo returns the actions repository to use for action mode references.
// Returns the override if set, otherwise returns the default GitHubActionsOrgRepo constant.
func (c *compilerInputs) effectiveActionsRepo() string {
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
func (c *Compiler) GetVersion() string {
	return c.version
}

// IncrementWarningCount increments the warning counter
func (c *compilerInputs) IncrementWarningCount() {
	c.reporting().warningCount++
}

// IncrementExperimentalWarningCount records a feature notice without changing its visibility.
func (c *compilerInputs) IncrementExperimentalWarningCount() {
	c.IncrementWarningCount()
	c.experimentalWarnings++
}

func (c *compilerInputs) recordLowSeverityWarning(path, message string) {
	c.recordDiagnostic(CompilerDiagnostic{Path: path, Level: "warning", Message: message, Severity: scanfindings.SeverityLow})
	c.warningCount++
	c.lowSeverityWarnings++
}

// ResetWarningCount resets the warning counter to zero
func (c *compilerInputs) ResetWarningCount() {
	if c.batchState == nil {
		return
	}
	c.warningCount = 0
	c.experimentalWarnings = 0
	c.lowSeverityWarnings = 0
	c.engineReleaseMetadataWarnings = 0
	c.engineReleaseDetails = nil
}

// SetWorkflowIdentifier sets the default schedule identity until replaced.
func (c *Compiler) SetWorkflowIdentifier(identifier string) {
	c.workflowIdentifier = identifier
}

// SetRepositorySlug sets the default for scheduling, repository checks and
// post-processing. Parsing and compiling do not clear or replace this default.
func (c *Compiler) SetRepositorySlug(slug string) {
	c.repositorySlug = slug
}

// IsRepositorySlugLocked reports whether the repository slug has been locked
// via the schedule seed and must not be overridden by per-file detection.
func (c *Compiler) IsRepositorySlugLocked() bool {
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
func (c *Compiler) GetRepositorySlug() string {
	return c.repositorySlug
}

// AddSafeUpdateWarning appends a safe update warning to the compiler's accumulated list.
// Callers should invoke this when a safe update violation is detected instead of
// returning a compilation error, so that compilation still succeeds and the agent
// receives actionable guidance.
func (c *compilerInputs) AddSafeUpdateWarning(warning string) {
	report := c.reporting()
	report.safeUpdateWarnings = append(report.safeUpdateWarnings, warning)
}

// ensureSharedActionCacheAndResolver lazily initializes (on first call) and returns the
// compiler's shared ActionCache and ActionResolver pair. The resolver always wraps the
// returned cache, so both values are initialized and returned together to keep that
// pairing explicit; all workflows compiled by this compiler instance share the same
// in-memory cache.
func (c *compilerInputs) ensureSharedActionCacheAndResolver() (*ActionCache, *ActionResolver) {
	if c.actionCache == nil {
		// Initialize cache and resolver on first use
		// Use git root if provided, otherwise fall back to current working directory
		baseDir := c.gitRoot
		if baseDir == "" {
			cwd, err := os.Getwd()
			if err != nil {
				cwd = "."
			}
			baseDir = cwd
		}
		c.actionCache = NewActionCache(baseDir)

		// Load existing cache unless force refresh is enabled
		if !c.forceRefreshActionPins {
			_ = c.actionCache.Load() // Ignore errors if cache doesn't exist
		} else {
			logTypes.Print("Force refresh action pins enabled: skipping cache load and will resolve all actions dynamically")
			// Mark as cleared since we skipped loading
			c.actionCacheCleared = true
		}

		c.actionResolver = NewActionResolver(c.actionCache)
		host := c.defaultGHHost
		c.actionResolver.lookup = func(ctx context.Context, repo, version string) (string, error) {
			return resolveFromGitHub(context.WithValue(ctx, defaultGHHostKey{}, host), repo, version)
		}
		logTypes.Print("Initialized shared action cache and resolver for compiler")
	} else if c.forceRefreshActionPins && !c.actionCacheCleared {
		// If cache already exists but force refresh is set and we haven't cleared it yet, clear it once
		logTypes.Print("Force refresh action pins: clearing existing cache once for this run")
		c.actionCache.clearEntries()
		if c.actionResolver != nil {
			c.actionResolver.ResetResolutionMemo()
		}
		c.actionCacheCleared = true
	}
	return c.actionCache, c.actionResolver
}

// getSharedImportCache returns the shared import cache, initializing it on first use
// This ensures all workflows compiled by this compiler instance share the same import cache
func (c *compilerInputs) getSharedImportCache() *parser.ImportCache {
	if c.importCache == nil {
		baseDir := c.gitRoot
		if baseDir == "" {
			cwd, err := os.Getwd()
			if err != nil {
				cwd = "."
			}
			baseDir = cwd
		}
		c.importCache = parser.NewImportCache(baseDir)
		c.importCache.SetContext(c.currentInputs().ctx)
		logTypes.Print("Initialized shared import cache for compiler")
	}
	c.importCache.SetReadOnly(c.readOnly)
	c.importCache.SetDiagnosticSink(c.emitDiagnostic)
	return c.importCache
}

// GetSharedActionCache returns the shared action cache used by this compiler instance.
// The cache is lazily initialized on first access and shared across all workflows.
// This allows action SHA validation and other operations to reuse cached resolutions.
func (c *compilerInputs) GetSharedActionCache() *ActionCache {
	cache, _ := c.ensureSharedActionCacheAndResolver()
	return cache
}

// GetSharedActionResolver returns the shared action resolver used by this compiler instance.
// The resolver is lazily initialized on first access and shared across all workflows.
// It tracks which cache keys were used during compilation, enabling orphaned-entry pruning.
func (c *compilerInputs) GetSharedActionResolver() *ActionResolver {
	_, resolver := c.ensureSharedActionCacheAndResolver()
	return resolver
}

// GetSharedActionPinWarnings returns the shared action pin warning deduplication map
// used by this compiler instance across all workflows in a batch compile.
func (c *compilerInputs) GetSharedActionPinWarnings() map[string]bool {
	if c.actionPinWarnings == nil {
		c.actionPinWarnings = make(map[string]bool)
	}
	return c.actionPinWarnings
}

// pinServices returns the compiler's currently attached action-pinning services
// without triggering lazy disk loading of the action cache.
func (c *compilerInputs) pinServices() actionPinServices {
	if c == nil {
		return actionPinServices{}
	}
	return c.pinServicesFor(c.engineBinding)
}

func (c *compilerInputs) pinServicesFor(engines engineBinding) actionPinServices {
	if c.actionPinWarnings == nil {
		c.actionPinWarnings = make(map[string]bool)
	}
	services := c.pinWarningServices()
	services.repositoryPins = c.repositoryPins
	services.actionMode = c.GetActionMode()
	services.strict = c.effectiveStrictMode()
	services.allowRefs = c.allowActionRefs
	services.ghes = c.ghesArtifactCompat
	services.validateAWF = !c.skipValidation
	services.useSamples = c.useSamples
	services.trial = c.effectiveTrial()
	services.ctx = c.requestContext()
	services.cache = c.actionCache
	services.resolver = c.actionResolver
	services.warnings = c.actionPinWarnings
	services.compiledVersion = c.emittedVersion()
	build := c.compilerBuild
	services.build = &build
	services.engineRegistry = engines.engineRegistry
	return services
}

func (c *compilation) pinServices() actionPinServices {
	return c.pinServicesFor(c.engineBinding)
}

func (c *compilation) pinServicesFor(engines engineBinding) actionPinServices {
	services := c.compilerInputs.pinServicesFor(engines)
	services.useSamples = c.compileState.policy.UseSamples
	services.recordGeneratedRef = c.compileState.pins.recordGeneratedActionRef
	services.recordResolutionFailure = c.compileState.pins.recordActionResolutionFailure
	services.recordDockerImages = c.compileState.pins.recordDockerImages
	if cache := c.compileState.cache; cache != nil {
		services.allowedDomains = cache.agentDomains
	}
	return services
}

func (c *compilerInputs) pinWarningServices() actionPinServices {
	services := actionPinServices{diagnosticSink: c.diagnosticSink}
	if c.worker != nil {
		services.warnings = c.actionPinWarnings
		services.emitWarning = c.worker.emitPinWarning
	} else if sink := c.diagnosticSink; sink.writer != nil {
		services.emitWarning = func(_ string, line string) { sink.emitDiagnostic(line) }
	}
	return services
}
