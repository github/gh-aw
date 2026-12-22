package model

import (
	"fmt"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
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
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/goccy/go-yaml"
)

func (data *Workflow) StructuralDiffCrossRunFingerprints() bool {
	files := data.EffectiveTools().LSP.StructuralDiffFiles
	return files != nil && files.CrossRunFingerprints
}

type EnginePrerequisites struct {
	PreAgentSteps string
	Runtimes      map[string]runtimes.Entry
}

// ShellScriptResource is a shell script defined in workflow frontmatter that is
// not rendered as a GitHub Actions run step.
type ShellScriptResource struct {
	Name   string
	Script string
	Shell  string
	// Source identifies where the script originated (e.g. the workflow that
	// declared it and, for graders, the evaluator file path) so findings can
	// be traced back to the responsible frontmatter, even when multiple
	// workflows define resources with the same Name.
	Source string
}

// ShellScriptResources returns frontmatter shell scripts that require linting
// in addition to run steps extracted from the generated lock file.
func (data *Workflow) ShellScriptResources() []ShellScriptResource {
	if data == nil {
		return nil
	}

	workflowID := data.WorkflowID
	if workflowID == "" {
		workflowID = data.DisplayName
	}

	var resources []ShellScriptResource
	for _, name := range sliceutil.SortedKeys(data.MCPScripts.Tools) {
		tool := data.MCPScripts.Tools[name]
		if tool != nil && tool.Run != "" {
			resources = append(resources, ShellScriptResource{
				Name:   "mcp-scripts." + name,
				Script: tool.Run,
				Shell:  "bash",
				Source: workflowID,
			})
		}
	}

	return resources
}

type ThreatDetectionSuppression struct {
	Rule    string `json:"rule"`
	Reason  string `json:"reason"`
	Expires string `json:"expires,omitempty"`
}

func (data *Workflow) EffectiveTools() *Tools {
	if data != nil && data.Tools != nil {
		return data.Tools
	}
	return &Tools{}
}

// EngineVisibleTools returns the permission inputs, including explicit refusals.
// CLI-mounted tools still need grants; converters remove their native MCP entries
// only after the wrappers have been created.
func (data *Workflow) EngineVisibleTools() map[string]any {
	tools := data.EffectiveTools()
	return tools.EngineVisibleTools(tools.WorkQueue.Enabled())
}

type WorkflowMetadata struct {
	Docs string
}

// WorkflowDocument records the input and its dependencies, not the authored source: key.
type WorkflowDocument struct {
	Source                    *SourceDocument                // Authored source before preprocessing, import merging, or defaults
	FrontmatterYAML           string                         // raw frontmatter YAML content (rendered as comment in lock file for reference)
	ResolvedFrontmatterYAML   string                         // self-contained frontmatter for reparsing imported constant aliases
	FrontmatterHash           string                         // SHA-256 hash of frontmatter (computed before job building, used to derive stable heredoc delimiters)
	RoutingFrontmatterHash    string                         // SHA-256 hash of task-defining frontmatter excluding routing tier, goal, and adaptive settings
	BodyHash                  string                         // SHA-256 hash of the markdown body (computed before job building)
	FrontmatterFieldLines     map[string]int                 // absolute 1-based line numbers of top-level frontmatter keys in the source file (populated by parser)
	RawMarkdown               string                         // raw markdown body before include expansion, used for frontmatter hash computation without re-reading the file
	ImportedFiles             []string                       // list of files imported via imports field (rendered as comment in lock file)
	ImportedMetadataDocuments map[string]string              // compiler-resolved raw imports for JSON metadata generation
	RoutingHashImports        []parser.RoutingHashImport     `json:"-" yaml:"-"`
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
	// InlinedImportsForced is set when split compilation enabled InlinedImports
	// that the source does not declare; source hashes must use the declared value.
	InlinedImportsForced bool
}

// Workflow holds resolved workflow settings. Programmatic callers providing
// authored frontmatter for validation should set Document.Source (including for
// decoded-only input) or supply Document.FrontmatterYAML when no document is available.
type Workflow struct {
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
	Split                   bool     // Compile every invocation as split mode
	SplitSet                bool     // Frontmatter explicitly selects split mode
	Metadata                WorkflowMetadata
	Resources               []string // Additional files fetched alongside the workflow
	Prompt                  PromptConfig
	Triggers                TriggerSummary
	Connectors              ConnectorState // Compiler-resolved connector plans, webhook subscriptions, and inference-auth provenance
	Permissions             *permission.Permissions
	GitHubApp               *GitHubAppConfig // Fallback for sections without their own credentials
	Concurrency             string           // workflow-level concurrency configuration
	RunName                 string
	Env                     WorkflowEnv
	If                      string
	TimeoutMinutes          string
	Steps                   StepList
	PreSteps                StepList                       // authored/imported steps to run at the very start of the agent job, before checkout
	PreAgentSteps           StepList                       // steps to run immediately before the agent execution step
	EnginePrerequisites     map[string]EnginePrerequisites `json:"-" yaml:"-"` // definition-local runtimes and pinned pre-agent-steps
	PostSteps               StepList                       // steps to run after AI execution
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
	SandboxedInstallSection string            `json:"-" yaml:"-"` // Emit the private AWF install before this section.
	SandboxedAgentStepCount int               `json:"-" yaml:"-"` // Number of already numbered steps in the parsed agent sections.
	EngineDefinitions       EngineDefinitions `json:"-" yaml:"-"`
	WebFetchFallback        bool              `json:"-" yaml:"-"` // Resolved engine preference for MCP detection and manifest generation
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

	Jobs                        map[string]any     // custom job configurations with dependencies
	Cache                       string             // cache configuration
	NeedsTextOutput             bool               // whether the workflow uses ${{ needs.task.outputs.text }}
	SafeOutputs                 *SafeOutputsConfig // output configuration for automatic output routes
	ThreatDetectionSuppressions []ThreatDetectionSuppression
	ConcurrencyJobDiscriminator string // optional discriminator expression appended to job-level concurrency groups (from concurrency.job-discriminator)
	ServicePortExpressions      string // comma-separated ${{ job.services['<id>'].ports['<port>'] }} expressions for AWF --allow-host-service-ports
}

func (d *Workflow) SelectedEngine() *EngineDefinition {
	if d == nil || d.Engine == nil {
		return nil
	}
	return d.EngineDefinitions.ByID[d.Engine.ID]
}

// BeforeAgentSteps returns merged, read-only steps in execution order.
func (d *Workflow) BeforeAgentSteps() ([]aw.ExecutionStep, error) {
	return d.agentJobSteps(false)
}

// AgentJobSteps includes post-steps, which run after credential cleanup.
func (d *Workflow) AgentJobSteps() ([]aw.ExecutionStep, error) {
	return d.agentJobSteps(true)
}

// StepList is a read-only merged section. A nil slice means the section was absent.
type StepList []map[string]any

type AgentStepSection struct {
	Path  string
	Steps StepList
	key   string
	raw   any
}

// AgentStepSections preserves declared sections, including empty hooks. Use
// AgentJobSteps instead when inspecting individual steps.
func (d *Workflow) AgentStepSections() []AgentStepSection {
	var sections []AgentStepSection
	job, _ := d.Jobs["agent"].(map[string]any)
	for _, key := range []string{"setup-steps", "pre-steps"} {
		if list, exists := job[key]; exists {
			sections = append(sections, AgentStepSection{Path: "jobs.agent." + key, key: key, raw: list})
		}
	}
	for _, section := range []struct {
		key   string
		steps StepList
	}{
		{"pre-steps", d.PreSteps}, {"steps", d.Steps}, {"pre-agent-steps", d.PreAgentSteps},
		{"post-steps", d.PostSteps},
	} {
		if section.steps != nil {
			sections = append(sections, AgentStepSection{Path: section.key, key: section.key, Steps: section.steps})
		}
	}
	return sections
}

func (d *Workflow) agentJobSteps(includePost bool) ([]aw.ExecutionStep, error) {
	var steps []aw.ExecutionStep
	if raw, exists := d.Jobs["agent"]; exists {
		if _, ok := raw.(map[string]any); !ok {
			return nil, fmt.Errorf("jobs.agent must be a mapping, got %T", raw)
		}
	}
	for _, section := range d.AgentStepSections() {
		if section.Path == "post-steps" && !includePost {
			continue
		}
		if section.Steps != nil {
			for i, fields := range section.Steps {
				if err := appendExecutionStep(&steps, section.Path, section.key, i, fields); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := appendExecutionSteps(&steps, section.Path, section.key, section.raw); err != nil {
			return nil, err
		}
	}
	return steps, nil
}

func appendExecutionSteps(steps *[]aw.ExecutionStep, path, section string, raw any) error {
	list, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("%s must be a step list, got %T", path, raw)
	}
	for i, item := range list {
		fields, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("%s[%d] must be a step mapping, got %T", path, i, item)
		}
		if err := appendExecutionStep(steps, path, section, i, fields); err != nil {
			return err
		}
	}
	return nil
}

func appendExecutionStep(steps *[]aw.ExecutionStep, path, section string, i int, fields map[string]any) error {
	stepPath := fmt.Sprintf("%s[%d]", path, i)
	*steps = append(*steps, aw.ExecutionStep{Path: stepPath, Section: section, Fields: fields, Post: section == "post-steps"})
	if group, exists := fields["parallel"]; exists {
		if err := appendExecutionSteps(steps, stepPath+".parallel", section, group); err != nil {
			return err
		}
	}
	return nil
}

// AuthoredFrontmatter is read-only. Without a source document, prefer the
// self-contained YAML with imported constant aliases resolved, if available.
// Decode the YAML before scanning so quoted and folded scalars are preserved.
func (d *Workflow) AuthoredFrontmatter() (map[string]any, error) {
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
