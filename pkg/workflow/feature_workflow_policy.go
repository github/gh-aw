package workflow

import (
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
)

func resolveWorkflowPolicy(frontmatter map[string]any, imports []parser.ImportedFrontmatter) (workflowpolicy.Resolved, error) {
	strict, err := workflowpolicy.DecodeStrict(frontmatter["strict"])
	if err != nil {
		return workflowpolicy.Resolved{}, &frontmatterConfigError{field: "strict", cause: err}
	}
	features, err := workflowpolicy.DecodeFeatures(frontmatter["features"])
	if err != nil {
		return workflowpolicy.Resolved{}, &frontmatterConfigError{field: "features", cause: err}
	}
	split, err := workflowpolicy.DecodeSplit(frontmatter["split"])
	if err != nil {
		return workflowpolicy.Resolved{}, &frontmatterConfigError{field: "split", cause: err}
	}
	var imported []workflowpolicy.Config
	for _, imp := range imports {
		// Relaxed Markdown imports may use features for unrelated content.
		if features, ok := imp.Frontmatter["features"].(map[string]any); ok {
			imported = append(imported, workflowpolicy.Config{Features: features})
		}
	}
	return workflowpolicy.Resolve(workflowpolicy.Config{Strict: strict, Split: split, Features: features}, imported), nil
}

// resolveEngineStagePolicy decodes only the policy fields needed by engine setup
// and strict frontmatter validations (strict and features), so engine-only
// inspection (ResolveEffectiveEngineConfig / ResolveEffectiveEngineID) is not
// blocked by unrelated malformed policy fields such as docker-image-pull-policy.
func (c *resolver) resolveEngineStagePolicy(frontmatter map[string]any) (strict bool, features map[string]any) {
	strict = c.resolveMainStrictMode(frontmatter)
	if decoded, err := workflowpolicy.DecodeFeatures(frontmatter["features"]); err == nil {
		features = decoded
	}
	return strict, features
}

// resolveMainStrictMode resolves effective strict mode for early pre-import
// frontmatter validation by binding host strictness over the pure workflowpolicy slice.
func (c *resolver) resolveMainStrictMode(frontmatter map[string]any) bool {
	strict, err := workflowpolicy.DecodeStrict(frontmatter["strict"])
	if err != nil {
		return true
	}
	return c.bindStrictMode(workflowpolicy.Resolve(workflowpolicy.Config{Strict: strict}, nil).Strict())
}

func (c *operation) workflowStrict(data *WorkflowData) bool {
	if c != nil && c.bound {
		return c.workflowStrictMode
	}
	return c != nil && c.bindStrictMode(data == nil || data.WorkflowPolicy.Strict())
}
