package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func (c *resolver) resolveActivationHooks(
	frontmatter map[string]any,
	workflowData *WorkflowData,
) (activationhooks.Config, error) {
	cfg, err := decodeSection(frontmatter, "on", activationhooks.Decode)
	if err != nil {
		return activationhooks.Config{}, err
	}
	if err := validateNoSandboxedRunStepMaps("on.steps", cfg.Steps); err != nil {
		return activationhooks.Config{}, err
	}
	if len(cfg.Steps) > 0 {
		pinnedSteps, err := c.pinActivationHookSteps(cfg.Steps, workflowData)
		if err != nil {
			return activationhooks.Config{}, err
		}
		cfg = cfg.WithSteps(pinnedSteps)
	}
	return cfg, nil
}

func (c *resolver) pinActivationHookSteps(steps []map[string]any, workflowData *WorkflowData) ([]map[string]any, error) {
	anySteps := make([]any, len(steps))
	for i, s := range steps {
		if err := validateSequentialStep(s); err != nil {
			return nil, fmt.Errorf("on.steps[%d]: %w", i, err)
		}
		anySteps[i] = s //nolint:uncheckedsliceindex // anySteps is allocated with len(steps).
	}
	typedSteps, convErr := SliceToSteps(anySteps)
	if convErr != nil {
		return nil, fmt.Errorf("on.steps: %w", convErr)
	}
	typedSteps, convErr = c.applySourceActionPins(typedSteps, workflowData)
	if convErr != nil {
		return nil, fmt.Errorf("on.steps: %w", convErr)
	}
	pinned := make([]map[string]any, len(typedSteps))
	for i, s := range typedSteps {
		pinned[i] = s.ToMap() //nolint:uncheckedsliceindex // pinned is allocated with len(typedSteps).
	}
	return pinned, nil
}

func applyActivationHooksPreActivationPermissions(data *WorkflowData, perms *Permissions) *Permissions {
	hookPerms := permissions.FromActivationHooks(data.Triggers.ActivationHooks.Permissions)
	if hookPerms == nil {
		return perms
	}
	if perms == nil {
		perms = permissions.New()
	}
	perms.Merge(hookPerms)
	return perms
}

func activationHooksRequireUbuntuLatestRunner(data *WorkflowData) bool {
	hasDriveMemory := data.EffectiveTools().Memory.Drive != nil && len(data.EffectiveTools().Memory.Drive.Drives) > 0
	return data.Triggers.ActivationHooks.RequiresUbuntuLatestRunner(hasDriveMemory)
}

func workflowMemoryStores(data *WorkflowData) activationhooks.MemoryStores {
	return activationhooks.MemoryStores{
		Cache:   data.EffectiveTools().Memory.Cache != nil && len(data.EffectiveTools().Memory.Cache.Caches) > 0,
		Drive:   data.EffectiveTools().Memory.Drive != nil && len(data.EffectiveTools().Memory.Drive.Drives) > 0,
		Repo:    data.EffectiveTools().Memory.Repo != nil && len(data.EffectiveTools().Memory.Repo.Memories) > 0,
		Comment: data.EffectiveTools().Memory.Comment != nil,
	}
}

// buildActivationHooksMemoryRestoreSteps restores memory stores before on.steps run in pre-activation.
// This is a read-only surface: it restores/loads memory data but does not emit write-back or commit steps.
func (c *compilation) buildActivationHooksMemoryRestoreSteps(slots *[]jobsteps.Slot, appTokens *appTokenOrigins, data *WorkflowData, steps []string) ([]string, PermissionLevel) {
	plan := data.Triggers.ActivationHooks.MemoryRestorePlan(workflowMemoryStores(data))

	if plan.Cache {
		var cacheMemorySteps strings.Builder
		c.generatePreActivationCacheMemoryRestoreSteps(&cacheMemorySteps, data)
		if cacheMemorySteps.Len() > 0 {
			steps = append(steps, cacheMemorySteps.String())
		}
	}

	var driveAccess PermissionLevel
	if plan.Drive {
		var driveMemorySteps strings.Builder
		c.generatePreActivationDriveMemoryRestoreSteps(&driveMemorySteps, data)
		if driveMemorySteps.Len() > 0 {
			driveAccess = PermissionRead
			steps = append(steps, driveMemorySteps.String())
		}
	}

	if plan.Repo {
		var repoMemorySteps strings.Builder
		var mixed agentResult
		c.generateRepoMemorySteps(&mixed, appTokens, &repoMemorySteps, data, string(constants.PreActivationJobName))
		*slots = append(*slots, mixed.generatedSlots(len(steps))...)
		if repoMemorySteps.Len() > 0 {
			steps = append(steps, repoMemorySteps.String())
		}
	}

	if plan.Comment {
		if configLines, ok := c.generateCommentMemoryEarlyConfigLines(data); ok {
			*slots = append(*slots, jobsteps.Slot{Before: len(steps), Steps: c.buildCommentMemoryAppTokenMintStep(appTokens, data, string(constants.PreActivationJobName), commentMemoryActivationAppTokenStepID)})
			steps = append(steps, strings.Join(configLines, ""))
			var commentMemorySteps strings.Builder
			commentMemorySteps.WriteString("      - name: Prepare comment memory files\n")
			fmt.Fprintf(&commentMemorySteps, "        uses: %s\n", c.getCachedActionPin("actions/github-script")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			commentMemorySteps.WriteString("        with:\n")
			fmt.Fprintf(&commentMemorySteps, "          github-token: %s\n", commentMemoryGitHubToken(data, commentMemoryActivationAppTokenStepID)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			commentMemorySteps.WriteString("          script: |\n")
			commentMemorySteps.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
			commentMemorySteps.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
			commentMemorySteps.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/setup_comment_memory_files.cjs');\n")
			commentMemorySteps.WriteString("            await main();\n")
			steps = append(steps, commentMemorySteps.String())
		}
	}

	return steps, driveAccess
}

func (c *compilation) generatePreActivationDriveMemoryRestoreSteps(builder *strings.Builder, data *WorkflowData) {
	if data.EffectiveTools().Memory.Drive == nil || len(data.EffectiveTools().Memory.Drive.Drives) == 0 {
		return
	}
	generateDriveMemorySteps(builder, driveMemoryRestoreOnlyData(data), c.getActionPin)
}

func (c *compilation) generatePreActivationCacheMemoryRestoreSteps(builder *strings.Builder, data *WorkflowData) {
	if data.EffectiveTools().Memory.Cache == nil || len(data.EffectiveTools().Memory.Cache.Caches) == 0 {
		return
	}

	tools := *data.Tools
	tools.Memory = memory.Config{Cache: tools.Memory.Cache}.DryRun()
	preActivationData := &WorkflowData{Tools: &tools, SafeOutputs: data.SafeOutputs}

	c.generateCacheMemorySteps(builder, preActivationData)
}

func (c *compilation) appendActivationHooksPreActivationSteps(data *WorkflowData, steps []string) ([]string, []string, error) {
	hookSteps := data.Triggers.ActivationHooks.Steps
	if len(hookSteps) == 0 {
		return steps, nil, nil
	}

	var onStepIDs []string
	compilerActivationJobsLog.Printf("Adding %d on.steps to pre-activation job", len(hookSteps))
	for i, stepMap := range hookSteps {
		stepYAML, err := ConvertStepToYAML(stepMap)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to convert on.steps[%d] to YAML (ensure the step is a valid GitHub Actions step object with 'name', 'uses', or 'run' fields): %w", i, err)
		}
		steps = append(steps, stepYAML)
		if id, ok := stepMap["id"].(string); ok && id != "" {
			onStepIDs = append(onStepIDs, id)
		}
	}
	return steps, onStepIDs, nil
}
