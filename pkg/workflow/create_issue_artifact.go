package workflow

import (
	"fmt"
	"maps"
)

// CreateIssueArtifactConfig configures attaching a new artifact to an existing issue.
type CreateIssueArtifactConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	MaxIssueArtifactSize   int `yaml:"max-issue-artifact-size,omitempty"`
	artifactSizeParseError error
}

func (c *Compiler) parseCreateIssueArtifactConfig(outputMap map[string]any) *CreateIssueArtifactConfig {
	value, exists := outputMap["create-issue-artifact"]
	if !exists {
		return nil
	}
	cfg := &CreateIssueArtifactConfig{MaxIssueArtifactSize: 64 * 1024}
	configMap, _ := value.(map[string]any)
	c.parseBaseSafeOutputConfig(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
	cfg.SafeOutputTargetConfig, _ = ParseTargetConfig(configMap)
	if size, ok := configMap["max-issue-artifact-size"].(string); ok {
		bytes, err := parseIssueArtifactSize(size)
		if err != nil {
			cfg.artifactSizeParseError = fmt.Errorf("safe-outputs.create-issue-artifact.max-issue-artifact-size: %w", err)
		} else {
			cfg.MaxIssueArtifactSize = bytes
		}
	} else if size := parseOptionalIssueArtifactLimit(configMap["max-issue-artifact-size"]); size != nil {
		cfg.MaxIssueArtifactSize = *size
	}
	return cfg
}
