package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/plugins"
)

// PluginReference is a compatibility alias for plugins.Reference until 02q
// switches downstream readers directly onto workflowData.Slices.Plugins.
type PluginReference = plugins.Reference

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
	syncResolvedPlugins(workflowData, resolved)
	return nil
}

func syncResolvedPlugins(workflowData *WorkflowData, resolved plugins.Config) {
	workflowData.Slices.Plugins = resolved
	// Compatibility copies populated for downstream compiler builders until 02q
	// switches readers directly onto workflowData.Slices.Plugins.
	workflowData.PluginReferences = resolved.CloneReferences()
	workflowData.Plugins = resolved.Strings()
}

func effectivePluginReferences(workflowData *WorkflowData) ([]plugins.Reference, error) {
	if workflowData == nil {
		return nil, nil
	}
	if len(workflowData.PluginReferences) > 0 && len(workflowData.Plugins) > 0 &&
		len(workflowData.PluginReferences) != len(workflowData.Plugins) {
		return nil, fmt.Errorf("plugins: internal error, PluginReferences length (%d) does not match Plugins length (%d)", len(workflowData.PluginReferences), len(workflowData.Plugins))
	}
	if len(workflowData.PluginReferences) > 0 {
		refs := make([]plugins.Reference, len(workflowData.PluginReferences))
		for i, ref := range workflowData.PluginReferences {
			refs[i] = ref.Clone()
		}
		return refs, nil
	}
	if len(workflowData.Plugins) == 0 {
		return nil, nil
	}
	refs := make([]plugins.Reference, len(workflowData.Plugins))
	for i, plugin := range workflowData.Plugins {
		refs[i] = plugins.Reference{Plugin: plugin}
	}
	return refs, nil
}

// validateResolvedPlugins validates, merges, and checks engine support on the
// effective compatibility plugin fields during CompileToYAML/CompileWorkflow so
// callers that construct or mutate WorkflowData directly still pass through the
// plugins slice before SHA pinning (until 02q removes the compatibility fields).
func (c *Compiler) validateResolvedPlugins(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	refs, err := effectivePluginReferences(workflowData)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		workflowData.Slices.Plugins = plugins.Config{}
		return nil
	}
	engine, err := c.getAgenticEngine(ResolveEngineID(workflowData))
	if err != nil {
		return err
	}
	resolved, err := plugins.Resolve(
		plugins.Config{References: refs},
		nil,
		plugins.Options{
			EngineID:       engine.GetID(),
			EngineSupports: engine.GetCapabilities().Plugins,
		},
	)
	if err != nil {
		return err
	}
	syncResolvedPlugins(workflowData, resolved)
	return nil
}

func isPluginsEnabled(workflowData *WorkflowData) bool {
	if workflowData == nil {
		return false
	}
	return workflowData.Slices.Plugins.Enabled() || len(workflowData.Plugins) > 0
}

func (c *Compiler) resolveFrontmatterPluginRefs(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	refs, err := effectivePluginReferences(workflowData)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		workflowData.Slices.Plugins = plugins.Config{}
		return nil
	}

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

	syncResolvedPlugins(workflowData, plugins.Config{References: refs})
	return nil
}
