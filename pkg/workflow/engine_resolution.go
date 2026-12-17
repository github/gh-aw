package workflow

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

// ResolveEffectiveEngineConfig resolves engine settings from the workflow and its imports/includes.
func (c *Compiler) ResolveEffectiveEngineConfig(content, markdownPath string) (*EngineConfig, error) {
	config, err := c.resolveEffectiveEngineConfig(content, markdownPath)
	if err != nil {
		return nil, err
	}
	if config != nil && config.ModelRouting != nil && config.ModelRouting.Goal == "cost-speed" {
		return nil, validateModelRoutingGoal(config.ModelRouting.Goal)
	}
	return config, nil
}

// ResolveEffectiveEngineID resolves the engine identity for upgrade setup without validating the routing goal of the resolved engine.
func (c *Compiler) ResolveEffectiveEngineID(content, markdownPath string) (string, error) {
	config, err := c.resolveEffectiveEngineConfig(content, markdownPath)
	if err != nil || config == nil {
		return "", err
	}
	return config.ID, nil
}

func (c *Compiler) resolveEffectiveEngineConfig(content, markdownPath string) (*EngineConfig, error) {
	if markdownPath == "" {
		return nil, errors.New("workflow path is required to resolve engine imports")
	}
	cleanPath := filepath.Clean(markdownPath)
	dir := filepath.Dir(cleanPath)
	cache := c.getSharedImportCache()
	result, err := parser.ExtractFrontmatterFromContent(content, parser.WithFrontmatterImports(dir, cache))
	if err != nil {
		return nil, fmt.Errorf("failed to parse workflow frontmatter: %w", err)
	}

	resolver := c.sourceResolver(cleanPath, cache)
	resolver.featureUsage = c.featureUsage
	setup, err := resolver.resolveWorkflowEngine(result, cleanPath, []byte(content), dir, nil)
	if err != nil {
		return nil, err
	}
	return setup.engineConfig, nil
}

// Engine inspection and full parsing share the early validation inputs, not
// the host's working registrations, strictness overrides or build state.
func (c *compilerInputs) sourceResolver(path string, cache *parser.ImportCache) *Compiler {
	return &Compiler{
		compilerInputs: compilerInputs{
			engineBinding: c.engineBinding,
			batchState:    newBatchState(), verifyAuthorization: c.verifyAuthorization, compilerBuild: c.compilerBuild,
			importCache: cache, readOnly: c.readOnly, ctx: cache.Context(), markdownPath: path,
			gitRoot: c.gitRoot, repoConfig: c.repoConfig, repoConfigErr: c.repoConfigErr, repoConfigLoaded: c.repoConfigLoaded,
			engineOverride: c.engineOverride, strictMode: c.strictMode, failFast: c.failFast,
			diagnosticSink: c.diagnosticSink, verbose: c.verbose, quiet: c.quiet, batchMode: c.batchMode,
		},
	}
}

// Apply a workflow-wide routing opt-out after the engine and imported defaults
// have been resolved, before either compilation or config inspection uses them.
func (c *Compiler) resolveWorkflowEngine(source *parser.FrontmatterResult, path string, content []byte, dir string, connectorConfigs map[string]*WorkflowConnector) (*engineSetupResult, error) {
	local := modelpolicy.IsRouterDisabled(source.Frontmatter[modelpolicy.ModelRoutingFieldName])
	if local && parser.LegacyModelRoutingWarning(source.Frontmatter) != "" {
		return nil, NewValidationError("model-routing", "false", "both top-level and nested routing are configured", "Keep top-level model-routing: false and remove engine.model-routing to opt out.")
	}
	setup, err := c.newEngineResolution().setupEngineAndImportsWithConnectors(source, path, content, dir, connectorConfigs)
	if err != nil {
		return nil, err
	}
	if !local && !setup.modelPolicy.ImportedRouterDisabled {
		return setup, nil
	}
	config := setup.engineConfig
	if config.ModelRouting != nil && config.ModelRouting.Requested != "" {
		return nil, NewValidationError("model-routing", "false", "a router model cannot be combined with model-routing: false", "Remove the opt-out (including any imported one) to route, or remove the router selector and shortlist to opt out.")
	}
	// As with the nested syntax, a local opt-out wins over an imported
	// routing object, but an imported opt-out does not override one.
	if local || config.ModelRouting == nil {
		config.ModelRouting = nil
		config.ModelRoutingDisabled = true
	}
	return setup, nil
}
