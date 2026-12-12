// Package triggeraccess owns decoding, import merging, defaults, and dry-run
// narrowing for trigger access control and user rate limiting: on.roles,
// on.bots, on.allow-bot-authored-trigger-comment, and top-level user-rate-limit.
package triggeraccess

import (
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/botalias"
)

// Keep in sync with actions/setup/js/check_rate_limit.cjs and the user-rate-limit.events schema enum.
var programmaticEvents = []string{
	"discussion",
	"discussion_comment",
	"issue_comment",
	"issues",
	"pull_request",
	"pull_request_review",
	"pull_request_review_comment",
	"repository_dispatch",
	"workflow_dispatch",
}

// DefaultRoles returns a copy of the default repository roles required to
// trigger a workflow when on.roles is omitted.
func DefaultRoles() []string {
	return []string{"admin", "maintainer", "write"}
}

// DefaultRateLimitIgnoredRoles returns a copy of the default roles exempt from
// user-rate-limit checks when user-rate-limit.ignored-roles is omitted.
func DefaultRateLimitIgnoredRoles() []string {
	return []string{"admin", "maintain", "write"}
}

// RateLimitConfig represents rate limiting configuration for workflow triggers.
// Limits how many times a user can trigger a workflow within a time window.
type RateLimitConfig struct {
	Max          int      // Maximum runs allowed per user per time window (default: 5)
	Window       int      // Time window in minutes (default: 60)
	Events       []string // Event types to apply rate limiting to
	IgnoredRoles []string // Roles exempt from rate limiting
}

// EffectiveMax returns Max when positive, or the default rate limit max.
func (r *RateLimitConfig) EffectiveMax() int {
	if r != nil && r.Max > 0 {
		return r.Max
	}
	return constants.DefaultRateLimitMax
}

// EffectiveWindow returns Window when positive, or the default window in minutes.
func (r *RateLimitConfig) EffectiveWindow() int {
	if r != nil && r.Window > 0 {
		return r.Window
	}
	return constants.DefaultRateLimitWindow
}

// Config holds decoded or resolved trigger access control and user rate-limit
// settings. Its zero value represents an unconfigured slice.
type Config struct {
	Roles                          []string
	Bots                           []string
	AllowBotAuthoredTriggerComment bool
	RateLimit                      *RateLimitConfig
}

// RolesAreAll reports whether on.roles is explicitly set to ["all"].
func (c Config) RolesAreAll() bool {
	return slices.Equal(c.Roles, []string{"all"})
}

// DryRun returns a copy of c narrowed for dry-run compilation: only trusted
// repository roles (admin, maintainer, maintain) are retained, defaulting to
// admin and maintainer if none remain, and all bot allowlist entries are cleared.
func (c Config) DryRun() Config {
	var roles []string
	for _, role := range c.Roles {
		if role == "admin" || role == "maintainer" || role == "maintain" {
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		roles = []string{"admin", "maintainer"}
	}
	c.Roles = roles
	c.Bots = nil
	return c
}

// Decode decodes on.roles, on.bots, on.allow-bot-authored-trigger-comment, and
// top-level user-rate-limit from a workflow's on: and user-rate-limit sections.
// Default roles are applied by Resolve so callers can distinguish omitted roles
// from explicit values.
func Decode(on any, userRateLimit any) (Config, error) {
	var cfg Config

	switch onVal := on.(type) {
	case nil, string, []any, []string:
		// Scalar, list, and nil trigger sections have no access-control keys.
	case map[string]any:
		var err error
		if raw, exists := onVal["roles"]; exists && raw != nil {
			cfg.Roles, err = decodeStringSlice(raw, "on.roles")
			if err != nil {
				return Config{}, err
			}
		}
		cfg.Bots, err = DecodeBots(onVal)
		if err != nil {
			return Config{}, err
		}
		if raw, exists := onVal["allow-bot-authored-trigger-comment"]; exists && raw != nil {
			allow, ok := raw.(bool)
			if !ok {
				return Config{}, fmt.Errorf("on.allow-bot-authored-trigger-comment must be a boolean, got %T", raw)
			}
			cfg.AllowBotAuthoredTriggerComment = allow
		}
	default:
		return Config{}, fmt.Errorf("invalid on: section format, expected a string, list, or object, got %T", on)
	}

	if userRateLimit != nil {
		rateLimit, err := decodeRateLimit(userRateLimit, on)
		if err != nil {
			return Config{}, err
		}
		cfg.RateLimit = rateLimit
	}

	return cfg, nil
}

// DecodeBots decodes on.bots from a workflow's on: mapping.
func DecodeBots(onMap map[string]any) ([]string, error) {
	if onMap == nil {
		return nil, nil
	}
	raw, exists := onMap["bots"]
	if !exists || raw == nil {
		return nil, nil
	}
	return decodeOptionalStringSlice(raw, "on.bots")
}

// Resolve applies default roles when omitted, merges imported on.bots in order
// with deduplication, and expands Copilot bot aliases.
func Resolve(main Config, importedBots [][]string) Config {
	resolved := Config{
		AllowBotAuthoredTriggerComment: main.AllowBotAuthoredTriggerComment,
	}
	if main.Roles == nil {
		resolved.Roles = DefaultRoles()
	} else {
		resolved.Roles = slices.Clone(main.Roles)
	}

	var imported []string
	for _, bots := range importedBots {
		imported = append(imported, bots...)
	}
	if len(main.Bots) > 0 || len(imported) > 0 {
		resolved.Bots = botalias.Expand(sliceutil.MergeUnique(main.Bots, imported...))
	}

	if main.RateLimit != nil {
		rl := *main.RateLimit
		rl.Events = slices.Clone(rl.Events)
		rl.IgnoredRoles = slices.Clone(rl.IgnoredRoles)
		resolved.RateLimit = &rl
	}
	return resolved
}

// inferRateLimitEvents infers sorted programmatic rate-limit events from a
// workflow's on: triggers, falling back to all supported programmatic events
// when on: is absent or has no recognized programmatic triggers.
func inferRateLimitEvents(on any) []string {
	if on == nil {
		return slices.Clone(programmaticEvents)
	}

	var events []string
	switch v := on.(type) {
	case map[string]any:
		for trigger := range v {
			if slices.Contains(programmaticEvents, trigger) {
				events = append(events, trigger)
			}
		}
	case []any:
		for _, item := range v {
			if trigger, ok := item.(string); ok && slices.Contains(programmaticEvents, trigger) {
				events = append(events, trigger)
			}
		}
	case []string:
		for _, trigger := range v {
			if slices.Contains(programmaticEvents, trigger) {
				events = append(events, trigger)
			}
		}
	case string:
		if slices.Contains(programmaticEvents, v) {
			events = []string{v}
		}
	}

	slices.Sort(events)
	if len(events) == 0 {
		return slices.Clone(programmaticEvents)
	}
	return events
}

func decodeOptionalStringSlice(raw any, field string) ([]string, error) {
	if value, ok := raw.(string); ok {
		if value == "" {
			return nil, nil
		}
		return []string{value}, nil
	}
	values, err := decodeStringSlice(raw, field)
	if err != nil {
		return nil, err
	}
	values = slices.DeleteFunc(values, func(value string) bool { return value == "" })
	if len(values) == 0 {
		return nil, nil
	}
	return values, nil
}

func decodeStringSlice(raw any, field string) ([]string, error) {
	switch v := raw.(type) {
	case string:
		return []string{v}, nil
	case []string:
		return slices.Clone(v), nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%s list items must be strings, got %T", field, item)
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s must be a string or list of strings, got %T", field, raw)
	}
}

func decodeRateLimit(raw any, on any) (*RateLimitConfig, error) {
	rateLimitMap, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("user-rate-limit must be an object, got %T", raw)
	}

	maxRuns, err := decodeRateLimitMax(rateLimitMap["max-runs-per-window"])
	if err != nil {
		return nil, err
	}
	window, err := decodeRateLimitInt(rateLimitMap["window"], "user-rate-limit.window")
	if err != nil {
		return nil, err
	}

	var events []string
	if rawEvents, exists := rateLimitMap["events"]; exists {
		if rawEvents != nil {
			events, err = decodeStringSlice(rawEvents, "user-rate-limit.events")
			if err != nil {
				return nil, err
			}
		}
	} else {
		events = inferRateLimitEvents(on)
	}

	var ignoredRoles []string
	if rawIgnored, exists := rateLimitMap["ignored-roles"]; exists {
		if rawIgnored != nil {
			ignoredRoles, err = decodeStringSlice(rawIgnored, "user-rate-limit.ignored-roles")
			if err != nil {
				return nil, err
			}
		}
	} else {
		ignoredRoles = DefaultRateLimitIgnoredRoles()
	}

	return &RateLimitConfig{
		Max:          maxRuns,
		Window:       window,
		Events:       events,
		IgnoredRoles: ignoredRoles,
	}, nil
}

func decodeRateLimitMax(raw any) (int, error) {
	if raw == nil {
		return 0, nil
	}
	// The workflow schema allows GitHub Actions expressions (e.g. "${{ inputs.max }}")
	// for max-runs-per-window; preserve existing fallback to the default integer max.
	if _, ok := raw.(string); ok {
		return 0, nil
	}
	return decodeRateLimitInt(raw, "user-rate-limit.max-runs-per-window")
}

func decodeRateLimitInt(raw any, field string) (int, error) {
	if raw == nil {
		return 0, nil
	}
	switch v := raw.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case uint64:
		return int(v), nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("%s must be an integer, got %T", field, raw)
	}
}
