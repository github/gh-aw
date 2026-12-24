package safeoutputs

import (
	"fmt"
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
)

const maxPRArtifactBytes = 32 * 1024
const maxPRArtifactAttachmentBytes = 512 * 1024

func parsePRArtifactSize(config map[string]any, key string, maximum int) (int, error) {
	value, configured := config[key]
	if !configured {
		return maximum, nil
	}
	var size int
	if text, ok := value.(string); ok {
		var err error
		size, err = ParseIssueArtifactSize(text)
		if err != nil {
			return 0, fmt.Errorf("safe-outputs.create-pull-request-artifact.%s: %w", key, err)
		}
	} else if n := parseOptionalIssueArtifactLimit(value); n != nil {
		size = *n
	}
	if size < 1 || size > maximum {
		return 0, fmt.Errorf("safe-outputs.create-pull-request-artifact.%s must be between 1 and %d bytes", key, maximum)
	}
	return size, nil
}

func defaultCreatePullRequestArtifactConfig() *model.CreatePullRequestArtifactConfig {
	return &model.CreatePullRequestArtifactConfig{
		Target:             "triggering",
		AllowedTypes:       []string{"generic", "embedded_html"},
		MaxSize:            maxPRArtifactBytes,
		MaxAttachments:     3,
		MaxAttachmentsSize: maxPRArtifactBytes,
	}
}

func (c *safeOutputDecoder) parseCreatePullRequestArtifactConfig(outputMap map[string]any) *model.CreatePullRequestArtifactConfig {
	value, exists := outputMap["create-pull-request-artifact"]
	if !exists {
		return nil
	}
	configMap, _ := value.(map[string]any)
	cfg := defaultCreatePullRequestArtifactConfig()
	ParseBase(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
	if target := extractTargetFromMap(configMap, safeOutputsConfigLog); target != "" {
		cfg.Target = target
	}
	if _, configured := configMap["allowed-types"]; configured {
		cfg.AllowedTypes = ParseStringArrayFromConfig(configMap, "allowed-types", safeOutputsConfigLog)
	}
	cfg.AllowedExtensions = ParseStringArrayFromConfig(configMap, "allowed-extensions", safeOutputsConfigLog)
	if count := parseOptionalIssueArtifactLimit(configMap["max-attachments"]); count != nil {
		cfg.MaxAttachments = *count
	}
	cfg.MaxSize, cfg.ArtifactSizeParseError = parsePRArtifactSize(configMap, "max-size", maxPRArtifactBytes)
	if _, configured := configMap["max-attachments-size"]; cfg.ArtifactSizeParseError == nil && configured {
		cfg.MaxAttachmentsSize, cfg.ArtifactSizeParseError = parsePRArtifactSize(configMap, "max-attachments-size", maxPRArtifactAttachmentBytes)
	}
	return cfg
}
