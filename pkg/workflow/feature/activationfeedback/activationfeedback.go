// Package activationfeedback owns decoding, defaults, validation, and dry-run
// suppression for trigger-time activation feedback configured under on:
// (on.status-comment, on.issues.lock-for-agent, and on.issue_comment.lock-for-agent).
package activationfeedback

import (
	"errors"
	"fmt"
)

// StatusCommentMode identifies the resolved on.status-comment mode.
type StatusCommentMode string

const (
	StatusCommentUnset       StatusCommentMode = ""
	StatusCommentDisabled    StatusCommentMode = "disabled"
	StatusCommentEnabled     StatusCommentMode = "enabled"
	StatusCommentFailureOnly StatusCommentMode = "failure-only"
)

// StatusCommentConfig holds decoded or resolved on.status-comment settings.
// Its zero value means status-comment is unconfigured and all target groups
// default to included when enabled.
type StatusCommentConfig struct {
	Mode                 StatusCommentMode
	IssuesDisabled       bool
	PullRequestsDisabled bool
	DiscussionsDisabled  bool
}

// Configured reports whether status-comment was explicitly set or defaulted.
func (c StatusCommentConfig) Configured() bool {
	return c.Mode != StatusCommentUnset
}

// Enabled reports whether any status comment mode (started or failure-only) is active.
func (c StatusCommentConfig) Enabled() bool {
	return c.Mode == StatusCommentEnabled || c.Mode == StatusCommentFailureOnly
}

// Started reports whether activation posts a started status comment and
// conclusion updates it.
func (c StatusCommentConfig) Started() bool {
	return c.Mode == StatusCommentEnabled
}

// FailureOnly reports whether status comments are posted only after a failed
// command workflow.
func (c StatusCommentConfig) FailureOnly() bool {
	return c.Mode == StatusCommentFailureOnly
}

// IncludesIssues reports whether status comments apply to issues and issue_comment triggers.
func (c StatusCommentConfig) IncludesIssues() bool {
	return !c.IssuesDisabled
}

// IncludesPullRequests reports whether status comments apply to pull_request and pull_request_review_comment triggers.
func (c StatusCommentConfig) IncludesPullRequests() bool {
	return !c.PullRequestsDisabled
}

// IncludesDiscussions reports whether status comments apply to discussion and discussion_comment triggers.
func (c StatusCommentConfig) IncludesDiscussions() bool {
	return !c.DiscussionsDisabled
}

// Config holds decoded or resolved activation feedback settings.
// Its zero value means neither status comments nor issue locking is configured.
type Config struct {
	StatusComment StatusCommentConfig
	LockForAgent  bool
}

// DryRun returns the dry-run activation feedback configuration with status
// comments and issue locking disabled.
func (c Config) DryRun() Config {
	c.StatusComment.Mode = StatusCommentDisabled
	c.LockForAgent = false
	return c
}

// Decode decodes activation feedback settings from a workflow's parsed on: map.
// A nil or empty map returns the zero Config.
func Decode(onMap map[string]any) (Config, error) {
	var cfg Config
	if len(onMap) == 0 {
		return cfg, nil
	}
	if raw, exists := onMap["status-comment"]; exists {
		sc, err := decodeStatusComment(raw)
		if err != nil {
			return Config{}, err
		}
		cfg.StatusComment = sc
	}
	for _, triggerKey := range []string{"issues", "issue_comment"} {
		triggerMap, ok := onMap[triggerKey].(map[string]any)
		if !ok {
			continue
		}
		raw, exists := triggerMap["lock-for-agent"]
		if !exists {
			continue
		}
		enabled, ok := raw.(bool)
		if !ok {
			return Config{}, fmt.Errorf("on.%s.lock-for-agent expects a boolean value, got %T", triggerKey, raw)
		}
		cfg.LockForAgent = enabled
	}
	return cfg, nil
}

// Resolve applies command-trigger defaults and validation to a decoded config.
// When a slash_command or label_command trigger is present and status-comment
// was not explicitly configured, status comments default to enabled.
// failure-only requires a slash_command or label_command trigger.
func Resolve(cfg Config, hasCommandTrigger bool) (Config, error) {
	if cfg.StatusComment.FailureOnly() && !hasCommandTrigger {
		return Config{}, errors.New("status-comment: failure-only requires a slash_command or label_command trigger")
	}
	if hasCommandTrigger && !cfg.StatusComment.Configured() {
		cfg.StatusComment.Mode = StatusCommentEnabled
	}
	return cfg, nil
}

func decodeStatusComment(raw any) (StatusCommentConfig, error) {
	if enabled, ok := raw.(bool); ok {
		if enabled {
			return StatusCommentConfig{Mode: StatusCommentEnabled}, nil
		}
		return StatusCommentConfig{Mode: StatusCommentDisabled}, nil
	}
	if mode, ok := raw.(string); ok && mode == "failure-only" {
		return StatusCommentConfig{Mode: StatusCommentFailureOnly}, nil
	}
	statusCommentMap, ok := raw.(map[string]any)
	if !ok {
		return StatusCommentConfig{}, fmt.Errorf("status-comment expects a boolean, failure-only, or an object, got %T. Example: status-comment: true", raw)
	}

	issues, err := decodeTargetBool(statusCommentMap, "issues")
	if err != nil {
		return StatusCommentConfig{}, err
	}
	pullRequests, err := decodeTargetBool(statusCommentMap, "pull-requests")
	if err != nil {
		return StatusCommentConfig{}, err
	}
	discussions, err := decodeTargetBool(statusCommentMap, "discussions")
	if err != nil {
		return StatusCommentConfig{}, err
	}

	if !issues && !pullRequests && !discussions {
		return StatusCommentConfig{}, errors.New("status-comment object requires at least one target to be enabled (issues, pull-requests, or discussions)")
	}
	return StatusCommentConfig{
		Mode:                 StatusCommentEnabled,
		IssuesDisabled:       !issues,
		PullRequestsDisabled: !pullRequests,
		DiscussionsDisabled:  !discussions,
	}, nil
}

func decodeTargetBool(m map[string]any, key string) (bool, error) {
	v, exists := m[key]
	if !exists {
		return true, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("status-comment.%s expects a boolean value, got %T. Example: status-comment:\n  %s: true", key, v, key)
	}
	return b, nil
}
