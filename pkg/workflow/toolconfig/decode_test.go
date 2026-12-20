//go:build !integration

package toolconfig

import (
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyDefaults(t *testing.T) {
	sandbox := Requirements{Sandbox: true}
	tools := Decode(nil)
	ApplyDefaults(tools, sandbox)
	require.True(t, tools.GitHub.ReadOnly)
	require.True(t, tools.Edit.ExplicitTrue)
	require.Contains(t, tools.Bash.AllowedCommands, "*")

	refused := map[string]any{"github": false, "bash": false, "edit": false}
	tools = Decode(refused)
	ApplyDefaults(tools, sandbox)
	require.Nil(t, tools.GitHub)
	require.Nil(t, tools.Bash)
	require.True(t, tools.BashDisabled)
	require.Nil(t, tools.Edit)

	tools = Decode(refused)
	ApplyDefaults(tools, Requirements{Steering: true})
	require.True(t, tools.GitHub.ReadOnly)
	require.True(t, tools.BashDisabled)
	require.Nil(t, tools.Bash)

	tools = Decode(refused)
	ApplyDefaults(tools, Requirements{GitCommands: true})
	require.Nil(t, tools.GitHub)
	require.Nil(t, tools.Edit)
	require.False(t, tools.BashDisabled)
	require.True(t, tools.Bash.Restricted())
	require.Contains(t, tools.Bash.AllowedCommands, "git commit:*")

	required := Requirements{Sandbox: true, Steering: true, GitCommands: true}
	tools = Decode(map[string]any{
		"github": map[string]any{"allowed": []any{"get_file_contents"}},
		"bash":   []any{"make", "git status"},
	})
	ApplyDefaults(tools, required)
	want := append(slices.Clone(constants.DefaultBashTools), "make", "git status",
		"git checkout:*", "git branch:*", "git switch:*", "git add:*", "git rm:*", "git commit:*", "git merge:*")
	require.Equal(t, want, tools.Bash.AllowedCommands)
	require.Equal(t, model.GitHubAllowedTools{"get_file_contents", "issue_read"}, tools.GitHub.Allowed)
	before := tools.ToMap()
	ApplyDefaults(tools, required)
	require.Equal(t, before, tools.ToMap())
	require.Equal(t, want, tools.Bash.AllowedCommands)
}

func TestInvalidBashDefaultsWithoutCompilerValidation(t *testing.T) {
	input := map[string]any{"bash": nil}
	tools := Decode(input)
	ApplyDefaults(tools, Requirements{})
	require.False(t, tools.InvalidBash)
	require.Equal(t, constants.DefaultBashTools, tools.Bash.AllowedCommands)

	tools = Decode(input)
	ApplyDefaults(tools, Requirements{GitCommands: true})
	require.True(t, tools.InvalidBash)
	require.Nil(t, tools.Bash)
}

func TestDecodeToolStates(t *testing.T) {
	missing := Decode(nil)
	assert.Nil(t, missing.Bash)
	assert.False(t, missing.InvalidBash)
	assert.False(t, missing.IsDisabled("bash"))

	disabled := Decode(map[string]any{"bash": false, "github": false, "web-fetch": nil})
	require.NotNil(t, disabled.Bash)
	assert.NotNil(t, disabled.Bash.AllowedCommands)
	assert.Empty(t, disabled.Bash.AllowedCommands)
	assert.True(t, disabled.IsDisabled("bash"))
	assert.True(t, disabled.IsDisabled("github"))
	assert.Nil(t, disabled.GitHub)
	assert.NotNil(t, disabled.WebFetch)

	invalid := Decode(map[string]any{"bash": nil, "ledger": "invalid"})
	assert.True(t, invalid.InvalidBash)
	assert.False(t, invalid.IsDisabled("bash"))
	assert.ErrorContains(t, invalid.ParseError(), "tools.ledger must be an object")
}

func TestDecodeCustomServers(t *testing.T) {
	server := map[string]any{"command": "server", "extension": true}
	settings := Decode(map[string]any{"lsp": server, "playwright": server})
	assert.Nil(t, settings.Playwright)
	assert.Equal(t, true, settings.Custom["lsp"].CustomFields["extension"])
	assert.Equal(t, true, settings.ShadowedMCPServers["playwright"].CustomFields["extension"])
	assert.Equal(t, map[string]any{"command": "server", "extension": true}, server)
}
