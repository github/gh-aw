// Package skipconditions owns decoding, defaults, and validation for
// pre-activation skip conditions configured under the workflow's on: section.
package skipconditions

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/botalias"
)

// Config holds pre-activation skip conditions decoded from the on: section.
// Its zero value means no skip conditions are configured.
type Config struct {
	IfMatch            *MatchConfig
	IfNoMatch          *NoMatchConfig
	IfCheckFailing     *CheckFailingConfig
	Roles              []string
	Bots               []string
	AuthorAssociations map[string][]string
}

// MatchConfig holds the configuration for on.skip-if-match.
type MatchConfig struct {
	Query string // GitHub search query to check before running workflow
	Max   int    // Maximum number of matches before skipping (defaults to 1)
	Scope string // Scope for the query: "none" disables auto repo:owner/repo scoping
}

// NoMatchConfig holds the configuration for on.skip-if-no-match.
type NoMatchConfig struct {
	Query string // GitHub search query to check before running workflow
	Min   int    // Minimum number of matches required to proceed (defaults to 1)
	Scope string // Scope for the query: "none" disables auto repo:owner/repo scoping
}

// CheckFailingConfig holds the configuration for on.skip-if-check-failing.
type CheckFailingConfig struct {
	Include      []string // check names to include (empty = all checks)
	Exclude      []string // check names to exclude
	Branch       string   // optional branch name to check (defaults to triggering ref or PR base branch)
	AllowPending bool     // if true, pending/in-progress checks are not treated as failing
}

// Decode decodes pre-activation skip conditions from a workflow's on: section.
// Scalar, list, and nil trigger sections have no skip keys and return the zero Config.
func Decode(on any) (Config, error) {
	switch onVal := on.(type) {
	case nil, string, []any, []string:
		return Config{}, nil
	case map[string]any:
		return decodeOnMap(onVal)
	default:
		return Config{}, errors.New("invalid on: section format. Expected a string or an object of triggers. Example:\non:\n  issues:\n    types: [opened]")
	}
}

// Resolve merges imported skip conditions into main and expands Copilot bot aliases.
// When importSearchGates is true (main on: is absent or a mapping), imported
// skip-if-match and skip-if-no-match apply first-wins when main omits them.
// Imported skip-roles and skip-bots always union. skip-if-check-failing and
// skip-author-associations are never imported.
func Resolve(main Config, imports []Config, importSearchGates bool) Config {
	resolved := main
	var importedRoles, importedBots []string
	for _, imp := range imports {
		if importSearchGates {
			resolved.IfMatch = cmp.Or(resolved.IfMatch, imp.IfMatch)
			resolved.IfNoMatch = cmp.Or(resolved.IfNoMatch, imp.IfNoMatch)
		}
		importedRoles = append(importedRoles, imp.Roles...)
		importedBots = append(importedBots, imp.Bots...)
	}
	resolved.Roles = mergeUniqueOptional(main.Roles, importedRoles)
	resolved.Bots = botalias.Expand(mergeUniqueOptional(main.Bots, importedBots))
	return resolved
}

func decodeOnMap(onMap map[string]any) (Config, error) {
	var cfg Config
	if raw, exists := onMap["skip-if-match"]; exists {
		bound, err := decodeBound(raw, "skip-if-match", "max", "is:issue is:open")
		if err != nil {
			return Config{}, err
		}
		cfg.IfMatch = &MatchConfig{Query: bound.query, Max: bound.bound, Scope: bound.scope}
	}
	if raw, exists := onMap["skip-if-no-match"]; exists {
		bound, err := decodeBound(raw, "skip-if-no-match", "min", "is:pr is:open")
		if err != nil {
			return Config{}, err
		}
		cfg.IfNoMatch = &NoMatchConfig{Query: bound.query, Min: bound.bound, Scope: bound.scope}
	}
	if raw, exists := onMap["skip-if-check-failing"]; exists {
		checkFailing, err := decodeCheckFailing(raw)
		if err != nil {
			return Config{}, err
		}
		cfg.IfCheckFailing = checkFailing
	}
	var err error
	if raw, exists := onMap["skip-roles"]; exists {
		cfg.Roles, err = decodeOptionalStringSlice(raw, "on.skip-roles")
		if err != nil {
			return Config{}, err
		}
	}
	if raw, exists := onMap["skip-bots"]; exists {
		cfg.Bots, err = decodeOptionalStringSlice(raw, "on.skip-bots")
		if err != nil {
			return Config{}, err
		}
	}
	if raw, exists := onMap["skip-author-associations"]; exists {
		cfg.AuthorAssociations, err = decodeAuthorAssociations(raw)
		if err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

type boundConfig struct {
	query string
	bound int
	scope string
}

func decodeBound(raw any, key, boundField, exampleQuery string) (boundConfig, error) {
	switch skip := raw.(type) {
	case string:
		return boundConfig{query: skip, bound: 1}, nil
	case map[string]any:
		return decodeBoundObject(skip, key, boundField, exampleQuery)
	default:
		return boundConfig{}, fmt.Errorf("%s value must be a string or object, got %T. Example:\n  %s: %q\n  %s:\n    query: \"is:pr is:open\"\n    %s: 3", key, raw, key, exampleQuery, key, boundField)
	}
}

func decodeBoundObject(skip map[string]any, key, boundField, exampleQuery string) (boundConfig, error) {
	queryVal, hasQuery := skip["query"]
	if !hasQuery {
		return boundConfig{}, fmt.Errorf("%s object must have a 'query' field. Example:\n  %s:\n    query: %q\n    %s: 3", key, key, exampleQuery, boundField)
	}
	query, ok := queryVal.(string)
	if !ok {
		return boundConfig{}, fmt.Errorf("%s 'query' field must be a string, got %T. Example:\n  %s:\n    query: %q", key, queryVal, key, exampleQuery)
	}
	bound := 1
	if raw, exists := skip[boundField]; exists {
		var err error
		bound, err = coerceBound(raw, key, boundField, exampleQuery)
		if err != nil {
			return boundConfig{}, err
		}
	}
	scope, err := decodeScope(skip, key)
	if err != nil {
		return boundConfig{}, err
	}
	return boundConfig{query: query, bound: bound, scope: scope}, nil
}

// coerceBound accepts int, int64, uint64, and float64 bounds, truncates
// fractional floats, and enforces a minimum of 1.
func coerceBound(raw any, key, boundField, exampleQuery string) (int, error) {
	var bound int
	switch value := raw.(type) {
	case int:
		bound = value
	case int64:
		bound = int(value)
	case uint64:
		bound = int(value)
	case float64:
		bound = int(value)
	default:
		return 0, fmt.Errorf("%s '%s' field must be an integer, got %T. Example: %s: 3", key, boundField, raw, boundField)
	}
	if bound < 1 {
		return 0, fmt.Errorf("%s '%s' field must be at least 1, got %d. Example:\n  %s:\n    query: %q\n    %s: 3", key, boundField, bound, key, exampleQuery, boundField)
	}
	return bound, nil
}

func decodeScope(skip map[string]any, key string) (string, error) {
	scopeRaw, hasScope := skip["scope"]
	if !hasScope {
		return "", nil
	}
	scopeStr, ok := scopeRaw.(string)
	if !ok {
		return "", fmt.Errorf("%s 'scope' field must be a string, got %T. Example: scope: none", key, scopeRaw)
	}
	if scopeStr != "none" {
		return "", fmt.Errorf("%s 'scope' field must be \"none\" or omitted, got %q. Example: scope: none", key, scopeStr)
	}
	return scopeStr, nil
}

func decodeCheckFailing(raw any) (*CheckFailingConfig, error) {
	switch skip := raw.(type) {
	case nil:
		return &CheckFailingConfig{}, nil
	case bool:
		if !skip {
			return nil, errors.New("skip-if-check-failing: false is not valid; remove the field to disable the check")
		}
		return &CheckFailingConfig{}, nil
	case map[string]any:
		return decodeCheckFailingObject(skip)
	default:
		return nil, fmt.Errorf("skip-if-check-failing value must be true or an object, got %T. Example:\n  skip-if-check-failing:\n  skip-if-check-failing: true\n  skip-if-check-failing:\n    include:\n      - build\n    branch: main\n    allow-pending: true", raw)
	}
}

func decodeCheckFailingObject(skip map[string]any) (*CheckFailingConfig, error) {
	cfg := &CheckFailingConfig{}
	if includeRaw, hasInclude := skip["include"]; hasInclude {
		include, err := decodeStrictStringList(
			includeRaw,
			"skip-if-check-failing 'include' field must be a list of strings. Example:\n  skip-if-check-failing:\n    include:\n      - build\n      - test",
			"skip-if-check-failing 'include' list items must be strings, got %T. Example:\n  skip-if-check-failing:\n    include:\n      - build",
		)
		if err != nil {
			return nil, err
		}
		cfg.Include = include
	}
	if excludeRaw, hasExclude := skip["exclude"]; hasExclude {
		exclude, err := decodeStrictStringList(
			excludeRaw,
			"skip-if-check-failing 'exclude' field must be a list of strings. Example:\n  skip-if-check-failing:\n    exclude:\n      - lint",
			"skip-if-check-failing 'exclude' list items must be strings, got %T. Example:\n  skip-if-check-failing:\n    exclude:\n      - lint",
		)
		if err != nil {
			return nil, err
		}
		cfg.Exclude = exclude
	}
	if branchRaw, hasBranch := skip["branch"]; hasBranch {
		branchStr, ok := branchRaw.(string)
		if !ok {
			return nil, fmt.Errorf("skip-if-check-failing 'branch' field must be a string, got %T. Example: branch: main", branchRaw)
		}
		cfg.Branch = branchStr
	}
	if allowPendingRaw, hasAllowPending := skip["allow-pending"]; hasAllowPending {
		allowPending, ok := allowPendingRaw.(bool)
		if !ok {
			return nil, fmt.Errorf("skip-if-check-failing 'allow-pending' field must be a boolean, got %T. Example: allow-pending: true", allowPendingRaw)
		}
		cfg.AllowPending = allowPending
	}
	return cfg, nil
}

func decodeStrictStringList(raw any, notListMsg, badItemFmt string) ([]string, error) {
	switch items := raw.(type) {
	case []string:
		return append([]string(nil), items...), nil
	case []any:
		var out []string
		for _, item := range items {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf(badItemFmt, item)
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, errors.New(notListMsg)
	}
}

func decodeAuthorAssociations(raw any) (map[string][]string, error) {
	rawMap, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("on.skip-author-associations must be an object, got %T", raw)
	}
	result := make(map[string][]string)
	for _, eventName := range slices.Sorted(maps.Keys(rawMap)) {
		associations, err := decodeOptionalStringSlice(rawMap[eventName], "on.skip-author-associations."+eventName)
		if err != nil {
			return nil, err
		}
		if len(associations) == 0 {
			continue
		}
		normalized := make([]string, 0, len(associations))
		for _, association := range associations {
			trimmed := strings.TrimSpace(association)
			if trimmed != "" {
				normalized = append(normalized, strings.ToUpper(trimmed))
			}
		}
		if len(normalized) == 0 {
			continue
		}
		result[eventName] = sliceutil.Deduplicate(normalized)
	}
	if len(result) == 0 {
		return nil, nil
	}
	return result, nil
}

func decodeOptionalStringSlice(raw any, field string) ([]string, error) {
	if value, ok := raw.(string); ok {
		if value == "" {
			return nil, nil
		}
		return []string{value}, nil
	}
	values, err := decodeStrictStringList(raw,
		fmt.Sprintf("%s must be a string or list of strings, got %T", field, raw),
		field+" list items must be strings, got %T",
	)
	if err != nil {
		return nil, err
	}
	values = slices.DeleteFunc(values, func(value string) bool { return value == "" })
	if len(values) == 0 {
		return nil, nil
	}
	return values, nil
}

func mergeUniqueOptional(top, imported []string) []string {
	if len(top) == 0 && len(imported) == 0 {
		return nil
	}
	return sliceutil.MergeUnique(top, imported...)
}
