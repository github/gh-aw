package jobsteps

import (
	"errors"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/stretchr/testify/require"
)

func TestIndexRejectsExplicitNullID(t *testing.T) {
	list := LegacyText([]string{"- run: echo ok\n- id: null\n  run: echo invalid\n"}, nil)
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
}

func TestTypedFederatedMintWithPinComment(t *testing.T) {
	const ref = "actions/create-github-app-token@0123456789abcdef0123456789abcdef01234567"
	mint := actions.ActionStep{
		StepOptions: actions.StepOptions{ID: "federated-app-token"},
		Uses:        ref + " # v3",
		With:        map[string]actions.Expression{"client-id": actions.Literal("app"), "skip-token-revoke": actions.Literal("true")},
	}
	var list List
	job := &actions.Job{ID: "build", Steps: []actions.Step{mint}}
	resolved, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.NoError(t, err)
	require.NoError(t, list.Lower("build", job.Steps, resolved, nil))
	require.True(t, list.HasFederatedMint([]string{ref}))
}

func TestLegacyAnchoredMint(t *testing.T) {
	list := LegacyText([]string{"- id: &mint create-token\n  uses: &action actions/create-github-app-token@v3\n- uses: *action\n"}, nil)
	require.NoError(t, list.Err())
	require.True(t, list.BindTokens())
}

func TestLegacyInvalidEnvBoundary(t *testing.T) {
	source := []string{"- name: first\n", "  run: echo ok\n", "- env:\n    OTHER: value\n  run: echo other\n"}
	list := LegacyText(source, &Legacy{Slots: []Slot{{Name: "late", Before: 1}}})
	missing := errors.New("step missing")
	require.ErrorIs(t, list.FillEnv("late", EnvEntry{Key: "PRIVATE", Value: "value"}, missing, errors.New("env missing")), missing)
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	require.Equal(t, strings.Join(source, ""), out.String())
}

func TestIndexKeepsOnlyRawIDsAcrossSlots(t *testing.T) {
	source := []string{"- run: &script echo original\n", "- id: 42\n  run: *script\n"}
	list := LegacyText(source, &Legacy{Slots: []Slot{{Before: 1, Steps: []actions.Step{actions.RunStep{Run: "middle"}}}}})
	source[0] = "- run: changed\n"
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	require.Len(t, job.Steps, 3)
	require.Equal(t, actions.IndexedStep{}, job.Steps[0])
	require.Equal(t, actions.RunStep{Run: "middle"}, job.Steps[1])
	require.IsType(t, uint64(42), job.Steps[2].(actions.IndexedStep).ID)
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
}

func TestLegacyScriptKeepsExistingValidation(t *testing.T) {
	const script = `echo "${{ github.workspace }}"`
	const source = "      - run: |\n          " + script + "\n"
	list := LegacyText([]string{source}, nil)
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	require.Equal(t, source, out.String())
	err := list.Lower("build", []actions.Step{actions.RunStep{Run: script}}, nil, nil)
	require.ErrorContains(t, err, "through env")
	err = list.Lower("build", []actions.Step{actions.AuthoredStep(map[string]any{"run": script})}, nil, nil)
	require.ErrorContains(t, err, "authored mapping")
}
