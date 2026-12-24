package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func (jm *JobManager) renderJobTo(out *strings.Builder, job *Job) {
	copy := *job
	copy.steps = job.loweredTestSteps()
	if err := jm.renderJobWithOrigins(out, &copy, nil); err != nil {
		panic(err)
	}
}

// Some assembly tests distinguish fragments from complete YAML steps.
type fragmentWriter []string

func (w *fragmentWriter) WriteString(s string) (int, error) {
	*w = append(*w, s)
	return len(s), nil
}

func (job *Job) loweredTestSteps() jobsteps.List {
	steps := job.steps
	if steps.HasTypedSteps() {
		if err := steps.Lower(job.Name, nil, &actions.Workflow{}, renderGeneratedStep); err != nil {
			panic(err)
		}
	}
	return steps
}

func (p preparedJobSteps) stepFragments() []string {
	job := Job{steps: jobsteps.LegacyText(p.steps, &jobsteps.Legacy{Slots: p.stepSlots})}
	return job.stepFragments()
}

func (job *Job) stepFragments() []string {
	var fragments fragmentWriter
	steps := job.loweredTestSteps()
	if err := steps.WriteYAML(&fragments); err != nil {
		panic(err)
	}
	return fragments
}
