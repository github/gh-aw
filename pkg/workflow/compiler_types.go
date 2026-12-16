package workflow

import (
	"context"
	"net/http"
	"time"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/scanfindings"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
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
	diagnosticSink
	repositoryPins repositoryPins
	batchState
	stringInput bool
	workflowRun
	compilerBuild
	defaultGHHost            string
	baseCatalog              *EngineCatalog  // Immutable registration snapshot shared by workers.
	ctx                      context.Context // Context for network operations (e.g. SHA resolution); defaults to context.Background()
	verbose                  bool
	quiet                    bool // If true, suppress success messages (for interactive mode)
	batchMode                bool // If true, aggregate repetitive notices across workflows
	engineOverride           string
	customOutput             string                   // If set, output will be written to this path instead of default location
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
	fileTracker              FileCreationTracker      // Optional file tracker for tracking created files
	actionCache              *ActionCache             // Shared cache for action pin resolutions across all workflows
	actionResolver           *ActionResolver          // Shared resolver for action pins across all workflows
	actionPinWarnings        map[string]bool          // Shared cache of already-warned action pin failures (key: "repo@version")
	importCache              *parser.ImportCache      // Shared cache for imported workflow files
	workflowIdentifier       string                   // Identifier for the current workflow being compiled (for schedule scattering)
	repositorySlug           string                   // Repository slug (owner/repo) used as seed for scattering
	repositorySlugLocked     bool                     // If true, repositorySlug was set via --schedule-seed and must not be overridden by per-file detection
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
	ownerTypeCache           *ownerTypeCache          // Shared across compilers in a batch
	permissionWarningShown   map[string]string        // Tracks markdown paths and last warning fingerprint (frontmatter hash when available, otherwise formatted warning text)
	allowedDomainsCache      map[string]allowedDomain // Cached allowed-domains per markdown path with the frontmatter hash that produced it
	configuredModelValidator func(data *WorkflowData) []string
	engineReleaseCache       *engineReleaseCache
	engineReleaseClient      *http.Client
	engineReleaseNow         func() time.Time
	workflowReads            workflowReadRecorder // Attempt outcome, retained even when compilation fails.
	worker                   *deferredWorkflowOutput
}

// File and string entry points snapshot the receiving host's defaults. A
// combined parse and compile shares this value, not the parser's working state.
type fileInputs struct {
	path           string
	identifier     string
	repositorySlug string
	ctx            context.Context
}

func (c *Compiler) inputsFor(path string) fileInputs {
	return fileInputs{path: path, identifier: c.workflowIdentifier, repositorySlug: c.repositorySlug, ctx: c.ctx}
}

// Standalone checks outside a parse or build use the current host defaults.
func (c *Compiler) currentInputs() fileInputs {
	if c.file != nil {
		return *c.file
	}
	return c.inputsFor(c.markdownPath)
}

// A run binds workflow-local declarations to the consuming host's adapters.
// No job construction or validation state is shared between attempts.
type workflowRun struct {
	file                    *fileInputs
	stringRun               bool
	yamlOutput              bool
	actionModeOverride      ActionMode
	strictOverride          *bool
	engineRegistry          *EngineRegistry
	engineCatalog           *EngineCatalog
	jobManager              *JobManager
	stepOrderTracker        *StepOrderTracker
	artifactManager         *ArtifactManager
	scheduleFriendlyFormats map[int]string
	scheduleSources         []scheduleSource
	wildcardAppTokenSteps   map[appTokenStepKey]bool
	sandboxedSteps          sandboxedStepExpansion
	compileState            compileState
}

func (c *Compiler) newWorkflowRun(parsed *EngineCatalog) workflowRun {
	if parsed == nil {
		parsed = c.baseCatalog.clone()
	}
	// Offline resolution belongs to the consuming host, not the parser.
	catalog := *parsed
	catalog.offline = c.verifyAuthorization
	catalog.version = c.version
	return workflowRun{
		engineRegistry:   catalog.registry,
		engineCatalog:    &catalog,
		jobManager:       NewJobManager(),
		stepOrderTracker: NewStepOrderTracker(),
		artifactManager:  NewArtifactManager(),
	}
}

// CompileResult holds post-compile results returned explicitly to callers
// rather than written back onto WorkflowData.
type CompileResult struct {
	LockFileChanged          bool `json:"-"` // Actual write, independent of subsequent CLI validation.
	WorkQueue                workqueueslice.Bound
	DynamicSecretReferences  []string
	ActionResolutionFailures []GHAWManifestResolutionFailure
	CompiledVersion          string
	RuntimeRequirements      []RuntimeRequirement
	FrontmatterHash          string
	BodyHash                 string
}

// compileState holds per-compile scratch state and caches that exist only during
// a single compilation and are reset at the start of every compile.
type compileState struct {
	features                  featureBindings
	active                    bool          // true while compiling (used to scope nested helper resets and route compile-time pin failures)
	policy                    compilePolicy // effective host compilation policy bound for this compile run
	dryRunNarrowed            bool          // true once original declarations validated and semantic dry-run narrowing ran
	jobEnv                    *workflowEnvView
	hashes                    *workflowHashes                 // source fingerprints computed before rendering
	jobBodyRenderCount        int                             // number of times the job body was rendered in this compile
	generatedActionRefs       map[string]struct{}             // compiler-owned references, including tag fallbacks when SHA resolution is unavailable
	compiledPromptMarkdown    []string                        // compiler-substituted prompt templates for runtime metadata provenance
	compiledMarkdownMetadata  *GHAWMarkdownMetadata           // full markdown metadata catalog built for the current compile
	installedEngineVersion    string                          // version selected during agent installation, if any
	mainWorkflowPromptPath    string                          // compiler-selected author source, not a runtime-import fragment
	dynamicSecretReferences   []string                        // computed secret selectors tracked for redaction, manifest, and safe updates
	actionResolutionFailures  []GHAWManifestResolutionFailure // compile-time unresolved action/container pinning failures
	dockerImages              []string                        // container images collected during compile (pinned refs when pins are cached)
	dockerImagePins           []GHAWManifestContainer         // full container pin info (image, digest, pinned_image) for manifest
	resolvedSafeOutputActions map[string]*SafeOutputActionConfig
	compiledVersion           string // emitted compiler version (GetCompiledVersionForEmission(c.version))
	runtimeRequirements       []RuntimeRequirement
	runtimeRequirementsReady  bool
	allowedDomainsReady       bool
	allowedDomains            string // Agent policy only, never sanitization-only domains.
	pullRequestTargetWarned   bool
}

type allowedDomain struct {
	frontmatterHash string
	domains         string
}
