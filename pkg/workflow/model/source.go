// Package model contains the resolved workflow and its value types.
package model

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/aw"
)

// SourceDocument is a read-only snapshot of a parsed AW document.
type SourceDocument struct {
	document *aw.Document
}

// NewSourceDocument captures the source before compiler preprocessing.
func NewSourceDocument(document *aw.Document) *SourceDocument {
	if document == nil {
		return nil
	}
	return &SourceDocument{document: document.Clone()}
}

// Frontmatter returns an independent copy of the authored frontmatter.
func (source *SourceDocument) Frontmatter() map[string]any {
	return source.document.FrontmatterResult().Frontmatter
}

// Location returns an independent copy of the source coordinates.
func (source *SourceDocument) Location() aw.SourceLocation {
	location := source.document.Location
	location.FrontmatterLines = slices.Clone(location.FrontmatterLines)
	location.FieldLines = maps.Clone(location.FieldLines)
	return location
}

// IsVirtual reports whether the source was parsed without a backing file.
func (source *SourceDocument) IsVirtual() bool {
	return source.document.Location.Virtual
}

// Markdown returns the authored Markdown body.
func (source *SourceDocument) Markdown() string {
	return source.document.Markdown
}

// Snapshot returns an editable copy, retaining original formatting for aw.Emit.
func (source *SourceDocument) Snapshot() *aw.Document {
	return source.document.Clone()
}
