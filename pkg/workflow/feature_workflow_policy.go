package workflow

import (
	"fmt"
	"strings"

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

func decodeMainWorkflowPolicy(frontmatter map[string]any) (workflowpolicy.Config, error) {
	cfg, err := workflowpolicy.Decode(workflowPolicySection(frontmatter))
	if err != nil {
		return workflowpolicy.Config{}, &frontmatterConfigError{
			field: workflowPolicyDecodeErrorField(err),
			cause: err,
		}
	}
	return cfg, nil
}

func workflowPolicyDecodeErrorField(err error) string {
	msg := err.Error()
	for _, prefix := range []string{
		"metadata.docs",
		"metadata",
		"docker-image-pull-policy",
		"inlined-imports",
		"github-app",
		"features",
		"strict",
	} {
		if strings.HasPrefix(msg, prefix) {
			return prefix
		}
	}
	return "strict"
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

func (c *Compiler) workflowPolicyOptions() workflowpolicy.Options {
	repoStrict := false
	if repoConfig, err := c.loadRepoConfig(); err == nil && repoConfig != nil && repoConfig.Strict {
		repoStrict = true
	}
	return workflowpolicy.Options{
		CLIStrict:     c.strictMode,
		RepoStrict:    repoStrict,
		CLIUseSamples: c.useSamples,
	}
}

func (c *Compiler) resolveMainWorkflowPolicy(mainCfg workflowpolicy.Config) workflowpolicy.Resolved {
	return workflowpolicy.Resolve(mainCfg, nil, c.workflowPolicyOptions())
}

// resolveEngineStagePolicy decodes only the policy fields needed by engine setup
// and strict frontmatter validations (strict and features), so engine-only
// inspection (ResolveEffectiveEngineConfig / ResolveEffectiveEngineID) is not
// blocked by unrelated malformed policy fields such as docker-image-pull-policy.
func (c *Compiler) resolveEngineStagePolicy(frontmatter map[string]any) (strict bool, features map[string]any) {
	if frontmatter == nil {
		return c.resolveMainWorkflowPolicy(workflowpolicy.Config{}).Strict(), nil
	}
	strict = c.resolveMainStrictMode(frontmatter)
	if cfg, err := workflowpolicy.Decode(workflowpolicy.Section{Features: frontmatter["features"]}); err == nil {
		features = cfg.Features
	}
	return strict, features
}

// resolveMainStrictMode resolves effective strict mode for early pre-import
// frontmatter validation through the workflowpolicy slice.
func (c *Compiler) resolveMainStrictMode(frontmatter map[string]any) bool {
	var rawStrict any
	if frontmatter != nil {
		rawStrict = frontmatter["strict"]
	}
	cfg, err := workflowpolicy.Decode(workflowpolicy.Section{Strict: rawStrict})
	if err != nil {
		return true
	}
	return c.resolveMainWorkflowPolicy(cfg).Strict()
}

// withCompileStrictOverrides returns a shallow copy of data with the compiling
// compiler's CLI and repository strict overrides applied to WorkflowPolicy when
// needed, without mutating the caller's WorkflowData.
func (c *Compiler) withCompileStrictOverrides(data *WorkflowData) *WorkflowData {
	if data == nil || !data.Slices.WorkflowPolicy.StrictDisabled {
		return data
	}
	if !c.strictMode {
		repoConfig, err := c.loadRepoConfig()
		if err != nil || repoConfig == nil || !repoConfig.Strict {
			return data
		}
	}
	copyData := *data
	copyData.Slices.WorkflowPolicy.StrictDisabled = false
	return &copyData
}

func (c *Compiler) resolveWorkflowPolicy(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (workflowpolicy.Resolved, error) {
	mainCfg, err := decodeMainWorkflowPolicy(frontmatter)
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
	return workflowpolicy.Resolve(mainCfg, importedCfgs, c.workflowPolicyOptions()), nil
}
