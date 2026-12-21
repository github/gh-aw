package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
)

// CollectImportedMarkdownSteps flattens a step section across ordered Markdown
// import frontmatters, skipping absent or nil entries and rejecting non-list values.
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

func collectCopilotSetupSteps(importsResult *parser.ImportsResult) []any {
	if importsResult == nil {
		return nil
	}
	var collected []any
	for _, yamlImport := range importsResult.YAMLWorkflowImports {
		if yamlImport.IsCopilotSetupSteps && len(yamlImport.SetupSteps) > 0 {
			collected = append(collected, yamlImport.SetupSteps...)
		}
	}
	return collected
}

func (c *Compiler) prepareImportedSteps(ctx *workflowBuildContext, steps []any, sectionName string) ([]any, error) {
	expanded, err := ctx.sandboxedSteps.expandSandboxedRunSteps(steps, sectionName, ctx.workflowData, c.actionCache)
	if err != nil {
		return nil, fmt.Errorf("imported %s: %w", sectionName, err)
	}
	typed, err := SliceToSteps(expanded)
	if err != nil {
		return nil, fmt.Errorf("imported %s could not be converted to typed steps, expected each entry to be a valid step object: %w", sectionName, err)
	}
	typed, err = c.applySourceActionPins(typed, ctx.workflowData)
	if err != nil {
		return nil, fmt.Errorf("imported %s: %w", sectionName, err)
	}
	return StepsToSlice(typed), nil
}

// processAndMergeSteps handles the merging of imported steps with main workflow steps.
func (c *Compiler) processAndMergeSteps(ctx *workflowBuildContext) error { //nolint:largefunc // Existing step merge handles main and imported steps together.
	workflowBuilderLog.Print("Processing and merging custom steps")

	workflowData, importsResult := ctx.workflowData, ctx.engineSetup.importsResult
	workflowData.Steps = c.extractTopLevelYAMLSection(ctx.frontmatter.Frontmatter, "steps")

	// Collect copilot-setup-steps from structured YAML workflow imports (these go at the start)
	var copilotSetupSteps []any
	if rawCopilotSteps := collectCopilotSetupSteps(importsResult); len(rawCopilotSteps) > 0 {
		var err error
		copilotSetupSteps, err = ctx.sandboxedSteps.expandSandboxedRunSteps(rawCopilotSteps, "steps", workflowData, c.actionCache)
		if err != nil {
			return fmt.Errorf("copilot-setup steps: %w", err)
		}
		// Convert to typed steps for action pinning
		typedCopilotSteps, err := SliceToSteps(copilotSetupSteps)
		if err != nil {
			return fmt.Errorf("copilot-setup steps: %w", err)
		}
		typedCopilotSteps, err = c.applySourceActionPins(typedCopilotSteps, workflowData)
		if err != nil {
			return fmt.Errorf("copilot-setup steps: %w", err)
		}
		copilotSetupSteps = StepsToSlice(typedCopilotSteps)
	}

	// Collect other imported steps in dependency order (after copilot-setup, before main steps)
	otherImportedSteps, err := CollectImportedMarkdownSteps(importsResult.FrontmattersInDependencyOrder(), "steps")
	if err != nil {
		return err
	}
	if len(otherImportedSteps) > 0 {
		otherImportedSteps, err = c.prepareImportedSteps(ctx, otherImportedSteps, "steps")
		if err != nil {
			return err
		}
	}

	// If there are main workflow steps, parse them
	var mainSteps []any
	if workflowData.Steps != "" {
		var mainStepsWrapper map[string]any
		if err := yaml.Unmarshal([]byte(workflowData.Steps), &mainStepsWrapper); err != nil {
			return fmt.Errorf("custom steps YAML is not recognized, expected a 'steps:' mapping with a valid list of steps: %w", err)
		}
		if mainStepsVal, hasSteps := mainStepsWrapper["steps"]; hasSteps {
			if steps, ok := mainStepsVal.([]any); ok {
				var err error
				mainSteps, err = ctx.sandboxedSteps.expandSandboxedRunSteps(steps, "steps", workflowData, c.actionCache)
				if err != nil {
					return err
				}
				// Convert to typed steps for action pinning
				typedMainSteps, err := SliceToSteps(mainSteps)
				if err != nil {
					return fmt.Errorf("main steps could not be converted to typed steps, expected each entry to be a valid step object: %w", err)
				}
				// Apply action pinning to main steps
				typedMainSteps, err = c.applySourceActionPins(typedMainSteps, workflowData)
				if err != nil {
					return fmt.Errorf("steps: %w", err)
				}
				// Convert back to []any for YAML marshaling
				mainSteps = StepsToSlice(typedMainSteps)
			}
		}
	}

	// Merge steps in the correct order:
	// 1. copilot-setup-steps (at start)
	// 2. other imported steps (after copilot-setup)
	// 3. main frontmatter steps (last)
	var allSteps []any
	if len(copilotSetupSteps) > 0 || len(mainSteps) > 0 || len(otherImportedSteps) > 0 {
		allSteps = append(allSteps, copilotSetupSteps...)
		allSteps = append(allSteps, otherImportedSteps...)
		allSteps = append(allSteps, mainSteps...)
		if err := validateAgentCheckoutCompletion(allSteps); err != nil {
			return err
		}
		if c.effectiveStrictMode() || ctx.workflowData.WorkflowPolicy.Strict() {
			if err := validateNoPersistedAgentCheckoutCredentials(allSteps); err != nil {
				return err
			}
		}
		for _, raw := range allSteps {
			if step, ok := raw.(map[string]any); ok {
				ensureCheckoutPersistCredentials(step)
			}
		}

		// Convert back to YAML with "steps:" wrapper
		stepsWrapper := map[string]any{"steps": allSteps}
		stepsYAML, err := yaml.Marshal(stepsWrapper)
		if err == nil {
			// Remove quotes from uses values with version comments
			workflowData.Steps = unquoteUsesWithComments(string(stepsYAML))
		}
	}
	return nil
}

// processAndMergePreSteps handles the processing and merging of pre-steps with action pinning.
// Pre-steps run at the very beginning of the agent job, before checkout and the subsequent
// built-in steps, allowing users to mint tokens or perform other setup that must happen
// before the repository is checked out. Imported pre-steps are merged in breadth-first
// import order before the main workflow's pre-steps so that the main workflow can override
// or extend the imports.
func (c *Compiler) processAndMergePreSteps(ctx *workflowBuildContext) error {
	var frontmatters []parser.ImportedFrontmatter
	if importsResult := ctx.engineSetup.importsResult; importsResult != nil {
		frontmatters = importsResult.Frontmatters
	}
	importedSteps, err := CollectImportedMarkdownSteps(frontmatters, "pre-steps")
	if err != nil {
		return err
	}
	return c.processAndMergePreStepSection(ctx, ctx.frontmatter.Frontmatter, "pre-steps", importedSteps, &ctx.workflowData.PreSteps)
}

// processAndMergePreAgentSteps handles processing and merging of pre-agent-steps with action pinning.
// Imported pre-agent-steps are prepended in dependency order so main workflow pre-agent-steps run last.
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
		var pinned string
		if err := c.processAndMergePreStepSection(ctx, nil, "pre-agent-steps", steps, &pinned); err != nil {
			return fmt.Errorf("engine %q prerequisites: %w", id, err)
		}
		prereqs.PreAgentSteps = pinned
		workflowData.EnginePrerequisites[id] = prereqs
	}
	importedSteps, err := CollectImportedMarkdownSteps(ctx.engineSetup.importsResult.FrontmattersInDependencyOrder(), "pre-agent-steps")
	if err != nil {
		return err
	}
	return c.processAndMergePreStepSection(ctx, ctx.frontmatter.Frontmatter, "pre-agent-steps", importedSteps, &workflowData.PreAgentSteps)
}

// processAndMergePreStepSection pins actions and prepends imported steps to main steps.
func (c *Compiler) processAndMergePreStepSection(ctx *workflowBuildContext, frontmatter map[string]any, sectionName string, rawImportedSteps []any, output *string) error {
	workflowBuilderLog.Printf("Processing and merging %s", sectionName)

	mainYAML := c.extractTopLevelYAMLSection(frontmatter, sectionName)

	var importedSteps []any
	if len(rawImportedSteps) > 0 {
		var err error
		importedSteps, err = c.prepareImportedSteps(ctx, rawImportedSteps, sectionName)
		if err != nil {
			return err
		}
	}

	var mainSteps []any
	if mainYAML != "" {
		var mainWrapper map[string]any
		if err := yaml.Unmarshal([]byte(mainYAML), &mainWrapper); err != nil {
			return fmt.Errorf("%s YAML is not recognized, expected a '%s:' mapping with a valid list of steps: %w", sectionName, sectionName, err)
		}
		if mainVal, ok := mainWrapper[sectionName]; ok {
			if steps, ok := mainVal.([]any); ok {
				var err error
				mainSteps, err = ctx.sandboxedSteps.expandSandboxedRunSteps(steps, sectionName, ctx.workflowData, c.actionCache)
				if err != nil {
					return err
				}
				typedMain, err := SliceToSteps(mainSteps)
				if err != nil {
					return fmt.Errorf("%s could not be converted to typed steps, expected each entry to be a valid step object: %w", sectionName, err)
				}
				typedMain, err = c.applySourceActionPins(typedMain, ctx.workflowData)
				if err != nil {
					return fmt.Errorf("%s: %w", sectionName, err)
				}
				mainSteps = StepsToSlice(typedMain)
			}
		}
	}

	var allSteps []any
	if len(importedSteps) > 0 || len(mainSteps) > 0 {
		allSteps = append(allSteps, importedSteps...)
		allSteps = append(allSteps, mainSteps...)
		if c.effectiveStrictMode() || ctx.workflowData.WorkflowPolicy.Strict() {
			if err := validateNoPersistedAgentCheckoutCredentials(allSteps); err != nil {
				return fmt.Errorf("%s: %w", sectionName, err)
			}
		}
		for _, raw := range allSteps {
			if step, ok := raw.(map[string]any); ok {
				ensureCheckoutPersistCredentials(step)
			}
		}

		stepsWrapper := map[string]any{sectionName: allSteps}
		stepsYAML, err := yaml.Marshal(stepsWrapper)
		if err != nil {
			return fmt.Errorf("%s could not be marshaled to YAML: %w", sectionName, err)
		}
		*output = unquoteUsesWithComments(string(stepsYAML))
	}
	return nil
}

// processAndMergePostSteps handles the processing and merging of post-steps with action pinning.
// Imported post-steps are appended in dependency order after the main workflow's post-steps.
func (c *Compiler) processAndMergePostSteps(ctx *workflowBuildContext) error {
	workflowBuilderLog.Print("Processing and merging post-steps")

	workflowData := ctx.workflowData
	mainPostStepsYAML := c.extractTopLevelYAMLSection(ctx.frontmatter.Frontmatter, "post-steps")

	// Collect imported post-steps in dependency order (these go after the main workflow's post-steps)
	importedPostSteps, err := CollectImportedMarkdownSteps(ctx.engineSetup.importsResult.FrontmattersInDependencyOrder(), "post-steps")
	if err != nil {
		return err
	}
	if len(importedPostSteps) > 0 {
		importedPostSteps, err = c.prepareImportedSteps(ctx, importedPostSteps, "post-steps")
		if err != nil {
			return err
		}
	}

	// Parse main workflow post-steps if present
	var mainPostSteps []any
	if mainPostStepsYAML != "" {
		var mainWrapper map[string]any
		if err := yaml.Unmarshal([]byte(mainPostStepsYAML), &mainWrapper); err != nil {
			return fmt.Errorf("post-steps YAML is not recognized, expected a 'post-steps:' mapping with a valid list of steps: %w", err)
		}
		if mainVal, ok := mainWrapper["post-steps"]; ok {
			if steps, ok := mainVal.([]any); ok {
				var err error
				mainPostSteps, err = ctx.sandboxedSteps.expandSandboxedRunSteps(steps, "post-steps", workflowData, c.actionCache)
				if err != nil {
					return err
				}
				typedMain, err := SliceToSteps(mainPostSteps)
				if err != nil {
					return fmt.Errorf("post-steps could not be converted to typed steps, expected each entry to be a valid step object: %w", err)
				}
				typedMain, err = c.applySourceActionPins(typedMain, workflowData)
				if err != nil {
					return fmt.Errorf("post-steps: %w", err)
				}
				mainPostSteps = StepsToSlice(typedMain)
			}
		}
	}

	// Merge in order: main workflow's post-steps first, then imported post-steps
	var allPostSteps []any
	if len(mainPostSteps) > 0 || len(importedPostSteps) > 0 {
		allPostSteps = append(allPostSteps, mainPostSteps...)
		allPostSteps = append(allPostSteps, importedPostSteps...)
		if err := validatePostStepsSafeOutputs(allPostSteps); err != nil {
			return err
		}
		if c.effectiveStrictMode() || workflowData.WorkflowPolicy.Strict() {
			if err := validateNoPersistedAgentCheckoutCredentials(allPostSteps); err != nil {
				return fmt.Errorf("post-steps: %w", err)
			}
		}
		for _, raw := range allPostSteps {
			if step, ok := raw.(map[string]any); ok {
				ensureCheckoutPersistCredentials(step)
			}
		}

		stepsWrapper := map[string]any{"post-steps": allPostSteps}
		stepsYAML, err := yaml.Marshal(stepsWrapper)
		if err == nil {
			workflowData.PostSteps = unquoteUsesWithComments(string(stepsYAML))
		}
	}
	return nil
}
