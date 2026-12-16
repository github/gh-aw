package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/feature/graders"
	"github.com/github/gh-aw/pkg/workflow/feature/mcpscripts"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
	"github.com/github/gh-aw/pkg/workflow/feature/tokenbroker"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/goccy/go-yaml"
)

type WorkflowMetadata struct {
	Docs string
}

// WorkflowDocument records the input and its dependencies, not the authored source: key.
type WorkflowDocument struct {
	Source                    *model.SourceDocument // Authored source before preprocessing, import merging, or defaults
	FrontmatterYAML           string                // raw frontmatter YAML content (rendered as comment in lock file for reference)
	ResolvedFrontmatterYAML   string                // self-contained frontmatter for reparsing imported constant aliases
	FrontmatterHash           string                // SHA-256 hash of frontmatter (computed before job building, used to derive stable heredoc delimiters)
	RoutingFrontmatterHash    string                // SHA-256 hash of task-defining frontmatter excluding routing tier, goal, and adaptive settings
	BodyHash                  string                // SHA-256 hash of the markdown body (computed before job building)
	FrontmatterFieldLines     map[string]int        // absolute 1-based line numbers of top-level frontmatter keys in the source file (populated by parser)
	RawMarkdown               string                // raw markdown body before include expansion, used for frontmatter hash computation without re-reading the file
	ImportedFiles             []string              // list of files imported via imports field (rendered as comment in lock file)
	ImportedMetadataDocuments map[string]string     // compiler-resolved raw imports for JSON metadata generation
	routingHashImports        []parser.RoutingHashImport
	IncludedFiles             []string                       // list of files included via @include directives (rendered as comment in lock file)
	ImportInputs              map[string]any                 // input values from imports with inputs (for github.aw.inputs.* substitution)
	AgentImportSpec           string                         // Original import specification for agent file (e.g., "owner/repo/path@ref")
	RepositoryImports         []string                       // Repository-only imports (format: "owner/repo@ref") for .github folder merging
	ActionPinSourceVersions   map[string]string              // inline labels for frontmatter steps already pinned by SHA
	UnresolvedActions         []actionpins.ResolutionFailure `json:"-" yaml:"-"`
}

type WorkflowEnv struct {
	YAML    string
	Sources map[string]string // env var name → source ("(main workflow)" or import file path) for lock file header
}

type PromptConfig struct {
	ImportedMarkdown     string   // Only imports WITH inputs (for compile-time substitution)
	ImportPaths          []string // Import file paths for runtime-import macro generation (imports without inputs)
	PromptImports        []parser.PromptImportEntry
	MainWorkflowMarkdown string // main workflow markdown without imports (for runtime-import)
	PromptMarkdown       string // expanded main body preserving inline definitions for embedding
	MarkdownContent      string
	InlinedImports       bool
}

// WorkflowData holds resolved workflow settings. Programmatic callers providing
// authored frontmatter for validation should set Document.Source (including for
// decoded-only input) or supply Document.FrontmatterYAML when no document is available.
type WorkflowData struct {
	Document                WorkflowDocument
	DisplayName             string
	WorkflowID              string   // workflow identifier derived from markdown filename (basename without extension)
	Name                    string   // name field from frontmatter (for code scanning alert driver default)
	Emoji                   string   // emoji field from frontmatter (for display in footers and UI)
	Description             string   // optional description rendered as comment in lock file
	Intent                  string   // optional intent (durable outcome the workflow exists to achieve) rendered as comment in lock file
	Source                  string   // optional source field (owner/repo@ref/path) rendered as comment in lock file
	Redirect                string   // optional redirect field describing a moved workflow location
	TrackerID               string   // optional tracker identifier for created assets (min 8 chars, alphanumeric + hyphens/underscores)
	Labels                  []string // Workflow categories, not labels applied by safe outputs
	Metadata                WorkflowMetadata
	Resources               []string // Additional files fetched alongside the workflow
	Prompt                  PromptConfig
	Triggers                TriggerSummary
	Connectors              ConnectorState // Compiler-resolved connector plans, webhook subscriptions, and inference-auth provenance
	Permissions             *Permissions
	GitHubApp               *GitHubAppConfig // Fallback for sections without their own credentials
	Concurrency             string           // workflow-level concurrency configuration
	RunName                 string
	Env                     WorkflowEnv
	If                      string
	TimeoutMinutes          string
	Steps                   string
	PreSteps                string                         // authored/imported steps to run at the very start of the agent job, before checkout
	PreAgentSteps           string                         // steps to run immediately before the agent execution step
	enginePrerequisites     map[string]enginePrerequisites // definition-local runtimes and pinned pre-agent-steps
	PostSteps               string                         // steps to run after AI execution
	RunsOn                  string
	AgentImageRunner        string                 // stable runner identifier for gh-aw-metadata header (string or JSON-encoded array/object)
	RunsOnSlim              string                 // rendered runs-on snippet for framework/generated jobs (activation, safe-outputs, unlock, etc.)
	Environment             string                 // environment setting for the main job
	Container               string                 // container setting for the main job
	Services                string                 // services setting for the main job
	Tools                   *ToolsConfig           // Effective built-in and MCP tool policy
	SubAgentModels          []parser.SubAgentModel // models declared by inline and imported sub-agents
	SubAgents               []parser.InlineSubAgent
	Model                   string            // Top-level LLM model override (from frontmatter model: field or imports)
	Engine                  *EngineConfig     // Extended engine configuration
	sandboxedAgentStepCount int               // Number of already numbered steps in the parsed agent sections.
	EngineDefinitions       EngineDefinitions `json:"-" yaml:"-"`
	webFetchFallback        bool              // Resolved engine preference for MCP detection and manifest generation
	AgentFile               string            // Path to custom agent file (from imports)

	Observability  observability.Resolved
	ExcludedEnv    excludedenv.Config
	AmbientFolders ambientfolders.Config
	SecretMasking  secretmasking.Config
	DailyAICredits dailyaicredits.Resolved
	Evals          evals.Config
	SkipIfDecision skipifdecision.Config
	TokenBroker    tokenbroker.Resolved
	Checkout       checkout.Resolved
	WorkflowPolicy workflowpolicy.Resolved
	Sandbox        sandbox.Config
	MCPScripts     mcpscripts.Config
	Network        network.Config
	Runner         runner.Config
	Enclaves       enclaves.Config
	ModelPolicy    modelpolicy.Resolved
	Budgets        budgets.Config
	Experiments    experiments.Config
	Runtimes       runtimes.Resolved
	Graders        graders.Resolved
	Skills         skills.Config
	Plugins        plugins.Config

	Jobs                         map[string]any     // custom job configurations with dependencies
	Cache                        string             // cache configuration
	NeedsTextOutput              bool               // whether the workflow uses ${{ needs.task.outputs.text }}
	SafeOutputs                  *SafeOutputsConfig // output configuration for automatic output routes
	ThreatDetectionSuppressions  []ThreatDetectionSuppression
	ConcurrencyJobDiscriminator  string              // optional discriminator expression appended to job-level concurrency groups (from concurrency.job-discriminator)
	ServicePortExpressions       string              // comma-separated ${{ job.services['<id>'].ports['<port>'] }} expressions for AWF --allow-host-service-ports
	KnownActionCredentialEnvVars map[string]struct{} // env vars for clean_known_action_credentials.sh; keyed by GH_AW_CLEAN_* names; nil when no known credential-leaking actions are detected
}

// EngineDefinitions contains the selected definition and workflow-local declarations.
// An inline provider override can refer to a runtime declared by an earlier import.
type EngineDefinitions struct {
	ByID             map[string]*EngineDefinition
	DeclaredRuntimes []*EngineDefinition
}

func (d *WorkflowData) SelectedEngine() *EngineDefinition {
	if d == nil || d.Engine == nil {
		return nil
	}
	return d.EngineDefinitions.ByID[d.Engine.ID]
}

// authoredFrontmatter is read-only. Without a source document, prefer the
// self-contained YAML with imported constant aliases resolved, if available.
// Decode the YAML before scanning so quoted and folded scalars are preserved.
func (d *WorkflowData) authoredFrontmatter() (map[string]any, error) {
	if d.Document.Source != nil {
		return d.Document.Source.Frontmatter(), nil
	}
	text := d.Document.ResolvedFrontmatterYAML
	if text == "" {
		text = d.Document.FrontmatterYAML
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
