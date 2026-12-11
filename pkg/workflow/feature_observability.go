package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
)

func (c *Compiler) resolveObservability(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	var rootMetadata map[string]any
	if frontmatter != nil {
		mainSection = frontmatter["observability"]
		rootMetadata, _ = frontmatter["metadata"].(map[string]any)
	}

	mainCfg, err := observability.Decode(mainSection)
	if err != nil {
		return err
	}
	var importedCfgs []observability.Config
	if mainCfg.State != observability.StateDisabled {
		importedCfgs, err = decodeImportedSections(importsResult, "observability", observability.Decode)
		if err != nil {
			return err
		}
	}
	resolved, err := observability.Resolve(mainCfg, importedCfgs, rootMetadata)
	if err != nil {
		return err
	}

	workflowData.Slices.Observability = resolved

	// Temporary projection for readers that still inspect RawFrontmatter until
	// follow-up reader migrations complete. Clone RawFrontmatter so parser maps
	// are never mutated.
	if projected := resolved.ProjectRaw(); projected != nil {
		if workflowData.RawFrontmatter == nil {
			workflowData.RawFrontmatter = map[string]any{"observability": projected}
		} else {
			cloned := maps.Clone(workflowData.RawFrontmatter)
			cloned["observability"] = projected
			workflowData.RawFrontmatter = cloned
		}
		if !resolved.UsesEnterpriseDefaults {
			otlpLog.Printf("Projected %d merged OTLP endpoint(s) into RawFrontmatter", len(resolved.Endpoints))
		}
		if len(resolved.Attributes) > 0 {
			otlpLog.Printf("Projected %d custom OTLP attribute(s) into RawFrontmatter", len(resolved.Attributes))
		}
		if len(resolved.ResourceAttributes) > 0 {
			otlpLog.Printf("Projected %d OTLP resource attribute(s) into RawFrontmatter", len(resolved.ResourceAttributes))
		}
	}

	return nil
}

// resolvedObservability returns the resolved observability slice on data.
// When data was constructed directly in unit tests without running
// resolveSettingsFeatures, it decodes and resolves through observability.Resolve
// so there is only one observability resolver in the compiler.
func resolvedObservability(data *WorkflowData) observability.Resolved {
	if data == nil {
		return observability.Resolved{}
	}
	if data.Slices.Observability.IsResolved() {
		return data.Slices.Observability
	}
	if data.DryRun {
		return (observability.Resolved{}).DryRun()
	}
	cfg := fallbackObservabilityConfig(data)
	resolved, err := observability.Resolve(cfg, nil, nil)
	if err != nil {
		return observability.Resolved{}
	}
	return resolved
}

func fallbackObservabilityConfig(data *WorkflowData) observability.Config {
	var cfg observability.Config
	if data.RawFrontmatter != nil {
		if decoded, err := observability.Decode(data.RawFrontmatter["observability"]); err == nil {
			cfg = decoded
		}
	}
	if cfg.State == observability.StateDisabled {
		return cfg
	}
	if data.ParsedFrontmatter == nil || data.ParsedFrontmatter.Observability == nil || data.ParsedFrontmatter.Observability.OTLP == nil {
		return cfg
	}
	otlp := data.ParsedFrontmatter.Observability.OTLP
	if len(cfg.Endpoints) == 0 {
		if ep, ok := otlp.Endpoint.(string); ok && ep != "" {
			cfg.State = observability.StateConfigured
			cfg.EndpointForm = observability.EndpointFormString
			cfg.Endpoints = []observability.Endpoint{{
				URL:     ep,
				Headers: observability.DecodeHeaders(otlp.Headers),
			}}
		}
	}
	if cfg.IfMissing == "" && otlp.IfMissing != "" {
		cfg.IfMissing = observability.NormalizeIfMissingMode(otlp.IfMissing)
	}
	if len(cfg.Attributes) == 0 && len(otlp.Attributes) > 0 {
		cfg.Attributes = maps.Clone(otlp.Attributes)
	}
	if len(cfg.ResourceAttributes) == 0 && len(otlp.ResourceAttributes) > 0 {
		cfg.ResourceAttributes = maps.Clone(otlp.ResourceAttributes)
	}
	if cfg.GitHubApp == nil && otlp.GitHubApp != nil {
		cfg.GitHubApp = &observability.GitHubAppAuth{Audience: otlp.GitHubApp.Audience}
	}
	if cfg.WorkloadIdentity == nil && otlp.WorkloadIdentity != nil {
		cfg.WorkloadIdentity = &observability.WorkloadIdentity{
			Provider:       otlp.WorkloadIdentity.Provider,
			Audience:       otlp.WorkloadIdentity.Audience,
			ServiceAccount: otlp.WorkloadIdentity.ServiceAccount,
			AzureTenantID:  otlp.WorkloadIdentity.AzureTenantID,
			AzureClientID:  otlp.WorkloadIdentity.AzureClientID,
			AzureCloud:     otlp.WorkloadIdentity.AzureCloud,
		}
	}
	if cfg.State == observability.StateUnset &&
		(cfg.IfMissing != "" || len(cfg.Attributes) > 0 || len(cfg.ResourceAttributes) > 0 || cfg.GitHubApp != nil || cfg.WorkloadIdentity != nil) {
		cfg.State = observability.StateConfigured
	}
	return cfg
}
