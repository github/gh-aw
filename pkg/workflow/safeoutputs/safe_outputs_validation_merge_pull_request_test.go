//go:build !integration

package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestMergePullRequestExplicitPolicies(t *testing.T) {

	cfg := new(safeOutputDecoder).parseMergePullRequestConfig(map[string]any{
		"merge-pull-request": map[string]any{
			"allowed-base-branches": []any{"agent-work/*"},
			"required-checks":       []any{"ci/test", "ci/lint"},
			"required-approvers":    []any{"maintainer"},
			"required-check-apps":   map[string]any{"ci/test": 123},
		},
	})
	require.NotNil(t, cfg)
	assert.Equal(t, []string{"ci/test", "ci/lint"}, cfg.RequiredChecks)
	assert.Equal(t, []string{"maintainer"}, cfg.RequiredApprovers)
	assert.Equal(t, []string{"agent-work/*"}, cfg.AllowedBaseBranches)
	assert.Equal(t, map[string]int64{"ci/test": 123}, cfg.RequiredCheckApps)
	config := &model.SafeOutputsConfig{MergePullRequest: cfg}
	require.NoError(t, validateSafeOutputsMergePullRequest(config))
	require.NoError(t, validateMergePullRequestPolicies(config, "Test Workflow"))
	handler := runtimeSafeOutputBuilder("merge_pull_request")(config)
	assert.Equal(t, []string{"ci/test", "ci/lint"}, handler["required_checks"])
	assert.Equal(t, []string{"maintainer"}, handler["required_approvers"])
	assert.Equal(t, []string{"agent-work/*"}, handler["allowed_base_branches"])
	assert.Equal(t, map[string]int64{"ci/test": 123}, handler["required_check_apps"])
	checkPermission, ok := ComputePermissionsForSafeOutputs(config).Get(model.PermissionChecks)
	require.True(t, ok)
	assert.Equal(t, model.PermissionRead, checkPermission)

	for _, field := range []string{"required-checks", "required-approvers"} {
		t.Run(field, func(t *testing.T) {
			invalid := new(safeOutputDecoder).parseMergePullRequestConfig(map[string]any{
				"merge-pull-request": map[string]any{"allowed-base-branches": []any{"agent-work/*"}, field: []any{"   "}},
			})
			err := validateMergePullRequestPolicies(&model.SafeOutputsConfig{MergePullRequest: invalid}, "Test Workflow")
			require.ErrorContains(t, err, field+"[0] cannot be empty")
		})
	}

	cfg.RequiredApprovers = []string{"@maintainer"}
	require.ErrorContains(t, validateMergePullRequestPolicies(config, "Test Workflow"), "invalid GitHub username")
}

func TestMergePullRequestProtectedFiles(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config any
		policy string
	}{
		{"defaults", nil, "blocked"},
		{"blocked", map[string]any{"protected-files": "blocked"}, "blocked"},
		{"allowed", map[string]any{"protected-files": "allowed"}, "allowed"},
		{"expression", map[string]any{"protected-files": "${{ inputs.policy }}"}, "${{ inputs.policy }}"},
		{"exclusions", map[string]any{"protected-files": map[string]any{"exclude": []any{"AGENTS.md", "/pyproject.toml"}}}, "blocked"},
		{"object policy", map[string]any{"protected-files": map[string]any{"policy": "allowed"}}, "allowed"},
		{"object expression", map[string]any{"protected-files": map[string]any{"policy": "${{ inputs.policy }}"}}, "${{ inputs.policy }}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			configMap, ok := tc.config.(map[string]any)
			if !ok {
				configMap = map[string]any{}
			}
			configMap["allowed-base-branches"] = []any{"agent-work/*"}
			tc.config = configMap
			cfg := new(safeOutputDecoder).parseMergePullRequestConfig(map[string]any{"merge-pull-request": tc.config})
			require.NotNil(t, cfg)
			config := &model.SafeOutputsConfig{MergePullRequest: cfg}
			require.NoError(t, validateMergePullRequestPolicies(config, "Test"))
			handler := runtimeSafeOutputBuilder("merge_pull_request")(config)
			if conditions.IsExpression(tc.policy) {
				expression, ok := handler["protected_files_policy"].(templatableJSONExpression)
				require.True(t, ok)
				assert.Equal(t, "${{ toJSON(inputs.policy) }}", expression.expr)
			} else {
				assert.Equal(t, tc.policy, handler["protected_files_policy"])
			}
			assert.Contains(t, handler["protected_files"], "package.json")
			assert.Equal(t, true, handler["protect_top_level_dot_folders"])
			assert.Contains(t, handler["_protected_files_exclude"], "CHANGELOG.md")
			if tc.name == "exclusions" {
				assert.Equal(t, []string{"AGENTS.md", "/pyproject.toml"}, cfg.ProtectedFilesExclude)
			}
		})
	}
	cfg := &model.SafeOutputsConfig{MergePullRequest: &model.MergePullRequestConfig{AllowedBaseBranches: []string{"agent-work/*"}, ProtectedFilesPolicy: "request-review"}}
	require.ErrorContains(t, validateMergePullRequestPolicies(cfg, "Test"), "protected-files")
}

func TestMergePullRequestCheckAppParsing(t *testing.T) {
	for _, value := range []any{123, int64(9007199254740991), uint64(9007199254740991), float64(9007199254740991), 1.5, "123", uint64(9007199254740992)} {
		cfg := new(safeOutputDecoder).parseMergePullRequestConfig(map[string]any{
			"merge-pull-request": map[string]any{
				"allowed-base-branches": []any{"agent-work/*"},
				"required-checks":       []any{"ci"},
				"required-check-apps":   map[string]any{"ci": value},
			},
		})
		err := validateMergePullRequestPolicies(&model.SafeOutputsConfig{MergePullRequest: cfg}, "Workflow")
		switch value {
		case 1.5, "123", uint64(9007199254740992):
			require.ErrorContains(t, err, "positive GitHub App ID")
		case 123:
			require.NoError(t, err)
			assert.Equal(t, int64(123), cfg.RequiredCheckApps["ci"])
		default:
			require.NoError(t, err)
			assert.Equal(t, int64(9007199254740991), cfg.RequiredCheckApps["ci"])
		}
	}
}

func TestMergePullRequestAllowedBaseBranches(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns []string
		wantErr  string
	}{
		{"omitted", nil, "is required"},
		{"empty", []string{}, "is required"},
		{"blank", []string{" "}, "invalid glob pattern"},
		{"wildcard", []string{"*"}, "unrestricted wildcard"},
		{"globstar", []string{"**"}, "unrestricted wildcard"},
		{"slash wildcard", []string{"*/*"}, "unrestricted wildcard"},
		{"slash globstar prefix", []string{"**/*"}, "unrestricted wildcard"},
		{"slash globstar suffix", []string{"*/**"}, "unrestricted wildcard"},
		{"slash globstar", []string{"**/**"}, "unrestricted wildcard"},
		{"mixed wildcard", []string{"agent-work/*", "*"}, "allowed-base-branches[1]"},
		{"invalid ref", []string{"agent work/*"}, "invalid glob pattern"},
		{"expression", []string{"${{ inputs.base }}"}, "static branch pattern"},
		{"compact expression", []string{"${{inputs.base}}"}, "static branch pattern"},
		{"embedded expression", []string{"agent-work/${{inputs.base}}"}, "static branch pattern"},
		{"negation", []string{"agent-work/**", "!agent-work/prod"}, "allowed-base-branches[1]"},
		{"character class", []string{"agent-work/[ab]"}, "static branch pattern"},
		{"optional character", []string{"agent-work/next?"}, "static branch pattern"},
		{"repetition", []string{"agent-work/next+"}, "static branch pattern"},
		{"brace expansion", []string{"agent-work/{next,prod}"}, "static branch pattern"},
		{"extglob", []string{"agent-work/@(next|prod)"}, "static branch pattern"},
		{"escape", []string{`agent-work/\*`}, "static branch pattern"},
		{"scoped", []string{"integration", "agent-work/*"}, ""},
		{"nested scope", []string{"agent-work/**"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMergePullRequestPolicies(&model.SafeOutputsConfig{
				MergePullRequest: &model.MergePullRequestConfig{AllowedBaseBranches: tc.patterns},
			}, "Test")
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
				require.ErrorContains(t, err, "allowed-base-branches")
			}
		})
	}
	cfg := new(safeOutputDecoder).parseMergePullRequestConfig(map[string]any{"merge-pull-request": nil})
	require.ErrorContains(t, validateMergePullRequestPolicies(&model.SafeOutputsConfig{MergePullRequest: cfg}, "Test"), "allowed-base-branches is required")
}
