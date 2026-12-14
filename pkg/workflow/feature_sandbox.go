package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

func (c *Compiler) resolveSandbox(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (sandbox.Config, error) {
	mainCfg, err := decodeSection(frontmatter, sandbox.FieldName, sandbox.Decode)
	if err != nil {
		return sandbox.Config{}, err
	}
	var importedCfgs []sandbox.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			section, exists := imp.Frontmatter[sandbox.FieldName]
			if !exists {
				continue
			}
			if cfg := sandbox.DecodeImport(section); cfg.Configured() {
				importedCfgs = append(importedCfgs, cfg)
			}
		}
	}
	return sandbox.Resolve(mainCfg, importedCfgs), nil
}

func resolveStrictSandbox(cfg sandbox.Config, strict bool) (sandbox.Config, error) {
	if !strict {
		return cfg, nil
	}
	if err := cfg.ValidateStrictCustomization(); err != nil {
		return cfg, err
	}
	return cfg.WithStrictAgentDefault(), nil
}

func applySandboxCacheMemoryWritePaths(workflowData *WorkflowData, cacheMemoryConfig *CacheMemoryConfig) {
	if workflowData == nil || cacheMemoryConfig == nil || len(cacheMemoryConfig.Caches) == 0 {
		return
	}
	paths := make([]string, 0, len(cacheMemoryConfig.Caches))
	for _, cache := range cacheMemoryConfig.Caches {
		paths = append(paths, cacheMemoryDirFor(cache.ID))
	}
	workflowData.Slices.Sandbox = workflowData.Slices.Sandbox.WithAllowWritePaths(paths...)
}

func applySandboxRepoMemoryWritePaths(workflowData *WorkflowData, repoMemoryConfig *RepoMemoryConfig) {
	if workflowData == nil || repoMemoryConfig == nil || len(repoMemoryConfig.Memories) == 0 {
		return
	}
	paths := make([]string, 0, len(repoMemoryConfig.Memories))
	for _, memory := range repoMemoryConfig.Memories {
		if memory.Ledger != nil {
			continue
		}
		paths = append(paths, constants.TmpRepoMemoryDir+memory.ID)
	}
	if len(paths) == 0 {
		return
	}
	workflowData.Slices.Sandbox = workflowData.Slices.Sandbox.WithAllowWritePaths(paths...)
}

func wrapSandboxValidationError(err error) error {
	if err == nil {
		return nil
	}
	var ve *sandbox.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.Field, ve.Value, ve.Reason, ve.Suggestion)
	}
	var ce *sandbox.ConfigError
	if errors.As(err, &ce) {
		return NewConfigurationError(ce.ConfigKey, ce.Value, ce.Reason, ce.Suggestion)
	}
	return err
}
