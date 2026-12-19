package workflow

import (
	"fmt"
	"maps"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type CreatePullRequestArtifactConfig = model.CreatePullRequestArtifactConfig

const maxPRArtifactBytes = 32 * 1024

func parsePRArtifactSize(config map[string]any, key string) (int, error) {
	value, configured := config[key]
	if !configured {
		return maxPRArtifactBytes, nil
	}
	var size int
	if text, ok := value.(string); ok {
		var err error
		size, err = parseIssueArtifactSize(text)
		if err != nil {
			return 0, fmt.Errorf("safe-outputs.create-pull-request-artifact.%s: %w", key, err)
		}
	} else if n := parseOptionalIssueArtifactLimit(value); n != nil {
		size = *n
	}
	if size < 1 || size > maxPRArtifactBytes {
		return 0, fmt.Errorf("safe-outputs.create-pull-request-artifact.%s must be between 1 byte and 32 KiB", key)
	}
	return size, nil
}

func defaultCreatePullRequestArtifactConfig() *CreatePullRequestArtifactConfig {
	return &CreatePullRequestArtifactConfig{
		Target:             "triggering",
		AllowedTypes:       []string{"generic", "embedded_html"},
		MaxSize:            maxPRArtifactBytes,
		MaxAttachments:     3,
		MaxAttachmentsSize: maxPRArtifactBytes,
	}
}

func (c *safeOutputDecoder) parseCreatePullRequestArtifactConfig(outputMap map[string]any) *CreatePullRequestArtifactConfig {
	value, exists := outputMap["create-pull-request-artifact"]
	if !exists {
		return nil
	}
	configMap, _ := value.(map[string]any)
	cfg := defaultCreatePullRequestArtifactConfig()
	safeoutputs.ParseBase(maps.Clone(configMap), &cfg.BaseSafeOutputConfig, 1)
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
	cfg.MaxSize, cfg.ArtifactSizeParseError = parsePRArtifactSize(configMap, "max-size")
	if cfg.ArtifactSizeParseError == nil {
		cfg.MaxAttachmentsSize, cfg.ArtifactSizeParseError = parsePRArtifactSize(configMap, "max-attachments-size")
	}
	return cfg
}
