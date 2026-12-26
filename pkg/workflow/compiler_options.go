package workflow

import (
	"context"
	"io"
	"maps"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/ghcli"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
)

var compilerOptionsLog = logger.New("workflow:compiler_options")

// CompilerOption is a functional option for configuring a Compiler
type CompilerOption func(*CompilerOptions)

// WithDiagnosticSink redirects formatted compiler messages, including their
// trailing newlines. A nil writer uses the current standard error stream.
func WithDiagnosticSink(w io.Writer) CompilerOption {
	return func(c *CompilerOptions) { c.DiagnosticSink = w }
}

// WithVerbose sets the verbose logging flag
func WithVerbose(verbose bool) CompilerOption {
	return func(c *CompilerOptions) { c.Verbose = verbose }
}

// WithEngineOverride sets the AI engine override
func WithEngineOverride(engine string) CompilerOption {
	return func(c *CompilerOptions) { c.EngineOverride = engine }
}

// WithSkipValidation configures whether to skip schema validation
func WithSkipValidation(skip bool) CompilerOption {
	return func(c *CompilerOptions) { c.Validate = !skip }
}

// WithLint enables built-in AST linting without changing compiler validation.
func WithLint(enabled bool) CompilerOption {
	return func(c *CompilerOptions) { c.Lint = enabled }
}

// WithNoEmit configures whether to validate without generating lock files
func WithNoEmit(noEmit bool) CompilerOption {
	return func(c *CompilerOptions) { c.NoEmit = noEmit }
}

// WithFailFast configures whether to stop at first validation error
func WithFailFast(failFast bool) CompilerOption {
	return func(c *CompilerOptions) { c.FailFast = failFast }
}

// WithWorkflowIdentifier sets the identifier for the current workflow being compiled
func WithWorkflowIdentifier(identifier string) CompilerOption {
	return func(c *CompilerOptions) { c.WorkflowIdentifier = identifier }
}

// WithVersion sets the compiler version, used to determine action mode and version-specific behavior
func WithVersion(version string) CompilerOption {
	return func(c *CompilerOptions) { c.Version = version }
}

// WithDefaultGHHost supplies the repository host when GH_HOST is unset.
func WithDefaultGHHost(host string) CompilerOption {
	return func(c *CompilerOptions) { c.DefaultGHHost = &host }
}

// WithEngineCatalog snapshots the base registrations for each workflow.
// Registered engines and definitions must be immutable after construction.
func WithEngineCatalog(catalog *EngineCatalog) CompilerOption {
	return func(c *CompilerOptions) { c.EngineCatalog = catalog }
}

// CompilerOptions is copied at construction. Services are shared, not owned by the compiler.
type CompilerOptions struct {
	Verbose, Quiet, BatchMode                                            bool
	EngineOverride, WorkflowIdentifier, Version                          string
	Validate, Lint, NoEmit, ReadOnly, FailFast                           bool
	StrictMode, AllowActionRefs, RequireDocker, RequireSelfHostedRunners bool
	Approve, ForceStaged, DryRun, TrialMode, UseSamples                  bool
	EnvironmentOverride, TrialLogicalRepoSlug                            string
	RefreshStopTime, ForceRefreshActionPins, NoLogo, GHESCompat          bool
	Split, SplitSet                                                      bool // SplitSet distinguishes explicit false from inheritance.
	ActionMode                                                           ActionMode
	ActionTag, ActionsRepo                                               string
	RepositorySlug                                                       string
	RepositorySlugLocked                                                 bool
	PriorManifests                                                       map[string]*lockmanifest.Manifest
	FileTracker                                                          FileCreationTracker
	ActionAdvisoryChecker                                                *actioncache.ActionAdvisoryChecker
	ConfiguredModelValidator                                             func(*WorkflowData) []string
	DefaultGHHost                                                        *string        // Nil uses the CLI default; empty selects the public host.
	EngineCatalog                                                        *EngineCatalog // Registrations are copied at construction.
	DiagnosticSink                                                       io.Writer      // nil uses the current standard error stream
}

// NewCompiler keeps the functional constructor for callers with a few overrides.
func NewCompiler(opts ...CompilerOption) *Compiler {
	var options CompilerOptions
	for _, opt := range opts {
		opt(&options)
	}
	return NewFileCompiler(options)
}

// NewFileCompiler creates the file host used by CLI compilation.
func NewFileCompiler(o CompilerOptions) *Compiler {
	compilerOptionsLog.Printf("Creating file compiler: version=%s action_mode=%s validate=%t no_emit=%t", o.Version, o.ActionMode, o.Validate, o.NoEmit)
	build := defaultCompilerBuild()
	if o.Version != "" {
		build.version = o.Version
	}
	if o.ActionMode == "" {
		o.ActionMode = build.detectActionMode(lookupProcessEnv)
		compilerOptionsLog.Printf("Detected action mode: %s", o.ActionMode)
	}
	defaultHost := ghcli.DefaultHost()
	if o.DefaultGHHost != nil {
		defaultHost = *o.DefaultGHHost
	}
	var baseCatalog *EngineCatalog
	if o.EngineCatalog != nil {
		baseCatalog = o.EngineCatalog.clone()
	} else {
		baseCatalog = NewEngineCatalog(NewEngineRegistry())
	}
	baseCatalog.version = build.version
	baseCatalog.offline = false
	requireSelfHosted, runnerPolicyErr := compilerenv.ResolveRequireSelfHostedRunners()
	c := &Compiler{
		fileTracker: o.FileTracker,
		resolver: resolver{engineBinding: engineBinding{engineRegistry: baseCatalog.registry, engineCatalog: baseCatalog}, operation: operation{
			compilerServices: compilerServices{
				runnerPolicyErr:          runnerPolicyErr,
				configuredModelValidator: o.ConfiguredModelValidator,
				ownerTypeCache:           &ownerTypeCache{entries: make(map[string]string)},
				actionAdvisories:         o.ActionAdvisoryChecker,
				forceRefreshActionPins:   o.ForceRefreshActionPins,
				ghesCompat:               o.GHESCompat,
			},
			buildSettings: buildSettings{
				fixedOptions: fixedOptions{
					compilerBuild: build, defaultGHHost: defaultHost, gitRoot: findGitRoot(),
					verbose: o.Verbose, quiet: o.Quiet, batchMode: o.BatchMode,
					engineOverride: o.EngineOverride, repositorySlugLocked: o.RepositorySlugLocked,
					skipValidation: !o.Validate, lint: o.Lint, noEmit: o.NoEmit, readOnly: o.ReadOnly, failFast: o.FailFast,
					allowActionRefs: o.AllowActionRefs, requireDocker: o.RequireDocker,
					requireSelfHosted: requireSelfHosted || o.RequireSelfHostedRunners, approve: o.Approve,
					refreshStopTime: o.RefreshStopTime,
					noLogo:          o.NoLogo,
					actionTag:       o.ActionTag, actionsRepo: o.ActionsRepo, splitSet: o.SplitSet,
				},
				actionMode:           o.ActionMode,
				strictMode:           o.StrictMode,
				forceStaged:          o.ForceStaged,
				dryRun:               o.DryRun,
				trialMode:            o.TrialMode,
				useSamples:           o.UseSamples,
				environmentOverride:  o.EnvironmentOverride,
				trialLogicalRepoSlug: o.TrialLogicalRepoSlug,
				split:                o.Split,
			},

			report:      diagnostics.Reporter{Sink: diagnostics.Sink{Writer: o.DiagnosticSink}},
			fileContext: fileContext{ctx: context.Background(), workflowIdentifier: o.WorkflowIdentifier, repositorySlug: o.RepositorySlug},
		}},
	}
	c.initLocalState(o.PriorManifests)
	return c
}

// Hosts and workers own their bookkeeping, even when they share lookup services.
func (c *Compiler) initLocalState(prior map[string]*lockmanifest.Manifest) {
	c.report.Batch = diagnostics.NewBatch()
	c.report.ActionPinWarnings = make(map[string]struct{})
	c.report.PermissionWarningShown = make(map[string]string)
	c.priorManifests = make(map[string]*lockmanifest.Manifest, len(prior))
	maps.Copy(c.priorManifests, prior)
}

// NewStringCompiler creates the non-publishing editor and Wasm host.
func NewStringCompiler(identifier string) *Compiler {
	compilerOptionsLog.Printf("Creating string compiler: identifier=%s", identifier)
	c := NewFileCompiler(CompilerOptions{NoEmit: true, ReadOnly: true, WorkflowIdentifier: identifier})
	c.stringInput = true
	c.actionResolver = actioncache.NewOfflineActionResolver(c.GetSharedActionCache())
	return c
}
