package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

func (c *resolver) resolveSandbox(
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

func memoryWritePaths(cache *CacheMemoryConfig, repo *RepoMemoryConfig) []string {
	var paths []string
	if cache != nil {
		for _, entry := range cache.Caches {
			paths = append(paths, cacheMemoryDirFor(entry.ID))
		}
	}
	if repo != nil {
		for _, entry := range repo.Memories {
			if entry.Ledger == nil {
				paths = append(paths, constants.TmpRepoMemoryDir+entry.ID)
			}
		}
	}
	return paths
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
