package workflow

import (
	"context"
)

// CompilerOption is a functional option for configuring a Compiler
type CompilerOption func(*Compiler)

// WithVerbose sets the verbose logging flag
func WithVerbose(verbose bool) CompilerOption {
	return func(c *Compiler) { c.verbose = verbose }
}

// WithEngineOverride sets the AI engine override
func WithEngineOverride(engine string) CompilerOption {
	return func(c *Compiler) { c.engineOverride = engine }
}

// WithSkipValidation configures whether to skip schema validation
func WithSkipValidation(skip bool) CompilerOption {
	return func(c *Compiler) { c.skipValidation = skip }
}

// WithLint enables built-in AST linting without changing compiler validation.
func WithLint(enabled bool) CompilerOption {
	return func(c *Compiler) { c.lint = enabled }
}

// WithNoEmit configures whether to validate without generating lock files
func WithNoEmit(noEmit bool) CompilerOption {
	return func(c *Compiler) { c.noEmit = noEmit }
}

// WithFailFast configures whether to stop at first validation error
func WithFailFast(failFast bool) CompilerOption {
	return func(c *Compiler) { c.failFast = failFast }
}

// WithWorkflowIdentifier sets the identifier for the current workflow being compiled
func WithWorkflowIdentifier(identifier string) CompilerOption {
	return func(c *Compiler) { c.workflowIdentifier = identifier }
}

// WithVersion sets the compiler version, used to determine action mode and version-specific behavior
func WithVersion(version string) CompilerOption {
	return func(c *Compiler) { c.version = version }
}

// WithDefaultGHHost supplies the repository host when GH_HOST is unset.
func WithDefaultGHHost(host string) CompilerOption {
	return func(c *Compiler) { c.defaultGHHost = host }
}

// WithEngineCatalog snapshots the base registrations for each workflow.
// Registered engines and definitions must be immutable after construction.
func WithEngineCatalog(catalog *EngineCatalog) CompilerOption {
	return func(c *Compiler) { c.baseCatalog = catalog.clone() }
}

// NewCompiler creates a new workflow compiler with functional options.
// By default, it auto-detects the version and action mode.
//
// Available options:
//   - WithVerbose: enable verbose logging
//   - WithEngineOverride: force a specific AI engine
//   - WithSkipValidation: skip schema validation
//   - WithNoEmit: validate without generating lock files
//   - WithFailFast: stop at the first validation error
//   - WithWorkflowIdentifier: set the identifier for the workflow being compiled
//   - WithVersion: set the compiler version (also re-derives actionMode)
//   - WithDefaultGHHost: set the default GitHub host
//   - WithEngineCatalog: supply the base engine catalog
//
// Constructor options (With*) configure values that are fixed for the
// lifetime of the Compiler and are only meaningful before compilation
// begins. Runtime mutators (Set*, defined in compiler_mutators.go) are for
// state that changes after construction, such as SetContext for per-run
// cancellation/deadlines or SetStrictMode for per-workflow overrides.
func NewCompiler(opts ...CompilerOption) *Compiler {
	// Auto-detect git repository root for action cache path resolution
	// This ensures actions-lock.json is created at repo root regardless of CWD
	gitRoot := findGitRoot()

	// Create compiler with defaults
	c := &Compiler{
		ctx:                    context.Background(), // Default context; override with SetContext
		verbose:                false,
		engineOverride:         "",
		compilerBuild:          defaultCompilerBuild(),
		defaultGHHost:          getDefaultGHHost(),
		skipValidation:         true,                  // Skip validation by default for now since existing workflows don't fully comply
		actionPinWarnings:      make(map[string]bool), // Initialize warning cache
		priorManifests:         make(map[string]*GHAWManifest),
		ownerTypeCache:         &ownerTypeCache{entries: make(map[string]string)},
		tipsShown:              make(map[string]bool),          // Initialize one-time tip tracking (keyed by message)
		featureUsage:           make(map[string]int),           // Initialize batch feature usage counts
		permissionWarningShown: make(map[string]string),        // Initialize one-time permission warning tracking (keyed by markdown path)
		allowedDomainsCache:    make(map[string]allowedDomain), // Initialize allowed-domains cache (keyed by markdown path)
		gitRoot:                gitRoot,                        // Auto-detected git root
	}

	// Apply functional options
	for _, opt := range opts {
		opt(c)
	}
	if c.baseCatalog == nil {
		c.baseCatalog = NewEngineCatalog(NewEngineRegistry())
	}
	c.workflowRun = c.newWorkflowRun(nil)
	c.actionMode = c.compilerBuild.detectActionMode(lookupProcessEnv)

	logTypes.Printf("Created compiler: version=%s, actionMode=%s, skipValidation=%t, strictMode=%t", c.version, c.actionMode, c.skipValidation, c.strictMode)

	return c
}
