package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
)

func resolveWorkflowPolicy(frontmatter map[string]any, imports []parser.ImportedFrontmatter) (workflowpolicy.Resolved, error) {
	main, err := workflowpolicy.Decode(workflowpolicy.Section{
		Strict:   frontmatter["strict"],
		Features: frontmatter["features"],
	})
	if err != nil {
		field := "strict"
		if strings.HasPrefix(err.Error(), "features") {
			field = "features"
		}
		return workflowpolicy.Resolved{}, &frontmatterConfigError{field: field, cause: err}
	}
	var imported []workflowpolicy.Config
	for _, imp := range imports {
		// Relaxed Markdown imports may use features for unrelated content.
		if features, ok := imp.Frontmatter["features"].(map[string]any); ok {
			imported = append(imported, workflowpolicy.Config{Features: features})
		}
	}
	return workflowpolicy.Resolve(main, imported), nil
}

// resolveEngineStagePolicy decodes only the policy fields needed by engine setup
// and strict frontmatter validations (strict and features), so engine-only
// inspection (ResolveEffectiveEngineConfig / ResolveEffectiveEngineID) is not
// blocked by unrelated malformed policy fields such as docker-image-pull-policy.
func (c *Compiler) resolveEngineStagePolicy(frontmatter map[string]any) (strict bool, features map[string]any) {
	strict = c.resolveMainStrictMode(frontmatter)
	if cfg, err := workflowpolicy.Decode(workflowpolicy.Section{Features: frontmatter["features"]}); err == nil {
		features = cfg.Features
	}
	return strict, features
}

// resolveMainStrictMode resolves effective strict mode for early pre-import
// frontmatter validation by binding host strictness over the pure workflowpolicy slice.
func (c *Compiler) resolveMainStrictMode(frontmatter map[string]any) bool {
	cfg, err := workflowpolicy.Decode(workflowpolicy.Section{Strict: frontmatter["strict"]})
	if err != nil {
		return true
	}
	return c.bindStrictMode(workflowpolicy.Resolve(cfg, nil).Strict())
}

func (c *Compiler) workflowStrict(data *WorkflowData) bool {
	return c.activePolicy(data).Strict
}
