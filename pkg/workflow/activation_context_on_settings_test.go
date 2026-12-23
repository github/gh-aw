//go:build !integration

package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/triggers"

	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestActivationContextNotTreatedAsCommandOtherEvent verifies that on.activation-context
// is a gh-aw setting and never becomes an unconditional non-command trigger when combined
// with slash_command and label_command.
func TestActivationContextNotTreatedAsCommandOtherEvent(t *testing.T) {
	onMap := map[string]any{
		"slash_command":      map[string]any{"name": "triage", "events": []any{"issue_comment"}},
		"label_command":      map[string]any{"name": "approved", "events": []any{"pull_request"}},
		"activation-context": "current",
	}
	frontmatter := map[string]any{"on": onMap}
	data := &WorkflowData{DisplayName: "combined"}

	var err error
	data.Triggers, err = NewCompiler().parseOnSection(frontmatter, data.Triggers, "combined.md")
	require.NoError(t, err)

	assert.NotContains(t, data.Triggers.Commands.Slash.OtherEvents, "activation-context", "activation-context must not be a command other event")
	assert.NotContains(t, data.Triggers.Commands.Label.OtherEvents, "activation-context", "activation-context must not be a label-command other event")
	assert.Empty(t, data.Triggers.Commands.Slash.OtherEvents, "no other events should be recorded for a command-only workflow")
	assert.Empty(t, data.Triggers.Commands.Label.OtherEvents, "no other events should be recorded for a label-command-only workflow")
}

// TestActivationContextDoesNotAddRoleCheckToDispatchOnlyWorkflow verifies that setting
// on.activation-context does not change the role-check decision for workflow_dispatch-only
// workflows with default roles.
func TestActivationContextDoesNotAddRoleCheckToDispatchOnlyWorkflow(t *testing.T) {
	compiler := NewCompiler()
	defaultRoles := []string{"admin", "maintainer", "write"}

	baseline := map[string]any{"on": map[string]any{"workflow_dispatch": nil}}
	data := &WorkflowData{Triggers: triggers.Summarize(baseline)}
	data.Triggers.TriggerAccess.Roles = defaultRoles
	require.False(t, compiler.standaloneSteps().needsRoleCheck(data), "dispatch-only workflow should not need a role check")

	for _, value := range []string{"base", "current"} {
		frontmatter := map[string]any{"on": map[string]any{"workflow_dispatch": nil, "activation-context": value}}
		data.Triggers = triggers.Summarize(frontmatter)
		data.Triggers.TriggerAccess.Roles = defaultRoles
		assert.False(t, compiler.standaloneSteps().needsRoleCheck(data), "activation-context: %s should not add a role check", value)
	}
}
