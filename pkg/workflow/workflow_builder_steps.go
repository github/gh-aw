package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
)

// CollectImportedMarkdownSteps returns the raw steps for source-level codemods.
func CollectImportedMarkdownSteps(frontmatters []parser.ImportedFrontmatter, sectionName string) ([]any, error) {
	var collected []any
	for _, imp := range frontmatters {
		raw, exists := imp.Frontmatter[sectionName]
		if !exists || raw == nil {
			continue
		}
		steps, ok := raw.([]any)
		if !ok {
			if imp.Path != "" {
				return nil, fmt.Errorf("imported %s YAML is not recognized in %q, expected a valid list of GitHub Actions steps", sectionName, imp.Path)
			}
			return nil, fmt.Errorf("imported %s YAML is not recognized, expected a valid list of GitHub Actions steps", sectionName)
		}
		collected = append(collected, steps...)
	}
	return collected, nil
}

func (c *Compiler) prepareAgentSteps(ctx *workflowBuildContext, name string, raw any) (stepList, error) {
	steps, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s YAML is not recognized, expected a valid list of GitHub Actions steps", name)
	}
	expanded, err := ctx.sandboxedSteps.expandSandboxedRunSteps(steps, name, ctx.workflowData, c.actionCache)
	if err != nil {
		return nil, err
	}
	typed, err := SliceToSteps(expanded)
	if err != nil {
		return nil, fmt.Errorf("%s could not be converted to typed steps: %w", name, err)
	}
	typed, err = c.applySourceActionPins(typed, ctx.workflowData)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	result := make(stepList, len(typed))
	for i, step := range typed {
		fields := step.ToMap()
		if len(step.Env) > 0 {
			env := make(map[string]any, len(step.Env))
			for k, v := range step.Env {
				env[k] = v
			}
			fields["env"] = env
		}
		result[i] = fields
	}
	if name == "post-steps" {
		rawSteps := make([]any, len(result))
		for i, step := range result {
			rawSteps[i] = step
		}
		if err := validatePostStepsSafeOutputs(rawSteps); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (c *Compiler) mergeAgentSection(ctx *workflowBuildContext, name string, target *stepList) error {
	imports := ctx.engineSetup.importsResult
	var imported stepList
	add := func(path string, raw any) error {
		steps, err := c.prepareAgentSteps(ctx, name, raw)
		if err != nil {
			return fmt.Errorf("imported %w in %q", err, path)
		}
		if imported == nil {
			imported = steps
		} else {
			imported = append(imported, steps...)
		}
		return nil
	}
	if imports != nil {
		if name == "steps" {
			for _, source := range imports.YAMLWorkflowImports {
				if source.IsCopilotSetupSteps && source.SetupSteps != nil {
					if err := add(source.Path, source.SetupSteps); err != nil {
						return err
					}
				}
			}
		}
		// Pre-steps use breadth-first order; other sections use dependency order.
		sources := imports.Frontmatters
		if name != "pre-steps" {
			sources = imports.FrontmattersInDependencyOrder()
		}
		for _, source := range sources {
			if raw := source.Frontmatter[name]; raw != nil {
				if err := add(source.Path, raw); err != nil {
					return err
				}
			}
		}
	}
	var main stepList
	if raw, exists := ctx.frontmatter.Frontmatter[name]; exists {
		var err error
		main, err = c.prepareAgentSteps(ctx, name, raw)
		if err != nil {
			return err
		}
	}
	if main == nil && imported == nil {
		return nil
	}
	first, last := imported, main
	if name == "post-steps" {
		first, last = main, imported
	}
	if first == nil {
		first = last
	} else {
		first = append(first, last...)
	}
	*target = first
	return nil
}

func (c *Compiler) processAndMergeSteps(ctx *workflowBuildContext) error {
	return c.mergeAgentSection(ctx, "steps", &ctx.workflowData.Steps)
}

func (c *Compiler) processAndMergePreSteps(ctx *workflowBuildContext) error {
	return c.mergeAgentSection(ctx, "pre-steps", &ctx.workflowData.PreSteps)
}

func (c *Compiler) processAndMergePostSteps(ctx *workflowBuildContext) error {
	return c.mergeAgentSection(ctx, "post-steps", &ctx.workflowData.PostSteps)
}

func (c *Compiler) processAndMergePreAgentSteps(ctx *workflowBuildContext) error {
	workflowData := ctx.workflowData
	for id, prereqs := range workflowData.EnginePrerequisites {
		var steps []any
		if prereqs.PreAgentSteps != "" {
			if err := yaml.Unmarshal([]byte(prereqs.PreAgentSteps), &steps); err != nil {
				return fmt.Errorf("engine %q prerequisites: invalid pre-agent-steps: %w", id, err)
			}
			if err := validateNoSandboxedRunSteps("engine "+id+" prerequisites pre-agent-steps", steps); err != nil {
				return err
			}
		}
		pinned, err := c.prepareAgentSteps(ctx, "pre-agent-steps", steps)
		if err != nil {
			return fmt.Errorf("engine %q prerequisites: %w", id, err)
		}
		prereqs.PreAgentSteps, err = renderStepSection("pre-agent-steps", pinned)
		if err != nil {
			return err
		}
		workflowData.EnginePrerequisites[id] = prereqs
	}
	return c.mergeAgentSection(ctx, "pre-agent-steps", &workflowData.PreAgentSteps)
}
