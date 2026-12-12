// Package workqueue owns decoding, policy validation, producer backoff
// configuration, schedule-pool defaults, and dry-run suppression for
// tools.work-queue.
package workqueue

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/slicedecode"
)

const (
	// ToolName is the frontmatter key under tools: for work-queue settings.
	ToolName = "work-queue"

	// DefaultSchedulePool is the implicit pool a scheduled worker submits to
	// when tools.work-queue.schedule-pool is omitted.
	DefaultSchedulePool = "default"

	// MaxBackoff is the upper bound for tools.work-queue.backoff-size and backoff-step.
	MaxBackoff = 4096

	RoleObserver   = "observer"
	RoleDispatcher = "dispatcher"
	RoleWorker     = "worker"

	DefaultIssuesLabel             = "work"
	DefaultIssuesTitlePrefix       = "[WQ]"
	DefaultIssuesOrphanedAfterDays = 30
	MinIssuesOrphanedAfterDays     = 1
	MaxIssuesOrphanedAfterDays     = 3650
	MaxIssuesLabelBytes            = 33
	MaxIssuesTitlePrefixBytes      = 80

	// WorkerRunName is the compiler-reserved run-name for work-queue workers
	// used to correlate dispatched runs with their Claim dispatch_id.
	WorkerRunName = `run-name: "${{ github.event_name == 'workflow_dispatch' && inputs.work_queue_assignment != '' && format('gh-aw work-queue {0}', fromJSON(inputs.work_queue_assignment).dispatch_id) || 'gh-aw work-queue unassigned' }}"`
)

// IssuesConfig holds work-queue Issue projection settings.
type IssuesConfig struct {
	Label             string
	TitlePrefix       string
	OrphanedAfterDays int
}

// Backoff holds the compiled producer backoff ladder. Env is its JSON encoding
// for GH_AW_WORK_QUEUE_BACKOFF.
type Backoff struct {
	Size      int      `json:"size"`
	Step      int      `json:"step,omitempty"`
	Schedules []string `json:"schedules"`
	Env       string   `json:"-"`
}

// ParseFacts captures the narrow frontmatter facts needed for work-queue policy
// validation so policy validation never reads raw frontmatter later.
type ParseFacts struct {
	HasRunName           bool
	IfCondition          string
	HasOnWithoutDispatch bool
}

// Config holds decoded tools.work-queue settings.
// Its zero value means tools.work-queue is not configured.
type Config struct {
	Enabled                        bool
	Worker                         bool
	AllowSubmitConfigured          bool
	DisableSubmit                  bool
	RequireAssignment              bool
	RequireAssignmentExplicitFalse bool
	SchedulePool                   string
	SchedulePoolDeclared           bool
	SchedulePoolSet                bool
	BackoffSize                    int
	HasBackoffSize                 bool
	BackoffStep                    int
	HasBackoffStep                 bool
	Issues                         *IssuesConfig
	WorkflowIssuesDeclared         bool
	RawMemory                      any
	HasMemory                      bool
}

// RequiresAssignment reports whether the decoded configuration requires an
// inbound work-queue assignment.
func (c Config) RequiresAssignment() bool {
	return c.Enabled && (c.Worker || c.RequireAssignment)
}

// EffectiveSchedulePool returns the configured schedule pool, or the implicit
// default pool when omitted.
func (c Config) EffectiveSchedulePool() string {
	if c.SchedulePoolSet {
		return c.SchedulePool
	}
	return DefaultSchedulePool
}

// ResolveOptions supplies compiler-owned facts needed to validate and resolve
// work-queue policy and producer backoff without reading raw frontmatter or
// importing compiler packages.
type ResolveOptions struct {
	ParseFacts              ParseFacts
	HasScheduleTrigger      bool
	HasDispatchTargets      bool
	StatusCommentEnabled    bool
	HasClaimAdapters        bool
	ClaimAdaptersParseError error
	ScheduleSourceCount     int
	HasFuzzySchedule        bool
	// BuildBackoffSchedules computes the doubled and scattered schedule ladder
	// for the single fuzzy schedule entry.
	BuildBackoffSchedules func() ([]string, error)
}

// Resolved holds resolved work-queue state stored on WorkflowData.
// Its zero value means tools.work-queue is not configured.
type Resolved struct {
	Config               Config
	ParseFacts           ParseFacts
	PolicyResolved       bool
	PolicyJSON           string
	Backoff              *Backoff
	RepoIssuesConfigured bool
	DryRunSuppressed     bool
	decodeErr            error
	invalidDeclaration   bool
}

// Capture decodes queue settings while retaining any error for policy preparation.
// This lets callers collect unrelated workflow metadata even if the queue is invalid.
func Capture(tools map[string]any, facts ParseFacts) Resolved {
	cfg, err := DecodeFromTools(tools)
	r := FromConfig(cfg, facts)
	r.decodeErr = err
	if err != nil {
		r.invalidDeclaration, _ = InspectToolsDeclaration(tools)
	}
	return r
}

// DecodeError reports a queue configuration error retained by Capture.
func (r Resolved) DecodeError() error {
	return r.decodeErr
}

// RequiresMaintenance keeps queue reconciliation for a declared queue even
// when its settings cannot be prepared.
func (r Resolved) RequiresMaintenance() bool {
	return !r.DryRunSuppressed && (r.Config.Enabled || r.invalidDeclaration)
}

// FromConfig builds an initial unresolved Resolved value from decoded config
// and parse-time facts captured at the parse boundary.
func FromConfig(cfg Config, facts ParseFacts) Resolved {
	return Resolved{
		Config:     cfg,
		ParseFacts: facts,
	}
}

// Enabled reports whether tools.work-queue is active and not suppressed by dry-run.
func (r Resolved) Enabled() bool {
	return r.Config.Enabled && !r.DryRunSuppressed
}

// IsWorker reports whether this workflow is an active declared work-queue worker.
func (r Resolved) IsWorker() bool {
	return r.Enabled() && r.Config.Worker
}

// RequiresAssignment reports whether this workflow requires an inbound worker
// assignment.
func (r Resolved) RequiresAssignment() bool {
	return r.Enabled() && r.Config.RequiresAssignment()
}

// RuntimeRole returns the runtime queue role ("worker", "dispatcher", or
// "observer") for this workflow.
func (r Resolved) RuntimeRole(hasDispatchTargets bool) string {
	if r.RequiresAssignment() {
		return RoleWorker
	}
	if hasDispatchTargets {
		return RoleDispatcher
	}
	return RoleObserver
}

// IsParticipant reports whether this workflow actively participates in the queue
// (worker or dispatcher) rather than observing it read-only.
func (r Resolved) IsParticipant(hasDispatchTargets bool) bool {
	return r.Enabled() && r.RuntimeRole(hasDispatchTargets) != RoleObserver
}

// EffectiveSchedulePool returns the schedule pool for a scheduled worker.
func (r Resolved) EffectiveSchedulePool() string {
	if !r.Enabled() {
		return DefaultSchedulePool
	}
	return r.Config.EffectiveSchedulePool()
}

// EffectiveIssues returns the active Issue projection settings, or nil when
// Issue projection is disabled or work-queue is inactive.
func (r Resolved) EffectiveIssues() *IssuesConfig {
	if !r.Enabled() {
		return nil
	}
	return r.Config.Issues
}

// HasPolicy reports whether work-queue policy validation has completed and is
// active (not suppressed by dry-run).
func (r Resolved) HasPolicy() bool {
	return r.PolicyResolved && !r.DryRunSuppressed
}

// HasBackoff reports whether a compiled producer backoff ladder is active.
func (r Resolved) HasBackoff() bool {
	return r.Enabled() && r.Backoff != nil
}

// ApplyRepoIssues applies repository-level aw.json work_queue.issues onto a
// copy of r, rejecting conflicts with workflow-level tools.work-queue.issues.
func (r Resolved) ApplyRepoIssues(raw any, repoConfigName string) (Resolved, error) {
	if !r.Enabled() || r.RepoIssuesConfigured {
		return r, nil
	}
	if r.Config.WorkflowIssuesDeclared {
		return Resolved{}, fmt.Errorf("tools.work-queue.issues conflicts with %s work_queue.issues; configure Issues and labels only in aw.json", repoConfigName)
	}
	issues, err := DecodeIssues(raw)
	if err != nil {
		return Resolved{}, err
	}
	r.Config.Issues = issues
	r.RepoIssuesConfigured = true
	return r, nil
}

// DryRun returns a copy of r with work-queue execution, compiled policy, and
// producer backoff suppressed while keeping the original value unchanged.
func (r Resolved) DryRun() Resolved {
	if !r.Enabled() && !r.PolicyResolved && r.PolicyJSON == "" && r.Backoff == nil {
		return r
	}
	r.DryRunSuppressed = true
	r.PolicyResolved = false
	r.PolicyJSON = ""
	r.Backoff = nil
	return r
}

// InspectToolsDeclaration reports whether a raw (possibly unmerged) tools map
// enables work-queue and whether it declares worker: true without enforcing
// cross-field validation rules that depend on merged imports.
func InspectToolsDeclaration(tools map[string]any) (enabled, worker bool) {
	if tools == nil {
		return false, false
	}
	raw, configured := tools[ToolName]
	if !configured || raw == false {
		return false, false
	}
	if m, ok := raw.(map[string]any); ok {
		w, _ := m["worker"].(bool)
		return true, w
	}
	return true, false
}

// SuppressWorkerRunName clears the compiler-reserved worker run-name while
// leaving any other run-name unchanged.
func SuppressWorkerRunName(current string) string {
	if current == WorkerRunName {
		return ""
	}
	return current
}

// DecodeFromTools looks up tools.work-queue in a merged tools map and decodes
// it. An absent key returns the zero Config; an explicit null value (`work-queue:`)
// enables the tool.
func DecodeFromTools(tools map[string]any) (Config, error) {
	if tools == nil {
		return Config{}, nil
	}
	raw, configured := tools[ToolName]
	if !configured {
		return Config{}, nil
	}
	return Decode(raw)
}

// Decode decodes the value of tools.work-queue when the key is present in the
// merged tools map.
func Decode(raw any) (Config, error) {
	switch v := raw.(type) {
	case nil:
		return Config{Enabled: true}, nil
	case bool:
		if !v {
			return Config{}, errors.New("tools.work-queue: scheduling cannot be disabled; remove the tool to use an ordinary workflow")
		}
		return Config{Enabled: true}, nil
	case map[string]any:
		return decodeMap(v)
	default:
		return Config{}, fmt.Errorf("tools.work-queue must be true, null, or an object, got %T", raw)
	}
}

func decodeMap(m map[string]any) (Config, error) {
	cfg := Config{Enabled: true}
	if m == nil {
		return cfg, nil
	}
	if rawIssues, exists := m["issues"]; exists {
		cfg.WorkflowIssuesDeclared = true
		issues, err := DecodeIssues(rawIssues)
		if err != nil {
			return Config{}, err
		}
		cfg.Issues = issues
	}
	if rawMemory, exists := m["memory"]; exists {
		cfg.HasMemory = true
		cfg.RawMemory = rawMemory
	}
	if worker, ok := m["worker"].(bool); ok {
		cfg.Worker = worker
	}
	if rawAllowSubmit, exists := m["allow-submit"]; exists {
		allowSubmit, ok := rawAllowSubmit.(bool)
		if !ok {
			return Config{}, errors.New("tools.work-queue.allow-submit: requires a boolean and worker: true")
		}
		cfg.AllowSubmitConfigured = true
		cfg.DisableSubmit = !allowSubmit
	}
	if required, exists := m["require-assignment"]; exists {
		if b, ok := required.(bool); ok {
			if b {
				cfg.RequireAssignment = true
			} else {
				cfg.RequireAssignmentExplicitFalse = true
			}
		}
	}
	if rawPool, exists := m["schedule-pool"]; exists {
		cfg.SchedulePoolDeclared = true
		if pool, ok := rawPool.(string); ok {
			cfg.SchedulePool = pool
			cfg.SchedulePoolSet = true
		}
	}
	if err := decodeBackoffFields(m, &cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func decodeBackoffFields(m map[string]any, cfg *Config) error {
	if rawSize, hasSize := m["backoff-size"]; hasSize {
		size, err := slicedecode.Int(rawSize, "tools.work-queue.backoff-size")
		if err != nil || size < 1 || size > MaxBackoff {
			return errors.New("tools.work-queue.backoff-size: must be an integer in 1..4096")
		}
		cfg.BackoffSize = size
		cfg.HasBackoffSize = true
	}
	if rawStep, hasStep := m["backoff-step"]; hasStep {
		step, err := slicedecode.Int(rawStep, "tools.work-queue.backoff-step")
		if err != nil || step < 1 || step > MaxBackoff {
			return errors.New("tools.work-queue.backoff-step: must be an integer in 1..4096")
		}
		cfg.BackoffStep = step
		cfg.HasBackoffStep = true
	}
	return nil
}

// DecodeIssues decodes and validates a tools.work-queue.issues or aw.json
// work_queue.issues value.
func DecodeIssues(raw any) (*IssuesConfig, error) {
	if enabled, ok := raw.(bool); ok {
		if !enabled {
			return nil, nil
		}
		return &IssuesConfig{
			Label:             DefaultIssuesLabel,
			TitlePrefix:       DefaultIssuesTitlePrefix,
			OrphanedAfterDays: DefaultIssuesOrphanedAfterDays,
		}, nil
	}
	fields, ok := raw.(map[string]any)
	if !ok || fields == nil {
		return nil, errors.New("tools.work-queue.issues must be true, false, or an object with optional label, title_prefix, and orphaned_after_days fields")
	}
	result := &IssuesConfig{
		Label:             DefaultIssuesLabel,
		TitlePrefix:       DefaultIssuesTitlePrefix,
		OrphanedAfterDays: DefaultIssuesOrphanedAfterDays,
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		value := fields[key]
		switch key {
		case "orphaned_after_days":
			days, err := slicedecode.Int(value, "tools.work-queue.issues.orphaned_after_days")
			if err != nil || days < MinIssuesOrphanedAfterDays || days > MaxIssuesOrphanedAfterDays {
				return nil, errors.New("tools.work-queue.issues.orphaned_after_days must be an integer between 1 and 3650")
			}
			result.OrphanedAfterDays = days
		case "label", "title_prefix":
			maxBytes := MaxIssuesLabelBytes
			if key == "title_prefix" {
				maxBytes = MaxIssuesTitlePrefixBytes
			}
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" || len(text) > maxBytes || strings.Contains(text, "${{") || hasControlChar(text) {
				return nil, fmt.Errorf("tools.work-queue.issues.%s must be a nonblank literal of at most %d bytes", key, maxBytes)
			}
			if key == "label" {
				result.Label = text
			} else {
				result.TitlePrefix = text
			}
		default:
			return nil, fmt.Errorf("tools.work-queue.issues: unsupported field %q; use label, title_prefix, or orphaned_after_days", key)
		}
	}
	return result, nil
}

func hasControlChar(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool {
		return r < 32 || (r >= 127 && r <= 159)
	}) >= 0
}

// Resolve validates work-queue policy rules and compiles producer backoff
// settings.
func Resolve(cfg Config, opts ResolveOptions) (Resolved, error) {
	if opts.ClaimAdaptersParseError != nil {
		return Resolved{}, opts.ClaimAdaptersParseError
	}
	if opts.HasClaimAdapters && !cfg.Worker {
		return Resolved{}, errors.New("safe-outputs.claim-adapters require a declared work-queue worker; unassigned dispatchers cannot delegate ordinary effects")
	}
	if !cfg.Enabled {
		return Resolved{ParseFacts: opts.ParseFacts}, nil
	}
	if cfg.Worker && opts.ParseFacts.HasRunName {
		return Resolved{}, errors.New("work-queue: worker run-name is reserved for dispatch correlation; remove run-name from frontmatter")
	}

	resolved := Resolved{
		Config:         cfg,
		ParseFacts:     opts.ParseFacts,
		PolicyResolved: true,
	}
	role := resolved.RuntimeRole(opts.HasDispatchTargets)
	if role != RoleObserver && opts.StatusCommentEnabled {
		return Resolved{}, errors.New("work-queue: status-comment writes are unscoped; use a Claim-scoped add-comment output")
	}
	if cfg.Worker && cfg.RequireAssignmentExplicitFalse {
		return Resolved{}, errors.New("tools.work-queue.require-assignment: queue workers cannot disable assignment validation")
	}
	if cfg.AllowSubmitConfigured && !cfg.Worker {
		return Resolved{}, errors.New("tools.work-queue.allow-submit: requires a boolean and worker: true")
	}

	scheduledWorker := cfg.Worker && opts.HasScheduleTrigger
	if cfg.SchedulePoolDeclared && !scheduledWorker {
		return Resolved{}, errors.New("tools.work-queue.schedule-pool: requires worker: true and on.schedule")
	}

	backoff, err := resolveBackoff(cfg, opts, role, scheduledWorker)
	if err != nil {
		return Resolved{}, err
	}
	resolved.Backoff = backoff

	if scheduledWorker && (strings.Contains(opts.ParseFacts.IfCondition, "github.event_name") || strings.Contains(opts.ParseFacts.IfCondition, "github.event.schedule")) {
		return Resolved{}, errors.New("if: scheduled work-queue workers run their queued Work as workflow_dispatch, so a condition on github.event_name or github.event.schedule cannot hold for both the schedule run and its delivery; remove it")
	}
	if cfg.Worker && opts.ParseFacts.HasOnWithoutDispatch {
		return Resolved{}, errors.New("work-queue: workers require workflow_dispatch to receive their dispatch assignment")
	}

	return resolved, nil
}

func resolveBackoff(cfg Config, opts ResolveOptions, role string, scheduledWorker bool) (*Backoff, error) {
	if !cfg.HasBackoffSize && !cfg.HasBackoffStep {
		return nil, nil
	}
	if !cfg.HasBackoffSize {
		return nil, errors.New("tools.work-queue.backoff-step: requires backoff-size")
	}
	scheduledProducer := scheduledWorker || (role == RoleDispatcher && opts.HasScheduleTrigger)
	if !scheduledProducer {
		return nil, errors.New("tools.work-queue.backoff-size: requires on.schedule and a workflow that submits Work: worker: true, or a dispatcher with safe-outputs.dispatch-workflow.workflows")
	}
	if opts.ScheduleSourceCount != 1 {
		return nil, fmt.Errorf("tools.work-queue.backoff-size: requires exactly one on.schedule entry, got %d", opts.ScheduleSourceCount)
	}
	if !opts.HasFuzzySchedule {
		return nil, errors.New(`tools.work-queue.backoff-size: on.schedule must be a fuzzy schedule such as "daily" or "every 30m"; a cron expression cannot be doubled`)
	}
	var schedules []string
	if opts.BuildBackoffSchedules != nil {
		var err error
		schedules, err = opts.BuildBackoffSchedules()
		if err != nil {
			return nil, fmt.Errorf("tools.work-queue.backoff-size: %w", err)
		}
	}
	if len(schedules) == 0 {
		return nil, errors.New("tools.work-queue.backoff-size: on.schedule interval cannot be doubled")
	}
	backoff := &Backoff{
		Size:      cfg.BackoffSize,
		Step:      cfg.BackoffStep,
		Schedules: schedules,
	}
	encoded, err := json.Marshal(backoff)
	if err != nil {
		return nil, fmt.Errorf("tools.work-queue.backoff-size: %w", err)
	}
	backoff.Env = string(encoded)
	return backoff, nil
}
