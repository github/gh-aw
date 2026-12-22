package workflow

import (
	"context"
	"net/http"
	"time"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
)

var logTypes = logger.New("workflow:compiler_types")

// FileCreationTracker interface for tracking files created during compilation
type FileCreationTracker interface {
	TrackCreated(filePath string)
}

type CompilerDiagnostic = diagnostics.CompilerDiagnostic
type EngineReleaseMetadataWarning = diagnostics.EngineReleaseMetadataWarning

// Compiler owns the reusable settings, base registrations and reporting services.
type Compiler struct {
	compilerInputs
	importRequestBound bool
	fileTracker        FileCreationTracker
}

// compilerServices holds synchronized lookups and the repository snapshot prepared before fan-out.
type compilerServices struct {
	runnerPolicyErr          error // Report invalid environment values at YAML generation, as before.
	configuredModelValidator func(data *WorkflowData) []string
	repositoryPins           repositoryPins
	actionAdvisories         *actioncache.ActionAdvisoryChecker // Optional GitHub Security Advisory lookup for known-vulnerable-actions
	actionCacheCleared       bool                               // Tracks if action cache has already been cleared (for forceRefreshActionPins)
	actionCache              *actioncache.ActionCache           // Shared cache for action pin resolutions across all workflows
	actionResolver           *actioncache.ActionResolver        // Shared resolver for action pins across all workflows
	repoConfig               *RepoConfig                        // Cached repository-level aw.json config
	repoConfigErr            error                              // Cached repo config load error
	repoConfigLoaded         bool                               // True once repo config has been loaded (success or failure)
	ghesCompatConfigured     bool                               // True once GHES compatibility has been resolved from CLI/config
	ownerTypeCache           *ownerTypeCache                    // Shared across compilers in a batch
	engineReleaseCache       *engineReleaseCache
	engineReleaseClient      *http.Client
	engineReleaseNow         func() time.Time
}

// Operations snapshot settings by value. Lookup services and the reporting
// destination stay shared, but no operation points back to the host.
type compilerInputs struct {
	buildSettings
	compilerServices
	report diagnostics.Reporter

	stringInput      bool
	engineBinding                    // Base registrations on the host; private indexes on a build.
	federatedMintPin string          // App token pin used by every federated mint in one build
	ctx              context.Context // Context for network operations (e.g. SHA resolution); defaults to context.Background()
	markdownPath     string          // Path to the markdown file being compiled (for context in dynamic tool generation)

	importCache        *parser.ImportCache               // Shared cache for imported workflow files
	workflowIdentifier string                            // Identifier for the current workflow being compiled (for schedule scattering)
	repositorySlug     string                            // Repository slug (owner/repo) used as seed for scattering
	priorManifests     map[string]*lockmanifest.Manifest // Pre-cached manifests keyed by lock file path; takes precedence over git HEAD / filesystem reads

	allowedDomainsCache map[string]allowedDomain // Cached allowed-domains per markdown path with the frontmatter hash that produced it
	workflowReads       workflowReadRecorder     // Direct observations, or the last completed operation on the host.
	worker              *deferredWorkflowOutput
}

// File and string entry points snapshot the receiving host's defaults. A
// combined parse and compile shares this value, not the parser's working state.
type fileInputs struct {
	path           string
	inheritedSplit bool
	identifier     string
	repositorySlug string
	ctx            context.Context
}

func (c *compilerInputs) inputsFor(path string) fileInputs {
	return fileInputs{path: path, identifier: c.workflowIdentifier, repositorySlug: c.repositorySlug, ctx: c.ctx}
}

func (c *compilerInputs) currentInputs() fileInputs {
	return c.inputsFor(c.markdownPath)
}

// Resolution records declarations, not adapters. Each build binds them to
// its receiving host, even when another compiler parsed the workflow.
type engineBinding struct {
	engineRegistry *EngineRegistry
	engineCatalog  *EngineCatalog
}

type compilation struct {
	compilerInputs
	compileState compileState
	refs         actionReferences
}

// Each source and each build gets independent indexes over the host's adapters.
func (c *compilerInputs) newEngineBinding() engineBinding {
	catalog := c.engineCatalog.clone()
	catalog.offline = c.verifyAuthorization
	catalog.version = c.version
	return engineBinding{engineRegistry: catalog.registry, engineCatalog: catalog}
}

// CompileResult holds post-compile results returned explicitly to callers
// rather than written back onto WorkflowData.
type CompileResult struct {
	LockFileChanged          bool `json:"-"` // Actual write, independent of subsequent CLI validation.
	WorkQueue                workqueueslice.Bound
	DynamicSecretReferences  []string
	ActionResolutionFailures []lockmanifest.ResolutionFailure
	CompiledVersion          string
	RuntimeRequirements      []RuntimeRequirement
	FrontmatterHash          string
	BodyHash                 string
}

// compileState belongs to one use of a resolved workflow.
type compileState struct {
	sandboxedSteps          sandboxedStepExpansion
	features                featureBindings
	jobEnv                  *workflowEnvView
	connectorRoutes         map[string]connectorJobRoutes
	hashes                  *workflowHashes // source fingerprints computed before rendering
	jobBodyRenderCount      int             // number of times the job body was rendered in this compile
	pins                    *pinEvidence
	wildcardAppTokenSteps   appTokenOrigins
	agentTokenFields        tokenFields
	compiledPromptMarkdown  []string // compiler-substituted prompt templates for runtime metadata provenance
	dynamicSecretReferences []string // computed secret selectors tracked for redaction, manifest, and safe updates
	cache                   *buildCache
	pullRequestTargetWarned bool
}

type pinFailure struct {
	actionpins.ResolutionFailure
	generated bool
}

// Pin services can outlive the call that requested them. Bind their writes to
// a separate allocation, never to a field overwritten when the host is reused.
type pinEvidence struct {
	generatedActionRefs      map[string]struct{}
	actionResolutionFailures []pinFailure
	dockerImages             []string
	dockerImagePins          []lockmanifest.Container
}

// Standalone lint calls have no generated inventory.
func (s *compileState) pinInventory() pinEvidence {
	if s.pins == nil {
		return pinEvidence{}
	}
	return *s.pins
}

// Only a build owns a cache. Validation and job setup share runtime detection
// unless dry-run filtering changes the inputs. Empty answers are cache hits.
type buildCache struct {
	runtimeRequirements []RuntimeRequirement
	runtimesReady       bool
	agentDomains        *string // Never includes sanitization-only domains.
}

type allowedDomain struct {
	frontmatterHash string
	domains         string
}
