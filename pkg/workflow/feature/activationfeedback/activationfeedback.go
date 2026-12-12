// Package activationfeedback owns decoding, defaults, validation, and dry-run
// suppression for trigger-time activation feedback configured under on:
// (on.reaction, on.status-comment, on.issues.lock-for-agent, and
// on.issue_comment.lock-for-agent).
package activationfeedback

import (
	"errors"
	"fmt"
	"slices"
)

// ReactionType identifies a supported GitHub reaction value (or "none" to disable reactions).
type ReactionType string

const (
	ReactionPlusOne  ReactionType = "+1"
	ReactionMinusOne ReactionType = "-1"
	ReactionLaugh    ReactionType = "laugh"
	ReactionConfused ReactionType = "confused"
	ReactionHeart    ReactionType = "heart"
	ReactionHooray   ReactionType = "hooray"
	ReactionRocket   ReactionType = "rocket"
	ReactionEyes     ReactionType = "eyes"
	ReactionNone     ReactionType = "none"
)

var validReactions = []ReactionType{
	ReactionPlusOne,
	ReactionMinusOne,
	ReactionLaugh,
	ReactionConfused,
	ReactionHeart,
	ReactionHooray,
	ReactionRocket,
	ReactionEyes,
	ReactionNone,
}

// ReactionConfig holds decoded or resolved trigger reaction settings.
// Its zero value means no reaction is configured and all trigger target groups
// default to included when enabled.
type ReactionConfig struct {
	Type                 ReactionType
	RemoveOnComplete     bool
	IssuesDisabled       bool
	PullRequestsDisabled bool
	DiscussionsDisabled  bool
}

// Configured reports whether a reaction value (including "none") is set.
func (c ReactionConfig) Configured() bool {
	return c.Type != ""
}

// Active reports whether reactions are enabled (a configured type other than "none").
func (c ReactionConfig) Active() bool {
	return c.Type != "" && c.Type != ReactionNone
}

// IncludesIssues reports whether reactions apply to issue and issue_comment triggers.
func (c ReactionConfig) IncludesIssues() bool {
	return !c.IssuesDisabled
}

// IncludesPullRequests reports whether reactions apply to pull_request and pull_request_review_comment triggers.
func (c ReactionConfig) IncludesPullRequests() bool {
	return !c.PullRequestsDisabled
}

// IncludesDiscussions reports whether reactions apply to discussion and discussion_comment triggers.
func (c ReactionConfig) IncludesDiscussions() bool {
	return !c.DiscussionsDisabled
}

// CleanupEnabled reports whether the trigger reaction should be removed on completion.
func (c ReactionConfig) CleanupEnabled() bool {
	return c.RemoveOnComplete && c.Active()
}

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
// Its zero value means neither reactions, status comments, nor issue locking is configured.
type Config struct {
	Reaction      ReactionConfig
	StatusComment StatusCommentConfig
	LockForAgent  bool
}

// DryRun returns the dry-run activation feedback configuration with reactions,
// reaction cleanup, status comments, and issue locking disabled.
func (c Config) DryRun() Config {
	c.Reaction.Type = ReactionNone
	c.Reaction.RemoveOnComplete = false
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
	if raw, exists := onMap["reaction"]; exists {
		reaction, err := decodeReaction(raw)
		if err != nil {
			return Config{}, err
		}
		cfg.Reaction = reaction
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
// When a slash_command or label_command trigger is present, unconfigured
// reactions default to "eyes" and unconfigured status comments default to
// enabled. failure-only status comments require a command trigger.
func Resolve(cfg Config, hasCommandTrigger bool) (Config, error) {
	if cfg.StatusComment.FailureOnly() && !hasCommandTrigger {
		return Config{}, errors.New("status-comment: failure-only requires a slash_command or label_command trigger")
	}
	if hasCommandTrigger {
		if !cfg.Reaction.Configured() {
			cfg.Reaction.Type = ReactionEyes
		}
		if !cfg.StatusComment.Configured() {
			cfg.StatusComment.Mode = StatusCommentEnabled
		}
	}
	return cfg, nil
}

func isValidReaction(reaction string) bool {
	return slices.Contains(validReactions, ReactionType(reaction))
}

func decodeReaction(section any) (ReactionConfig, error) {
	if reactionMap, ok := section.(map[string]any); ok {
		return decodeReactionMap(reactionMap)
	}
	reactionStr, err := parseReactionValue(section)
	if err != nil {
		return ReactionConfig{}, err
	}
	if !isValidReaction(reactionStr) {
		return ReactionConfig{}, fmt.Errorf("reaction value '%s' is not supported. Valid reactions are: %v. Example: reaction: eyes", reactionStr, validReactions)
	}
	return ReactionConfig{Type: ReactionType(reactionStr)}, nil
}

func decodeReactionMap(reactionMap map[string]any) (ReactionConfig, error) {
	reactionStr := string(ReactionEyes)
	if typeValue, hasType := reactionMap["type"]; hasType {
		parsedType, err := parseReactionValue(typeValue)
		if err != nil {
			return ReactionConfig{}, err
		}
		reactionStr = parsedType
	}

	issues, pullRequests, discussions, err := decodeTargetFlags(reactionMap, func(key string, v any) error {
		return fmt.Errorf("reaction.%s has type %T, expected a boolean value. Example: reaction:\n  %s: true", key, v, key)
	})
	if err != nil {
		return ReactionConfig{}, err
	}

	if !issues && !pullRequests && !discussions {
		return ReactionConfig{}, errors.New("reaction object has all targets disabled, expected at least one of issues, pull-requests, or discussions to be enabled. Example: reaction:\n  type: eyes\n  issues: true")
	}
	if !isValidReaction(reactionStr) {
		return ReactionConfig{}, fmt.Errorf("reaction value '%s' is not supported. Valid reactions are: %v. Example: reaction: eyes", reactionStr, validReactions)
	}

	var removeOnComplete bool
	if value, exists := reactionMap["remove-on-complete"]; exists {
		remove, ok := value.(bool)
		if !ok {
			return ReactionConfig{}, fmt.Errorf("reaction.remove-on-complete has type %T, expected a boolean value. Example: reaction:\n  remove-on-complete: true", value)
		}
		removeOnComplete = remove
	}

	return ReactionConfig{
		Type:                 ReactionType(reactionStr),
		RemoveOnComplete:     removeOnComplete,
		IssuesDisabled:       !issues,
		PullRequestsDisabled: !pullRequests,
		DiscussionsDisabled:  !discussions,
	}, nil
}

// parseReactionValue converts a YAML reaction scalar to a string.
// YAML parsers may decode unquoted +1 and -1 as numeric types.
func parseReactionValue(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case int:
		return intToReactionString(int64(v))
	case int64:
		return intToReactionString(v)
	case uint64:
		if v == 1 {
			return string(ReactionPlusOne), nil
		}
		return "", fmt.Errorf("reaction value '%d' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	case float64:
		if v == 1.0 {
			return string(ReactionPlusOne), nil
		}
		if v == -1.0 {
			return string(ReactionMinusOne), nil
		}
		return "", fmt.Errorf("reaction value '%v' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	default:
		return "", fmt.Errorf("reaction has type %T, expected a string or integer value. Example: reaction: eyes", value)
	}
}

func intToReactionString(v int64) (string, error) {
	switch v {
	case 1:
		return string(ReactionPlusOne), nil
	case -1:
		return string(ReactionMinusOne), nil
	default:
		return "", fmt.Errorf("reaction value '%d' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	}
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

	issues, pullRequests, discussions, err := decodeTargetFlags(statusCommentMap, func(key string, v any) error {
		return fmt.Errorf("status-comment.%s expects a boolean value, got %T. Example: status-comment:\n  %s: true", key, v, key)
	})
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

func decodeTargetFlags(m map[string]any, formatErr func(key string, v any) error) (issues, pullRequests, discussions bool, err error) {
	if issues, err = decodeTargetBool(m, "issues", formatErr); err != nil {
		return false, false, false, err
	}
	if pullRequests, err = decodeTargetBool(m, "pull-requests", formatErr); err != nil {
		return false, false, false, err
	}
	if discussions, err = decodeTargetBool(m, "discussions", formatErr); err != nil {
		return false, false, false, err
	}
	return issues, pullRequests, discussions, nil
}

func decodeTargetBool(m map[string]any, key string, formatErr func(key string, v any) error) (bool, error) {
	v, exists := m[key]
	if !exists {
		return true, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, formatErr(key, v)
	}
	return b, nil
}
