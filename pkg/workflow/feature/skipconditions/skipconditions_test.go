//go:build !integration

package skipconditions

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeNonMapOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   any
		err  string
	}{
		{name: "nil on", on: nil},
		{name: "string on", on: "push"},
		{name: "any slice on", on: []any{"push", "pull_request"}},
		{name: "string slice on", on: []string{"push", "pull_request"}},
		{name: "empty map on", on: map[string]any{}},
		{name: "map without skip keys", on: map[string]any{"push": nil}},
		{name: "invalid int on", on: 3, err: "invalid on: section format. Expected a string or an object of triggers. Example:\non:\n  issues:\n    types: [opened]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.on)
			if tc.err != "" {
				require.EqualError(t, err, tc.err)
				assert.Equal(t, Config{}, cfg)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, Config{}, cfg)
		})
	}
}

func TestDecodeBoundedSearchGates(t *testing.T) {
	conditions := []struct {
		key, field, example string
		pick                func(Config) (query string, bound int, scope string, ok bool)
	}{
		{
			key: "skip-if-match", field: "max", example: "is:issue is:open",
			pick: func(c Config) (string, int, string, bool) {
				if c.IfMatch == nil {
					return "", 0, "", false
				}
				return c.IfMatch.Query, c.IfMatch.Max, c.IfMatch.Scope, true
			},
		},
		{
			key: "skip-if-no-match", field: "min", example: "is:pr is:open",
			pick: func(c Config) (string, int, string, bool) {
				if c.IfNoMatch == nil {
					return "", 0, "", false
				}
				return c.IfNoMatch.Query, c.IfNoMatch.Min, c.IfNoMatch.Scope, true
			},
		},
	}

	for _, condition := range conditions {
		t.Run(condition.key, func(t *testing.T) {
			key, field, example := condition.key, condition.field, condition.example
			object := func(bound any) map[string]any {
				return map[string]any{"query": "custom query", field: bound, "scope": "none"}
			}
			otherField := "min"
			if field == "min" {
				otherField = "max"
			}
			tests := []struct {
				name      string
				raw       any
				wantQuery string
				wantBound int
				wantScope string
				err       string
			}{
				{name: "string", raw: "custom query", wantQuery: "custom query", wantBound: 1},
				{name: "empty query", raw: "", wantQuery: "", wantBound: 1},
				{name: "default bound", raw: map[string]any{"query": "custom query"}, wantQuery: "custom query", wantBound: 1},
				{name: "minimum bound", raw: object(1), wantQuery: "custom query", wantBound: 1, wantScope: "none"},
				{name: "int", raw: object(3), wantQuery: "custom query", wantBound: 3, wantScope: "none"},
				{name: "int64", raw: object(int64(4)), wantQuery: "custom query", wantBound: 4, wantScope: "none"},
				{name: "uint64", raw: object(uint64(5)), wantQuery: "custom query", wantBound: 5, wantScope: "none"},
				{name: "float64", raw: object(float64(6)), wantQuery: "custom query", wantBound: 6, wantScope: "none"},
				{name: "fractional float rejected", raw: object(3.9), err: fmt.Sprintf("%s '%s' field must be an integer, got fractional number 3.9. Example: %s: 3", key, field, field)},
				{name: "other bound ignored", raw: map[string]any{"query": "custom query", "max": 7, "min": 8}, wantQuery: "custom query", wantBound: map[string]int{"max": 7, "min": 8}[field]},
				{name: "other bound alone ignored", raw: map[string]any{"query": "custom query", otherField: 9}, wantQuery: "custom query", wantBound: 1},
				{name: "missing query", raw: map[string]any{}, err: fmt.Sprintf("%s object must have a 'query' field. Example:\n  %s:\n    query: %q\n    %s: 3", key, key, example, field)},
				{name: "invalid query", raw: map[string]any{"query": 3}, err: fmt.Sprintf("%s 'query' field must be a string, got int. Example:\n  %s:\n    query: %q", key, key, example)},
				{name: "invalid bound type", raw: object("3"), err: fmt.Sprintf("%s '%s' field must be an integer, got string. Example: %s: 3", key, field, field)},
				{name: "unsupported integer type", raw: object(int32(3)), err: fmt.Sprintf("%s '%s' field must be an integer, got int32. Example: %s: 3", key, field, field)},
				{name: "null bound", raw: object(nil), err: fmt.Sprintf("%s '%s' field must be an integer, got <nil>. Example: %s: 3", key, field, field)},
				{name: "zero bound", raw: object(0), err: fmt.Sprintf("%s '%s' field must be at least 1, got 0. Example:\n  %s:\n    query: %q\n    %s: 3", key, field, key, example, field)},
				{name: "negative bound", raw: object(-2), err: fmt.Sprintf("%s '%s' field must be at least 1, got -2. Example:\n  %s:\n    query: %q\n    %s: 3", key, field, key, example, field)},
				{name: "uint64 overflow rejected", raw: object(^uint64(0)), err: fmt.Sprintf("%s '%s' field integer value %d is out of range. Example: %s: 3", key, field, ^uint64(0), field)},
				{name: "small fractional float rejected", raw: object(0.9), err: fmt.Sprintf("%s '%s' field must be an integer, got fractional number 0.9. Example: %s: 3", key, field, field)},
				{name: "inexact float rejected", raw: object(float64(1 << 54)), err: fmt.Sprintf("%s '%s' field integer value %g is out of range. Example: %s: 3", key, field, float64(1<<54), field)},
				{name: "NaN bound rejected", raw: object(math.NaN()), err: fmt.Sprintf("%s '%s' field must be an integer, got NaN. Example: %s: 3", key, field, field)},
				{name: "invalid scope type", raw: map[string]any{"query": "custom query", "scope": true}, err: key + " 'scope' field must be a string, got bool. Example: scope: none"},
				{name: "invalid scope", raw: map[string]any{"query": "custom query", "scope": "repo"}, err: key + " 'scope' field must be \"none\" or omitted, got \"repo\". Example: scope: none"},
				{name: "invalid condition", raw: true, err: fmt.Sprintf("%s value must be a string or object, got bool. Example:\n  %s: %q\n  %s:\n    query: \"is:pr is:open\"\n    %s: 3", key, key, example, key, field)},
				{name: "null condition", raw: nil, err: fmt.Sprintf("%s value must be a string or object, got <nil>. Example:\n  %s: %q\n  %s:\n    query: \"is:pr is:open\"\n    %s: 3", key, key, example, key, field)},
			}
			for _, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					cfg, err := Decode(map[string]any{key: tc.raw})
					if tc.err != "" {
						require.EqualError(t, err, tc.err)
						assert.Equal(t, Config{}, cfg)
						return
					}
					require.NoError(t, err)
					q, b, s, ok := condition.pick(cfg)
					require.True(t, ok)
					assert.Equal(t, tc.wantQuery, q)
					assert.Equal(t, tc.wantBound, b)
					assert.Equal(t, tc.wantScope, s)
				})
			}
		})
	}
}

func TestDecodeCheckFailing(t *testing.T) {
	tests := []struct {
		name string
		raw  any
		want *CheckFailingConfig
		err  string
	}{
		{name: "bare null", raw: nil, want: &CheckFailingConfig{}},
		{name: "boolean true", raw: true, want: &CheckFailingConfig{}},
		{name: "boolean false rejected", raw: false, err: "skip-if-check-failing: false is not valid; remove the field to disable the check"},
		{
			name: "full object",
			raw: map[string]any{
				"include":       []any{"build", "test"},
				"exclude":       []any{"lint"},
				"branch":        "main",
				"allow-pending": true,
			},
			want: &CheckFailingConfig{
				Include:      []string{"build", "test"},
				Exclude:      []string{"lint"},
				Branch:       "main",
				AllowPending: true,
			},
		},
		{name: "invalid include type", raw: map[string]any{"include": "build"}, err: "skip-if-check-failing 'include' field must be a list of strings. Example:\n  skip-if-check-failing:\n    include:\n      - build\n      - test"},
		{name: "invalid include item", raw: map[string]any{"include": []any{42}}, err: "skip-if-check-failing 'include' list items must be strings, got int. Example:\n  skip-if-check-failing:\n    include:\n      - build"},
		{name: "invalid exclude type", raw: map[string]any{"exclude": "lint"}, err: "skip-if-check-failing 'exclude' field must be a list of strings. Example:\n  skip-if-check-failing:\n    exclude:\n      - lint"},
		{name: "invalid exclude item", raw: map[string]any{"exclude": []any{true}}, err: "skip-if-check-failing 'exclude' list items must be strings, got bool. Example:\n  skip-if-check-failing:\n    exclude:\n      - lint"},
		{name: "invalid branch type", raw: map[string]any{"branch": 123}, err: "skip-if-check-failing 'branch' field must be a string, got int. Example: branch: main"},
		{name: "invalid allow-pending type", raw: map[string]any{"allow-pending": "yes"}, err: "skip-if-check-failing 'allow-pending' field must be a boolean, got string. Example: allow-pending: true"},
		{name: "invalid top-level type", raw: "always", err: "skip-if-check-failing value must be true or an object, got string. Example:\n  skip-if-check-failing:\n  skip-if-check-failing: true\n  skip-if-check-failing:\n    include:\n      - build\n    branch: main\n    allow-pending: true"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(map[string]any{"skip-if-check-failing": tc.raw})
			if tc.err != "" {
				require.EqualError(t, err, tc.err)
				assert.Equal(t, Config{}, cfg)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.IfCheckFailing)
		})
	}
}

func TestDecodeRolesBotsAndAuthorAssociations(t *testing.T) {
	cfg, err := Decode(map[string]any{
		"skip-roles": []any{"admin", "", "write"},
		"skip-bots":  "dependabot[bot]",
		"skip-author-associations": map[string]any{
			"issue_comment":                "contributor",
			"pull_request_review_comment":  []any{"OWNER", "member", "owner", ""},
			"discussion_comment":           []string{"first_timer"},
			"pull_request_review":          "",
			"pull_request_review_threaded": []any{},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"admin", "write"}, cfg.Roles)
	assert.Equal(t, []string{"dependabot[bot]"}, cfg.Bots)
	assert.Equal(t, map[string][]string{
		"issue_comment":               {"CONTRIBUTOR"},
		"pull_request_review_comment": {"OWNER", "MEMBER"},
		"discussion_comment":          {"FIRST_TIMER"},
	}, cfg.AuthorAssociations)
}

func TestDecodeRejectsMalformedSkipFilters(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   map[string]any
		err  string
	}{
		{"roles mixed list", map[string]any{"skip-roles": []any{"admin", 42}}, "on.skip-roles list items must be strings, got int"},
		{"bots boolean", map[string]any{"skip-bots": true}, "on.skip-bots must be a string or list of strings, got bool"},
		{"bots mixed list", map[string]any{"skip-bots": []any{"dependabot[bot]", 42}}, "on.skip-bots list items must be strings, got int"},
		{"associations list", map[string]any{"skip-author-associations": []any{"OWNER"}}, "on.skip-author-associations must be an object, got []interface {}"},
		{"association null", map[string]any{"skip-author-associations": map[string]any{"issues": nil}}, "on.skip-author-associations.issues must be a string or list of strings, got <nil>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Decode(tc.on)
			require.EqualError(t, err, tc.err)
			assert.Equal(t, Config{}, cfg)
		})
	}
}

func TestResolvePrecedenceAndMerging(t *testing.T) {
	t.Run("zero value stays zero", func(t *testing.T) {
		assert.Equal(t, Config{}, Resolve(Config{}, nil, true))
		assert.Equal(t, Config{}, Resolve(Config{}, nil, false))
	})

	t.Run("importSearchGates true applies first import per key when main omits it and unions lists", func(t *testing.T) {
		main := Config{
			Roles: []string{"admin", "write"},
			Bots:  []string{"dependabot[bot]"},
		}
		imports := []Config{
			{
				IfMatch: &MatchConfig{Query: "is:issue label:first", Max: 2},
				Roles:   []string{"write", "maintain"},
				Bots:    []string{"copilot"},
			},
			{
				IfMatch:   &MatchConfig{Query: "is:issue label:second", Max: 5},
				IfNoMatch: &NoMatchConfig{Query: "is:pr is:open", Min: 3, Scope: "none"},
				Roles:     []string{"triage", "admin"},
				Bots:      []string{"dependabot[bot]", "renovate[bot]"},
			},
			{
				IfNoMatch: &NoMatchConfig{Query: "is:pr label:later", Min: 9},
			},
		}

		got := Resolve(main, imports, true)
		assert.Equal(t, &MatchConfig{Query: "is:issue label:first", Max: 2}, got.IfMatch)
		assert.Equal(t, &NoMatchConfig{Query: "is:pr is:open", Min: 3, Scope: "none"}, got.IfNoMatch)
		assert.Equal(t, []string{"admin", "write", "maintain", "triage"}, got.Roles)
		assert.Equal(t, []string{
			"dependabot[bot]",
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
			"renovate[bot]",
		}, got.Bots)
	})

	t.Run("main search gates win over imports independently per key", func(t *testing.T) {
		main := Config{
			IfMatch: &MatchConfig{Query: "is:issue label:main", Max: 4},
		}
		imports := []Config{
			{
				IfMatch:   &MatchConfig{Query: "is:issue label:imported", Max: 1},
				IfNoMatch: &NoMatchConfig{Query: "is:pr label:imported", Min: 2},
			},
		}

		got := Resolve(main, imports, true)
		assert.Equal(t, &MatchConfig{Query: "is:issue label:main", Max: 4}, got.IfMatch)
		assert.Equal(t, &NoMatchConfig{Query: "is:pr label:imported", Min: 2}, got.IfNoMatch)
	})

	t.Run("importSearchGates false ignores imported search gates while unioning roles and bots", func(t *testing.T) {
		imports := []Config{
			{
				IfMatch:   &MatchConfig{Query: "is:issue is:open", Max: 1},
				IfNoMatch: &NoMatchConfig{Query: "is:pr is:open", Min: 1},
				Roles:     []string{"write"},
				Bots:      []string{"copilot"},
			},
			{
				Roles: []string{"write", "admin"},
				Bots:  []string{"renovate[bot]"},
			},
		}

		got := Resolve(Config{}, imports, false)
		assert.Nil(t, got.IfMatch)
		assert.Nil(t, got.IfNoMatch)
		assert.Equal(t, []string{"write", "admin"}, got.Roles)
		assert.Equal(t, []string{
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
			"renovate[bot]",
		}, got.Bots)
	})

	t.Run("skip-if-check-failing and skip-author-associations are never imported", func(t *testing.T) {
		imports := []Config{
			{
				IfCheckFailing:     &CheckFailingConfig{Include: []string{"build"}, Branch: "main"},
				AuthorAssociations: map[string][]string{"issues": {"OWNER"}},
			},
		}

		got := Resolve(Config{}, imports, true)
		assert.Nil(t, got.IfCheckFailing)
		assert.Nil(t, got.AuthorAssociations)

		main := Config{
			IfCheckFailing:     &CheckFailingConfig{Branch: "release"},
			AuthorAssociations: map[string][]string{"issue_comment": {"MEMBER"}},
		}
		gotWithMain := Resolve(main, imports, true)
		assert.Equal(t, main.IfCheckFailing, gotWithMain.IfCheckFailing)
		assert.Equal(t, main.AuthorAssociations, gotWithMain.AuthorAssociations)
	})
}
