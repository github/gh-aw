package workflow

import (
	"errors"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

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
	if err := resolveLedgerSchemas(decoded.Ledger, markdownDir); err != nil {
		return err
	}

	// Cross-feature checkout/permissions validation stays in the compiler adapter
	// and runs before comment-backed ledger resolution to preserve error precedence.
	if decoded.Ledger.Enabled() {
		if workflowData.Slices.Checkout.Disabled || workflowData.Slices.Checkout.SkipDefault || workflowData.Permissions == "permissions: {}" {
			return errors.New("tools.ledger requires the workflow repository checkout and contents: read permission")
		}
	}

	resolved, err := memory.Resolve(decoded, memory.ResolveOptions{
		WorkflowID: workflowData.WorkflowID,
	})
	if err != nil {
		return wrapMemoryValidationError(err)
	}

	workflowData.Slices.Memory = resolved
	syncMemoryCompatFields(workflowData, resolved)

	// Cross-feature sandbox allowWrite path additions stay in the compiler adapter.
	applySandboxCacheMemoryWritePaths(workflowData, workflowData.CacheMemoryConfig)
	applySandboxRepoMemoryWritePaths(workflowData, workflowData.RepoMemoryConfig)
	return nil
}

// syncMemoryCompatFields populates the five legacy WorkflowData storage fields
// so downstream builders keep working untouched until 02i switches them onto
// workflowData.Slices.Memory.
func syncMemoryCompatFields(workflowData *WorkflowData, resolved memory.Config) {
	workflowData.CacheMemoryConfig = resolved.Cache
	workflowData.DriveMemoryConfig = resolved.Drive
	workflowData.CommentMemoryConfig = commentMemoryConfigFromSlice(resolved.Comment)
	workflowData.RepoMemoryConfig = repoMemoryConfigFromSlice(resolved.Repo)
	workflowData.LedgerConfig = ledgerToolConfigFromSlice(resolved.Ledger)
}

func applyDryRunMemory(result *WorkflowData) {
	if result.Slices.Memory.Cache == nil && result.CacheMemoryConfig != nil {
		result.Slices.Memory.Cache = result.CacheMemoryConfig
	}
	if result.Slices.Memory.Drive == nil && result.DriveMemoryConfig != nil {
		result.Slices.Memory.Drive = result.DriveMemoryConfig
	}
	result.Slices.Memory = result.Slices.Memory.DryRun()
	result.CacheMemoryConfig = result.Slices.Memory.Cache
	result.DriveMemoryConfig = result.Slices.Memory.Drive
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

func commentMemoryConfigFromSlice(cfg *memory.CommentConfig) *CommentMemoryConfig {
	if cfg == nil {
		return nil
	}
	cloned := cfg.Clone()
	var staged *TemplatableBool
	if cloned.Staged != nil {
		v := TemplatableBool(*cloned.Staged)
		staged = &v
	}
	return &CommentMemoryConfig{
		BaseSafeOutputConfig: BaseSafeOutputConfig{
			Max:                      cloned.Max,
			GitHubToken:              cloned.GitHubToken,
			GitHubApp:                cloned.GitHubApp,
			Staged:                   staged,
			Footer:                   cloned.Footer,
			BodyFooter:               cloned.BodyFooter,
			IssueIntent:              cloned.IssueIntent,
			NormalizeClosingKeywords: cloned.NormalizeClosingKeywords,
			Samples:                  cloned.Samples,
		},
		Target:         cloned.Target,
		TargetRepoSlug: cloned.TargetRepoSlug,
		AllowedRepos:   cloned.AllowedRepos,
		MemoryID:       cloned.MemoryID,
	}
}

func repoMemoryConfigFromSlice(cfg *memory.RepoConfig) *RepoMemoryConfig {
	if cfg == nil {
		return nil
	}
	out := &RepoMemoryConfig{
		BranchPrefix: cfg.BranchPrefix,
	}
	if len(cfg.Memories) > 0 {
		out.Memories = make([]RepoMemoryEntry, len(cfg.Memories))
		for i, entry := range cfg.Memories {
			out.Memories[i] = RepoMemoryEntry{
				ID:                entry.ID,
				TargetRepo:        entry.TargetRepo,
				GitHubApp:         entry.GitHubApp,
				GitHubAppRead:     entry.GitHubAppRead,
				GitHubAppWrite:    entry.GitHubAppWrite,
				BranchName:        entry.BranchName,
				FileGlob:          slices.Clone(entry.FileGlob),
				MaxFileSize:       entry.MaxFileSize,
				MaxFileCount:      entry.MaxFileCount,
				MaxPatchSize:      entry.MaxPatchSize,
				Description:       entry.Description,
				CreateOrphan:      entry.CreateOrphan,
				AllowedExtensions: slices.Clone(entry.AllowedExtensions),
				Wiki:              entry.Wiki,
				FormatJSON:        entry.FormatJSON,
				Validation:        entry.Validation,
				Ledger:            entry.Ledger,
			}
		}
	}
	return out
}

func ledgerToolConfigFromSlice(cfg *memory.LedgerToolConfig) *LedgerToolConfig {
	if cfg == nil {
		return nil
	}
	return &LedgerToolConfig{
		Ledgers: slices.Clone(cfg.Ledgers),
	}
}
