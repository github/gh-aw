package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

// SafeOutputJobConfig describes a single prepared output.
type SafeOutputJobConfig struct {
	JobName     string
	Permissions *Permissions
	Outputs     map[string]string
	Condition   conditions.ConditionNode
	Needs       []string
}

type singleOutputSteps struct {
	pre, token, git, script, post []string
	origins                       appTokenOrigins
}

func buildSafeOutputJob(setup setupResult, placement stateJobPlacement, config SafeOutputJobConfig, parts singleOutputSteps, env map[string]string) (*Job, appTokenOrigins) {
	steps := append(setup.steps, parts.pre...)
	steps = append(steps, parts.token...)
	steps = append(steps, parts.git...)
	steps = append(steps, parts.script...)
	steps = append(steps, parts.post...)
	return &Job{
		Name:           config.JobName,
		If:             RenderCondition(config.Condition),
		RunsOn:         placement.runsOn,
		Environment:    placement.environment,
		Permissions:    config.Permissions,
		TimeoutMinutes: 10,
		steps:          jobsteps.New(steps, setup.preStepSlots()...),
		setup:          setup.requirements,
		Outputs:        config.Outputs,
		Needs:          config.Needs,
		Env:            env,
	}, parts.origins
}
