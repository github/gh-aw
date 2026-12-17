package workqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"unicode"
	"unicode/utf8"
)

// Settings contains scheduling and optional Issues projection preferences,
// never queue authorization or routes.
// ParseSettings accepts the raw work_queue property from .github/workflows/aw.json.
type Settings struct {
	Concurrency  int                     `json:"concurrency"`
	PendingLimit int                     `json:"pending_limit"`
	Retry        SettingsRetry           `json:"retry"`
	Pools        map[string]PoolSettings `json:"pools"`
	Issues       *IssuesSettings         `json:"issues,omitempty"`
	// Mode is the repository default tracker mode: ModeIssue or ModeProject.
	Mode string `json:"mode,omitempty"`
	// PruneClaimBranches opts in to maintenance cleanup after checkpoint publication.
	PruneClaimBranches bool `json:"prune_claim_branches,omitempty"`
	// Deadline is the repository default Work deadline in minutes (0 = none).
	Deadline    int `json:"deadline,omitempty"`
	deadlineSet bool
	// MaxCount is the repository default pool max_count (0 = none).
	MaxCount int `json:"max_count,omitempty"`
}

// Work queue tracker modes.
const (
	ModeIssue   = "issue"
	ModeProject = "project"
)

type SettingsRetry struct {
	MaxAttempts int `json:"max_attempts"`
}

// PoolSettings overrides scheduling for one pool.
// Frequency is the schedule expression (fuzzy schedule or cron) of the pool's generated
// wq-<pool>.yml dispatcher workflow. Dispatcher pool names start with an ASCII letter
// or digit and contain 1..64 ASCII letters, digits, '_' or '-'.
type PoolSettings struct {
	Concurrency int           `json:"concurrency"`
	Retry       SettingsRetry `json:"retry"`
	Frequency   string        `json:"frequency,omitempty"`
	Mode        string        `json:"mode,omitempty"`
	Deadline    int           `json:"deadline,omitempty"`
	MaxCount    int           `json:"max_count,omitempty"`
}

// DefaultFrequency schedules a pool's dispatcher when aw.json omits frequency.
const DefaultFrequency = "every 1h"

// dailyDeadlineMinutes is the implicit Work deadline for pools with a daily frequency.
const dailyDeadlineMinutes = 4320

// max_attempts includes the first try, so the default permits two retries.
func defaultSettings() Settings {
	return Settings{
		Concurrency: 16, PendingLimit: 4096,
		Retry: SettingsRetry{MaxAttempts: 3},
		Pools: map[string]PoolSettings{}, Mode: ModeIssue,
	}
}

// ResolvedPools returns every scheduling pool, including the implicit "default" pool,
// which inherits the global settings when aw.json does not declare it.
func (s Settings) ResolvedPools() map[string]PoolSettings {
	pools := maps.Clone(s.Pools)
	if pools == nil {
		pools = map[string]PoolSettings{}
	}
	if _, ok := pools["default"]; !ok {
		pools["default"] = PoolSettings{
			Concurrency: s.Concurrency, Retry: s.Retry, Frequency: DefaultFrequency, Mode: s.Mode,
			Deadline: resolvePoolDeadline(s, DefaultFrequency, nil), MaxCount: s.MaxCount,
		}
	}
	return pools
}

// ParseSettings resolves omitted preferences to the ordinary singleton queue defaults.
// A missing section is nil/empty bytes; explicit null or malformed input is an error.
// runs_on selects the runner of the generated dispatcher workflows; the compiler reads it,
// and the aw.json schema validates it.
func ParseSettings(data []byte) (Settings, error) {
	settings := defaultSettings()
	if len(data) == 0 {
		return settings, nil
	}
	object, err := settingsObject(data, "work_queue", []string{"concurrency", "pending_limit", "retry", "pools", "issues", "mode", "runs_on", "prune_claim_branches", "deadline", "max_count"})
	if err != nil {
		return Settings{}, err
	}
	if err := decodeSettingsScalars(object, &settings); err != nil {
		return Settings{}, err
	}
	if value, ok := object["prune_claim_branches"]; ok {
		if string(value) != "true" && string(value) != "false" {
			return Settings{}, settingsError("work_queue.prune_claim_branches", "must be a boolean")
		}
		settings.PruneClaimBranches = string(value) == "true"
	}
	if value, ok := object["retry"]; ok {
		settings.Retry, err = parseSettingsRetry(value, "work_queue.retry", settings.Retry)
		if err != nil {
			return Settings{}, err
		}
	}
	if value, ok := object["mode"]; ok {
		if settings.Mode, err = parseSettingsMode(value, "work_queue.mode"); err != nil {
			return Settings{}, err
		}
	}
	if value, ok := object["deadline"]; ok {
		if settings.Deadline, err = parseSettingsDeadline(value, "work_queue.deadline"); err != nil {
			return Settings{}, err
		}
		settings.deadlineSet = true
	}
	if value, ok := object["max_count"]; ok {
		if settings.MaxCount, err = parseSettingsMaxCount(value, "work_queue.max_count"); err != nil {
			return Settings{}, err
		}
	}
	if value, ok := object["pools"]; ok {
		settings.Pools, err = parseSettingsPools(value, settings)
		if err != nil {
			return Settings{}, err
		}
	}
	if _, declared := settings.Pools["default"]; !declared && settings.MaxCount != 0 && settings.MaxCount <= settings.Concurrency {
		return Settings{}, maxCountConcurrencyError("work_queue.max_count", settings.Concurrency)
	}
	if value, exists := object["issues"]; exists {
		settings.Issues, err = parseIssuesSettings(value)
		if err != nil {
			return Settings{}, err
		}
	}
	_, issuesSet := object["issues"]
	if err := resolveProjectMode(&settings, issuesSet); err != nil {
		return Settings{}, err
	}
	if _, err := decodeStrict(data); err != nil {
		return Settings{}, settingsError("work_queue", fmt.Sprintf("must be valid scheduling JSON: %v", err))
	}
	return settings, nil
}

// maxLabelLength is GitHub's limit on label names, in characters.
const maxLabelLength = 50

// resolveProjectMode gives project-mode pools task Issues, with the default label and title
// prefix when `issues` is omitted. Their cards also carry the pool label `<label>:<pool>`,
// which must fit GitHub's label limit.
func resolveProjectMode(settings *Settings, issuesSet bool) error {
	pools := settings.ResolvedPools()
	names := slices.Sorted(maps.Keys(pools))
	for _, name := range names {
		if pools[name].Mode != ModeProject {
			continue
		}
		if settings.Issues == nil {
			if issuesSet {
				return settingsError("work_queue.issues", fmt.Sprintf("must not be false: project-mode pool %s tracks its Work with task Issues", name))
			}
			settings.Issues = defaultIssuesSettings()
		}
		if label := settings.Issues.Label + ":" + name; utf8.RuneCountInString(label) > maxLabelLength {
			return settingsError("work_queue.pools."+name+".mode", fmt.Sprintf("project mode labels task Issues %q, which exceeds GitHub's %d-character label limit; shorten the pool name or work_queue.issues.label", label, maxLabelLength))
		}
	}
	return nil
}

func settingsError(property, message string) error {
	return fmt.Errorf("%s: %s; update .github/workflows/aw.json", property, message)
}

func settingsObject(data []byte, property string, allowed []string) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, settingsError(property, "must be a JSON object, not null, an array, or a scalar")
	}
	result := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, settingsError(property, "must be valid JSON")
		}
		if _, duplicate := result[key]; duplicate {
			return nil, settingsError(property+"."+key, "duplicate property is not allowed")
		}
		if allowed != nil && !slices.Contains(allowed, key) {
			return nil, settingsError(property+"."+key, "unknown scheduling property; worker routes and credentials are managed by AW")
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, settingsError(property+"."+key, "must be valid JSON")
		}
		result[key] = raw
	}
	if _, err := decoder.Token(); err != nil {
		return nil, settingsError(property, "must be valid JSON")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, settingsError(property, "must contain exactly one JSON object")
	}
	return result, nil
}

func settingsInteger(data []byte, property string, maximum int) (int, error) {
	var value int
	if json.Unmarshal(data, &value) != nil || value < 1 || value > maximum {
		return 0, settingsError(property, fmt.Sprintf("must be an integer in 1..%d", maximum))
	}
	return value, nil
}

func parseSettingsRetry(data []byte, property string, defaults SettingsRetry) (SettingsRetry, error) {
	fields, err := settingsObject(data, property, []string{"max_attempts"})
	if err != nil {
		return SettingsRetry{}, err
	}
	if raw, ok := fields["max_attempts"]; ok {
		defaults.MaxAttempts, err = settingsInteger(raw, property+".max_attempts", 16)
		if err != nil {
			return SettingsRetry{}, err
		}
	}
	return defaults, nil
}

func validIdentity(value string, allowEmpty bool, maximum int) bool {
	if (!allowEmpty && value == "") || len(value) > maximum || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
