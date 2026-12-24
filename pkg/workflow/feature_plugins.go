package workflow

import (
	"context"
	"fmt"
	"github.com/github/gh-aw/pkg/workflow/actioncache"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
)

func resolvePlugins(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
	engine CodingAgentEngine,
) (plugins.Config, error) {
	mainCfg, err := decodeSection(frontmatter, plugins.FieldName, plugins.Decode)
	if err != nil {
		return plugins.Config{}, err
	}
	var importedCfgs []plugins.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			cfg, err := plugins.DecodeImport(imp.Frontmatter, imp.RelaxedRuntimeValidation)
			if err != nil {
				return plugins.Config{}, fmt.Errorf("import %q: %w", imp.Path, err)
			}
			if cfg.Enabled() {
				importedCfgs = append(importedCfgs, cfg)
			}
		}
	}
	var opts plugins.Options
	if engine != nil {
		opts.EngineID = engine.GetID()
		opts.EngineSupports = engine.GetCapabilities().Plugins
	}
	return plugins.Resolve(mainCfg, importedCfgs, opts)
}

// CompileToYAML callers can supply or change plugins after parsing.
func (engines engineBinding) resolveFrontmatterPluginRefs(ctx context.Context, lookup *actioncache.ActionResolver, cfg plugins.Config, engineID string) (plugins.Config, error) {
	if !cfg.Enabled() {
		return cfg, nil
	}
	engine, err := engines.getAgenticEngine(engineID)
	if err != nil {
		return cfg, err
	}
	resolved, err := plugins.Resolve(
		cfg,
		nil,
		plugins.Options{
			EngineID:       engine.GetID(),
			EngineSupports: engine.GetCapabilities().Plugins,
		},
	)
	if err != nil {
		return cfg, err
	}
	// Resolve owns its references. Publish only after every pin succeeds.
	refs := resolved.References
	for i, ref := range refs {
		parsed := plugins.ParseRef(ref.Plugin)
		if !parsed.IsRemote || parsed.Ref == "" {
			return cfg, fmt.Errorf("plugins[%d]: plugin reference %q cannot be pinned; expected owner/repository[/path]@ref, for example github/awesome-copilot/plugins/example@v1", i, ref.Plugin)
		}
		if parsed.IsFullSHA {
			continue
		}
		if lookup == nil {
			return cfg, fmt.Errorf("plugins[%d]: %q cannot be resolved to a commit SHA because no GitHub reference resolver is available; expected an ActionResolver to be configured", i, ref.Plugin)
		}

		sha, err := lookup.ResolveSHA(
			ctx,
			parsed.RepoPath,
			parsed.Ref,
		)
		if err != nil {
			return cfg, fmt.Errorf("plugins[%d]: %q could not be resolved to a commit SHA, expected a valid branch, tag, or SHA reachable from the repository: %w", i, ref.Plugin, err)
		}
		if !gitutil.IsValidFullSHA(sha) {
			return cfg, fmt.Errorf("plugins[%d]: resolved %q to invalid commit SHA %q; expected a full 40-character lowercase hexadecimal SHA", i, ref.Plugin, sha)
		}
		refs[i].Plugin = parsed.RepoPath + "@" + sha
	}

	return plugins.Config{References: refs}, nil
}

func isPluginsEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Plugins().Enabled()
}
