// Package workflow - Deterministic graders compatibility aliases and helpers.
package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/graders"

// Compatibility aliases until 02o switches compiler readers directly onto the
// graders feature slice.
type BuiltinGraderMeta = graders.BuiltinMeta

type GraderDefinition = graders.Definition

type GradersConfig = graders.Resolved

var (
	BuiltinGraderRegistry = graders.BuiltinRegistry
	BuiltinGraderIDs      = graders.BuiltinIDs
	DefaultGraderIDs      = graders.DefaultIDs
)

// ParseGradersFromFrontmatter is a public standalone convenience wrapper.
func ParseGradersFromFrontmatter(frontmatter map[string]any) (*GradersConfig, error) {
	mainCfg, err := decodeSection(frontmatter, graders.FieldName, graders.Decode)
	if err != nil {
		return nil, err
	}
	resolved, err := graders.Resolve(mainCfg, nil)
	if err != nil {
		return nil, err
	}
	return &resolved, nil
}
