package workflow

import "strings"

func (jm *JobManager) renderJobTo(out *strings.Builder, job *Job) {
	if err := jm.renderJobWithOrigins(out, job, nil); err != nil {
		panic(err)
	}
}

// Some assembly tests distinguish fragments from complete YAML steps.
type fragmentWriter []string

func (w *fragmentWriter) WriteString(s string) (int, error) {
	*w = append(*w, s)
	return len(s), nil
}

func (job *Job) stepFragments() []string {
	var fragments fragmentWriter
	if err := job.steps.WriteYAML(&fragments); err != nil {
		panic(err)
	}
	return fragments
}
