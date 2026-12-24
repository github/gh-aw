package workflow

import (
	"encoding/json"
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func cacheLabel(config *CacheMemoryConfig, id string) string {
	if len(config.Caches) == 1 && id == "default" {
		return ""
	}
	return " (" + id + ")"
}

// Custom jobs restore inline without the agent's git setup or automatic save.
func cacheMemorySteps(config *CacheMemoryConfig, github *GitHubToolConfig, pin func(string) string, detection, custom bool) []actions.Step {
	if config == nil {
		return nil
	}
	var steps []actions.Step
	for i, cache := range config.Caches {
		dir := cacheMemoryDirFor(cache.ID)
		label := cacheLabel(config, cache.ID)
		restoreName := "Restore cache-memory file share data"
		comment := "Cache memory file share configuration from frontmatter processed below"
		if custom {
			label = " (" + cache.ID + ")"
			restoreName = "Restore cache-memory"
			comment = "restore-memory: cache-memory (read-only restore)"
		}
		create := actions.RunStep{Run: "mkdir -p " + dir + "\n"}
		if label == "" {
			create.Run = `bash "${RUNNER_TEMP}/gh-aw/actions/create_cache_memory_dir.sh"`
		}
		if i == 0 {
			create.Comment = comment
		}
		create.Name = "Create cache-memory directory" + label
		action := "actions/cache"
		if custom || detection || cache.RestoreOnly {
			action += "/restore"
		}
		restore := actions.ActionStep{Uses: pin(action)}
		restore.Name = restoreName + label
		restore.ID = actions.StepID(fmt.Sprintf("restore_cache_memory_%d", i))
		key := computeIntegrityCacheKey(cache, github)
		restore.SetWith("key", actions.Literal(key))
		restore.SetWith("path", actions.Literal(dir))
		if keys := buildCacheRestoreKeys(key, cache.Scope); len(keys) > 0 {
			restore.SetWith("restore-keys", actions.Literal(strings.Join(keys, "\n")+"\n"))
		}
		steps = append(steps, create, restore)
		if !custom {
			steps = append(steps, cacheGitSetup(cache, dir, cacheIntegrityLevel(github), label))
		}
	}
	return steps
}

func cacheGitSetup(cache CacheMemoryEntry, dir, level, label string) actions.RunStep {
	step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/setup_cache_memory_git.sh"`}
	step.Name = "Setup cache-memory git repository" + label
	step.SetEnv("GH_AW_CACHE_DIR", actions.Literal(dir))
	step.SetEnv("GH_AW_MIN_INTEGRITY", actions.Literal(level))
	if len(cache.AllowedExtensions) > 0 {
		step.SetEnv("GH_AW_ALLOWED_EXTENSIONS", actions.Literal(strings.Join(cache.AllowedExtensions, ":")))
	}
	return step
}

func cacheValidationGuard(cache CacheMemoryEntry) string {
	if !cacheHasValidationStep(cache) {
		return ""
	}
	return " && steps." + cacheMemoryValidationStepID(cache.ID) + ".outcome == 'success'"
}

func cacheCommitSteps(config *CacheMemoryConfig) []actions.Step {
	if config == nil {
		return nil
	}
	var steps []actions.Step
	for _, cache := range config.Caches {
		if cache.RestoreOnly {
			continue
		}
		step := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/commit_cache_memory_git.sh"`}
		step.Name = "Commit cache-memory changes" + cacheLabel(config, cache.ID)
		step.If = actions.Context("always()" + cacheValidationGuard(cache))
		step.SetEnv("GH_AW_CACHE_DIR", actions.Literal(cacheMemoryDirFor(cache.ID)))
		steps = append(steps, step)
	}
	return steps
}

func cacheValidationStep(cache CacheMemoryEntry, ref, name, condition string, writeMarker bool) actions.ActionStep {
	options := "kind: 'cache'"
	if writeMarker {
		options += ", writeMarker: true"
	}
	step := memoryValidationStep(ref, options)
	step.Name = name
	step.ID = actions.StepID(cacheMemoryValidationStepID(cache.ID))
	step.If = actions.Context(condition)
	step.SetEnv("MEMORY_DIR", actions.Literal(cacheMemoryDirFor(cache.ID)))
	step.SetEnv("MEMORY_ID", actions.Literal(cache.ID))
	allowed, _ := json.Marshal(cache.AllowedExtensions)
	step.SetEnv("ALLOWED_EXTENSIONS", actions.Literal(allowed))
	setMemoryValidationEnv(&step, cache.Validation)
	return step
}

func memoryValidationStep(ref, options string) actions.ActionStep {
	return actions.GitHubScript(ref, workflowyaml.RunnerTempScript(workflowyaml.GitHubScriptSetupBody(false)+
		"const { validateMemoryStep } = require('${{ runner.temp }}/gh-aw/actions/validate_memory_step.cjs');\n"+
		"validateMemoryStep(core, { "+options+" });\n"))
}

func cacheValidationSteps(config *CacheMemoryConfig, pin func(string) string) []actions.Step {
	if config == nil {
		return nil
	}
	var steps []actions.Step
	for _, cache := range config.Caches {
		if cache.RestoreOnly || !cacheHasValidationStep(cache) {
			continue
		}
		name := "Validate cache-memory file types"
		if cache.Validation != nil {
			name += " and domain content"
		}
		steps = append(steps, cacheValidationStep(cache, pin("actions/github-script"), name+cacheLabel(config, cache.ID), "always()", true))
	}
	return steps
}

func (out memoryUploads) cache(config *CacheMemoryConfig, detection bool) {
	if config == nil || !detection {
		return
	}
	for _, cache := range config.Caches {
		if cache.RestoreOnly {
			continue
		}
		label := cacheLabel(config, cache.ID)
		dir := cacheMemoryDirFor(cache.ID)
		check := actions.RunStep{Run: `bash "${RUNNER_TEMP}/gh-aw/actions/check_cache_memory_git_integrity.sh"`}
		check.Name = "Check cache-memory git integrity" + label
		check.If = actions.Context("always()")
		check.ContinueOnError = actions.Boolean(true)
		check.SetEnv("GH_AW_CACHE_DIR", actions.Literal(dir))
		out.add(check)
		id := SanitizeWorkflowIDForCacheKey(cache.ID)
		recovery := "validate_recovery_cache_" + id
		out.recovery(recovery, "cache memory ("+id+")", dir)
		upload := actions.ActionStep{Uses: out.pin("actions/upload-artifact")}
		upload.Name = "Upload cache-memory data as artifact" + label
		upload.If = actions.Context("always() && " + out.redaction + " && steps." + recovery + ".outcome == 'success'" + cacheValidationGuard(cache))
		name := out.prefix + "cache-memory"
		if label != "" {
			name += "-" + cache.ID
		}
		upload.SetWith("name", actions.Literal(name))
		upload.SetWith("include-hidden-files", actions.Boolean(true))
		upload.SetWith("path", actions.Literal(dir))
		if cache.RetentionDays != nil {
			upload.SetWith("retention-days", actions.Number(*cache.RetentionDays))
		}
		out.add(upload)
	}
}

func buildCacheMemoryPromptSection(config *CacheMemoryConfig) *PromptSection {
	if config == nil || len(config.Caches) == 0 {
		return nil
	}

	// Check if there's only one cache with ID "default" to use singular template
	if len(config.Caches) == 1 && config.Caches[0].ID == "default" {
		cache := config.Caches[0]
		// Trailing slash makes the path look like a directory in prompt context.
		cacheDir := cacheMemoryDirFor(cache.ID) + "/"

		// Build description text
		descriptionText := ""
		if cache.Description != "" {
			descriptionText = cache.Description
		}

		// Build allowed extensions text.
		// When non-empty, add a compact plain-text restriction line.
		// When empty (all extensions allowed), the placeholder is replaced with nothing.
		var allowedExtsText string
		if len(cache.AllowedExtensions) > 0 {
			allowedExtsText = "\nAllowed file extensions: " + strings.Join(cache.AllowedExtensions, ", ") + "."
		}

		cacheLog.Printf("Building cache memory prompt section with env vars: cache_dir=%s, description=%s, allowed_extensions=%v", cacheDir, descriptionText, cache.AllowedExtensions)

		// Return prompt section with template file and environment variables for substitution
		return &PromptSection{
			Content: cacheMemoryPromptFile,
			IsFile:  true,
			EnvVars: map[string]string{
				"GH_AW_CACHE_DIR":          cacheDir,
				"GH_AW_CACHE_DESCRIPTION":  descriptionText,
				"GH_AW_ALLOWED_EXTENSIONS": allowedExtsText,
			},
		}
	}

	// Multiple caches or non-default single cache - use template file with substitutions
	cacheLog.Print("Building cache memory prompt section for multiple caches using template")

	// Build cache list
	var cacheList strings.Builder
	for _, cache := range config.Caches {
		// Trailing slash makes the path look like a directory in prompt context.
		cacheDir := cacheMemoryDirFor(cache.ID) + "/"
		if cache.Description != "" {
			fmt.Fprintf(&cacheList, "- **%s**: `%s` - %s\n", cache.ID, cacheDir, cache.Description)
		} else {
			fmt.Fprintf(&cacheList, "- **%s**: `%s`\n", cache.ID, cacheDir)
		}
	}

	// Build allowed extensions text.
	// Compute the union of all allowed extensions across all caches.
	// When non-empty, add a compact plain-text restriction line.
	// When empty (all extensions allowed for all caches), the placeholder is replaced with nothing.
	allSame := true
	for i := 1; i < len(config.Caches); i++ {
		if len(config.Caches[i].AllowedExtensions) != len(config.Caches[0].AllowedExtensions) {
			allSame = false
			break
		}
		for j, ext := range config.Caches[i].AllowedExtensions {
			if ext != config.Caches[0].AllowedExtensions[j] {
				allSame = false
				break
			}
		}
		if !allSame {
			break
		}
	}

	var extsUnion []string
	if allSame {
		extsUnion = config.Caches[0].AllowedExtensions
	} else {
		extensionSet := make(map[string]struct {
		})
		for _, cache := range config.Caches {
			for _, ext := range cache.AllowedExtensions {
				extensionSet[ext] = struct {
				}{}
			}
		}
		for ext := range extensionSet {
			extsUnion = append(extsUnion, ext)
		}
		slices.Sort(extsUnion)
	}

	var allowedExtsText string
	if len(extsUnion) > 0 {
		allowedExtsText = "\nAllowed file extensions: " + strings.Join(extsUnion, ", ") + "."
	}

	// Build cache examples
	var cacheExamples strings.Builder
	for _, cache := range config.Caches {
		cacheDir := cacheMemoryDirFor(cache.ID)
		fmt.Fprintf(&cacheExamples, "- `%s/notes.txt` - general notes and observations\n", cacheDir)
		fmt.Fprintf(&cacheExamples, "- `%s/notes.md` - markdown formatted notes\n", cacheDir)
		fmt.Fprintf(&cacheExamples, "- `%s/preferences.json` - user preferences and settings\n", cacheDir)
		fmt.Fprintf(&cacheExamples, "- `%s/history.jsonl` - activity history in JSON Lines format\n", cacheDir)
		fmt.Fprintf(&cacheExamples, "- `%s/data.csv` - tabular data\n", cacheDir)
		fmt.Fprintf(&cacheExamples, "- `%s/state/` - organized state files in subdirectories (with allowed file types)\n", cacheDir)
	}

	return &PromptSection{
		Content: cacheMemoryPromptMultiFile,
		IsFile:  true,
		EnvVars: map[string]string{
			"GH_AW_CACHE_LIST":         cacheList.String(),
			"GH_AW_ALLOWED_EXTENSIONS": allowedExtsText,
			"GH_AW_CACHE_EXAMPLES":     cacheExamples.String(),
		},
	}
}

// buildUpdateCacheMemoryJob builds a job that updates cache-memory after detection passes
// This job downloads cache-memory artifacts and saves them to GitHub Actions cache
func (c *compilation) buildUpdateCacheMemoryJob(data *WorkflowData, threatDetectionEnabled bool) (*Job, error) {
	if data.EffectiveTools().Memory.Cache == nil || len(data.EffectiveTools().Memory.Cache.Caches) == 0 {
		return nil, nil
	}

	// Only create this job if threat detection is enabled
	// Otherwise, cache is updated automatically by actions/cache post-action
	if !threatDetectionEnabled {
		return nil, nil
	}

	cacheLog.Printf("Building update_cache_memory job for %d caches (threatDetectionEnabled=%v)", len(data.EffectiveTools().Memory.Cache.Caches), threatDetectionEnabled)

	var githubConfig *GitHubToolConfig
	if data.Tools != nil {
		githubConfig = data.Tools.GitHub
	}
	steps := cacheSaveSteps(c.references().generated, data.EffectiveTools().Memory.Cache.Caches, githubConfig, artifactPrefixExprForAgentDownstreamJob(data))
	if len(steps) == 0 {
		return nil, nil
	}
	setup := c.prepareStateSetup(data, updateCacheMemoryJobName)
	writeOnly := !c.settings.ghesArtifactCompat && !c.settings.dryRunEffects().ReadOnlyCacheMode
	return buildUpdateCacheMemoryJob(steps, setup, c.formatFrameworkJobRunsOn(data), data.WorkflowID, writeOnly), nil
}

func cacheSaveSteps(refs actionrefs.References, caches []CacheMemoryEntry, githubConfig *GitHubToolConfig, cacheArtifactPrefix string) []actions.Step {
	var steps []actions.Step
	for _, cache := range caches {
		if cache.RestoreOnly {
			continue
		}
		dir := cacheMemoryDirFor(cache.ID)
		name := cacheArtifactPrefix + "cache-memory"
		if cache.ID != "default" {
			name += "-" + cache.ID
		}
		id := strings.ReplaceAll(cache.ID, "-", "_")
		steps = append(steps, buildArtifactDownloadSteps(ArtifactDownloadConfig{ArtifactName: name, DownloadPath: dir, StepName: "Download cache-memory artifact (" + cache.ID + ")", StepID: "download_cache_" + id}, refs.StrictPin)...)
		check := actions.RunStep{Shell: "bash", Run: fmt.Sprintf(`if [ -d "%[1]s" ] && [ "$(ls -A %[1]s 2>/dev/null)" ]; then
  echo "has_content=true" >> "$GITHUB_OUTPUT"
else
  echo "has_content=false" >> "$GITHUB_OUTPUT"
fi
`, dir)}
		check.Name = "Check if cache-memory folder has content (" + cache.ID + ")"
		check.ID = actions.StepID("check_cache_" + id)
		steps = append(steps, check)
		condition := "steps.check_cache_" + id + ".outputs.has_content == 'true'"
		if cacheHasValidationStep(cache) {
			steps = append(steps, cacheValidationStep(cache, refs.Pin("actions/github-script"), "Validate cache-memory before save ("+cache.ID+")", condition, false))
		}
		save := actions.ActionStep{Uses: refs.StrictPin("actions/cache/save")}
		save.Name = "Save cache-memory to cache (" + cache.ID + ")"
		save.If = actions.Context(condition + cacheValidationGuard(cache))
		save.SetWith("key", actions.Literal(computeIntegrityCacheKey(cache, githubConfig)))
		save.SetWith("path", actions.Literal(dir))
		steps = append(steps, save)
	}
	return steps
}

func buildUpdateCacheMemoryJob(steps []actions.Step, setup stateJobSetup, runsOn, workflowID string, writeOnly bool) *Job {
	slots := append(setup.stepSlots, jobsteps.Slot{Before: len(setup.steps), Steps: steps})
	agentSucceeded := BuildEquals(
		BuildPropertyAccess(fmt.Sprintf("needs.%s.result", constants.AgentJobName)),
		BuildStringLiteral("success"),
	)
	jobCondition := RenderCondition(BuildAnd(
		BuildAnd(BuildAnd(BuildFunctionCall("always"), buildDetectionAcceptedCondition()), agentSucceeded),
		cacheWriteAllowedCondition(),
	))

	// Set up permissions for the cache update job.
	// actions: write is required only when this job actually emits cache-save steps.
	// Without it, cache saves fail with "cache write denied: token has no writable scopes".
	perms := permissions.NewEmpty()
	perms.Set(PermissionActions, PermissionWrite)
	if setup.hasRef && setup.requirements.actionsCheckout {
		// In dev mode (local action path), also need contents: read to checkout the actions folder
		perms.Set(PermissionContents, PermissionRead)
	}

	// Set GH_AW_WORKFLOW_ID_SANITIZED so cache keys match those used in the agent job
	var jobEnv map[string]string
	if workflowID != "" {
		jobEnv = map[string]string{
			"GH_AW_WORKFLOW_ID_SANITIZED": SanitizeWorkflowIDForCacheKey(workflowID),
		}
	}

	job := &Job{
		Name:        updateCacheMemoryJobName,
		DisplayName: "", // No display name - job ID is sufficient
		RunsOn:      runsOn,
		If:          jobCondition,
		Permissions: perms,
		Needs:       []string{string(constants.AgentJobName), string(constants.DetectionJobName), string(constants.ActivationJobName)},
		Env:         jobEnv,
		steps:       jobsteps.LegacyText(setup.steps, &jobsteps.Legacy{Slots: slots}),
		setup:       setup.requirements,
	}
	if writeOnly {
		// Only this detection-gated publisher may save; it never restores caches.
		job.CacheMode = "write-only"
	}

	return job
}
