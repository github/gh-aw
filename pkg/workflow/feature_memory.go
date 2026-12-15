package workflow

import (
	"errors"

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
		if workflowData.Slices.Checkout.Disabled || workflowData.Slices.Checkout.SkipDefault || workflowData.Permissions.isExplicitEmpty() {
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
