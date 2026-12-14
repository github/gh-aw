package workflow

import (
	"context"
	"net/http"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/scanfindings"
)

var logTypes = logger.New("workflow:compiler_types")

// FileCreationTracker interface for tracking files created during compilation
type FileCreationTracker interface {
	TrackCreated(filePath string)
}

// CompilerDiagnostic is a warning or error produced during compilation.
type CompilerDiagnostic struct {
	Path     string                     `json:"path,omitempty"`
	Level    string                     `json:"level"`
	Message  string                     `json:"message"`
	Severity scanfindings.SeverityLevel `json:"severity,omitempty"`
}

// EngineReleaseMetadataWarning describes an engine release whose cooldown
// could not be verified from public release metadata.
type EngineReleaseMetadataWarning struct {
	Workflow    string `json:"workflow"`
	Engine      string `json:"engine"`
	Version     string `json:"version"`
	MetadataURL string `json:"metadata_url"`
	Reason      string `json:"reason"`
}

// Compiler handles converting markdown workflows to GitHub Actions YAML
type Compiler struct {
	ctx                      context.Context // Context for network operations (e.g. SHA resolution); defaults to context.Background()
	verbose                  bool
	quiet                    bool // If true, suppress success messages (for interactive mode)
	batchMode                bool // If true, aggregate repetitive notices across workflows
	engineOverride           string
	customOutput             string                   // If set, output will be written to this path instead of default location
	version                  string                   // Version of the extension
	skipValidation           bool                     // If true, skip schema validation
	lint                     bool                     // Enable in-memory Actions/AW AST linting for CLI compilation
	noEmit                   bool                     // If true, validate without generating lock files
	readOnly                 bool                     // If true, prevent compilation from populating caches or pulling images
	verifyAuthorization      bool                     // Requires offline, reproducible compiler inputs
	strictMode               bool                     // If true, enforce strict validation requirements
	allowActionRefs          bool                     // If true, unresolved action refs are warnings instead of errors
	actionAdvisories         *ActionAdvisoryChecker   // Optional GitHub Security Advisory lookup for known-vulnerable-actions
	approve                  bool                     // If true, approve safe update changes (skip safe update enforcement)
	forceStaged              bool                     // If true, force all safe-outputs into staged mode
	dryRun                   bool                     // If true, disable push jobs and conclusion issue/comment writes
	environmentOverride      string                   // If set, override the environment on every generated job
	trialMode                bool                     // If true, suppress safe outputs for trial mode execution
	trialLogicalRepoSlug     string                   // If set in trial mode, the logical repository to checkout
	useSamples               bool                     // If true, replace the agentic step with a deterministic samples replay driver (hidden feature)
	refreshStopTime          bool                     // If true, regenerate stop-after times instead of preserving existing ones
	forceRefreshActionPins   bool                     // If true, clear action cache and resolve all actions from GitHub API
	failFast                 bool                     // If true, stop at first validation error instead of collecting all errors
	actionCacheCleared       bool                     // Tracks if action cache has already been cleared (for forceRefreshActionPins)
	markdownPath             string                   // Path to the markdown file being compiled (for context in dynamic tool generation)
	actionMode               ActionMode               // Mode for generating JavaScript steps (inline vs custom actions)
	actionTag                string                   // Override action SHA or tag for actions/setup (when set, overrides actionMode to release)
	actionsRepo              string                   // Override the external actions repository (default: github/gh-aw-actions)
	jobManager               *JobManager              // Manages jobs and dependencies
	prCheckoutLintBlock      string                   // Compiler-owned checkout/authentication steps eligible for the artipacked exception
	agentCheckoutLintBlocks  []string                 // Exact compiler-emitted agent checkout blocks, not authored steps
	engineRegistry           *EngineRegistry          // Registry of available agentic engines
	engineCatalog            *EngineCatalog           // Catalog of engine definitions backed by the registry
	fileTracker              FileCreationTracker      // Optional file tracker for tracking created files
	warningCount             int                      // Number of warnings encountered during compilation
	experimentalWarnings     int                      // Experimental-feature notices, also included in warningCount
	lowSeverityWarnings      int                      // Advisory compiler diagnostics, also included in warningCount
	stepOrderTracker         *StepOrderTracker        // Tracks step ordering for validation
	actionCache              *ActionCache             // Shared cache for action pin resolutions across all workflows
	actionResolver           *ActionResolver          // Shared resolver for action pins across all workflows
	actionPinWarnings        map[string]bool          // Shared cache of already-warned action pin failures (key: "repo@version")
	importCache              *parser.ImportCache      // Shared cache for imported workflow files
	workflowIdentifier       string                   // Identifier for the current workflow being compiled (for schedule scattering)
	scheduleWarnings         []string                 // Accumulated schedule warnings for this compiler instance
	safeUpdateWarnings       []string                 // Accumulated safe update warnings (new secrets/actions requiring review)
	repositorySlug           string                   // Repository slug (owner/repo) used as seed for scattering
	repositorySlugLocked     bool                     // If true, repositorySlug was set via --schedule-seed and must not be overridden by per-file detection
	artifactManager          *ArtifactManager         // Tracks artifact uploads/downloads for validation
	scheduleFriendlyFormats  map[int]string           // Maps schedule item index to friendly format string for current workflow
	scheduleSources          []scheduleSource         // on.schedule entries of the workflow being parsed, in order
	gitRoot                  string                   // Git repository root directory (if set, used for action cache path)
	repoConfig               *RepoConfig              // Cached repository-level aw.json config
	repoConfigErr            error                    // Cached repo config load error
	repoConfigLoaded         bool                     // True once repo config has been loaded (success or failure)
	skipHeader               bool                     // If true, skip ASCII art header in generated YAML (for Wasm/editor mode)
	noLogo                   bool                     // If true, omit only the ASCII logo from generated headers
	inlinePrompt             bool                     // If true, inline markdown content in YAML instead of using runtime-import macros (for Wasm builds)
	priorManifests           map[string]*GHAWManifest // Pre-cached manifests keyed by lock file path; takes precedence over git HEAD / filesystem reads
	requireDocker            bool                     // If true, fail validation when Docker is not available instead of silently skipping
	requireSelfHosted        bool                     // If true, validate that every generated job selects a self-hosted runner
	ghesCompatFromCLI        bool                     // If true, GHES compat was requested via --ghes CLI flag (takes precedence over aw.json)
	ghesArtifactCompat       bool                     // If true, emit GHES-compatible v3 pins for artifact actions
	ghesCompatConfigured     bool                     // True once GHES compatibility has been resolved from CLI/config
	ownerTypeCache           map[string]string        // Cached GitHub owner type ("User"/"Organization"/"") keyed by owner login; not goroutine-safe (Compiler is used sequentially)
	tipsShown                map[string]bool          // Tracks tip messages already emitted across workflows in this compiler instance
	copilotTipNeeded         bool                     // Tracks whether batch output should include the copilot-requests enable tip
	defaultRoutingCount      int                      // Counts workflows given the implicit model-routing default in batch mode
	featureUsage             map[string]int           // Counts experimental feature usage across workflows in batch mode
	permissionWarningShown   map[string]string        // Tracks markdown paths and last warning fingerprint (frontmatter hash when available, otherwise formatted warning text)
	allowedDomainsCache      map[string]allowedDomain // Cached allowed-domains per markdown path with the frontmatter hash that produced it
	wildcardAppTokenSteps    map[appTokenStepKey]bool // Job-scoped compiler-generated token steps with explicit repositories: ["*"].
	configuredModelValidator func(data *WorkflowData) []string
	engineReleaseCache       *engineReleaseCache
	engineReleaseClient      *http.Client
	engineReleaseNow         func() time.Time
	engineReleaseWarnings    map[string]bool // One metadata warning per engine release per compiler instance.
	engineReleaseDetails     []EngineReleaseMetadataWarning
	diagnostics              []CompilerDiagnostic
	compileState             compileState // Per-compile scratch state reset at the start of each compile

	engineReleaseMetadataWarnings int // Missing release metadata warnings, also included in warningCount.
}

// CompileResult holds post-compile results returned explicitly to callers
// rather than written back onto WorkflowData.
type CompileResult struct {
	DynamicSecretReferences  []string
	ActionResolutionFailures []GHAWManifestResolutionFailure
	CompiledVersion          string
	RuntimeRequirements      []RuntimeRequirement
}

// compileState holds per-compile scratch state and caches that exist only during
// a single compilation and are reset at the start of every compile.
type compileState struct {
	active                    bool                            // true while compiling (used to scope nested helper resets and route compile-time pin failures)
	forceStrict               *bool                           // CLI or repo override from the public compile entry point
	generatedActionRefs       map[string]struct{}             // compiler-owned references, including tag fallbacks when SHA resolution is unavailable
	compiledMarkdownMetadata  *GHAWMarkdownMetadata           // full markdown metadata catalog built for the current compile
	durableExecutionPlan      *DurableExecutionPlan           // durable execution plan for the current compile's agent job
	deferredPromptExpressions []*ExpressionMapping            // prompt values resolved after activation in the agent job
	mainWorkflowPromptPath    string                          // compiler-selected author source, not a runtime-import fragment
	dynamicSecretReferences   []string                        // computed secret selectors tracked for redaction, manifest, and safe updates
	actionResolutionFailures  []GHAWManifestResolutionFailure // compile-time unresolved action/container pinning failures
	compiledVersion           string                          // emitted compiler version (GetCompiledVersionForEmission(c.version))
	runtimeRequirements       []RuntimeRequirement            // cached runtime requirements detected for the current compile
	runtimeRequirementsData   *WorkflowData                   // non-nil once runtimeRequirements has been populated; keys cache to the rendered WorkflowData

	concurrencyData         *WorkflowData // workflow data the cached concurrency validation belongs to; nil until computed
	concurrencyGroupExprErr error         // cached result of validateConcurrencyGroupExpression; nil = valid
	parsedToolsetsData      *WorkflowData // workflow data the cached parsed GitHub toolsets belong to; nil until computed
	parsedToolsets          []string      // cached result of ParseGitHubToolsets for the GitHub tool
	allowedDomainsData      *WorkflowData // workflow data the cached allowed-domains string belongs to; nil until computed
	allowedDomains          string        // cached agent firewall policy; sanitization-only domains must not be stored here
	parsedPermissionsRaw    string        // data.Permissions value cached in parsedPermissions
	parsedPermissions       *Permissions  // cached parsed Permissions for the current compile
	permissionScopeNamesRaw string        // data.Permissions value cached in permissionScopeNamesErr
	permissionScopeNamesErr error         // cached result of ValidatePermissionScopeNames for the current compile
	permissionScopeNamesSet bool          // true once permissionScopeNamesErr has been computed for permissionScopeNamesRaw
}

func (s *compileState) clearEmitScratch() {
	s.compiledMarkdownMetadata = nil
	s.durableExecutionPlan = nil
	s.deferredPromptExpressions = nil
	s.mainWorkflowPromptPath = ""
}

func (s *compileState) clearPermissionsCache() {
	s.parsedPermissionsRaw = ""
	s.parsedPermissions = nil
	s.permissionScopeNamesRaw = ""
	s.permissionScopeNamesErr = nil
	s.permissionScopeNamesSet = false
}

type allowedDomain struct {
	frontmatterHash string
	domains         string
}
