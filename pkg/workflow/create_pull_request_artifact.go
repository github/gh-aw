package workflow

import (
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
)

type CreatePullRequestArtifactConfig = model.CreatePullRequestArtifactConfig

func (c *Compiler) parseCreatePullRequestArtifactConfig(outputMap map[string]any) *CreatePullRequestArtifactConfig {
	value, exists := outputMap["create-pull-request-artifact"]
	if !exists {
		return nil
	}
	configMap, _ := value.(map[string]any)
	cfg := &CreatePullRequestArtifactConfig{
		Target:       "triggering",
		AllowedTypes: []string{"generic", "embedded_html"},
	}
	c.parseBaseSafeOutputConfig(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
	if target := extractTargetFromMap(configMap, safeOutputsConfigLog); target != "" {
		cfg.Target = target
	}
	if _, configured := configMap["allowed-types"]; configured {
		cfg.AllowedTypes = ParseStringArrayFromConfig(configMap, "allowed-types", safeOutputsConfigLog)
	}
	return cfg
}
