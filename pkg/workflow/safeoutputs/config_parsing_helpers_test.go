//go:build !integration

package safeoutputs

import (
	"maps"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

func TestParseIssuesConfigWithHelpers(t *testing.T) {
	outputMap := map[string]any{
		"create-issue": map[string]any{
			"title-prefix": "[bot] ",
			"labels":       []any{"automation", "ai-generated"},
			"target-repo":  "owner/repo",
		},
	}

	result := new(safeOutputDecoder).parseCreateIssuesConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.TitlePrefix != "[bot] " {
		t.Errorf("expected title-prefix '[bot] ', got %q", result.TitlePrefix)
	}

	if len(result.Labels) != 2 {
		t.Errorf("expected 2 labels, got %d", len(result.Labels))
	}

	if result.TargetRepoSlug != "owner/repo" {
		t.Errorf("expected target-repo 'owner/repo', got %q", result.TargetRepoSlug)
	}
}

func TestParsePullRequestsConfigWithHelpers(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request": map[string]any{
			"title-prefix":    "[auto] ",
			"labels":          []any{"automated", "needs-review"},
			"fallback-labels": []any{"failure", "automated"},
			"target-repo":     "org/project",
		},
	}

	result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.TitlePrefix != "[auto] " {
		t.Errorf("expected title-prefix '[auto] ', got %q", result.TitlePrefix)
	}

	if len(result.Labels) != 2 {
		t.Errorf("expected 2 labels, got %d", len(result.Labels))
	}

	if len(result.FallbackLabels) != 2 {
		t.Errorf("expected 2 fallback labels, got %d", len(result.FallbackLabels))
	}

	if result.TargetRepoSlug != "org/project" {
		t.Errorf("expected target-repo 'org/project', got %q", result.TargetRepoSlug)
	}
}

func TestParseIssuesConfigWithSingleStringAssignee(t *testing.T) {
	outputMap := map[string]any{
		"create-issue": map[string]any{
			"assignees": "single-assignee",
		},
	}

	result := new(safeOutputDecoder).parseCreateIssuesConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if len(result.Assignees) != 1 {
		t.Fatalf("expected 1 assignee, got %d", len(result.Assignees))
	}
	if result.Assignees[0] != "single-assignee" {
		t.Errorf("expected assignee 'single-assignee', got %q", result.Assignees[0])
	}
}

func TestParsePullRequestsConfigWithSingleStringReviewerAndTeamReviewer(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request": map[string]any{
			"reviewers":      "single-reviewer",
			"team-reviewers": "single-team",
		},
	}

	result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if len(result.Reviewers) != 1 {
		t.Fatalf("expected 1 reviewer, got %d", len(result.Reviewers))
	}
	if result.Reviewers[0] != "single-reviewer" {
		t.Errorf("expected reviewer 'single-reviewer', got %q", result.Reviewers[0])
	}

	if len(result.TeamReviewers) != 1 {
		t.Fatalf("expected 1 team reviewer, got %d", len(result.TeamReviewers))
	}
	if result.TeamReviewers[0] != "single-team" {
		t.Errorf("expected team reviewer 'single-team', got %q", result.TeamReviewers[0])
	}
}

func TestParsePullRequestsConfigWithSingleStringAssignee(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request": map[string]any{
			"assignees": "single-assignee",
		},
	}

	result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if len(result.Assignees) != 1 {
		t.Fatalf("expected 1 assignee, got %d", len(result.Assignees))
	}
	if result.Assignees[0] != "single-assignee" {
		t.Errorf("expected assignee 'single-assignee', got %q", result.Assignees[0])
	}
}

func TestParsePullRequestsConfigExpires(t *testing.T) {
	tests := []struct {
		name          string
		expiresInput  any
		expectedHours int
	}{
		{
			name:          "integer days converted to hours",
			expiresInput:  14,
			expectedHours: 14 * 24,
		},
		{
			name:          "string duration converted to hours",
			expiresInput:  "7d",
			expectedHours: 7 * 24,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			outputMap := map[string]any{
				"create-pull-request": map[string]any{
					"expires": tt.expiresInput,
				},
			}

			result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
			if result == nil {
				t.Fatal("expected non-nil result")
			}

			if result.Expires != tt.expectedHours {
				t.Errorf("expected expires %d hours, got %d", tt.expectedHours, result.Expires)
			}
		})
	}
}

func TestParseDiscussionsConfigWithHelpers(t *testing.T) {
	outputMap := map[string]any{
		"create-discussion": map[string]any{
			"title-prefix": "[analysis] ",
			"target-repo":  "team/discussions",
		},
	}

	result := new(safeOutputDecoder).parseCreateDiscussionsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.TitlePrefix != "[analysis] " {
		t.Errorf("expected title-prefix '[analysis] ', got %q", result.TitlePrefix)
	}

	if result.TargetRepoSlug != "team/discussions" {
		t.Errorf("expected target-repo 'team/discussions', got %q", result.TargetRepoSlug)
	}
}

func TestParseCommentsConfigWithHelpers(t *testing.T) {
	outputMap := map[string]any{
		"add-comment": map[string]any{
			"target-repo": "upstream/project",
		},
	}

	result := new(safeOutputDecoder).parseCommentsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.TargetRepoSlug != "upstream/project" {
		t.Errorf("expected target-repo 'upstream/project', got %q", result.TargetRepoSlug)
	}
}

func TestParsePRReviewCommentsConfigWithHelpers(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request-review-comment": map[string]any{
			"target-repo": "company/codebase",
		},
	}

	result := new(safeOutputDecoder).parsePullRequestReviewCommentsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.TargetRepoSlug != "company/codebase" {
		t.Errorf("expected target-repo 'company/codebase', got %q", result.TargetRepoSlug)
	}
}

func TestParseIssuesConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"create-issue": map[string]any{
			"target-repo": "*",
		},
	}

	result := new(safeOutputDecoder).parseCreateIssuesConfig(outputMap)
	if result == nil {
		t.Errorf("expected non-nil config for wildcard target-repo, got nil")
	} else if result.TargetRepoSlug != "*" {
		t.Errorf("expected TargetRepoSlug to be \"*\", got %q", result.TargetRepoSlug)
	}
}

func TestParsePullRequestsConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request": map[string]any{
			"target-repo": "*",
		},
	}

	result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
	if result == nil {
		t.Errorf("expected non-nil config for wildcard target-repo, got nil")
	} else if result.TargetRepoSlug != "*" {
		t.Errorf("expected TargetRepoSlug to be \"*\", got %q", result.TargetRepoSlug)
	}
}

func TestParseDiscussionsConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"create-discussion": map[string]any{
			"target-repo": "*",
			"category":    "General",
		},
	}

	result := new(safeOutputDecoder).parseCreateDiscussionsConfig(outputMap)
	if result == nil {
		t.Errorf("expected non-nil config for wildcard target-repo, got nil")
	} else if result.TargetRepoSlug != "*" {
		t.Errorf("expected TargetRepoSlug to be \"*\", got %q", result.TargetRepoSlug)
	}
}

func TestParseCommentsConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"add-comment": map[string]any{
			"target-repo": "*",
		},
	}

	result := new(safeOutputDecoder).parseCommentsConfig(outputMap)
	if result == nil {
		t.Errorf("expected non-nil config for wildcard target-repo, got nil")
	} else if result.TargetRepoSlug != "*" {
		t.Errorf("expected TargetRepoSlug to be \"*\", got %q", result.TargetRepoSlug)
	}
}

func TestParsePRReviewCommentsConfigWithWildcardTargetRepo(t *testing.T) {
	outputMap := map[string]any{
		"create-pull-request-review-comment": map[string]any{
			"target-repo": "*",
		},
	}

	result := new(safeOutputDecoder).parsePullRequestReviewCommentsConfig(outputMap)
	if result != nil {
		t.Errorf("expected nil for wildcard target-repo, got %+v", result)
	}
}

func TestParseTargetRepoWithValidation(t *testing.T) {
	tests := []struct {
		name          string
		input         map[string]any
		expectedSlug  string
		expectedError bool
	}{
		{
			name: "valid target-repo",
			input: map[string]any{
				"target-repo": "owner/repo",
			},
			expectedSlug:  "owner/repo",
			expectedError: false,
		},
		{
			name: "empty target-repo",
			input: map[string]any{
				"target-repo": "",
			},
			expectedSlug:  "",
			expectedError: false,
		},
		{
			name:          "missing target-repo",
			input:         map[string]any{},
			expectedSlug:  "",
			expectedError: false,
		},
		{
			name: "wildcard target-repo (invalid)",
			input: map[string]any{
				"target-repo": "*",
			},
			expectedSlug:  "",
			expectedError: true,
		},
		{
			name: "target-repo with special characters",
			input: map[string]any{
				"target-repo": "github-next/gh-aw",
			},
			expectedSlug:  "github-next/gh-aw",
			expectedError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slug, isInvalid := parseTargetRepoWithValidation(tt.input)
			if slug != tt.expectedSlug {
				t.Errorf("expected slug %q, got %q", tt.expectedSlug, slug)
			}
			if isInvalid != tt.expectedError {
				t.Errorf("expected error %v, got %v", tt.expectedError, isInvalid)
			}
		})
	}
}

func TestPreprocessExpiresField(t *testing.T) {
	tests := []struct {
		name             string
		input            map[string]any
		expectedDisabled bool
		expectedValue    int
	}{
		{
			name: "valid integer days - converted to hours",
			input: map[string]any{
				"expires": 7,
			},
			expectedDisabled: false,
			expectedValue:    168, // 7 days * 24 hours
		},
		{
			name: "valid string format - 48h",
			input: map[string]any{
				"expires": "48h",
			},
			expectedDisabled: false,
			expectedValue:    48,
		},
		{
			name: "valid string format - 7d",
			input: map[string]any{
				"expires": "7d",
			},
			expectedDisabled: false,
			expectedValue:    168,
		},
		{
			name: "explicitly disabled with false",
			input: map[string]any{
				"expires": false,
			},
			expectedDisabled: true,
			expectedValue:    0,
		},
		{
			name: "invalid - true boolean",
			input: map[string]any{
				"expires": true,
			},
			expectedDisabled: false,
			expectedValue:    0,
		},
		{
			name: "invalid - 1 hour (below minimum)",
			input: map[string]any{
				"expires": "1h",
			},
			expectedDisabled: false,
			expectedValue:    0,
		},
		{
			name: "valid - 2 hours (at minimum)",
			input: map[string]any{
				"expires": "2h",
			},
			expectedDisabled: false,
			expectedValue:    2,
		},
		{
			name:             "no expires field",
			input:            map[string]any{},
			expectedDisabled: false,
			expectedValue:    0, // configData["expires"] not set when field missing
		},
		{
			name: "invalid string format",
			input: map[string]any{
				"expires": "invalid",
			},
			expectedDisabled: false,
			expectedValue:    0,
		},
		{
			name:             "nil configData",
			input:            nil,
			expectedDisabled: false,
			expectedValue:    0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Make a copy of input to check modification
			var configData map[string]any
			if tt.input != nil {
				configData = make(map[string]any)
				maps.Copy(configData, tt.input)
			}

			disabled := preprocessExpiresField(configData, nil)

			if disabled != tt.expectedDisabled {
				t.Errorf("expected disabled=%v, got %v", tt.expectedDisabled, disabled)
			}

			// Check that configData["expires"] was updated (if configData is not nil)
			if configData != nil && tt.input != nil {
				if _, exists := tt.input["expires"]; exists {
					expiresValue, ok := configData["expires"].(int)
					if !ok && configData["expires"] != nil {
						t.Errorf("expected expires to be int, got %T", configData["expires"])
					}
					if expiresValue != tt.expectedValue {
						t.Errorf("expected configData[\"expires\"]=%d, got %d", tt.expectedValue, expiresValue)
					}
				}
			}
		})
	}
}

func TestUnmarshalConfig(t *testing.T) {
	tests := []struct {
		name        string
		inputMap    map[string]any
		key         string
		expectError bool
		validate    func(*testing.T, *model.CreateIssuesConfig)
	}{
		{
			name: "valid config with all fields",
			inputMap: map[string]any{
				"create-issue": map[string]any{
					"title-prefix":   "[bot] ",
					"labels":         []any{"bug", "enhancement"},
					"allowed-labels": []any{"bug", "feature"},
					"assignees":      []any{"user1", "user2"},
					"target-repo":    "owner/repo",
					"allowed-repos":  []any{"owner/repo1", "owner/repo2"},
					"expires":        7,
					"max":            5,
					"github-token":   "${{ secrets.TOKEN }}",
				},
			},
			key:         "create-issue",
			expectError: false,
			validate: func(t *testing.T, config *model.CreateIssuesConfig) {
				if config.TitlePrefix != "[bot] " {
					t.Errorf("expected title-prefix '[bot] ', got %q", config.TitlePrefix)
				}
				if len(config.Labels) != 2 || config.Labels[0] != "bug" || config.Labels[1] != "enhancement" {
					t.Errorf("expected labels [bug, enhancement], got %v", config.Labels)
				}
				if len(config.AllowedLabels) != 2 {
					t.Errorf("expected 2 allowed-labels, got %d", len(config.AllowedLabels))
				}
				if len(config.Assignees) != 2 {
					t.Errorf("expected 2 assignees, got %d", len(config.Assignees))
				}
				if config.TargetRepoSlug != "owner/repo" {
					t.Errorf("expected target-repo 'owner/repo', got %q", config.TargetRepoSlug)
				}
				if len(config.AllowedRepos) != 2 {
					t.Errorf("expected 2 allowed-repos, got %d", len(config.AllowedRepos))
				}
				if config.Expires != 7 {
					t.Errorf("expected expires 7, got %d", config.Expires)
				}
				if TemplatableIntValue(config.Max) != 5 {
					t.Errorf("expected max 5, got %v", config.Max)
				}
				if config.GitHubToken != "${{ secrets.TOKEN }}" {
					t.Errorf("expected github-token, got %q", config.GitHubToken)
				}
			},
		},
		{
			name: "empty config (nil value)",
			inputMap: map[string]any{
				"create-issue": nil,
			},
			key:         "create-issue",
			expectError: false,
			validate: func(t *testing.T, config *model.CreateIssuesConfig) {
				// All fields should be zero values
				if config.TitlePrefix != "" {
					t.Errorf("expected empty title-prefix, got %q", config.TitlePrefix)
				}
				if len(config.Labels) != 0 {
					t.Errorf("expected no labels, got %v", config.Labels)
				}
			},
		},
		{
			name: "partial config",
			inputMap: map[string]any{
				"create-issue": map[string]any{
					"title-prefix": "[auto] ",
					"max":          3,
				},
			},
			key:         "create-issue",
			expectError: false,
			validate: func(t *testing.T, config *model.CreateIssuesConfig) {
				if config.TitlePrefix != "[auto] " {
					t.Errorf("expected title-prefix '[auto] ', got %q", config.TitlePrefix)
				}
				if TemplatableIntValue(config.Max) != 3 {
					t.Errorf("expected max 3, got %v", config.Max)
				}
				// Other fields should be zero values
				if len(config.Labels) != 0 {
					t.Errorf("expected no labels, got %v", config.Labels)
				}
			},
		},
		{
			name: "missing key",
			inputMap: map[string]any{
				"other-key": map[string]any{},
			},
			key:         "create-issue",
			expectError: true,
		},
		{
			name: "empty map",
			inputMap: map[string]any{
				"create-issue": map[string]any{},
			},
			key:         "create-issue",
			expectError: false,
			validate: func(t *testing.T, config *model.CreateIssuesConfig) {
				// All fields should be zero values
				if TemplatableIntValue(config.Max) != 0 {
					t.Errorf("expected max 0, got %v", config.Max)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var config model.CreateIssuesConfig
			err := unmarshalConfig(tt.inputMap, tt.key, &config, nil)

			if tt.expectError {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}

			if tt.validate != nil {
				tt.validate(t, &config)
			}
		})
	}
}

// TestPreprocessStringArrayFieldAsTemplatable verifies that the expression-aware
// preprocessor wraps expression strings and rejects non-expression strings.
func TestPreprocessStringArrayFieldAsTemplatable(t *testing.T) {
	tests := []struct {
		name            string
		configData      map[string]any
		fieldName       string
		wantErr         bool
		wantErrContains []string // substrings the error message must contain
		wantWrapped     bool     // true when the value should be wrapped in []string{expr}
	}{
		{
			name:        "nil configData is a no-op",
			configData:  nil,
			fieldName:   "labels",
			wantErr:     false,
			wantWrapped: false,
		},
		{
			name:        "missing field is a no-op",
			configData:  map[string]any{},
			fieldName:   "labels",
			wantErr:     false,
			wantWrapped: false,
		},
		{
			name: "array value is left unchanged",
			configData: map[string]any{
				"labels": []string{"bug"},
			},
			fieldName:   "labels",
			wantErr:     false,
			wantWrapped: false,
		},
		{
			name: "expression string is wrapped",
			configData: map[string]any{
				"labels": "${{ inputs.labels }}",
			},
			fieldName:   "labels",
			wantErr:     false,
			wantWrapped: true,
		},
		{
			name: "non-expression string returns error with actionable message",
			configData: map[string]any{
				"labels": "automation",
			},
			fieldName:       "labels",
			wantErr:         true,
			wantErrContains: []string{"labels", "array", "expression"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := preprocessStringArrayFieldAsTemplatable(tt.configData, tt.fieldName, nil)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
					return
				}
				for _, substr := range tt.wantErrContains {
					if !strings.Contains(err.Error(), substr) {
						t.Errorf("error message %q does not contain expected substring %q", err.Error(), substr)
					}
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			if tt.wantWrapped {
				val, exists := tt.configData[tt.fieldName]
				if !exists {
					t.Errorf("field %q disappeared from configData", tt.fieldName)
					return
				}
				wrapped, ok := val.([]string)
				if !ok {
					t.Errorf("expected []string, got %T: %v", val, val)
					return
				}
				if len(wrapped) != 1 {
					t.Errorf("expected single-element slice, got len=%d: %v", len(wrapped), wrapped)
					return
				}
				if !conditions.IsExpression(wrapped[0]) {
					t.Errorf("expected expression in wrapped slice, got %q", wrapped[0])
				}
			}
		})
	}
}

// TestAddTemplatableStringSliceBuilder verifies the handler config builder method.
func TestAddTemplatableStringSliceBuilder(t *testing.T) {
	tests := []struct {
		name        string
		value       []string
		wantKey     bool
		wantAsArray bool   // true if stored as []string; false if stored as string
		wantValue   string // expected string when stored as expression
	}{
		{
			name:    "nil slice omits key",
			value:   nil,
			wantKey: false,
		},
		{
			name:    "empty slice omits key",
			value:   []string{},
			wantKey: false,
		},
		{
			name:        "literal slice stored as array",
			value:       []string{"bug", "enhancement"},
			wantKey:     true,
			wantAsArray: true,
		},
		{
			name:        "expression single-element stored as string",
			value:       []string{"${{ inputs.labels }}"},
			wantKey:     true,
			wantAsArray: false,
			wantValue:   "${{ inputs.labels }}",
		},
		{
			name:        "multi-element slice with expression-like string stored as array",
			value:       []string{"${{ inputs.labels }}", "bug"},
			wantKey:     true,
			wantAsArray: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewHandlerConfigBuilder()
			b.AddTemplatableStringSlice("field", tt.value)
			cfg := b.Build()

			if !tt.wantKey {
				if _, exists := cfg["field"]; exists {
					t.Errorf("expected key to be absent, but it was present: %v", cfg["field"])
				}
				return
			}

			val, exists := cfg["field"]
			if !exists {
				t.Error("expected key to be present, but it was absent")
				return
			}

			if tt.wantAsArray {
				arr, ok := val.([]string)
				if !ok {
					t.Errorf("expected []string, got %T: %v", val, val)
					return
				}
				if len(arr) != len(tt.value) {
					t.Errorf("array length mismatch: expected %d, got %d", len(tt.value), len(arr))
				}
			} else {
				s, ok := val.(string)
				if !ok {
					t.Errorf("expected string (expression), got %T: %v", val, val)
					return
				}
				if s != tt.wantValue {
					t.Errorf("expression value: expected %q, got %q", tt.wantValue, s)
				}
			}
		})
	}
}

// TestParsePullRequestsConfigExpressionFields verifies that create-pull-request
// accepts GitHub Actions expression strings for labels, reviewers,
// team-reviewers, assignees, allowed-repos, allowed-base-branches, and
// allowed-branches.
func TestParsePullRequestsConfigExpressionFields(t *testing.T) {
	tests := []struct {
		name     string
		field    string
		expr     string
		getField func(*model.CreatePullRequestsConfig) []string
	}{
		{
			name:     "labels as expression",
			field:    "labels",
			expr:     "${{ inputs.labels }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.Labels },
		},
		{
			name:     "reviewers as expression",
			field:    "reviewers",
			expr:     "${{ github.event.pull_request.user.login }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.Reviewers },
		},
		{
			name:     "team-reviewers as expression",
			field:    "team-reviewers",
			expr:     "${{ inputs['review-team'] }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.TeamReviewers },
		},
		{
			name:     "assignees as expression",
			field:    "assignees",
			expr:     "${{ github.event.pull_request.user.login }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.Assignees },
		},
		{
			name:     "allowed-repos as expression",
			field:    "allowed-repos",
			expr:     "${{ inputs['allowed-repos'] }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.AllowedRepos },
		},
		{
			name:     "allowed-base-branches as expression",
			field:    "allowed-base-branches",
			expr:     "${{ inputs['allowed-base-branches'] }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.AllowedBaseBranches },
		},
		{
			name:     "allowed-branches as expression",
			field:    "allowed-branches",
			expr:     "${{ inputs['allowed-branches'] }}",
			getField: func(c *model.CreatePullRequestsConfig) []string { return c.AllowedBranches },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			outputMap := map[string]any{
				"create-pull-request": map[string]any{
					tt.field: tt.expr,
				},
			}

			result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
			if result == nil {
				t.Fatal("expected non-nil result")
			}

			got := tt.getField(result)
			if len(got) != 1 {
				t.Fatalf("expected single-element slice, got %v", got)
			}
			if got[0] != tt.expr {
				t.Errorf("expected expression %q, got %q", tt.expr, got[0])
			}
		})
	}
}

// TestParseAddCommentConfigExpressionFields verifies that add-comment accepts a
// GitHub Actions expression string for allowed-repos.
func TestParseAddCommentConfigExpressionFields(t *testing.T) {
	expr := "${{ inputs['allowed-repos'] }}"
	outputMap := map[string]any{
		"add-comment": map[string]any{
			"allowed-repos": expr,
		},
	}

	result := new(safeOutputDecoder).parseCommentsConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if len(result.AllowedRepos) != 1 {
		t.Fatalf("expected single-element AllowedRepos, got %v", result.AllowedRepos)
	}
	if result.AllowedRepos[0] != expr {
		t.Errorf("expected expression %q, got %q", expr, result.AllowedRepos[0])
	}
}

// TestParsePushToPullRequestBranchExpressionFields verifies that
// push-to-pull-request-branch accepts GitHub Actions expression strings for
// required-labels and allowed-repos.
func TestParsePushToPullRequestBranchExpressionFields(t *testing.T) {
	tests := []struct {
		name     string
		field    string
		expr     string
		getField func(*model.PushToPullRequestBranchConfig) []string
	}{
		{
			name:     "required-labels as expression",
			field:    "required-labels",
			expr:     "${{ inputs['required-labels'] }}",
			getField: func(c *model.PushToPullRequestBranchConfig) []string { return c.RequiredLabels },
		},
		{
			name:     "allowed-repos as expression",
			field:    "allowed-repos",
			expr:     "${{ inputs['allowed-repos'] }}",
			getField: func(c *model.PushToPullRequestBranchConfig) []string { return c.AllowedRepos },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {

			outputMap := map[string]any{
				"push-to-pull-request-branch": map[string]any{
					tt.field: tt.expr,
				},
			}

			result := new(safeOutputDecoder).parsePushToPullRequestBranchConfig(outputMap)
			if result == nil {
				t.Fatal("expected non-nil result")
			}

			got := tt.getField(result)
			if len(got) != 1 {
				t.Fatalf("expected single-element slice, got %v", got)
			}
			if got[0] != tt.expr {
				t.Errorf("expected expression %q, got %q", tt.expr, got[0])
			}
		})
	}
}

func TestParsePushToPullRequestBranchMaxPatchSize(t *testing.T) {
	outputMap := map[string]any{
		"push-to-pull-request-branch": map[string]any{
			"max-patch-size": 2048,
		},
	}

	result := new(safeOutputDecoder).parsePushToPullRequestBranchConfig(outputMap)
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if result.MaxPatchSize != 2048 {
		t.Fatalf("expected MaxPatchSize=2048, got %d", result.MaxPatchSize)
	}
}

// TestHandlerConfigExpressionFields verifies that the handler config builder
// emits expression strings as JSON strings (not arrays) when a single-element
// expression slice is provided.
func TestHandlerConfigExpressionFields(t *testing.T) {
	tests := []struct {
		name      string
		safeOuts  *model.SafeOutputsConfig
		handler   string
		configKey string
		wantValue string // expected string in config; empty means wantArray=true
		wantArray bool
	}{
		{
			name: "create_pull_request labels expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					Labels: []string{"${{ inputs.labels }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "labels",
			wantValue: "${{ inputs.labels }}",
		},
		{
			name: "create_pull_request labels literal stored as array",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					Labels: []string{"bug", "enhancement"},
				},
			},
			handler:   "create_pull_request",
			configKey: "labels",
			wantArray: true,
		},
		{
			name: "create_pull_request reviewers expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					Reviewers: []string{"${{ github.event.pull_request.user.login }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "reviewers",
			wantValue: "${{ github.event.pull_request.user.login }}",
		},
		{
			name: "create_pull_request team_reviewers expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					TeamReviewers: []string{"${{ inputs['review-team'] }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "team_reviewers",
			wantValue: "${{ inputs['review-team'] }}",
		},
		{
			name: "create_pull_request assignees expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					Assignees: []string{"${{ github.event.pull_request.user.login }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "assignees",
			wantValue: "${{ github.event.pull_request.user.login }}",
		},
		{
			name: "create_pull_request allowed_repos expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					AllowedRepos: []string{"${{ inputs['allowed-repos'] }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "allowed_repos",
			wantValue: "${{ inputs['allowed-repos'] }}",
		},
		{
			name: "create_pull_request allowed_base_branches expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					AllowedBaseBranches: []string{"${{ inputs['allowed-base-branches'] }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "allowed_base_branches",
			wantValue: "${{ inputs['allowed-base-branches'] }}",
		},
		{
			name: "create_pull_request allowed_branches expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				CreatePullRequests: &model.CreatePullRequestsConfig{
					AllowedBranches: []string{"${{ inputs['allowed-branches'] }}"},
				},
			},
			handler:   "create_pull_request",
			configKey: "allowed_branches",
			wantValue: "${{ inputs['allowed-branches'] }}",
		},
		{
			name: "add_comment allowed_repos expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				AddComments: &model.AddCommentsConfig{
					AllowedRepos: []string{"${{ inputs['allowed-repos'] }}"},
				},
			},
			handler:   "add_comment",
			configKey: "allowed_repos",
			wantValue: "${{ inputs['allowed-repos'] }}",
		},
		{
			name: "push_to_pull_request_branch required_labels expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				PushToPullRequestBranch: &model.PushToPullRequestBranchConfig{
					RequiredLabels: []string{"${{ inputs['required-labels'] }}"},
				},
			},
			handler:   "push_to_pull_request_branch",
			configKey: "required_labels",
			wantValue: "${{ inputs['required-labels'] }}",
		},
		{
			name: "push_to_pull_request_branch allowed_repos expression stored as string",
			safeOuts: &model.SafeOutputsConfig{
				PushToPullRequestBranch: &model.PushToPullRequestBranchConfig{
					AllowedRepos: []string{"${{ inputs['allowed-repos'] }}"},
				},
			},
			handler:   "push_to_pull_request_branch",
			configKey: "allowed_repos",
			wantValue: "${{ inputs['allowed-repos'] }}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder := runtimeSafeOutputBuilder(tt.handler)
			if builder == nil {
				t.Fatalf("handler %q not found in registry", tt.handler)
			}

			cfg := builder(tt.safeOuts)
			if cfg == nil {
				t.Fatal("handler returned nil config")
			}

			val, exists := cfg[tt.configKey]
			if !exists {
				t.Fatalf("key %q not found in handler config; config: %v", tt.configKey, cfg)
			}

			if tt.wantArray {
				_, ok := val.([]string)
				if !ok {
					t.Errorf("expected []string, got %T: %v", val, val)
				}
			} else {
				s, ok := val.(string)
				if !ok {
					t.Errorf("expected string (expression), got %T: %v", val, val)
					return
				}
				if s != tt.wantValue {
					t.Errorf("expected %q, got %q", tt.wantValue, s)
				}
			}
		})
	}
}

// TestExpressionFieldsRejectedForInvalidStrings verifies that non-expression bare strings
// are rejected (return nil / return error) rather than silently accepted.
func TestExpressionFieldsRejectedForInvalidStrings(t *testing.T) {
	// create-pull-request: non-expression bare string returns nil config

	for _, field := range []string{"labels", "allowed-repos", "allowed-base-branches", "allowed-branches"} {
		t.Run("create-pull-request/"+field+"/non-expression", func(t *testing.T) {
			outputMap := map[string]any{
				"create-pull-request": map[string]any{
					field: "not-an-expression",
				},
			}
			result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
			// Must return nil (invalid input is rejected)
			if result != nil {
				t.Errorf("expected nil result for invalid bare string in %q, got %+v", field, result)
			}
		})
	}

	// add-comment: non-expression bare string returns nil config
	t.Run("add-comment/allowed-repos/non-expression", func(t *testing.T) {
		outputMap := map[string]any{
			"add-comment": map[string]any{
				"allowed-repos": "not-an-expression",
			},
		}
		result := new(safeOutputDecoder).parseCommentsConfig(outputMap)
		if result != nil {
			t.Errorf("expected nil result for invalid bare string in allowed-repos, got %+v", result)
		}
	})
}

// TestAllListEncodingForms verifies all supported list encodings for the templatable
// string-array safe-output fields, covering both compile-time (literal arrays) and
// runtime (expression strings) forms.
//
// Compile-time forms (supported by the Go parser):
//   - Literal array with multiple items
//   - Literal array with a single item
//   - Empty literal array (→ omitted from handler config)
//   - GitHub Actions expression string (bracket notation required for names with hyphens)
//
// Runtime forms (resolved by GitHub Actions before config.json is written, then parsed
// by JS handlers using comma-splitting):
//   - The expression resolves to a comma-separated string: "bug,enhancement"
//   - The expression resolves to a single value: "bug"
//   - The expression resolves to a value with spaces: "bug, enhancement"
//
// This test covers the Go compile-time pipeline only.  The JS runtime forms are
// covered by the existing JS handler tests (parseAllowedRepos, parseStringListConfig,
// parseAllowedBaseBranches).
func TestAllListEncodingForms(t *testing.T) {
	type listFieldCase struct {
		value     any      // raw value as it would appear in the config map
		wantSlice []string // expected []string in the parsed config struct; nil = field absent
	}

	// Helper: run a single field case through parseCreatePullRequestsConfig.labels and
	// verify the Labels field.
	runPRLabelsCase := func(t *testing.T, tc listFieldCase) {
		t.Helper()

		outputMap := map[string]any{
			"create-pull-request": map[string]any{
				"labels": tc.value,
			},
		}
		result := new(safeOutputDecoder).parseCreatePullRequestsConfig(outputMap)
		if tc.wantSlice == nil {
			// Invalid input — parser should reject (nil config)
			if result != nil && len(result.Labels) > 0 {
				t.Errorf("expected empty/absent Labels, got %v", result.Labels)
			}
			return
		}
		if result == nil {
			t.Fatal("expected non-nil config")
		}
		if len(result.Labels) != len(tc.wantSlice) {
			t.Fatalf("Labels length: expected %d, got %d (%v)", len(tc.wantSlice), len(result.Labels), result.Labels)
		}
		for i, v := range tc.wantSlice {
			if result.Labels[i] != v {
				t.Errorf("Labels[%d]: expected %q, got %q", i, v, result.Labels[i])
			}
		}
	}

	// Helper: run a case through the handler builder and check the JSON output.
	runHandlerLabelsCase := func(t *testing.T, tc listFieldCase, wantKey bool, wantArray bool, wantExprValue string) {
		t.Helper()
		labels, ok := tc.value.([]string)
		if !ok {
			t.Skip("handler test requires []string input")
		}
		builder := runtimeSafeOutputBuilder("create_pull_request")
		if builder == nil {
			t.Fatal("create_pull_request handler not found")
		}
		cfg := builder(&model.SafeOutputsConfig{
			CreatePullRequests: &model.CreatePullRequestsConfig{Labels: labels},
		})
		if cfg == nil {
			t.Fatal("handler returned nil config")
		}
		val, exists := cfg["labels"]
		if !wantKey {
			if exists {
				t.Errorf("expected 'labels' key absent, got %v", val)
			}
			return
		}
		if !exists {
			t.Errorf("expected 'labels' key present, but absent")
			return
		}
		if wantArray {
			if _, ok := val.([]string); !ok {
				t.Errorf("expected []string, got %T: %v", val, val)
			}
		} else {
			s, ok := val.(string)
			if !ok {
				t.Errorf("expected string (expression), got %T: %v", val, val)
				return
			}
			if s != wantExprValue {
				t.Errorf("expected expression %q, got %q", wantExprValue, s)
			}
		}
	}

	t.Run("parser/literal_multi_item_array", func(t *testing.T) {
		runPRLabelsCase(t, listFieldCase{
			value:     []any{"bug", "enhancement"},
			wantSlice: []string{"bug", "enhancement"},
		})
	})

	t.Run("parser/literal_single_item_array", func(t *testing.T) {
		runPRLabelsCase(t, listFieldCase{
			value:     []any{"automation"},
			wantSlice: []string{"automation"},
		})
	})

	t.Run("parser/literal_empty_array", func(t *testing.T) {
		runPRLabelsCase(t, listFieldCase{
			value:     []any{},
			wantSlice: []string{},
		})
	})

	t.Run("parser/expression_with_bracket_notation", func(t *testing.T) {
		expr := "${{ inputs['required-labels'] }}"
		runPRLabelsCase(t, listFieldCase{
			value:     expr,
			wantSlice: []string{expr},
		})
	})

	t.Run("parser/expression_vars_reference", func(t *testing.T) {
		expr := "${{ vars.PR_LABELS }}"
		runPRLabelsCase(t, listFieldCase{
			value:     expr,
			wantSlice: []string{expr},
		})
	})

	t.Run("parser/expression_with_fallback_operator", func(t *testing.T) {
		expr := "${{ inputs.labels || 'automation' }}"
		runPRLabelsCase(t, listFieldCase{
			value:     expr,
			wantSlice: []string{expr},
		})
	})

	t.Run("parser/expression_env_reference", func(t *testing.T) {
		expr := "${{ env.DEFAULT_LABELS }}"
		runPRLabelsCase(t, listFieldCase{
			value:     expr,
			wantSlice: []string{expr},
		})
	})

	// Handler builder forms — verify JSON config output.
	t.Run("builder/multi_item_array_stored_as_array", func(t *testing.T) {
		runHandlerLabelsCase(t, listFieldCase{value: []string{"bug", "enhancement"}}, true, true, "")
	})

	t.Run("builder/single_item_literal_stored_as_array", func(t *testing.T) {
		runHandlerLabelsCase(t, listFieldCase{value: []string{"automation"}}, true, true, "")
	})

	t.Run("builder/empty_array_omits_key", func(t *testing.T) {
		runHandlerLabelsCase(t, listFieldCase{value: []string{}}, false, false, "")
	})

	t.Run("builder/expression_string_stored_as_string", func(t *testing.T) {
		expr := "${{ inputs['required-labels'] }}"
		runHandlerLabelsCase(t, listFieldCase{value: []string{expr}}, true, false, expr)
	})

	t.Run("builder/vars_expression_stored_as_string", func(t *testing.T) {
		expr := "${{ vars.PR_LABELS }}"
		runHandlerLabelsCase(t, listFieldCase{value: []string{expr}}, true, false, expr)
	})

	// ParseStringArrayOrExprFromConfig — all resolved string forms.
	// These represent what the expression might resolve to at runtime (passed through
	// the Go helper when config is read from a pre-expanded config.json at startup time).
	t.Run("parseHelper/comma_separated_string_not_accepted_at_compile_time", func(t *testing.T) {
		// A comma-separated bare string is rejected at compile time (not an expression).
		// At runtime the expression resolves before Go code runs, so this case never
		// occurs in practice — but we document it explicitly.
		result := ParseStringArrayOrExprFromConfig(map[string]any{
			"labels": "automation,bot",
		}, "labels", nil)
		if result != nil {
			t.Errorf("expected nil for non-expression bare string, got %v", result)
		}
	})

	t.Run("parseHelper/expression_string_accepted", func(t *testing.T) {
		expr := "${{ inputs.labels }}"
		result := ParseStringArrayOrExprFromConfig(map[string]any{
			"labels": expr,
		}, "labels", nil)
		if len(result) != 1 || result[0] != expr {
			t.Errorf("expected [%q], got %v", expr, result)
		}
	})

	t.Run("parseHelper/string_array_all_forms", func(t *testing.T) {
		cases := []struct {
			name     string
			value    any
			wantLen  int
			wantVals []string
		}{
			{"single-string-array", []string{"automation"}, 1, []string{"automation"}},
			{"multi-string-array", []string{"automation", "bot"}, 2, []string{"automation", "bot"}},
			{"any-array", []any{"automation", "bot"}, 2, []string{"automation", "bot"}},
			{"empty-array", []string{}, 0, []string{}},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				result := ParseStringArrayOrExprFromConfig(map[string]any{"labels": c.value}, "labels", nil)
				if len(result) != c.wantLen {
					t.Fatalf("expected len %d, got %d: %v", c.wantLen, len(result), result)
				}
				for i, v := range c.wantVals {
					if result[i] != v {
						t.Errorf("[%d]: expected %q, got %q", i, v, result[i])
					}
				}
			})
		}
	})

	// Error message content for hyphenated vs non-hyphenated field names.
	t.Run("errorMessage/hyphenated_field_uses_bracket_notation", func(t *testing.T) {
		err := preprocessStringArrayFieldAsTemplatable(
			map[string]any{"allowed-repos": "not-an-expr"},
			"allowed-repos", nil,
		)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		msg := err.Error()
		if !strings.Contains(msg, "inputs['allowed-repos']") {
			t.Errorf("error message should use bracket notation, got: %q", msg)
		}
	})

	t.Run("errorMessage/non_hyphenated_field_uses_dot_notation", func(t *testing.T) {
		err := preprocessStringArrayFieldAsTemplatable(
			map[string]any{"labels": "not-an-expr"},
			"labels", nil,
		)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		msg := err.Error()
		if !strings.Contains(msg, "inputs.labels") {
			t.Errorf("error message should use dot notation, got: %q", msg)
		}
	})
}

func TestParsePullRequestsConfigStackedPullRequests(t *testing.T) {

	tests := []struct {
		name          string
		config        map[string]any
		expectEnabled bool
	}{
		{
			name:          "enabled by default",
			config:        map[string]any{},
			expectEnabled: true,
		},
		{
			name:          "disabled with stacked: false",
			config:        map[string]any{"stacked": false},
			expectEnabled: false,
		},
		{
			name:          "enabled explicitly",
			config:        map[string]any{"stacked": true},
			expectEnabled: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := new(safeOutputDecoder).parseCreatePullRequestsConfig(map[string]any{"create-pull-request": tt.config})
			if result == nil {
				t.Fatal("expected non-nil result")
			}
			if got := isStackedPullRequestsEnabled(result); got != tt.expectEnabled {
				t.Errorf("expected stacked pull requests enabled=%v, got %v", tt.expectEnabled, got)
			}
		})
	}

	if !isStackedPullRequestsEnabled(nil) {
		t.Error("expected stacked pull requests to be enabled for a nil config")
	}
}

func TestCreatePullRequestHandlerConfigStackedPullRequests(t *testing.T) {
	disabled := false
	cfgDisabled := &model.SafeOutputsConfig{CreatePullRequests: &model.CreatePullRequestsConfig{Stacked: &disabled}}
	handlerConfig := runtimeSafeOutputBuilder("create_pull_request")(cfgDisabled)
	if got, ok := handlerConfig["stacked"]; !ok || got != false {
		t.Errorf("expected stacked=false in handler config, got %v (present=%v)", got, ok)
	}

	cfgDefault := &model.SafeOutputsConfig{CreatePullRequests: &model.CreatePullRequestsConfig{}}
	handlerConfig = runtimeSafeOutputBuilder("create_pull_request")(cfgDefault)
	if _, ok := handlerConfig["stacked"]; ok {
		t.Error("expected stacked to be omitted when stacked pull requests are enabled")
	}
}
