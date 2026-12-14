package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
)

func (c *Compiler) resolvePlugins(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
	engine CodingAgentEngine,
) error {
	mainCfg, err := decodeSection(frontmatter, plugins.FieldName, plugins.Decode)
	if err != nil {
		return err
	}
	var importedCfgs []plugins.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			section, exists := imp.Frontmatter[plugins.FieldName]
			if !exists {
				continue
			}
			decode := plugins.Decode
			if imp.RelaxedRuntimeValidation {
				decode = plugins.DecodeRelaxed
			}
			cfg, err := decode(section)
			if err != nil {
				return fmt.Errorf("import %q: %w", imp.Path, err)
			}
			importedCfgs = append(importedCfgs, cfg)
		}
	}
	var opts plugins.Options
	if engine != nil {
		opts.EngineID = engine.GetID()
		opts.EngineSupports = engine.GetCapabilities().Plugins
	}
	resolved, err := plugins.Resolve(mainCfg, importedCfgs, opts)
	if err != nil {
		return err
	}
	workflowData.Slices.Plugins = resolved
	return nil
}

// CompileToYAML callers can supply or change plugins after parsing.
func (c *Compiler) validateResolvedPlugins(workflowData *WorkflowData) error {
	if !isPluginsEnabled(workflowData) {
		return nil
	}
	engine, err := c.getAgenticEngine(ResolveEngineID(workflowData))
	if err != nil {
		return err
	}
	resolved, err := plugins.Resolve(
		workflowData.Slices.Plugins,
		nil,
		plugins.Options{
			EngineID:       engine.GetID(),
			EngineSupports: engine.GetCapabilities().Plugins,
		},
	)
	if err != nil {
		return err
	}
	workflowData.Slices.Plugins = resolved
	return nil
}

func isPluginsEnabled(input engineInput) bool {
	workflowData := engineSettings(input)

	return workflowData != nil && workflowData.Slices.Plugins.Enabled()
}

func (c *Compiler) resolveFrontmatterPluginRefs(workflowData *WorkflowData) error {
	if !isPluginsEnabled(workflowData) {
		return nil
	}

	// Publish pins only after every reference resolves successfully.
	refs := workflowData.Slices.Plugins.CloneReferences()
	for i, ref := range refs {
		parsed := plugins.ParseRef(ref.Plugin)
		if !parsed.IsRemote || parsed.Ref == "" {
			return fmt.Errorf("plugins[%d]: plugin reference %q cannot be pinned; expected owner/repository[/path]@ref, for example github/awesome-copilot/plugins/example@v1", i, ref.Plugin)
		}
		if parsed.IsFullSHA {
			continue
		}
		if c.actionResolver == nil {
			return fmt.Errorf("plugins[%d]: %q cannot be resolved to a commit SHA because no GitHub reference resolver is available; expected an ActionResolver to be configured", i, ref.Plugin)
		}

		sha, err := c.actionResolver.ResolveSHA(
			c.requestContext(),
			parsed.RepoPath,
			parsed.Ref,
		)
		if err != nil {
			return fmt.Errorf("plugins[%d]: %q could not be resolved to a commit SHA, expected a valid branch, tag, or SHA reachable from the repository: %w", i, ref.Plugin, err)
		}
		if !gitutil.IsValidFullSHA(sha) {
			return fmt.Errorf("plugins[%d]: resolved %q to invalid commit SHA %q; expected a full 40-character lowercase hexadecimal SHA", i, ref.Plugin, sha)
		}
		refs[i].Plugin = parsed.RepoPath + "@" + sha
	}

	workflowData.Slices.Plugins = plugins.Config{References: refs}
	return nil
}
