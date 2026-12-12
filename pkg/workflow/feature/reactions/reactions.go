// Package reactions owns decoding, defaults, validation, and dry-run
// suppression for trigger reactions configured under on.reaction.
package reactions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/logger"
)

var log = logger.New("workflow:reactions")

// Type identifies a supported GitHub reaction value (or "none" to disable reactions).
type Type string

const (
	TypePlusOne  Type = "+1"
	TypeMinusOne Type = "-1"
	TypeLaugh    Type = "laugh"
	TypeConfused Type = "confused"
	TypeHeart    Type = "heart"
	TypeHooray   Type = "hooray"
	TypeRocket   Type = "rocket"
	TypeEyes     Type = "eyes"
	TypeNone     Type = "none"
)

var validReactions = []Type{
	TypePlusOne,
	TypeMinusOne,
	TypeLaugh,
	TypeConfused,
	TypeHeart,
	TypeHooray,
	TypeRocket,
	TypeEyes,
	TypeNone,
}

// Config holds decoded or resolved trigger reaction settings.
// Its zero value means no reaction is configured and all trigger target groups
// default to enabled.
type Config struct {
	Type                 Type
	RemoveOnComplete     bool
	IssuesDisabled       bool
	PullRequestsDisabled bool
	DiscussionsDisabled  bool
}

// Configured reports whether a reaction value (including "none") is set.
func (c Config) Configured() bool {
	return c.Type != ""
}

// Active reports whether reactions are enabled (a configured type other than "none").
func (c Config) Active() bool {
	return c.Type != "" && c.Type != TypeNone
}

// IncludesIssues reports whether reactions apply to issue and issue_comment triggers.
func (c Config) IncludesIssues() bool {
	return !c.IssuesDisabled
}

// IncludesPullRequests reports whether reactions apply to pull_request and pull_request_review_comment triggers.
func (c Config) IncludesPullRequests() bool {
	return !c.PullRequestsDisabled
}

// IncludesDiscussions reports whether reactions apply to discussion and discussion_comment triggers.
func (c Config) IncludesDiscussions() bool {
	return !c.DiscussionsDisabled
}

// CleanupEnabled reports whether the trigger reaction should be removed on completion.
func (c Config) CleanupEnabled() bool {
	return c.RemoveOnComplete && c.Active()
}

// DryRun returns the dry-run reaction configuration with reactions and
// completion cleanup disabled.
func (c Config) DryRun() Config {
	c.Type = TypeNone
	c.RemoveOnComplete = false
	return c
}

// isValid reports whether reaction is a supported reaction value.
func isValid(reaction string) bool {
	return slices.Contains(validReactions, Type(reaction))
}

// Decode decodes an on.reaction value (scalar name/integer or object form) and
// validates its fields.
func Decode(section any) (Config, error) {
	if reactionMap, ok := section.(map[string]any); ok {
		return decodeMap(reactionMap)
	}
	reactionStr, err := parseReactionValue(section)
	if err != nil {
		return Config{}, err
	}
	if !isValid(reactionStr) {
		return Config{}, fmt.Errorf("reaction value '%s' is not supported. Valid reactions are: %v. Example: reaction: eyes", reactionStr, validReactions)
	}
	return Config{Type: Type(reactionStr)}, nil
}

// Resolve applies command-trigger defaults to a decoded reaction config.
// When a slash_command or label_command trigger is present and no reaction was
// explicitly configured (including "none"), Type defaults to "eyes".
func Resolve(cfg Config, hasCommandTrigger bool) Config {
	if hasCommandTrigger && !cfg.Configured() {
		cfg.Type = TypeEyes
	}
	return cfg
}

func decodeMap(reactionMap map[string]any) (Config, error) {
	reactionStr := string(TypeEyes)
	if typeValue, hasType := reactionMap["type"]; hasType {
		parsedType, err := parseReactionValue(typeValue)
		if err != nil {
			return Config{}, err
		}
		reactionStr = parsedType
	}

	issues, err := parseBoolField(reactionMap, "issues")
	if err != nil {
		return Config{}, err
	}
	pullRequests, err := parseBoolField(reactionMap, "pull-requests")
	if err != nil {
		return Config{}, err
	}
	discussions, err := parseBoolField(reactionMap, "discussions")
	if err != nil {
		return Config{}, err
	}

	if !issues && !pullRequests && !discussions {
		return Config{}, errors.New("reaction object has all targets disabled, expected at least one of issues, pull-requests, or discussions to be enabled. Example: reaction:\n  type: eyes\n  issues: true")
	}
	if !isValid(reactionStr) {
		return Config{}, fmt.Errorf("reaction value '%s' is not supported. Valid reactions are: %v. Example: reaction: eyes", reactionStr, validReactions)
	}

	var removeOnComplete bool
	if value, exists := reactionMap["remove-on-complete"]; exists {
		remove, ok := value.(bool)
		if !ok {
			return Config{}, fmt.Errorf("reaction.remove-on-complete has type %T, expected a boolean value. Example: reaction:\n  remove-on-complete: true", value)
		}
		removeOnComplete = remove
	}

	return Config{
		Type:                 Type(reactionStr),
		RemoveOnComplete:     removeOnComplete,
		IssuesDisabled:       !issues,
		PullRequestsDisabled: !pullRequests,
		DiscussionsDisabled:  !discussions,
	}, nil
}

// parseReactionValue converts a YAML reaction scalar to a string.
// YAML parsers may decode unquoted +1 and -1 as numeric types.
func parseReactionValue(value any) (string, error) {
	log.Printf("Parsing reaction value: type=%T, value=%v", value, value)

	switch v := value.(type) {
	case string:
		log.Printf("Parsed string reaction: %s", v)
		return v, nil
	case int:
		return intToReactionString(int64(v))
	case int64:
		return intToReactionString(v)
	case uint64:
		if v == 1 {
			log.Print("Parsed uint64 reaction: +1")
			return string(TypePlusOne), nil
		}
		log.Printf("Invalid uint64 reaction value: %d", v)
		return "", fmt.Errorf("reaction value '%d' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	case float64:
		if v == 1.0 {
			log.Print("Parsed float64 reaction: +1")
			return string(TypePlusOne), nil
		}
		if v == -1.0 {
			log.Print("Parsed float64 reaction: -1")
			return string(TypeMinusOne), nil
		}
		log.Printf("Invalid float64 reaction value: %f", v)
		return "", fmt.Errorf("reaction value '%v' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	default:
		log.Printf("Invalid reaction type: %T", value)
		return "", fmt.Errorf("reaction has type %T, expected a string or integer value. Example: reaction: eyes", value)
	}
}

func intToReactionString(v int64) (string, error) {
	switch v {
	case 1:
		return string(TypePlusOne), nil
	case -1:
		return string(TypeMinusOne), nil
	default:
		return "", fmt.Errorf("reaction value '%d' is not supported, expected one of %v. Example: reaction: eyes", v, validReactions)
	}
}

func parseBoolField(m map[string]any, key string) (bool, error) {
	v, ok := m[key]
	if !ok {
		return true, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("reaction.%s has type %T, expected a boolean value. Example: reaction:\n  %s: true", key, v, key)
	}
	return b, nil
}
