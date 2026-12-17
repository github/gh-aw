package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

func buildMemoryPromptSections(config memory.Config) []PromptSection {
	var sections []PromptSection
	if section := buildCacheMemoryPromptSection(config.Cache); section != nil {
		sections = append(sections, *section)
	}
	if section := buildDriveMemoryPromptSection(config.Drive); section != nil {
		sections = append(sections, *section)
	}
	if section := buildLedgerPromptSection(config.Ledger); section != nil {
		sections = append(sections, *section)
	}
	if section := buildRepoMemoryPromptSection(config.Repo); section != nil {
		sections = append(sections, *section)
	}
	if config.Repo.LedgerEntry() != nil {
		sections = append(sections, PromptSection{
			Content: "Use `ledger_append`, `ledger_query`, `ledger_get`, and `ledger_status` to record and inspect structured events. " +
				"Do not edit ledger storage directly.",
		})
	}
	return sections
}

type conclusionMemory struct {
	jobEnv                          map[string]string
	repoFailureEnv, cacheFailureEnv []string
}

func memoryConclusion(config memory.Config, mainJobName string) conclusionMemory {
	jobEnv, repoEnv := repoMemoryConclusion(config.Repo)
	result := conclusionMemory{jobEnv: jobEnv, repoFailureEnv: repoEnv}
	if config.Cache == nil || len(config.Cache.Caches) == 0 {
		return result
	}
	result.cacheFailureEnv = append(result.cacheFailureEnv, "          GH_AW_CACHE_MEMORY_ENABLED: \"true\"\n")
	for i := range config.Cache.Caches {
		result.cacheFailureEnv = append(result.cacheFailureEnv, fmt.Sprintf("          GH_AW_CACHE_MEMORY_RESTORE_%d_MATCHED_KEY: ${{ needs.%s.outputs.cache_memory_restore_%d_matched_key || '' }}\n", i, mainJobName, i))
		result.cacheFailureEnv = append(result.cacheFailureEnv, fmt.Sprintf("          GH_AW_CACHE_MEMORY_RESTORE_%d_CACHE_HIT: ${{ needs.%s.outputs.cache_memory_restore_%d_cache_hit || 'false' }}\n", i, mainJobName, i))
	}
	return result
}

// Only trusted persistence metadata belongs in the job environment. Validation errors stay on the failure step.
func repoMemoryConclusion(config *RepoMemoryConfig) (map[string]string, []string) {
	if config == nil || len(config.Memories) == 0 {
		return nil, nil
	}
	envVars := []string{"          GH_AW_PUSH_REPO_MEMORY_RESULT: ${{ needs.push_repo_memory.result }}\n"}
	results := make(map[string]map[string]string, len(config.Memories))
	var jsonExpressions []string
	for _, memory := range config.Memories {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_VALIDATION_FAILED_%s: ${{ needs.push_repo_memory.outputs.validation_failed_%s }}\n", memory.ID, memory.ID))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_VALIDATION_ERROR_%s: ${{ needs.push_repo_memory.outputs.validation_error_%s }}\n", memory.ID, memory.ID))
		envVars = append(envVars, fmt.Sprintf("          GH_AW_REPO_MEMORY_PATCH_SIZE_EXCEEDED_%s: ${{ needs.push_repo_memory.outputs.patch_size_exceeded_%s }}\n", memory.ID, memory.ID))
		results[memory.ID] = map[string]string{
			"jobResult": "${{ needs.push_repo_memory.result }}",
			"outcome":   fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_outcome_%s }}", memory.ID),
			"status":    fmt.Sprintf("${{ needs.push_repo_memory.outputs.save_status_%s }}", memory.ID),
		}
		for _, field := range []string{"branch", "commit"} {
			expression := fmt.Sprintf("${{ toJSON(needs.push_repo_memory.outputs.save_%s_%s) }}", field, memory.ID)
			results[memory.ID][field] = expression
			jsonExpressions = append(jsonExpressions, expression)
		}
	}
	value, err := json.Marshal(results)
	if err != nil {
		panic(fmt.Sprintf("BUG: failed to marshal memory save results: %v", err))
	}
	// Free-text metadata must be JSON-encoded by Actions, not interpolated into JSON strings.
	metadata := string(value)
	for _, expression := range jsonExpressions {
		metadata = strings.ReplaceAll(metadata, strconv.Quote(expression), expression)
	}
	return map[string]string{"GH_AW_MEMORY_SAVE_RESULTS": fmt.Sprintf("%q", metadata)}, envVars
}

func extractMemorySection(tools map[string]any) memory.Section {
	if tools == nil {
		return memory.Section{}
	}
	cacheVal, hasCache := tools[memory.CacheFieldName]
	driveVal, hasDrive := tools[memory.DriveFieldName]
	commentVal, hasComment := tools[memory.CommentFieldName]
	repoVal, hasRepo := tools[memory.RepoFieldName]
	ledgerVal, hasLedger := tools[memory.LedgerFieldName]
	return memory.Section{
		CacheMemory:      cacheVal,
		HasCacheMemory:   hasCache,
		DriveMemory:      driveVal,
		HasDriveMemory:   hasDrive,
		CommentMemory:    commentVal,
		HasCommentMemory: hasComment,
		RepoMemory:       repoVal,
		HasRepoMemory:    hasRepo,
		Ledger:           ledgerVal,
		HasLedger:        hasLedger,
	}
}

func (c *Compiler) resolveMemory(tools map[string]any, markdownDir string, workflowData *WorkflowData) error {
	decoded, err := memory.Decode(extractMemorySection(tools))
	if err != nil {
		return wrapMemoryValidationError(err)
	}

	// File I/O for external ledger schema files stays in the compiler adapter.
	if err := c.resolveLedgerSchemas(decoded.Ledger, markdownDir); err != nil {
		return err
	}

	// Cross-feature checkout/permissions validation stays in the compiler adapter
	// and runs before comment-backed ledger resolution to preserve error precedence.
	if decoded.Ledger.Enabled() {
		if workflowData.Checkout.Disabled || workflowData.Checkout.SkipDefault || workflowData.Permissions.IsExplicitEmpty() {
			return errors.New("tools.ledger requires the workflow repository checkout and contents: read permission")
		}
	}

	resolved, err := memory.Resolve(decoded, memory.ResolveOptions{
		WorkflowID: workflowData.WorkflowID,
	})
	if err != nil {
		return wrapMemoryValidationError(err)
	}

	workflowData.Tools = workflowData.EffectiveTools()
	workflowData.Tools.Memory = resolved

	// Cross-feature sandbox allowWrite path additions stay in the compiler adapter.
	applySandboxCacheMemoryWritePaths(workflowData, resolved.Cache)
	applySandboxRepoMemoryWritePaths(workflowData, resolved.Repo)
	return nil
}

func wrapMemoryValidationError(err error) error {
	if err == nil {
		return nil
	}
	var ve *memory.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.Field, ve.Value, ve.Reason, ve.Suggestion)
	}
	return err
}
