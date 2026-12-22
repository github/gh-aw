package jobsteps

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/stretchr/testify/require"
)

func TestIndexKeepsOnlyRawIDsAcrossSlots(t *testing.T) {
	source := []string{"- run: &script echo original\n", "- id: 42\n  run: *script\n"}
	list := New(source, Slot{Before: 1, Steps: []actions.Step{actions.RunStep{Run: "middle"}}})
	source[0] = "- run: changed\n"
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	require.Len(t, job.Steps, 3)
	require.Equal(t, actions.RawStep{}, job.Steps[0])
	require.Equal(t, actions.RunStep{Run: "middle"}, job.Steps[1])
	require.Len(t, job.Steps[2].(actions.RawStep).Fields, 1)
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
}
