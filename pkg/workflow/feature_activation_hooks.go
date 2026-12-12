package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
)

var activationHooksLog = logger.New("workflow:activation_hooks")

func (c *Compiler) resolveActivationHooks(
	frontmatter map[string]any,
	workflowData *WorkflowData,
) error {
	cfg, err := decodeSection(frontmatter, "on", activationhooks.Decode)
	if err != nil {
		return err
	}
	if err := validateNoSandboxedRunStepMaps("on.steps", cfg.Steps); err != nil {
		return err
	}
	if len(cfg.Steps) > 0 {
		pinnedSteps, err := c.pinActivationHookSteps(cfg.Steps, workflowData)
		if err != nil {
			return err
		}
		cfg = cfg.WithSteps(pinnedSteps)
	}
	workflowData.Slices.ActivationHooks = cfg
	return nil
}

func (c *Compiler) pinActivationHookSteps(steps []map[string]any, workflowData *WorkflowData) ([]map[string]any, error) {
	anySteps := make([]any, len(steps))
	for i, s := range steps {
		anySteps[i] = s //nolint:uncheckedsliceindex // anySteps is allocated with len(steps).
	}
	typedSteps, convErr := SliceToSteps(anySteps)
	if convErr != nil {
		activationHooksLog.Printf("Failed to convert on.steps to typed steps for action pinning: %v", convErr)
		return steps, nil
	}
	typedSteps, convErr = c.applyActionPinsToTypedSteps(typedSteps, workflowData)
	if convErr != nil {
		return nil, fmt.Errorf("on.steps: %w", convErr)
	}
	pinned := make([]map[string]any, len(typedSteps))
	for i, s := range typedSteps {
		pinned[i] = s.ToMap() //nolint:uncheckedsliceindex // pinned is allocated with len(typedSteps).
	}
	return pinned, nil
}

func activationHooksPermissions(perms *activationhooks.Permissions) *Permissions {
	if perms == nil {
		return nil
	}
	return (&PermissionsParser{
		parsedPerms:     perms.Scopes,
		isShorthand:     perms.Shorthand != "",
		shorthandValue:  perms.Shorthand,
		hasAll:          perms.All != "",
		allLevel:        perms.All,
		isExplicitEmpty: perms.ExplicitEmpty,
	}).ToPermissions()
}

func applyActivationHooksPreActivationPermissions(data *WorkflowData, perms *Permissions) *Permissions {
	hookPerms := activationHooksPermissions(data.Slices.ActivationHooks.Permissions)
	if hookPerms == nil {
		return perms
	}
	if perms == nil {
		perms = NewPermissions()
	}
	perms.Merge(hookPerms)
	return perms
}

func activationHooksRequireUbuntuLatestRunner(data *WorkflowData) bool {
	hasDriveMemory := data.DriveMemoryConfig != nil && len(data.DriveMemoryConfig.Drives) > 0
	return data.Slices.ActivationHooks.RequiresUbuntuLatestRunner(hasDriveMemory)
}

func workflowMemoryStores(data *WorkflowData) activationhooks.MemoryStores {
	return activationhooks.MemoryStores{
		Cache:   data.CacheMemoryConfig != nil && len(data.CacheMemoryConfig.Caches) > 0,
		Drive:   data.DriveMemoryConfig != nil && len(data.DriveMemoryConfig.Drives) > 0,
		Repo:    data.RepoMemoryConfig != nil && len(data.RepoMemoryConfig.Memories) > 0,
		Comment: data.CommentMemoryConfig != nil,
	}
}

// buildActivationHooksMemoryRestoreSteps restores memory stores before on.steps run in pre-activation.
// This is a read-only surface: it restores/loads memory data but does not emit write-back or commit steps.
func (c *Compiler) buildActivationHooksMemoryRestoreSteps(data *WorkflowData, steps []string) []string {
	plan := data.Slices.ActivationHooks.MemoryRestorePlan(workflowMemoryStores(data))

	if plan.Cache {
		var cacheMemorySteps strings.Builder
		generatePreActivationCacheMemoryRestoreSteps(&cacheMemorySteps, data)
		if cacheMemorySteps.Len() > 0 {
			steps = append(steps, cacheMemorySteps.String())
		}
	}

	if plan.Drive {
		var driveMemorySteps strings.Builder
		c.generatePreActivationDriveMemoryRestoreSteps(&driveMemorySteps, data)
		if driveMemorySteps.Len() > 0 {
			steps = append(steps, driveMemorySteps.String())
		}
	}

	if plan.Repo {
		var repoMemorySteps strings.Builder
		c.generateRepoMemorySteps(&repoMemorySteps, data, string(constants.PreActivationJobName))
		if repoMemorySteps.Len() > 0 {
			steps = append(steps, repoMemorySteps.String())
		}
	}

	if plan.Comment {
		if configLines, ok := c.generateCommentMemoryEarlyConfigLines(data); ok {
			steps = append(steps, strings.Join(configLines, ""))
			var commentMemorySteps strings.Builder
			commentMemorySteps.WriteString("      - name: Prepare comment memory files\n")
			fmt.Fprintf(&commentMemorySteps, "        uses: %s\n", c.getCachedActionPin("actions/github-script", data)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			commentMemorySteps.WriteString("        with:\n")
			fmt.Fprintf(&commentMemorySteps, "          github-token: %s\n", resolveSafeOutputGitHubToken(data.CommentMemoryConfig.GitHubToken)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
			commentMemorySteps.WriteString("          script: |\n")
			commentMemorySteps.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
			commentMemorySteps.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
			commentMemorySteps.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/setup_comment_memory_files.cjs');\n")
			commentMemorySteps.WriteString("            await main();\n")
			steps = append(steps, commentMemorySteps.String())
		}
	}

	return steps
}

func (c *Compiler) generatePreActivationDriveMemoryRestoreSteps(builder *strings.Builder, data *WorkflowData) {
	if data.DriveMemoryConfig == nil || len(data.DriveMemoryConfig.Drives) == 0 {
		return
	}
	generateDriveMemorySteps(builder, driveMemoryRestoreOnlyData(data), c.getActionPin)
}

func generatePreActivationCacheMemoryRestoreSteps(builder *strings.Builder, data *WorkflowData) {
	if data.CacheMemoryConfig == nil || len(data.CacheMemoryConfig.Caches) == 0 {
		return
	}

	preActivationData := &WorkflowData{
		ParsedTools: data.ParsedTools,
		SafeOutputs: data.SafeOutputs,
		CacheMemoryConfig: &CacheMemoryConfig{
			Caches: make([]CacheMemoryEntry, len(data.CacheMemoryConfig.Caches)),
		},
	}
	restoreCaches := make([]CacheMemoryEntry, 0, len(data.CacheMemoryConfig.Caches))
	for _, cache := range data.CacheMemoryConfig.Caches {
		cacheCopy := CacheMemoryEntry{
			ID:          cache.ID,
			Key:         cache.Key,
			Description: cache.Description,
			RestoreOnly: true,
			Scope:       cache.Scope,
		}
		if cache.AllowedExtensions != nil {
			cacheCopy.AllowedExtensions = append([]string(nil), cache.AllowedExtensions...)
		}
		if cache.RetentionDays != nil {
			retentionDays := *cache.RetentionDays
			cacheCopy.RetentionDays = &retentionDays
		}
		restoreCaches = append(restoreCaches, cacheCopy)
	}
	preActivationData.CacheMemoryConfig.Caches = restoreCaches

	generateCacheMemorySteps(builder, preActivationData)
}

func (c *Compiler) appendActivationHooksPreActivationSteps(data *WorkflowData, steps []string) ([]string, []string, error) {
	hookSteps := data.Slices.ActivationHooks.Steps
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
