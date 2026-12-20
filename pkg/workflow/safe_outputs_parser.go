package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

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
