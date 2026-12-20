package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputParserLog = logger.New("workflow:safe_outputs_parser")

// ParseTargetConfig parses target and target-repo fields from a config map.
// Returns the parsed SafeOutputTargetConfig and a boolean indicating if there was a validation error.
// target-repo accepts "*" (wildcard) to indicate that any repository can be targeted.
func ParseTargetConfig(configMap map[string]any) (model.SafeOutputTargetConfig, bool) {
	safeOutputParserLog.Print("Parsing target config from map")
	config := model.SafeOutputTargetConfig{}

	// Parse target
	if targetStr := extractTargetFromMap(configMap, safeOutputParserLog); targetStr != "" {
		config.Target = targetStr
		safeOutputParserLog.Printf("Target set to: %s", targetStr)
	}

	// Parse target-repo; wildcard "*" is allowed and means "any repository"
	config.TargetRepoSlug = ExtractStringFromMap(configMap, "target-repo", safeOutputParserLog)

	// Parse allowed-repos
	config.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", safeOutputParserLog)

	return config, false
}

// ParseFilterConfig parses required-labels and required-title-prefix fields from a config map.
func ParseFilterConfig(configMap map[string]any) model.SafeOutputFilterConfig {
	safeOutputParserLog.Print("Parsing filter config from map")
	config := model.SafeOutputFilterConfig{}

	// Parse required-labels (ALL must match)
	config.RequiredLabels = ParseStringArrayFromConfig(configMap, "required-labels", safeOutputParserLog)
	if len(config.RequiredLabels) > 0 {
		safeOutputParserLog.Printf("Parsed %d required labels", len(config.RequiredLabels))
	}

	// Parse required-title-prefix (preferred) with fallback to deprecated title-prefix
	config.RequiredTitlePrefix = ExtractStringFromMap(configMap, "required-title-prefix", safeOutputParserLog)
	if config.RequiredTitlePrefix == "" {
		config.RequiredTitlePrefix = ExtractStringFromMap(configMap, "title-prefix", safeOutputParserLog)
	}

	return config
}
