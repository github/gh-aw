package model

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSourceDocumentReturnsIndependentViews(t *testing.T) {
	const content = "---\non: workflow_dispatch\nsteps:\n  - run: echo original\n---\nOriginal prompt.\n"
	document, err := aw.Parse(content)
	require.NoError(t, err)
	source := NewSourceDocument(document)

	document.Location.FrontmatterLines[0] = "on: issues"
	document.Frontmatter["on"] = "issues"
	document.Frontmatter["steps"].([]any)[0].(map[string]any)["run"] = "echo changed at source"
	document.Markdown = "Edited prompt."

	view := source.Frontmatter()
	view["on"] = "push"
	view["steps"].([]any)[0].(map[string]any)["run"] = "echo edited"
	location := source.Location()
	location.FrontmatterLines[0] = "on: push"
	delete(location.FieldLines, "on")

	copy := source.Snapshot()
	copy.Frontmatter["on"] = "schedule"
	copy.Markdown = "Different prompt."

	got, err := aw.Emit(source.Snapshot())
	require.NoError(t, err)
	assert.Equal(t, content, got)
	assert.Equal(t, "workflow_dispatch", source.Frontmatter()["on"])
	assert.Equal(t, "echo original", source.Frontmatter()["steps"].([]any)[0].(map[string]any)["run"])
	assert.Equal(t, "on: workflow_dispatch", source.Location().FrontmatterLines[0])
	assert.Contains(t, source.Location().FieldLines, "on")
	assert.Equal(t, "Original prompt.\n", source.Markdown())
}

func TestSourceDocumentCopiesDecodedOnlyMappings(t *testing.T) {
	steps := []map[string]any{{"env": map[any]any{"MODE": "original"}}}
	source := NewSourceDocument(&aw.Document{Frontmatter: map[string]any{"steps": steps}})
	steps[0]["env"] = nil
	source.Frontmatter()["steps"].([]map[string]any)[0]["env"].(map[any]any)["MODE"] = "changed"
	assert.Equal(t, "original", source.Snapshot().Frontmatter["steps"].([]map[string]any)[0]["env"].(map[any]any)["MODE"])
}

func TestSourceDocumentIsolatesTypedCollections(t *testing.T) {
	steps := []map[string]string{{"run": "original"}}
	source := NewSourceDocument(&aw.Document{Frontmatter: map[string]any{"steps": steps}})
	steps[0]["run"] = "changed at source"
	view := source.Frontmatter()["steps"].([]map[string]string)
	assert.Equal(t, "original", view[0]["run"])
	view[0]["run"] = "changed via view"
	source.Snapshot().Frontmatter["steps"].([]map[string]string)[0] = nil
	assert.Equal(t, "original", source.Frontmatter()["steps"].([]map[string]string)[0]["run"])
}
