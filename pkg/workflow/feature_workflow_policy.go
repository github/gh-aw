package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
)

func workflowPolicySection(frontmatter map[string]any) workflowpolicy.Section {
	if frontmatter == nil {
		return workflowpolicy.Section{}
	}
	return workflowpolicy.Section{
		Strict:                frontmatter["strict"],
		Features:              frontmatter["features"],
		InlinedImports:        frontmatter["inlined-imports"],
		Metadata:              frontmatter["metadata"],
		DockerImagePullPolicy: frontmatter["docker-image-pull-policy"],
		GitHubApp:             frontmatter["github-app"],
	}
}

// importedWorkflowPolicySection extracts workflow-shaped importable policy
// sections from an imported Markdown document. Non-workflow Markdown imports
// (outside .github/workflows) may carry unrelated frontmatter under generic
// keys like metadata or features; ignore non-matching shapes just like the
// legacy import extractors did.
func importedWorkflowPolicySection(frontmatter map[string]any) workflowpolicy.Section {
	if frontmatter == nil {
		return workflowpolicy.Section{}
	}
	var section workflowpolicy.Section
	if features, ok := frontmatter["features"].(map[string]any); ok {
		section.Features = features
	}
	switch meta := frontmatter["metadata"].(type) {
	case map[string]any:
		if docs, ok := meta["docs"].(string); ok {
			section.Metadata = map[string]any{"docs": docs}
		}
	case map[string]string:
		if docs, ok := meta["docs"]; ok {
			section.Metadata = map[string]string{"docs": docs}
		}
	}
	switch app := frontmatter["github-app"].(type) {
	case map[string]any, map[string]string:
		section.GitHubApp = app
	}
	return section
}

func (c *Compiler) resolveWorkflowPolicy(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (workflowpolicy.Resolved, error) {
	mainCfg, err := workflowpolicy.Decode(workflowPolicySection(frontmatter))
	if err != nil {
		return workflowpolicy.Resolved{}, err
	}

	var importedCfgs []workflowpolicy.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			cfg, err := workflowpolicy.Decode(importedWorkflowPolicySection(imp.Frontmatter))
			if err != nil {
				return workflowpolicy.Resolved{}, fmt.Errorf("import %q: %w", imp.Path, err)
			}
			importedCfgs = append(importedCfgs, cfg)
		}
	}

	repoStrict := false
	if repoConfig, err := c.loadRepoConfig(); err == nil && repoConfig != nil && repoConfig.Strict {
		repoStrict = true
	}

	return workflowpolicy.Resolve(mainCfg, importedCfgs, workflowpolicy.Options{
		CLIStrict:     c.strictMode,
		RepoStrict:    repoStrict,
		CLIUseSamples: c.useSamples,
	}), nil
}
