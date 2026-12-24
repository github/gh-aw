package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var customJobMemoryLog = logger.New("workflow:compiler_custom_job_memory")

// restoreMemoryConfig holds the parsed restore-memory configuration for a custom job.
// Each field is set to true only when the corresponding memory store is configured in tools:.
// No write-back or commit steps are ever emitted for restore-memory.
type restoreMemoryConfig struct {
	CacheMemory   bool
	DriveMemory   bool
	RepoMemory    bool
	CommentMemory bool
}

// extractRestoreMemoryConfig parses the restore-memory field from a custom job config map.
// The field accepts a boolean: true enables all memory stores that are configured in tools:,
// false (or absent) disables restore-memory entirely.
// Returns nil if the field is absent or false, an error if the value is not a boolean,
// and an error if true is set but no memory stores are configured in tools:.
func extractRestoreMemoryConfig(configMap map[string]any, jobName string, stores memory.Config) (*restoreMemoryConfig, error) {
	rawVal, hasField := configMap["restore-memory"]
	if !hasField {
		return nil, nil
	}

	enabled, ok := rawVal.(bool)
	if !ok {
		return nil, fmt.Errorf("jobs.%s.restore-memory must be a boolean (true or false)", jobName)
	}
	if !enabled {
		return nil, nil
	}

	cfg := &restoreMemoryConfig{
		CacheMemory:   stores.Cache != nil && len(stores.Cache.Caches) > 0,
		DriveMemory:   stores.Drive != nil && len(stores.Drive.Drives) > 0,
		RepoMemory:    stores.Repo != nil && len(stores.Repo.Memories) > 0,
		CommentMemory: stores.Comment != nil,
	}

	if !cfg.CacheMemory && !cfg.DriveMemory && !cfg.RepoMemory && !cfg.CommentMemory {
		return nil, fmt.Errorf("jobs.%s.restore-memory: no memory stores are configured in tools", jobName)
	}
	customJobMemoryLog.Printf("restore-memory enabled for job %s: cache=%t drive=%t repo=%t comment=%t", jobName, cfg.CacheMemory, cfg.DriveMemory, cfg.RepoMemory, cfg.CommentMemory)
	return cfg, nil
}

// buildRestoreMemorySteps returns setup separately from memory operations:
//   - setup: gh-aw checkout + setup steps (only when repo-memory or comment-memory
//     is requested, since those need scripts from the setup action)
//   - memoryLines: the actual memory restore/clone/prepare steps
//
// No write-back steps are ever emitted; all injected steps are read-only.
func (c *compilation) buildRestoreMemorySteps(slots *[]jobsteps.Slot, start int, appTokens *appTokenOrigins, cfg *restoreMemoryConfig, jobName string, data *WorkflowData) (setup setupResult, memoryLines []string) {
	if cfg == nil {
		return setupResult{}, nil
	}

	customJobMemoryLog.Printf("Building restore-memory steps for job %s", jobName)

	// repo-memory and comment-memory rely on scripts installed by the gh-aw setup action.
	// Inject the setup step before any memory steps so those scripts are available.
	if cfg.DriveMemory || cfg.RepoMemory || cfg.CommentMemory {
		setup = c.workflowSetup(c.engines, data, jobSetup{jobName: jobName})
	}

	if cfg.CacheMemory {
		tools := data.EffectiveTools()
		*slots = append(*slots, generatedAt(start+len(setup.steps), cacheMemorySteps(tools.Memory.Cache, tools.GitHub, c.getActionPin, false, true)...))
	}
	if cfg.DriveMemory {
		*slots = append(*slots, generatedAt(start+len(setup.steps)+len(memoryLines), driveRestoreSteps(data.EffectiveTools(), c.getActionPin)...))
	}
	if cfg.RepoMemory {
		*slots = append(*slots, generatedAt(start+len(setup.steps)+len(memoryLines), repoMemorySteps(data.EffectiveTools().Memory.Repo, appTokens, jobName, c.federatedAppTokenPin)...))
	}

	if cfg.CommentMemory {
		if config := commentMemoryEarlyConfigSteps(data.EffectiveTools().Memory.Comment, data.SafeOutputs, c.getCachedActionPin); len(config) > 0 {
			*slots = append(*slots, generatedAt(start+len(setup.steps)+len(memoryLines), config...))
			*slots = append(*slots, jobsteps.Slot{Before: start + len(setup.steps) + len(memoryLines), Steps: c.buildCommentMemoryAppTokenMintStep(appTokens, data, jobName, "comment-memory-restore-app-token")})
			*slots = append(*slots, generatedAt(start+len(setup.steps)+len(memoryLines), commentMemoryRestoreStep(c.getCachedActionPin("actions/github-script"), commentMemoryGitHubToken(data, "comment-memory-restore-app-token"))))
		}
	}

	return setup, memoryLines
}

func driveRestoreSteps(tools *ToolsConfig, pin func(string) string) []actions.Step {
	return driveMemorySteps(driveEntries(tools.Memory.Drive), driveSetup{pin: pin, integrity: cacheIntegrityLevel(tools.GitHub), restoreOnly: true})
}

func commentMemoryRestoreStep(ref, token string) actions.ActionStep {
	step := actions.ActionStep{Uses: ref}
	step.Comment = "restore-memory: comment-memory (read-only restore)"
	step.Name = "Prepare comment memory files"
	step.SetWith("github-token", actions.Literal(token))
	script := workflowyaml.GitHubScriptSetupBody(false) + "const { main } = require('${{ runner.temp }}/gh-aw/actions/setup_comment_memory_files.cjs');\nawait main();\n"
	step.SetWith("script", actions.Literal(workflowyaml.RunnerTempScript(script)))
	return step
}
