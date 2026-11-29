//go:build !integration

package codemod_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/codemod"
)

const specMarkdown = "\n# Authored workflow\n\nThe word before belongs to Markdown.\n"

const specFrontmatter = "---\n" +
	"# authored comment\n" +
	"keep: \"quoted\" # keep comment\n" +
	"source: before # original source comment\n" +
	"destination: authoritative\n" +
	"empty: {}\n" +
	"list-source: [alpha]\n" +
	"list-target: [beta]\n" +
	"---\n"

// TestSpec_PublicAPI_Apply checks README / Public API: no-op transformations
// preserve every byte, and errors roll back the entire transformation.
func TestSpec_PublicAPI_Apply(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		content string
		edit    bool
	}{
		{name: "LF no-op", content: specFrontmatter + specMarkdown},
		{name: "CRLF no-op", content: strings.ReplaceAll(specFrontmatter+specMarkdown, "\n", "\r\n")},
		{name: "rollback after an edit", content: specFrontmatter + specMarkdown, edit: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, _, err := codemod.Apply(tt.content, func(frontmatter *codemod.Frontmatter) error {
				if !tt.edit {
					return nil
				}
				if err := frontmatter.Set([]string{"source"}, "after"); err != nil {
					t.Errorf("the valid edit preceding rollback should succeed: %v", err)
					return err
				}
				return errors.New("spec transformation failed")
			})
			if tt.edit {
				require.Error(t, err, "a failed transformation should return an error")
			} else {
				require.NoError(t, err, "a no-op transformation should succeed")
			}
			assert.Equal(t, tt.content, result, "no-op and failed transformations should return byte-identical input")
		})
	}
}

// TestSpec_PublicAPI_Lookup checks README / Public API: paths are exact and
// present null values remain distinguishable from absent fields.
func TestSpec_PublicAPI_Lookup(t *testing.T) {
	t.Parallel()
	content := "---\nnested:\n  value: nested-value\nnested.value: dotted-value\noptional: null\n---\n" + specMarkdown

	for _, tt := range []struct {
		name    string
		path    []string
		present bool
		value   any
	}{
		{name: "nested mapping", path: []string{"nested", "value"}, present: true, value: "nested-value"},
		{name: "literal dotted key", path: []string{"nested.value"}, present: true, value: "dotted-value"},
		{name: "present null", path: []string{"optional"}, present: true},
		{name: "absent field", path: []string{"missing"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, _, err := codemod.Apply(content, func(frontmatter *codemod.Frontmatter) error {
				value, present := frontmatter.Lookup(tt.path...)
				assert.Equal(t, tt.present, present, "Lookup should report presence for the exact authored path")
				if tt.present {
					assert.Equal(t, tt.value, value, "Lookup should return the authored value, including null")
				}
				return nil
			})
			require.NoError(t, err, "looking up authored fields should succeed")
			assert.Equal(t, content, result, "Lookup should leave the source byte-identical")
		})
	}
}

// TestSpec_PublicAPI_MappingEdits checks README / Overview and Public API:
// authored paths change while unrelated syntax and Markdown remain intact.
// SPEC_AMBIGUITY: The README does not define the exact formatting of changed
// fields, Move collisions, or MergeSequence ordering and duplicate handling.
func TestSpec_PublicAPI_MappingEdits(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		transform func(*codemod.Frontmatter) error
		path      []string
		present   bool
		value     any
		removed   []string
		sequence  bool
	}{
		{
			name: "Set",
			transform: func(f *codemod.Frontmatter) error {
				return f.Set([]string{"source"}, "after")
			},
			path: []string{"source"}, present: true, value: "after",
		},
		{
			name: "Remove",
			transform: func(f *codemod.Frontmatter) error {
				return f.Remove("source")
			},
			path: []string{"source"},
		},
		{
			name: "Rename",
			transform: func(f *codemod.Frontmatter) error {
				return f.Rename([]string{"source"}, "renamed")
			},
			path: []string{"renamed"}, present: true, value: "before", removed: []string{"source"},
		},
		{
			name: "Rename retains authoritative destination",
			transform: func(f *codemod.Frontmatter) error {
				return f.Rename([]string{"source"}, "destination")
			},
			path: []string{"destination"}, present: true, value: "authoritative",
		},
		{
			name: "PruneEmpty",
			transform: func(f *codemod.Frontmatter) error {
				return f.PruneEmpty("empty")
			},
			path: []string{"empty"},
		},
		{
			name: "Move",
			transform: func(f *codemod.Frontmatter) error {
				return f.Move([]string{"source"}, []string{"moved"})
			},
			path: []string{"moved"}, present: true, value: "before", removed: []string{"source"},
		},
		{
			name: "MergeSequence",
			transform: func(f *codemod.Frontmatter) error {
				return f.MergeSequence([]string{"list-source"}, []string{"list-target"})
			},
			path: []string{"list-target"}, present: true, value: []any{"alpha", "beta"}, sequence: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, _, err := codemod.Apply(specFrontmatter+specMarkdown, tt.transform)
			require.NoError(t, err, "the documented %s edit should succeed", tt.name)
			assert.Contains(t, result, "# authored comment\n", "edits should preserve unrelated comments")
			assert.Contains(t, result, "keep: \"quoted\" # keep comment\n", "edits should preserve unrelated quoting and inline comments")
			assert.True(t, strings.HasSuffix(result, "---\n"+specMarkdown), "edits should preserve the complete Markdown body")

			_, _, err = codemod.Apply(result, func(frontmatter *codemod.Frontmatter) error {
				value, present := frontmatter.Lookup(tt.path...)
				assert.Equal(t, tt.present, present, "%s should update the selected mapping path", tt.name)
				if present {
					if tt.sequence {
						assert.ElementsMatch(t, tt.value, value, "merging should retain both disjoint sequence values")
					} else {
						assert.Equal(t, tt.value, value, "%s should expose the documented value", tt.name)
					}
				}
				if tt.removed != nil {
					_, remains := frontmatter.Lookup(tt.removed...)
					assert.False(t, remains, "%s should remove the original mapping path", tt.name)
				}
				return nil
			})
			require.NoError(t, err, "the edited frontmatter should remain readable")
		})
	}
}

// TestSpec_PublicAPI_Edit checks README / Public API: semantic edits operate
// on an independent document and preserve the Markdown body.
func TestSpec_PublicAPI_Edit(t *testing.T) {
	t.Parallel()
	result, _, err := codemod.Apply(specFrontmatter+specMarkdown, func(frontmatter *codemod.Frontmatter) error {
		original := frontmatter.Document
		return frontmatter.Edit(func(document *aw.Document) error {
			assert.NotSame(t, original, document, "Edit should provide an independent document")
			document.Frontmatter["source"] = "after"
			assert.Equal(t, "before", original.Frontmatter["source"], "semantic edits should not mutate the original document")
			return nil
		})
	})
	require.NoError(t, err, "a semantic frontmatter edit should succeed")
	assert.True(t, strings.HasSuffix(result, "---\n"+specMarkdown), "semantic editing should preserve the Markdown body")
	_, _, err = codemod.Apply(result, func(frontmatter *codemod.Frontmatter) error {
		value, present := frontmatter.Lookup("source")
		assert.True(t, present, "the semantically edited field should remain present")
		assert.Equal(t, "after", value, "the semantic edit should be reflected in the emitted frontmatter")
		return nil
	})
	require.NoError(t, err, "semantically edited frontmatter should remain readable")
}

// TestSpec_PublicAPI_Comment checks README / Public API: annotations preserve
// existing comments and the field's authored value.
func TestSpec_PublicAPI_Comment(t *testing.T) {
	t.Parallel()
	result, _, err := codemod.Apply(specFrontmatter+specMarkdown, func(frontmatter *codemod.Frontmatter) error {
		return frontmatter.Comment([]string{"source"}, "spec annotation")
	})
	require.NoError(t, err, "a single-line annotation should be accepted")
	assert.Contains(t, result, "original source comment", "adding an annotation should preserve the existing comment")
	assert.Contains(t, result, "spec annotation", "the new annotation should appear in frontmatter")
	assert.True(t, strings.HasSuffix(result, "---\n"+specMarkdown), "annotations should preserve the Markdown body")
	_, _, err = codemod.Apply(result, func(frontmatter *codemod.Frontmatter) error {
		value, present := frontmatter.Lookup("source")
		assert.True(t, present, "an annotated field should remain present")
		assert.Equal(t, "before", value, "an annotation should not replace the field value")
		return nil
	})
	require.NoError(t, err, "annotated frontmatter should remain readable")
}

// TestSpec_PublicAPI_TransferInlineComment checks README / Public API:
// comments on source keys and values are appended to a field under a sequence.
// SPEC_AMBIGUITY: Comment ordering, separators, and retention at the source
// are unspecified; only preservation at the destination is asserted.
func TestSpec_PublicAPI_TransferInlineComment(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		source   string
		comments []string
	}{
		{
			name:     "value comment",
			source:   "source: before # source value annotation\n",
			comments: []string{"source value annotation"},
		},
		{
			name:     "key comment",
			source:   "? source # source key annotation\n: before\n",
			comments: []string{"source key annotation"},
		},
		{
			name:     "key and value comments",
			source:   "? source # source key annotation\n: before # source value annotation\n",
			comments: []string{"source key annotation", "source value annotation"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			content := "---\n" + tt.source +
				"keep: \"quoted\" # unrelated comment\n" +
				"jobs:\n  steps:\n" +
				"    - run: first # untouched step\n" +
				"    - run: command # destination annotation\n" +
				"---\n" + specMarkdown

			result, _, err := codemod.Apply(content, func(frontmatter *codemod.Frontmatter) error {
				return frontmatter.TransferInlineComment(
					[]string{"source"},
					[]any{"jobs", "steps", 1, "run"},
				)
			})
			require.NoError(t, err, "transferring a documented %s should succeed", tt.name)

			var destinationLine string
			for line := range strings.SplitSeq(result, "\n") {
				if strings.Contains(line, "run: command") {
					destinationLine = line
					break
				}
			}
			require.NotEmpty(t, destinationLine, "the destination field should remain in the edited source")
			assert.Contains(t, destinationLine, "destination annotation", "transferring comments should retain existing destination comments")
			for _, comment := range tt.comments {
				assert.Contains(t, destinationLine, comment, "the source comment should be appended to the destination field")
			}
			assert.Contains(t, result, "keep: \"quoted\" # unrelated comment\n", "transferring comments should preserve unrelated syntax")
			assert.Contains(t, result, "    - run: first # untouched step\n", "the destination index should select only the requested sequence entry")
			assert.True(t, strings.HasSuffix(result, "---\n"+specMarkdown), "transferring comments should preserve the Markdown body")
		})
	}
}

// TestSpec_PublicAPI_TransferInlineCommentNoComment checks README / Public API:
// a source without inline comments succeeds, and Apply preserves a no-op.
func TestSpec_PublicAPI_TransferInlineCommentNoComment(t *testing.T) {
	t.Parallel()
	content := "---\nsource: before\nsteps:\n  - run: command # existing annotation\n---\n" + specMarkdown

	result, _, err := codemod.Apply(content, func(frontmatter *codemod.Frontmatter) error {
		return frontmatter.TransferInlineComment([]string{"source"}, []any{"steps", 0, "run"})
	})
	require.NoError(t, err, "a source with no inline comments should return nil")
	assert.Equal(t, content, result, "transferring no comment should leave the source byte-identical")
}

// TestSpec_PublicAPI_TransferInlineCommentErrors checks README / Public API:
// empty paths, missing entries, and invalid destinations error atomically.
func TestSpec_PublicAPI_TransferInlineCommentErrors(t *testing.T) {
	t.Parallel()
	content := "---\nsource: before # source annotation\nsteps:\n  - run: command\n---\n" + specMarkdown

	for _, tt := range []struct {
		name        string
		source      []string
		destination []any
	}{
		{name: "empty source", destination: []any{"steps", 0, "run"}},
		{name: "empty destination", source: []string{"source"}},
		{name: "missing source", source: []string{"missing"}, destination: []any{"steps", 0, "run"}},
		{name: "missing destination", source: []string{"source"}, destination: []any{"steps", 0, "missing"}},
		{name: "negative index", source: []string{"source"}, destination: []any{"steps", -1, "run"}},
		{name: "out of range index", source: []string{"source"}, destination: []any{"steps", 1, "run"}},
		{name: "key instead of index", source: []string{"source"}, destination: []any{"steps", "run"}},
		{name: "index instead of key", source: []string{"source"}, destination: []any{0, "steps"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, _, err := codemod.Apply(content, func(frontmatter *codemod.Frontmatter) error {
				if err := frontmatter.Set([]string{"source"}, "after"); err != nil {
					t.Errorf("the valid edit preceding the failing transfer should succeed: %v", err)
					return err
				}
				err := frontmatter.TransferInlineComment(tt.source, tt.destination)
				assert.Error(t, err, "%s should be rejected by TransferInlineComment", tt.name)
				return err
			})
			require.Error(t, err, "%s should fail the transformation", tt.name)
			assert.Equal(t, content, result, "a failed transfer should roll back all preceding edits")
		})
	}
}

// TestSpec_PublicAPI_ValidationRollback checks README / Public API:
// edits that fail validation leave the original content unchanged.
func TestSpec_PublicAPI_ValidationRollback(t *testing.T) {
	t.Parallel()
	content := specFrontmatter + specMarkdown

	result, _, err := codemod.Apply(content, func(frontmatter *codemod.Frontmatter) error {
		if err := frontmatter.Set([]string{"source"}, "after"); err != nil {
			t.Errorf("the valid edit preceding validation failure should succeed: %v", err)
			return err
		}
		return frontmatter.RewriteText(func(string) string {
			return "source: [\n"
		})
	})
	require.Error(t, err, "an edit producing invalid YAML should fail validation")
	assert.Equal(t, content, result, "failed validation should roll back all edits and preserve the original bytes")
}

// TestSpec_PublicAPI_RewriteText checks README / Public API: lexical
// transformations affect frontmatter while leaving Markdown outside the edit.
func TestSpec_PublicAPI_RewriteText(t *testing.T) {
	t.Parallel()
	result, _, err := codemod.Apply(specFrontmatter+specMarkdown, func(frontmatter *codemod.Frontmatter) error {
		return frontmatter.RewriteText(func(text string) string {
			return strings.ReplaceAll(text, "before", "after")
		})
	})
	require.NoError(t, err, "a valid lexical frontmatter transformation should succeed")
	assert.Contains(t, result, "source: after # original source comment\n", "the lexical replacement should affect frontmatter")
	assert.True(t, strings.HasSuffix(result, "---\n"+specMarkdown), "the same word in Markdown should remain unchanged")
}
