//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveCommandsAdapterPopulatesSlice(t *testing.T) {
	onMap := map[string]any{
		"slash_command": map[string]any{
			"name":        []any{"review", "check"},
			"events":      []any{"issue_comment"},
			"strategy":    "centralized",
			"placeholder": "to review this PR",
		},
		"label_command": map[string]any{
			"name":         "triage",
			"events":       []any{"issues"},
			"strategy":     "decentralized",
			"remove_label": true,
		},
		"workflow_dispatch": nil,
	}
	data := &WorkflowData{
		Name:              "commands-test",
		On:                "on:\n  workflow_dispatch:\n",
		ParsedFrontmatter: &FrontmatterConfig{On: onMap},
	}

	c := NewCompiler()
	require.NoError(t, c.parseOnSection(map[string]any{"on": onMap}, data, "/repo/.github/workflows/triage.md"))

	assert.Empty(t, data.On, "command triggers clear On for applyDefaults")
	assert.Equal(t, []string{"review", "check"}, data.Slices.Commands.Slash.Names)
	assert.Equal(t, []string{"issue_comment"}, data.Slices.Commands.Slash.Events)
	assert.True(t, data.Slices.Commands.Slash.Centralized)
	assert.Equal(t, "to review this PR", data.Slices.Commands.Slash.Placeholder)
	assert.Equal(t, map[string]any{"workflow_dispatch": nil}, data.Slices.Commands.Slash.OtherEvents)
	assert.Equal(t, []string{"triage"}, data.Slices.Commands.Label.Names)
	assert.Equal(t, []string{"issues"}, data.Slices.Commands.Label.Events)
	assert.True(t, data.Slices.Commands.Label.Decentralized)
	assert.True(t, data.Slices.Commands.Label.RemoveLabel)
	assert.Nil(t, data.Slices.Commands.Label.OtherEvents)
	assert.Zero(t, c.GetWarningCount())
}

func TestResolveCommandsDeprecatedCommandIncrementsWarningCount(t *testing.T) {
	onMap := map[string]any{"command": "legacy-cmd"}
	data := &WorkflowData{
		ParsedFrontmatter: &FrontmatterConfig{On: onMap},
	}

	c := NewCompiler()
	require.NoError(t, c.parseOnSection(map[string]any{"on": onMap}, data, "legacy.md"))

	assert.Equal(t, []string{"legacy-cmd"}, data.Slices.Commands.Slash.Names)
	assert.True(t, data.Slices.Commands.Slash.Deprecated)
	assert.Equal(t, 1, c.GetWarningCount())

	// Deprecation warning is still emitted before conflict validation rejects the workflow.
	conflictOn := map[string]any{
		"command": nil,
		"issues":  map[string]any{"types": []any{"opened"}},
	}
	conflictCompiler := NewCompiler()
	err := conflictCompiler.parseOnSection(
		map[string]any{"on": conflictOn},
		&WorkflowData{ParsedFrontmatter: &FrontmatterConfig{On: conflictOn}},
		"conflict.md",
	)
	require.ErrorContains(t, err, "'command' and 'issues' triggers are mutually exclusive")
	assert.Equal(t, 1, conflictCompiler.GetWarningCount())
}

func TestResolveCommandsUnconfiguredLeavesZeroSlice(t *testing.T) {
	onMap := map[string]any{"push": map[string]any{}}
	data := &WorkflowData{
		ParsedFrontmatter: &FrontmatterConfig{On: onMap},
	}

	c := NewCompiler()
	require.NoError(t, c.parseOnSection(map[string]any{"on": onMap}, data, "push.md"))

	assert.False(t, data.Slices.Commands.HasAny())
	assert.False(t, data.Slices.Commands.Label.RemoveLabel)
}

func TestApplyDefaultsReadsCommandsOnlyFromSlice(t *testing.T) {
	tmpDir := t.TempDir()
	diskPath := filepath.Join(tmpDir, "disk-command.md")
	require.NoError(t, os.WriteFile(diskPath, []byte("---\non:\n  slash_command: from-disk\n---\n# Body\n"), 0o644))

	// When Slices.Commands is empty, applyDefaults does not fall back to re-parsing raw frontmatter from disk.
	unconfigured := &WorkflowData{Name: "No Slice Command"}
	require.NoError(t, NewCompiler().applyDefaults(unconfigured, diskPath))
	assert.Contains(t, unconfigured.On, "schedule:")
	assert.Empty(t, unconfigured.If)

	// When Slices.Commands is populated, applyDefaults generates command triggers even without a file on disk.
	fromSlice := &WorkflowData{
		Name: "Slice Command",
		Slices: FeatureSlices{
			Commands: commands.Config{
				Slash: commands.SlashConfig{Names: []string{"review"}, Events: []string{"issue_comment"}},
			},
		},
	}
	require.NoError(t, NewCompiler().applyDefaults(fromSlice, filepath.Join(tmpDir, "missing.md")))
	assert.Contains(t, fromSlice.On, "issue_comment:")
	assert.Contains(t, fromSlice.If, "/review")
}
