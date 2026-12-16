package model

import (
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/activationchecks"
	"github.com/github/gh-aw/pkg/workflow/feature/activationcredentials"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/rungating"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

type LabelFilter struct {
	Event              string   `json:"-" yaml:"-"`
	Names              []string `json:"-" yaml:"-"`
	Labeled, Unlabeled bool     `json:"-" yaml:"-"`
}

// IssueStatusFilterConfig matches the captured transition, not the issue snapshot.
type IssueStatusFilterConfig struct {
	StatusIDs        []int64  `json:"status-ids,omitempty"`
	StatusCategories []string `json:"status-categories,omitempty"`
}

// scheduleSource is one on.schedule entry as authored: its fuzzy schedule before
// scattering and the scatter seed. fuzzyCron is empty for a cron expression.
type ScheduleSource struct {
	FuzzyCron, Seed string `json:"-" yaml:"-"`
}

// TriggerSummary keeps authored policy facts separate from the effective events
// and YAML, which can change during command, webhook and dry-run lowering.
type TriggerSummary struct {
	SkipConditions        skipconditions.Config
	ActivationFeedback    activationfeedback.Config
	ActivationChecks      activationchecks.Config // Also owns check-for-updates.
	ActivationCredentials activationcredentials.Config
	ActivationHooks       activationhooks.Config
	RunGating             rungating.Resolved
	TriggerAccess         triggeraccess.Config // Also owns user-rate-limit.
	Commands              commands.Config

	YAML                  string
	Names                 []string
	DispatchInputs        map[string]TriggerInput `json:"-" yaml:"-"` // authored inputs for command and reserved-name validation
	HasDispatchInputs     bool                    `json:"-" yaml:"-"` // includes compiler-generated inputs for concurrency warnings
	CallInputs            map[string]TriggerInput `json:"-" yaml:"-"`
	HasDispatchItemNumber bool
	ScheduleSources       []ScheduleSource `json:"-" yaml:"-"`

	HasOn                bool                    `json:"-" yaml:"-"`
	DispatchOnly         bool                    `json:"-" yaml:"-"`
	SafeEventsOnly       bool                    `json:"-" yaml:"-"`
	WorkflowRun          bool                    `json:"-" yaml:"-"`
	WorkflowRunFilter    string                  `json:"-" yaml:"-"`
	HasPullRequest       bool                    `json:"-" yaml:"-"`
	HasPullRequestTarget bool                    `json:"-" yaml:"-"`
	PullRequestMaxStack  int                     `json:"-" yaml:"-"`
	Target               PullRequestTargetPolicy `json:"-" yaml:"-"`
	HeadSHAExpression    string                  `json:"-" yaml:"-"`
	LabelNames           []string
	LabelFilters         []LabelFilter `json:"-" yaml:"-"`
	IssueStatusFilter    *IssueStatusFilterConfig
}

type TriggerInput struct {
	Required bool `json:"-" yaml:"-"`
}

type PullRequestTargetPolicy struct {
	SupportedForks    bool           `json:"-" yaml:"-"`
	UnrestrictedForks bool           `json:"-" yaml:"-"`
	Acknowledged      bool           `json:"-" yaml:"-"`
	AllowedCheckouts  []CheckoutPair `json:"-" yaml:"-"`
}

type CheckoutPair struct {
	Repository, Ref string `json:"-" yaml:"-"`
}

func (t *TriggerSummary) AddDispatch() {
	if !slices.Contains(t.Names, "workflow_dispatch") {
		t.Names = append(slices.Clone(t.Names), "workflow_dispatch")
		slices.Sort(t.Names)
	}
}

func (t TriggerSummary) PullRequestTargetOnly() bool {
	return t.HasPullRequestTarget && !t.HasPullRequest
}

func (t TriggerSummary) AcceptsAwContext() bool {
	return slices.Contains(t.Names, "workflow_dispatch") || slices.Contains(t.Names, "workflow_call")
}
