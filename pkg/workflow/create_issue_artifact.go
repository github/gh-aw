package workflow

import (
	"fmt"
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type CreateIssueArtifactConfig = model.CreateIssueArtifactConfig

func (c *safeOutputDecoder) parseCreateIssueArtifactConfig(outputMap map[string]any) *CreateIssueArtifactConfig {
	value, exists := outputMap["create-issue-artifact"]
	if !exists {
		return nil
	}
	cfg := &CreateIssueArtifactConfig{MaxSize: defaultMaxIssueArtifactSize}
	configMap, _ := value.(map[string]any)
	safeoutputs.ParseBase(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
	cfg.SafeOutputTargetConfig, _ = ParseTargetConfig(configMap)
	cfg.AllowedTypes = ParseStringArrayFromConfig(configMap, "allowed-types", safeOutputsConfigLog)
	if size, ok := configMap["max-size"].(string); ok {
		bytes, err := parseIssueArtifactSize(size)
		if err != nil {
			cfg.ArtifactSizeParseError = fmt.Errorf("safe-outputs.create-issue-artifact.max-size: %w", err)
		} else {
			cfg.MaxSize = bytes
		}
	} else if size := parseOptionalIssueArtifactLimit(configMap["max-size"]); size != nil {
		cfg.MaxSize = *size
	}
	return cfg
}
