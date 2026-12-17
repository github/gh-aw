package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputParserLog = logger.New("workflow:safe_outputs_parser")

type (
	SafeOutputTargetConfig           = model.SafeOutputTargetConfig
	SafeOutputAllowedLabelsConfig    = model.SafeOutputAllowedLabelsConfig
	SafeOutputFilterConfig           = model.SafeOutputFilterConfig
	SafeOutputDiscussionFilterConfig = model.SafeOutputDiscussionFilterConfig
	SafeOutputAllowBlockConfig       = model.SafeOutputAllowBlockConfig
)

// CloseJobConfig represents common configuration for close operations (close-issue, close-discussion, close-pull-request)
type CloseJobConfig struct {
	SafeOutputTargetConfig `yaml:",inline"`
	SafeOutputFilterConfig `yaml:",inline"`
}

// ListJobConfig represents common configuration for list-based operations (add-labels, add-reviewer, assign-milestone)
type ListJobConfig struct {
	SafeOutputTargetConfig     `yaml:",inline"`
	SafeOutputAllowBlockConfig `yaml:",inline"`
}

// ParseTargetConfig parses target and target-repo fields from a config map.
// Returns the parsed SafeOutputTargetConfig and a boolean indicating if there was a validation error.
// target-repo accepts "*" (wildcard) to indicate that any repository can be targeted.
func ParseTargetConfig(configMap map[string]any) (SafeOutputTargetConfig, bool) {
	safeOutputParserLog.Print("Parsing target config from map")
	config := SafeOutputTargetConfig{}

	// Parse target
	if targetStr := extractTargetFromMap(configMap, safeOutputParserLog); targetStr != "" {
		config.Target = targetStr
		safeOutputParserLog.Printf("Target set to: %s", targetStr)
	}

	// Parse target-repo; wildcard "*" is allowed and means "any repository"
	config.TargetRepoSlug = extractStringFromMap(configMap, "target-repo", safeOutputParserLog)

	// Parse allowed-repos
	config.AllowedRepos = ParseStringArrayFromConfig(configMap, "allowed-repos", safeOutputParserLog)

	return config, false
}

// ParseFilterConfig parses required-labels and required-title-prefix fields from a config map.
func ParseFilterConfig(configMap map[string]any) SafeOutputFilterConfig {
	safeOutputParserLog.Print("Parsing filter config from map")
	config := SafeOutputFilterConfig{}

	// Parse required-labels (ALL must match)
	config.RequiredLabels = ParseStringArrayFromConfig(configMap, "required-labels", safeOutputParserLog)
	if len(config.RequiredLabels) > 0 {
		safeOutputParserLog.Printf("Parsed %d required labels", len(config.RequiredLabels))
	}

	// Parse required-title-prefix (preferred) with fallback to deprecated title-prefix
	config.RequiredTitlePrefix = extractStringFromMap(configMap, "required-title-prefix", safeOutputParserLog)
	if config.RequiredTitlePrefix == "" {
		config.RequiredTitlePrefix = extractStringFromMap(configMap, "title-prefix", safeOutputParserLog)
	}

	return config
}
