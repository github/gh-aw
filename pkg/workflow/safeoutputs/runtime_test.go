//go:build !integration

package safeoutputs

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
)

func TestHandlerAudiences(t *testing.T) {
	t.Parallel()
	const expression = "${{ needs.publish.outputs.limit }}"
	source := map[string]any{
		"github-token": "publish-token", "head-github-token": "head-token", "review": map[string]any{"github-token": "review-token"},
		"tools":    map[string]any{"notify": map[string]any{"github-token": "tool-token", "max": 2}},
		"workflow": "private", "workflow_file": "private.yml", "max_depth": 3, "aw_context": "private", "route": "route", "max": expression,
	}
	var p ProtectedFiles
	agent := p.AgentHandler("request_continuation", source, &model.SafeOutputsConfig{})
	SanitizeAgentConfig(map[string]any{"request_continuation": agent}, []string{"publish"})
	trusted := p.TrustedHandler(source, "")
	assert.Equal(t, map[string]any{"route": "route", "max": "", "tools": map[string]any{"notify": map[string]any{"max": 2}}}, agent)
	assert.Equal(t, source, trusted)
	assert.Equal(t, expression, trusted["max"])
	assert.Equal(t, "tool-token", trusted["tools"].(map[string]any)["notify"].(map[string]any)["github-token"])
}

func TestHandlerProtection(t *testing.T) {
	t.Parallel()
	p := ProtectedFiles{Files: []string{"AGENTS.md", "CLAUDE.md"}, Prefixes: []string{".agents/"}, Exclusions: []string{"generated"}}
	source := map[string]any{"protected_files": true, "_protected_files_exclude": []string{"AGENTS.md", ".agents/", "/docs"}, "body_footer": "local"}
	trusted := p.TrustedHandler(source, "global")
	agent := p.AgentHandler("create_pull_request", source, &model.SafeOutputsConfig{})
	for _, settings := range []map[string]any{agent, trusted} {
		assert.Equal(t, []string{"CLAUDE.md"}, settings["protected_files"])
		assert.Equal(t, []string{"docs", "generated"}, settings["protected_files_path_exclude"])
		assert.Equal(t, []string{".agents/"}, settings["protected_dot_folder_excludes"])
		assert.NotContains(t, settings, "protected_path_prefixes")
		assert.NotContains(t, settings, "_protected_files_exclude")
	}
	assert.Equal(t, "local\n\nglobal", trusted["body_footer"])
	assert.Equal(t, "local", agent["body_footer"])
}
