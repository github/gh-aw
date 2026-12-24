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
		DisplayName: "commands-test",
		Triggers:    TriggerSummary{YAML: "on:\n  workflow_dispatch:\n"},
	}

	c := NewCompiler()
	var err error
	data.Triggers, err = c.parseOnSection(map[string]any{"on": onMap}, data.Triggers, "/repo/.github/workflows/triage.md")
	require.NoError(t, err)

	assert.Empty(t, data.Triggers.YAML, "command triggers clear On for resolveTriggerDefaults")
	assert.Equal(t, []string{"review", "check"}, data.Triggers.Commands.Slash.Names)
	assert.Equal(t, []string{"issue_comment"}, data.Triggers.Commands.Slash.Events)
	assert.True(t, data.Triggers.Commands.Slash.Centralized)
	assert.Equal(t, "to review this PR", data.Triggers.Commands.Slash.Placeholder)
	assert.Equal(t, map[string]any{"workflow_dispatch": nil}, data.Triggers.Commands.Slash.OtherEvents)
	assert.Equal(t, []string{"triage"}, data.Triggers.Commands.Label.Names)
	assert.Equal(t, []string{"issues"}, data.Triggers.Commands.Label.Events)
	assert.True(t, data.Triggers.Commands.Label.Decentralized)
	assert.True(t, data.Triggers.Commands.Label.RemoveLabel)
	assert.Nil(t, data.Triggers.Commands.Label.OtherEvents)
	assert.Zero(t, c.BatchReport().WarningCount)
}

func TestResolveCommandsDeprecatedCommandIncrementsWarningCount(t *testing.T) {
	onMap := map[string]any{"command": "legacy-cmd"}
	data := &WorkflowData{}

	c := NewCompiler()
	var err error
	data.Triggers, err = c.parseOnSection(map[string]any{"on": onMap}, data.Triggers, "legacy.md")
	require.NoError(t, err)

	assert.Equal(t, []string{"legacy-cmd"}, data.Triggers.Commands.Slash.Names)
	assert.True(t, data.Triggers.Commands.Slash.Deprecated)
	assert.Equal(t, 1, c.BatchReport().WarningCount)

	// Deprecation warning is still emitted before conflict validation rejects the workflow.
	conflictOn := map[string]any{
		"command": nil,
		"issues":  map[string]any{"types": []any{"opened"}},
	}
	conflictCompiler := NewCompiler()
	_, err = conflictCompiler.parseOnSection(
		map[string]any{"on": conflictOn},
		TriggerSummary{},
		"conflict.md",
	)
	require.ErrorContains(t, err, "'command' and 'issues' triggers are mutually exclusive")
	assert.Equal(t, 1, conflictCompiler.BatchReport().WarningCount)
}

func TestResolveCommandsUnconfiguredLeavesZeroSlice(t *testing.T) {
	onMap := map[string]any{"push": map[string]any{}}
	data := &WorkflowData{}

	c := NewCompiler()
	var err error
	data.Triggers, err = c.parseOnSection(map[string]any{"on": onMap}, data.Triggers, "push.md")
	require.NoError(t, err)

	assert.False(t, data.Triggers.Commands.HasAny())
	assert.False(t, data.Triggers.Commands.Label.RemoveLabel)
}

func TestApplyDefaultsReadsCommandsOnlyFromSlice(t *testing.T) {
	tmpDir := t.TempDir()
	diskPath := filepath.Join(tmpDir, "disk-command.md")
	require.NoError(t, os.WriteFile(diskPath, []byte("---\non:\n  slash_command: from-disk\n---\n# Body\n"), 0o644))

	// When Slices.Commands is empty, resolveTriggerDefaults does not fall back to re-parsing raw frontmatter from disk.
	unconfigured := &WorkflowData{DisplayName: "No Slice Command"}
	unconfiguredResult, err := NewCompiler().resolveTriggerDefaults(unconfigured.Triggers, "")
	require.NoError(t, err)
	assert.False(t, unconfiguredResult.commandGenerated)
	assert.Contains(t, unconfiguredResult.summary.YAML, "schedule:")
	assert.Empty(t, unconfiguredResult.condition)

	// When Slices.Commands is populated, resolveTriggerDefaults generates command triggers even without a file on disk.
	fromSlice := &WorkflowData{
		DisplayName: "Slice Command",
		Triggers: TriggerSummary{
			Commands: commands.Config{
				Slash: commands.SlashConfig{Names: []string{"review"}, Events: []string{"issue_comment"}},
			},
		},
	}
	fromSliceResult, err := NewCompiler().resolveTriggerDefaults(fromSlice.Triggers, "")
	require.NoError(t, err)
	assert.True(t, fromSliceResult.commandGenerated)
	assert.Contains(t, fromSliceResult.summary.YAML, "issue_comment:")
	assert.Contains(t, fromSliceResult.condition, "/review")
}
