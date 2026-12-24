package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// SafeOutputJobConfig holds configuration for building a safe output job
// This config struct extracts the common parameters across all safe output job builders
type SafeOutputJobConfig struct {
	// Job metadata
	JobName     string // e.g., "create_issue"
	StepName    string // e.g., "Create Output Issue"
	StepID      string // e.g., "create_issue"
	MainJobName string // Main workflow job name for dependencies

	// Custom environment variables specific to this safe output type
	CustomEnvVars []string

	// JavaScript script constant to include in the GitHub Script step
	Script string

	// Script name for looking up custom action path (optional)
	// If provided and action mode is custom, the compiler will use a custom action
	// instead of inline JavaScript. Example: "create_issue"
	ScriptName string

	// Job configuration
	Permissions                *Permissions             // Job permissions
	Outputs                    map[string]string        // Job outputs
	Condition                  conditions.ConditionNode // Job condition (if clause)
	Needs                      []string                 // Job dependencies
	PreSteps                   []string                 // Optional steps to run before the GitHub Script step
	PostSteps                  []string                 // Optional steps to run after the GitHub Script step
	Token                      string                   // GitHub token for this output type
	GitHubApp                  *GitHubAppConfig         // Optional per-handler installation credential
	UseCopilotRequestsToken    bool                     // Whether to use Copilot token preference chain
	UseCopilotCodingAgentToken bool                     // Whether to use agent token preference chain (config token > GH_AW_AGENT_TOKEN)
	TargetRepoSlug             string                   // Target repository for cross-repo operations
}

type singleOutputSteps struct {
	restore        actions.Step
	pre, script    []actions.Step
	git            actions.RunStep
	token, cleanup []actions.Step
	evidence       actions.Step
	origins        appTokenOrigins
}

func buildSafeOutputJob(setup setupResult, placement stateJobPlacement, config SafeOutputJobConfig, parts singleOutputSteps, env map[string]string) *Job {
	slots := append(setup.preStepSlots(), generatedAt(len(setup.steps), parts.pre...))
	steps := setup.steps
	slots = append(slots, generatedAt(len(steps), parts.token...))
	slots = append(slots, generatedAt(len(steps), parts.git), generatedAt(len(steps), parts.script...))
	if parts.restore != nil {
		slots = append(slots, generatedAt(len(steps), parts.restore))
	}
	slots = append(slots, jobsteps.Slot{Before: len(steps), Steps: parts.cleanup})
	if parts.evidence != nil {
		slots = append(slots, generatedAt(len(steps), parts.evidence))
	}
	return &Job{
		appTokens:      parts.origins,
		Name:           config.JobName,
		If:             RenderCondition(config.Condition),
		RunsOn:         placement.runsOn,
		Environment:    placement.environment,
		Permissions:    config.Permissions,
		TimeoutMinutes: 10,
		steps:          jobsteps.LegacyText(steps, &jobsteps.Legacy{Slots: slots}),
		setup:          setup.requirements,
		Outputs:        config.Outputs,
		Needs:          config.Needs,
		Env:            env,
	}
}
