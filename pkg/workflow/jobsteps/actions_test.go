package jobsteps

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/actions"
)

func TestSourceStepRejectsCustomWriter(t *testing.T) {
	out, err := exec.Command("go", "build", "./testdata/customwriter").CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "cannot use customWriter")
	require.Contains(t, string(out), "in argument to jobsteps.SourceStep")
}

func TestFragmentNameIgnoresScriptAndInternalSteps(t *testing.T) {
	var external External[[]string]
	list := external.Steps([][]string{{"- run: |", "    name: same", "- name: same", "  run: true"}})
	list.Append(external.Steps([][]string{{"- name: same", "  run: true"}}))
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
	var external External[[]string]
	list := external.Steps([][]string{{"- run: echo ok", "- id: null", "  run: echo invalid"}})
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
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
	var external External[[]string]
	broken := external.Steps([][]string{{"not a sequence"}})
	require.ErrorContains(t, broken.Fill("agent", "setup", List{}), "must be a sequence")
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
	require.NoError(t, list.Lower("build", job.Steps, resolved))
	require.True(t, list.HasFederatedMint([]string{ref}))
}

func TestExternalAnchoredMint(t *testing.T) {
	var external External[[]string]
	list := external.Steps([][]string{{"- id: &mint create-token", "  uses: &action actions/create-github-app-token@v3", "- uses: *action"}})
	require.NoError(t, list.Err())
	require.True(t, list.BindTokens())
}

func TestIndexKeepsOnlyRawIDsAcrossSlots(t *testing.T) {
	var external External[[]string]
	list := external.Steps([][]string{{"- run: &script echo original"}})
	list.Append(Generated(actions.RunStep{Run: "middle"}, nil))
	list.Append(external.Steps([][]string{{"- id: 42", "  run: *script"}}))
	job := &actions.Job{ID: "build"}
	require.NoError(t, list.Index(job))
	require.Len(t, job.Steps, 3)
	require.Equal(t, actions.IndexedStep{}, job.Steps[0])
	require.Equal(t, actions.RunStep{Run: "middle"}, job.Steps[1])
	require.IsType(t, uint64(42), job.Steps[2].(actions.IndexedStep).ID)
	_, err := actions.Resolve(&actions.Workflow{Jobs: []*actions.Job{job}})
	require.ErrorContains(t, err, "raw workflow step id must be a string")
}

func TestExternalScriptKeepsExistingValidation(t *testing.T) {
	const script = `echo "${{ github.workspace }}"`
	const source = "      - run: |\n          " + script + "\n"
	var external External[[]string]
	list := external.Steps([][]string{{strings.TrimSuffix(source, "\n")}})
	var out strings.Builder
	require.NoError(t, list.WriteYAML(&out))
	require.Equal(t, source, out.String())
	err := list.Lower("build", []actions.Step{actions.RunStep{Run: script}}, nil)
	require.ErrorContains(t, err, "through env")
	err = list.Lower("build", []actions.Step{actions.AuthoredStep(map[string]any{"run": script})}, nil)
	require.ErrorContains(t, err, "authored mapping")
}
