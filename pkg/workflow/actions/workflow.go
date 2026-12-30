package actions

import "errors"

// Workflow contains only GitHub Actions workflow properties.
type Workflow struct {
	Name         string
	RunName      string
	On           any
	Permissions  any
	Env          map[string]Expression
	Defaults     map[string]any
	Concurrency  any
	CacheMode    string
	CacheModeSet bool // Distinguishes an authored empty value from an absent cache policy.
	Jobs         []*Job

	source *workflowSource
}

type Job struct {
	ID      JobID
	Name    string
	RunsOn  any
	Needs   []JobID
	If      Expression
	Env     map[string]Expression
	Steps   []Step
	Outputs map[OutputName]Expression

	Permissions              any
	CacheMode                string
	CacheModeSet             bool
	Defaults                 map[string]any
	Concurrency              any
	Environment              any
	Strategy                 map[string]any
	Container                any
	Services                 map[string]any
	TimeoutMinutes           int
	TimeoutMinutesSet        bool // Preserves an explicit zero separately from an absent literal timeout.
	TimeoutMinutesExpression Expression
	ContinueOnError          Expression

	// Uses makes this a reusable-workflow call rather than a runner job.
	Uses           string
	With           map[string]Expression
	Secrets        map[string]Expression
	SecretsInherit bool
	// CallOutputs declares outputs exported by the called workflow. These
	// names are validated but are not emitted as caller-side output bindings.
	CallOutputs []OutputDecl
}

type Step interface {
	actionsStep()
}

type OutputDecl struct {
	Name OutputName
}

type StepOptions struct {
	Comment                  string
	Before                   map[string]string // Field or entry, e.g. "uses" or "with.script".
	envOrder                 []string
	blockEnv                 map[string]bool
	SeparateLeadingBlocks    bool // Preserve separators when mixed with whitespace-protected scalars.
	ID                       StepID
	Name                     string
	If                       Expression
	BlockIf                  bool // Preserve literal block layout without embedding newlines in expressions.
	Env                      map[string]Expression
	ContinueOnError          Expression
	TimeoutMinutes           int
	TimeoutMinutesSet        bool // An explicit zero is different from an omitted step timeout.
	TimeoutMinutesExpression Expression
	Outputs                  []OutputDecl
}

// WithAuthorText marks a generated step that embeds an author's command or file.
// The compiler still checks the finished workflow in validateTemplateInjection,
// including validateRunScriptExpressions. LowerStep alone does not check author text.
func WithAuthorText(step RunStep) RunStep {
	step.authorText = true
	return step
}

type RunStep struct {
	authorText bool
	StepOptions
	// ExporterEnv names restricted workflow variables used by trusted telemetry helpers.
	ExporterEnv      []string
	BlankLineAfter   bool // Separate blocks without changing the script's YAML chomping indicator.
	RunComment       string
	Run              string
	Shell            string
	WorkingDirectory string
}

type ActionStep struct {
	StepOptions
	FixedRetention bool
	withOrder      []string
	Uses           string
	With           map[string]Expression
}

func (s *StepOptions) SetEnv(key string, value Expression) {
	setEntry(&s.Env, &s.envOrder, key, value)
	delete(s.blockEnv, key)
}

// SetBlockEnv keeps multiline configuration readable without changing the
// default double-quoted representation of environment values.
func (s *StepOptions) SetBlockEnv(key, value string) {
	s.SetEnv(key, Literal(value))
	if s.blockEnv == nil {
		s.blockEnv = make(map[string]bool)
	}
	s.blockEnv[key] = true
}

func (s *ActionStep) SetWith(key string, value Expression) {
	setEntry(&s.With, &s.withOrder, key, value)
}

func setEntry(values *map[string]Expression, order *[]string, key string, value Expression) {
	if *values == nil {
		*values = make(map[string]Expression)
	}
	if _, exists := (*values)[key]; !exists {
		*order = append(*order, key)
	}
	(*values)[key] = value
}

func GitHubScript(ref, script string) ActionStep {
	step := ActionStep{Uses: ref}
	step.SetWith("script", Literal(script))
	return step
}

// RawStep is one complete authored step mapping, without a list marker.
// The graph indexes its id, but cannot discover output declarations or typed
// references inside arbitrary scripts/expressions. Use typed steps for those.
type RawStep struct {
	Fields map[string]any
}

// IndexedStep contributes only an ID to the compiler's reference graph.
// It is not an executable step.
type IndexedStep struct {
	ID    any
	HasID bool
}

func (IndexedStep) actionsStep() {}

func AuthoredStep(fields map[string]any) RawStep { return RawStep{Fields: fields} }

func (RunStep) actionsStep()    {}
func (ActionStep) actionsStep() {}
func (RawStep) actionsStep()    {}

func options(step Step) (StepOptions, error) {
	switch value := step.(type) {
	case RunStep:
		return value.StepOptions, nil
	case ActionStep:
		return value.StepOptions, nil
	case RawStep:
		raw, exists := value.Fields["id"]
		return indexedOptions(raw, exists)
	case IndexedStep:
		return indexedOptions(value.ID, value.HasID)
	default:
		return StepOptions{}, errInvalidStep
	}
}

func indexedOptions(raw any, exists bool) (StepOptions, error) {
	var result StepOptions
	if exists {
		id, ok := raw.(string)
		if !ok {
			return StepOptions{}, errors.New("raw workflow step id must be a string")
		}
		if err := validateIdentifier("step id", id); err != nil {
			return StepOptions{}, err
		}
		result.ID = StepID(id)
	}
	return result, nil
}
