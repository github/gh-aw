package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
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
func (c *compilation) buildActivationHooksMemoryRestoreSteps(appTokens *appTokenOrigins, data *WorkflowData) ([]actions.Step, PermissionLevel) {
	plan := data.Triggers.ActivationHooks.MemoryRestorePlan(workflowMemoryStores(data))
	tools := data.EffectiveTools()
	var steps []actions.Step
	if plan.Cache {
		cache := memory.Config{Cache: tools.Memory.Cache}.DryRun().Cache
		steps = append(steps, cacheMemorySteps(cache, tools.GitHub, c.getActionPin, true, false)...)
	}
	var driveAccess PermissionLevel
	if plan.Drive {
		drives := driveRestoreSteps(tools, c.getActionPin)
		if len(drives) > 0 {
			driveAccess = PermissionRead
			steps = append(steps, drives...)
		}
	}
	if plan.Repo {
		steps = append(steps, repoMemorySteps(tools.Memory.Repo, appTokens, string(constants.PreActivationJobName), c.federatedAppTokenPin)...)
	}
	if plan.Comment {
		if config := commentMemoryEarlyConfigSteps(tools.Memory.Comment, data.SafeOutputs, c.getCachedActionPin); len(config) > 0 {
			steps = append(steps, c.buildCommentMemoryAppTokenMintStep(appTokens, data, string(constants.PreActivationJobName), commentMemoryActivationAppTokenStepID)...)
			prepare := prepareCommentMemoryStep(c.getCachedActionPin("actions/github-script"), commentMemoryGitHubToken(data, commentMemoryActivationAppTokenStepID))
			steps = append(steps, config...)
			steps = append(steps, prepare)
		}
	}
	return steps, driveAccess
}
