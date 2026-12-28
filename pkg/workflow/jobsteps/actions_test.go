package jobsteps

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/stretchr/testify/require"
)

func TestFragmentNameIgnoresScriptAndInternalSteps(t *testing.T) {
	list := LegacyText([]string{"- run: |\n    name: same\n- name: same\n  run: true\n", "- name: same\n  run: true\n"}, nil)
	require.NoError(t, list.Err())
	name, _, _ := list.DuplicateName()
	require.Empty(t, name)
	list.Append(Authored(map[string]any{"name": "same"}))
	name, first, second := list.DuplicateName()
	require.Equal(t, "same", name)
	require.Equal(t, 1, first)
	require.Equal(t, 2, second)
}

func TestTokenUsesMultilineInput(t *testing.T) {
	list := Authored(map[string]any{"with": map[string]any{
		"script": "doWork()\nconsole.log('${{ steps.mint.outputs.token }}')",
	}})
	require.Empty(t, slices.Collect(list.TokenUses([]string{"mint"})))
	list.Append(Authored(map[string]any{"env": map[string]any{"TOKEN": "${{ steps.mint.outputs.token }}"}}))
	require.Equal(t, []TokenUse{{ID: "mint"}}, slices.Collect(list.TokenUses([]string{"mint"})))
}

func TestIndexRejectsExplicitNullID(t *testing.T) {
	list := LegacyText([]string{"- run: echo ok\n- id: null\n  run: echo invalid\n"}, nil)
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
}

func TestStructuredSlotBeforeComment(t *testing.T) {
	const first = "      - name: Setup\n        run: echo first\n"
	const next = "\n      # checkout\n      - uses: actions/checkout@v4\n"
	input := actions.RunStep{StepOptions: actions.StepOptions{Name: "Setup"}, Run: "echo middle"}
	list := LegacyText([]string{first + next}, &Legacy{
		Slots:     []Slot{{Name: "middle", Offset: len(first), Steps: []actions.Step{input}}},
		Checkouts: []CheckoutStart{{Line: 4}},
	})
	require.NoError(t, list.Err())
	name, _, _ := list.DuplicateName()
	require.Empty(t, name)
	require.NoError(t, list.Lower("build", nil, &actions.Workflow{}, actions.RenderStep))
	var out strings.Builder
	origins := make([]int, list.Len())
	require.NoError(t, list.WriteWithOrigins(&out, origins))
	require.Contains(t, out.String(), "echo middle\n"+next)
	require.Equal(t, []int{0, 0, 7}, origins)
}

func TestInvalidStructuredInputsKeepCause(t *testing.T) {
	raw := actions.AuthoredStep(map[string]any{"run": "echo ok", "env": map[string]any{"A": "a"}})
	list := Generated(raw, nil)
	require.ErrorContains(t, list.Err(), "authored mapping")
	var invalid List
	invalid.Reserve(Slot{Name: "setup", Steps: []actions.Step{actions.ActionStep{}}})
	err := invalid.Index(&actions.Job{ID: "build"})
	require.ErrorContains(t, err, `step slot "setup"`)
	require.ErrorContains(t, err, "nonempty uses")
	require.NotContains(t, err.Error(), "create-token")
	broken := LegacyText([]string{"not a sequence"}, nil)
	require.ErrorContains(t, broken.Fill("agent", "setup", List{}), "expected a sequence")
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
