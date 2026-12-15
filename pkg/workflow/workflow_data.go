package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/goccy/go-yaml"
)

// WorkflowData holds resolved workflow settings. Programmatic callers providing
// authored frontmatter for validation should set SourceDocument (including for
// decoded-only input) or supply FrontmatterYAML when no document is available.
type WorkflowData struct {
	SourceDocument                *aw.Document // Authored source before preprocessing, import merging, or defaults
	DryRun                        bool         // Disable compiler-managed GitHub mutations while retaining local diagnostics
	Name                          string
	WorkflowID                    string            // workflow identifier derived from markdown filename (basename without extension)
	TrialMode                     bool              // whether the workflow is running in trial mode
	TrialLogicalRepo              string            // target repository slug for trial mode (owner/repo)
	FrontmatterName               string            // name field from frontmatter (for code scanning alert driver default)
	FrontmatterEmoji              string            // emoji field from frontmatter (for display in footers and UI)
	FrontmatterYAML               string            // raw frontmatter YAML content (rendered as comment in lock file for reference)
	ResolvedFrontmatterYAML       string            // self-contained frontmatter for reparsing imported constant aliases
	FrontmatterHash               string            // SHA-256 hash of frontmatter (computed before job building, used to derive stable heredoc delimiters)
	RoutingFrontmatterHash        string            // SHA-256 hash of task-defining frontmatter excluding routing tier, goal, and adaptive settings
	BodyHash                      string            // SHA-256 hash of the markdown body (computed before job building)
	FrontmatterFieldLines         map[string]int    // absolute 1-based line numbers of top-level frontmatter keys in the source file (populated by parser)
	RawMarkdown                   string            // raw markdown body before include expansion, used for frontmatter hash computation without re-reading the file
	Description                   string            // optional description rendered as comment in lock file
	Intent                        string            // optional intent (durable outcome the workflow exists to achieve) rendered as comment in lock file
	Source                        string            // optional source field (owner/repo@ref/path) rendered as comment in lock file
	Redirect                      string            // optional redirect field describing a moved workflow location
	TrackerID                     string            // optional tracker identifier for created assets (min 8 chars, alphanumeric + hyphens/underscores)
	Labels                        []string          // Workflow categories, not labels applied by safe outputs
	Resources                     []string          // Additional files fetched alongside the workflow
	ImportedFiles                 []string          // list of files imported via imports field (rendered as comment in lock file)
	ResolvedDependencyFiles       []string          // canonical local dependency paths captured during protected verification
	ImportedMetadataDocuments     map[string]string // compiler-resolved raw imports for JSON metadata generation
	routingHashImports            []parser.RoutingHashImport
	ImportedMarkdown              string   // Only imports WITH inputs (for compile-time substitution)
	ImportPaths                   []string // Import file paths for runtime-import macro generation (imports without inputs)
	PromptImports                 []parser.PromptImportEntry
	MainWorkflowMarkdown          string         // main workflow markdown without imports (for runtime-import)
	PromptMarkdown                string         // expanded main body preserving inline definitions for embedding
	IncludedFiles                 []string       // list of files included via @include directives (rendered as comment in lock file)
	ImportInputs                  map[string]any // input values from imports with inputs (for github.aw.inputs.* substitution)
	Triggers                      TriggerSummary
	Connectors                    ConnectorState // Compiler-resolved connector plans, webhook subscriptions, and inference-auth provenance
	Permissions                   *Permissions
	Concurrency                   string // workflow-level concurrency configuration
	RunName                       string
	Env                           string
	EnvSources                    map[string]string // env var name → source ("(main workflow)" or import file path) for lock file header
	If                            string
	TimeoutMinutes                string
	CustomSteps                   string
	PreSteps                      string                         // authored/imported steps to run at the very start of the agent job, before checkout
	GeneratedPreSteps             string                         // compiler-owned pre-steps, kept separate from authored/imported steps for effect validation
	PreAgentSteps                 string                         // steps to run immediately before the agent execution step
	enginePrerequisites           map[string]enginePrerequisites // definition-local runtimes and pinned pre-agent-steps
	PostSteps                     string                         // steps to run after AI execution
	RunsOn                        string
	AgentImageRunner              string       // stable runner identifier for gh-aw-metadata header (string or JSON-encoded array/object)
	RunsOnSlim                    string       // rendered runs-on snippet for framework/generated jobs (activation, safe-outputs, unlock, etc.)
	Environment                   string       // environment setting for the main job
	Container                     string       // container setting for the main job
	Services                      string       // services setting for the main job
	Tools                         *ToolsConfig // Effective built-in and MCP tool policy
	MarkdownContent               string
	CompiledPromptMarkdown        []string               // Actual compiler-substituted prompt templates for runtime metadata provenance
	SubAgentModels                []parser.SubAgentModel // models declared by inline and imported sub-agents
	SubAgents                     []parser.InlineSubAgent
	Model                         string            // Top-level LLM model override (from frontmatter model: field or imports)
	EngineConfig                  *EngineConfig     // Extended engine configuration
	sandboxedAgentStepCount       int               // Number of already numbered steps in the parsed agent sections.
	engineCatalog                 *EngineCatalog    // Read-only after parse, including imported detector runtimes.
	engineDefinition              *EngineDefinition // Per-workflow metadata, retained across batch compiler registry resets
	engineRuntime                 CodingAgentEngine
	webFetchFallback              bool                    // Resolved engine preference for MCP detection and manifest generation
	AgentFile                     string                  // Path to custom agent file (from imports)
	AgentImportSpec               string                  // Original import specification for agent file (e.g., "owner/repo/path@ref")
	RepositoryImports             []string                // Repository-only imports (format: "owner/repo@ref") for .github folder merging
	Slices                        FeatureSlices           // resolved per-feature slice configurations
	Jobs                          map[string]any          // custom job configurations with dependencies
	Cache                         string                  // cache configuration
	NeedsTextOutput               bool                    // whether the workflow uses ${{ needs.task.outputs.text }}
	SafeOutputs                   *SafeOutputsConfig      // output configuration for automatic output routes
	SafeOutputsInputEnvVars       map[string]string       // GH_AW_INPUT_* env vars referenced by safe-outputs config; populated during MCP setup generation so renderers can forward them to the nested container
	ToolsTimeout                  string                  // timeout for tool/MCP operations: numeric string (seconds) or GitHub Actions expression (empty = use engine default)
	ToolsStartupTimeout           string                  // timeout for MCP server startup: numeric string (seconds) or GitHub Actions expression (empty = use engine default)
	DockerImages                  []string                // container images collected at compile time (pinned refs when pins are cached)
	DockerImagePins               []GHAWManifestContainer // full container pin info (image, digest, pinned_image) for manifest
	ThreatDetectionSuppressions   []ThreatDetectionSuppression
	parseActionResolutionFailures []GHAWManifestResolutionFailure // immutable parse-time action pin failures recorded while pinning authored steps; never mutated during compile
	ConcurrencyJobDiscriminator   string                          // optional discriminator expression appended to job-level concurrency groups (from concurrency.job-discriminator)
	ServicePortExpressions        string                          // comma-separated ${{ job.services['<id>'].ports['<port>'] }} expressions for AWF --allow-host-service-ports
	KnownActionCredentialEnvVars  map[string]struct{}             // env vars for clean_known_action_credentials.sh; keyed by GH_AW_CLEAN_* names; nil when no known credential-leaking actions are detected
	ActionPinSourceVersions       map[string]string               // inline labels for frontmatter steps already pinned by SHA
}

// authoredFrontmatter is read-only. Without a source document, prefer the
// self-contained YAML with imported constant aliases resolved, if available.
// Decode the YAML before scanning so quoted and folded scalars are preserved.
func (d *WorkflowData) authoredFrontmatter() (map[string]any, error) {
	if d.SourceDocument != nil {
		return d.SourceDocument.Frontmatter, nil
	}
	text := d.ResolvedFrontmatterYAML
	if text == "" {
		text = d.FrontmatterYAML
	}
	if text == "" {
		return nil, nil
	}
	var fields map[string]any
	if err := yaml.Unmarshal([]byte(text), &fields); err != nil {
		return nil, fmt.Errorf("decoding authored frontmatter for validation: %w", err)
	}
	return fields, nil
}
