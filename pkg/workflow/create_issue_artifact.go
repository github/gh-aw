package workflow

import (
	"fmt"
	"maps"
)

// CreateIssueArtifactConfig configures attaching a new artifact to an existing issue.
type CreateIssueArtifactConfig struct {
	BaseSafeOutputConfig   `yaml:",inline"`
	SafeOutputTargetConfig `yaml:",inline"`
	MaxSize                int      `yaml:"max-size,omitempty"`
	AllowedTypes           []string `yaml:"allowed-types,omitempty"`
	artifactSizeParseError error
}

func (c *Compiler) parseCreateIssueArtifactConfig(outputMap map[string]any) *CreateIssueArtifactConfig {
	value, exists := outputMap["create-issue-artifact"]
	if !exists {
		return nil
	}
	cfg := &CreateIssueArtifactConfig{MaxSize: defaultMaxIssueArtifactSize}
	configMap, _ := value.(map[string]any)
	c.parseBaseSafeOutputConfig(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
	cfg.SafeOutputTargetConfig, _ = ParseTargetConfig(configMap)
	cfg.AllowedTypes = ParseStringArrayFromConfig(configMap, "allowed-types", safeOutputsConfigLog)
	if size, ok := configMap["max-size"].(string); ok {
		bytes, err := parseIssueArtifactSize(size)
		if err != nil {
			cfg.artifactSizeParseError = fmt.Errorf("safe-outputs.create-issue-artifact.max-size: %w", err)
		} else {
			cfg.MaxSize = bytes
		}
	} else if size := parseOptionalIssueArtifactLimit(configMap["max-size"]); size != nil {
		cfg.MaxSize = *size
	}
	return cfg
}
