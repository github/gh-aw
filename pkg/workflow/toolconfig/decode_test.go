//go:build !integration

package toolconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
