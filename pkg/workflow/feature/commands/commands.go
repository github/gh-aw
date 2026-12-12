// Package commands owns decoding, validation, dispatch strategy resolution,
// and dry-run rules for on.slash_command (plus deprecated on.command) and
// on.label_command.
package commands

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

var (
	slashConflictingEvents = []string{"issues", "issue_comment", "pull_request", "pull_request_review_comment"}
	labelConflictingEvents = []string{"issues", "pull_request", "discussion"}
)

// SlashConfig holds decoded or resolved settings for on.slash_command
// (or deprecated on.command).
type SlashConfig struct {
	configured  bool
	Deprecated  bool
	Names       []string
	Events      []string // nil means all comment events
	Centralized bool
	Placeholder string
	OtherEvents map[string]any
}

// Enabled reports whether a slash command trigger is active.
func (s SlashConfig) Enabled() bool {
	return len(s.Names) > 0
}

// LabelConfig holds decoded or resolved settings for on.label_command.
type LabelConfig struct {
	configured    bool
	Names         []string
	Events        []string // nil means all label-command events (issues, pull_request, discussion)
	Decentralized bool
	RemoveLabel   bool
	OtherEvents   map[string]any
}

// Enabled reports whether a label command trigger is active.
func (l LabelConfig) Enabled() bool {
	return len(l.Names) > 0
}

// Config holds decoded or resolved command trigger settings.
// Its zero value represents no command triggers configured.
type Config struct {
	Slash SlashConfig
	Label LabelConfig
}

// HasAny reports whether either a slash command or label command trigger is active.
func (c Config) HasAny() bool {
	return c.Slash.Enabled() || c.Label.Enabled()
}

// DryRun returns a copy of c with automatic triggering-label removal suppressed.
func (c Config) DryRun() Config {
	c.Label.RemoveLabel = false
	return c
}

// ResolveOptions supplies trigger-section context needed to default command names,
// validate event conflicts, and attach non-command events.
type ResolveOptions struct {
	DefaultName string
	OnEvents    map[string]any
	OtherEvents map[string]any
}

// Decode decodes on.slash_command (or deprecated on.command) and on.label_command
// from a workflow's on: section.
func Decode(onSection any) (Config, error) {
	switch onVal := onSection.(type) {
	case nil, string, []any, []string:
		return Config{}, nil
	case map[string]any:
		var cfg Config
		var err error

		if raw, exists := onVal["slash_command"]; exists {
			cfg.Slash, err = decodeSlash(raw, "slash_command", false)
			if err != nil {
				return Config{}, err
			}
		} else if raw, exists := onVal["command"]; exists {
			cfg.Slash, err = decodeSlash(raw, "command", true)
			if err != nil {
				return Config{}, err
			}
		}

		if raw, exists := onVal["label_command"]; exists {
			cfg.Label, err = decodeLabel(raw)
			if err != nil {
				return Config{}, err
			}
		}

		return cfg, nil
	default:
		return Config{}, fmt.Errorf("invalid on: section format, expected a string, list, or object, got %T", onSection)
	}
}

func decodeSlash(raw any, key string, deprecated bool) (SlashConfig, error) {
	cfg := SlashConfig{
		configured: true,
		Deprecated: deprecated,
	}
	switch val := raw.(type) {
	case nil:
		return cfg, nil
	case string:
		cfg.Names = []string{val}
		return cfg, nil
	case map[string]any:
		cfg.Names = normalizeStringSlice(val["name"])
		if eventsVal, hasEvents := val["events"]; hasEvents {
			cfg.Events = ParseEvents(eventsVal)
		}
		if strategyRaw, hasStrategy := val["strategy"]; hasStrategy {
			if strategy, ok := strategyRaw.(string); ok && strings.EqualFold(strings.TrimSpace(strategy), "centralized") {
				cfg.Centralized = true
			}
		}
		if placeholderRaw, hasPlaceholder := val["placeholder"]; hasPlaceholder {
			if placeholderStr, ok := placeholderRaw.(string); ok {
				if trimmed := strings.TrimSpace(placeholderStr); trimmed != "" {
					cfg.Placeholder = trimmed
				}
			}
		}
		return cfg, nil
	default:
		return SlashConfig{}, fmt.Errorf("on.%s must be a string, object, or null, got %T", key, raw)
	}
}

func decodeLabel(raw any) (LabelConfig, error) {
	cfg := LabelConfig{
		configured:  true,
		RemoveLabel: true,
	}
	switch val := raw.(type) {
	case nil:
		return cfg, nil
	case string:
		cfg.Names = []string{val}
		return cfg, nil
	case map[string]any:
		names := normalizeStringSlice(val["name"])
		if namesVal, hasNames := val["names"]; hasNames {
			names = append(names, normalizeStringSlice(namesVal)...)
		}
		cfg.Names = names
		if eventsVal, hasEvents := val["events"]; hasEvents {
			cfg.Events = ParseEvents(eventsVal)
		}
		if strategyRaw, hasStrategy := val["strategy"]; hasStrategy {
			if strategy, ok := strategyRaw.(string); ok && strings.EqualFold(strings.TrimSpace(strategy), "decentralized") {
				cfg.Decentralized = true
			}
		}
		if removeLabelRaw, hasRemoveLabel := val["remove_label"]; hasRemoveLabel {
			if b, ok := removeLabelRaw.(bool); ok {
				cfg.RemoveLabel = b
			}
		}
		return cfg, nil
	default:
		return LabelConfig{}, fmt.Errorf("on.label_command must be a string, object, or null, got %T", raw)
	}
}

// Resolve applies default names, validates event conflicts against opts.OnEvents,
// and attaches non-command trigger events.
func Resolve(cfg Config, opts ResolveOptions) (Config, error) {
	slashActive := cfg.Slash.configured || len(cfg.Slash.Names) > 0
	labelActive := cfg.Label.configured || len(cfg.Label.Names) > 0
	if !slashActive && !labelActive {
		return Config{}, nil
	}

	var resolved Config

	if slashActive {
		resolved.Slash = SlashConfig{
			configured:  true,
			Deprecated:  cfg.Slash.Deprecated,
			Names:       slices.Clone(cfg.Slash.Names),
			Events:      slices.Clone(cfg.Slash.Events),
			Centralized: cfg.Slash.Centralized,
			Placeholder: cfg.Slash.Placeholder,
		}
		if len(resolved.Slash.Names) == 0 {
			resolved.Slash.Names = []string{opts.DefaultName}
		}
		if !resolved.Slash.Centralized {
			if err := validateSlashEventConflicts(resolved.Slash.Deprecated, opts.OnEvents); err != nil {
				return Config{}, err
			}
		}
	}

	if labelActive {
		resolved.Label = LabelConfig{
			configured:    true,
			Names:         slices.Clone(cfg.Label.Names),
			Events:        slices.Clone(cfg.Label.Events),
			Decentralized: cfg.Label.Decentralized,
			RemoveLabel:   cfg.Label.RemoveLabel,
		}
		if len(resolved.Label.Names) == 0 {
			resolved.Label.Names = []string{opts.DefaultName}
		}
		if !resolved.Label.Decentralized {
			if err := validateLabelEventConflicts(opts.OnEvents); err != nil {
				return Config{}, err
			}
		}
	}

	if len(opts.OtherEvents) > 0 {
		if slashActive {
			resolved.Slash.OtherEvents = maps.Clone(opts.OtherEvents)
		} else if labelActive {
			resolved.Label.OtherEvents = maps.Clone(opts.OtherEvents)
		}
	}

	return resolved, nil
}

// ParseEvents parses the events field from slash_command or label_command configuration.
// It returns a slice of event identifiers, or nil for the default (all events).
func ParseEvents(eventsValue any) []string {
	if str, ok := eventsValue.(string); ok && str == "*" {
		return nil
	}
	return normalizeStringSlice(eventsValue)
}

func validateSlashEventConflicts(deprecated bool, onEvents map[string]any) error {
	if len(onEvents) == 0 {
		return nil
	}
	triggerKey := "slash_command"
	if deprecated {
		triggerKey = "command"
	}
	for _, eventName := range slashConflictingEvents {
		eventValue, hasConflict := onEvents[eventName]
		if !hasConflict {
			continue
		}
		if (eventName == "issues" || eventName == "pull_request") && hasOnlyAllowedEventTypes(eventValue, "labeled", "unlabeled", "ready_for_review") {
			continue
		}
		return fmt.Errorf("'%s' and '%s' triggers are mutually exclusive in the same workflow. Remove one of them, or use centralized command mode", triggerKey, eventName)
	}
	return nil
}

func validateLabelEventConflicts(onEvents map[string]any) error {
	if len(onEvents) == 0 {
		return nil
	}
	for _, eventName := range labelConflictingEvents {
		eventValue, hasConflict := onEvents[eventName]
		if !hasConflict {
			continue
		}
		if !hasOnlyAllowedEventTypes(eventValue, "labeled", "unlabeled") {
			return fmt.Errorf("'label_command' requires only labeled/unlabeled event types, but '%s' trigger uses a non-label type. Remove this trigger or use only labeled/unlabeled types", eventName)
		}
	}
	return nil
}

func hasOnlyAllowedEventTypes(eventValue any, allowed ...string) bool {
	eventMap, ok := eventValue.(map[string]any)
	if !ok {
		return false
	}
	rawTypes, exists := eventMap["types"]
	if !exists {
		return false
	}
	switch v := rawTypes.(type) {
	case []string:
		if len(v) == 0 {
			return false
		}
		for _, t := range v {
			if !slices.Contains(allowed, t) {
				return false
			}
		}
		return true
	case []any:
		if len(v) == 0 {
			return false
		}
		for _, item := range v {
			t, ok := item.(string)
			if !ok || !slices.Contains(allowed, t) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func normalizeStringSlice(raw any) []string {
	switch v := raw.(type) {
	case string:
		return []string{v}
	case []string:
		if len(v) == 0 {
			return nil
		}
		return slices.Clone(v)
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
