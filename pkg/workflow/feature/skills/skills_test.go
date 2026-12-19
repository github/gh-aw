//go:build !integration

package skills_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSkillSHA = "1f181b37d3fe5862ab590648f25a292e345b5de6"

func TestSkillConditions(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    *skills.Condition
		wantErr string
	}{
		{"literal", true, &skills.Condition{Op: "true"}, ""},
		{"grouped operands", "${{ (experiments.review) == ('treatment') }}", &skills.Condition{Op: "==", Experiment: "review", Variant: "treatment"}, ""},
		{"literal left bracket reference", "${{ ('treatment') != (experiments['review']) }}", &skills.Condition{Op: "!=", Experiment: "review", Variant: "treatment"}, ""},
		{"logical", "${{ !(experiments.review == 'control') }}", &skills.Condition{Op: "!", Args: []*skills.Condition{{Op: "==", Experiment: "review", Variant: "control"}}}, ""},
		{"wrong type", 1, nil, "skills[0].enabled"},
		{"unwrapped", "true", nil, "skills[0].enabled"},
		{"unknown context", "${{ github.ref == 'main' }}", nil, "skills[0].enabled"},
		{"empty variant", "${{ experiments.review == '' }}", nil, "skills[0].enabled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := skills.Decode([]any{map[string]any{"skill": "skills/review", "enabled": tt.value}})
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.References[0].Enabled)
			require.NoError(t, cfg.ValidateConditions(map[string][]string{"review": {"control", "treatment"}}))
		})
	}
	for _, tt := range []struct{ expr, want string }{
		{"${{ experiments.other == 'control' }}", `skills[0].enabled: undeclared experiment "other"`},
		{"${{ experiments.review == 'missing' }}", `skills[0].enabled: unknown variant "missing"`},
	} {
		cfg, err := skills.Decode([]any{map[string]any{"skill": "skills/review", "enabled": tt.expr}})
		require.NoError(t, err)
		require.ErrorContains(t, cfg.ValidateConditions(map[string][]string{"review": {"control"}}), tt.want)
	}
}

func TestDecode_EntryForms(t *testing.T) {
	t.Run("nil and empty slices return zero Config", func(t *testing.T) {
		for _, input := range []any{nil, []any{}} {
			cfg, err := skills.Decode(input)
			require.NoError(t, err)
			assert.False(t, cfg.Enabled())
			assert.Nil(t, cfg.References)
			assert.Nil(t, cfg.Specs())
		}
	})

	t.Run("decodes pinned repository, remote path, branch/tag, default-branch, and local specs", func(t *testing.T) {
		cfg, err := skills.Decode([]any{
			"githubnext/skills@" + testSkillSHA,
			"githubnext/skills/review/security@" + testSkillSHA,
			"githubnext/skills@main",
			"githubnext/skills/review/security@v1.2.3",
			"githubnext/skills@release/1.0",
			"githubnext/skills@",
			"githubnext/skills/review/security@",
			"  skills/rig  ",
			".github/skills/my-skill",
			"./skills/my-skill",
		})
		require.NoError(t, err)
		assert.True(t, cfg.Enabled())
		assert.Equal(t, []string{
			"githubnext/skills@" + testSkillSHA,
			"githubnext/skills/review/security@" + testSkillSHA,
			"githubnext/skills@main",
			"githubnext/skills/review/security@v1.2.3",
			"githubnext/skills@release/1.0",
			"githubnext/skills@",
			"githubnext/skills/review/security@",
			"skills/rig",
			".github/skills/my-skill",
			"./skills/my-skill",
		}, cfg.Specs())
	})

	t.Run("decodes object entries with local path, github-token, and github-app", func(t *testing.T) {
		cfg, err := skills.Decode([]any{
			map[string]any{
				"skill": "  skills/rig  ",
			},
			map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": "${{ secrets.SOME_TOKEN }}",
			},
			map[string]any{
				"skill":        "githubnext/skills@main",
				"github-token": "${{ needs.auth.outputs.token }}",
			},
			map[string]any{
				"skill": "githubnext/skills/review/security@" + testSkillSHA,
				"github-app": map[string]any{
					"client-id":         "${{ vars.APP_ID }}",
					"private-key":       "${{ secrets.APP_PRIVATE_KEY }}",
					"ignore-if-missing": true,
					"owner":             "githubnext",
					"repositories":      []any{"skills"},
					"permissions":       map[string]any{"contents": "read"},
				},
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.References, 4)

		assert.Equal(t, skills.Reference{Skill: "skills/rig"}, cfg.References[0])
		assert.Equal(t, skills.Reference{
			Skill:       "githubnext/skills@" + testSkillSHA,
			GitHubToken: "${{ secrets.SOME_TOKEN }}",
		}, cfg.References[1])
		assert.Equal(t, skills.Reference{
			Skill:       "githubnext/skills@main",
			GitHubToken: "${{ needs.auth.outputs.token }}",
		}, cfg.References[2])

		appRef := cfg.References[3]
		assert.Equal(t, "githubnext/skills/review/security@"+testSkillSHA, appRef.Skill)
		require.NotNil(t, appRef.GitHubApp)
		assert.Equal(t, "${{ vars.APP_ID }}", appRef.GitHubApp.AppID)
		assert.Equal(t, "${{ secrets.APP_PRIVATE_KEY }}", appRef.GitHubApp.PrivateKey)
		assert.True(t, appRef.GitHubApp.IgnoreIfMissing)
		assert.Equal(t, "githubnext", appRef.GitHubApp.Owner)
		assert.Equal(t, []string{"skills"}, appRef.GitHubApp.Repositories)
		assert.Equal(t, map[string]string{"contents": "read"}, appRef.GitHubApp.Permissions)
	})
}

func TestDecode_ValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		section any
		wantErr string
	}{
		{
			name:    "non-array section",
			section: "githubnext/skills@main",
			wantErr: "skills must be an array of skill references",
		},
		{
			name:    "non-string non-object item",
			section: []any{42},
			wantErr: "skills[0] must be a string or object",
		},
		{
			name:    "empty string item",
			section: []any{"   "},
			wantErr: "skills[0] must be a non-empty string",
		},
		{
			name:    "local path traversal inside segment",
			section: []any{"skills/../rig"},
			wantErr: "without '..' traversal segments",
		},
		{
			name:    "local path traversal leading",
			section: []any{"../skills/rig"},
			wantErr: "without '..' traversal segments",
		},
		{
			name:    "absolute local path",
			section: []any{"/etc/skills"},
			wantErr: "without '..' traversal segments",
		},
		{
			name:    "bare expression",
			section: []any{"${{ inputs.skill_ref }}"},
			wantErr: "does not support expressions",
		},
		{
			name:    "remote expression ref",
			section: []any{"githubnext/skills@${{ github.sha }}"},
			wantErr: "does not support expressions",
		},
		{
			name:    "invalid remote spec shape",
			section: []any{"owner@main"},
			wantErr: "owner/repo@<ref>",
		},
		{
			name:    "truncated 7-char hex sha",
			section: []any{"githubnext/skills@1f181b3"},
			wantErr: "truncated or malformed commit SHA",
		},
		{
			name:    "truncated 39-char hex sha",
			section: []any{"githubnext/skills@1f181b37d3fe5862ab590648f25a292e345b5de"},
			wantErr: "truncated or malformed commit SHA",
		},
		{
			name:    "uppercase 40-char sha",
			section: []any{"githubnext/skills@1F181B37D3FE5862AB590648F25A292E345B5DE6"},
			wantErr: "truncated or malformed commit SHA",
		},
		{
			name:    "unsafe characters in ref",
			section: []any{"githubnext/skills@main; rm -rf /"},
			wantErr: "contains unsupported characters",
		},
		{
			name:    "double dot in ref",
			section: []any{"githubnext/skills@main..dev"},
			wantErr: "contains unsupported characters",
		},
		{
			name:    "empty object",
			section: []any{map[string]any{}},
			wantErr: "skills[0] must include a non-empty skill field",
		},
		{
			name:    "object without skill",
			section: []any{map[string]any{"github-token": "${{ secrets.SOME_TOKEN }}"}},
			wantErr: "skills[0].skill is required",
		},
		{
			name:    "object with non-string skill",
			section: []any{map[string]any{"skill": 123}},
			wantErr: "skills[0].skill must be a string",
		},
		{
			name:    "object with blank skill",
			section: []any{map[string]any{"skill": "   "}},
			wantErr: "skills[0].skill must be a non-empty string",
		},
		{
			name: "object with unknown field",
			section: []any{map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": "${{ secrets.SOME_TOKEN }}",
				"token":        "${{ secrets.OTHER_TOKEN }}",
			}},
			wantErr: "skills[0].token is not supported",
		},
		{
			name: "object setting both github-token and github-app",
			section: []any{map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": "${{ secrets.SOME_TOKEN }}",
				"github-app": map[string]any{
					"client-id":   "${{ vars.APP_ID }}",
					"private-key": "${{ secrets.APP_PRIVATE_KEY }}",
				},
			}},
			wantErr: "mutually exclusive",
		},
		{
			name: "object with non-string github-token",
			section: []any{map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": 123,
			}},
			wantErr: "skills[0].github-token must be a string",
		},
		{
			name: "object with steps output github-token",
			section: []any{map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": "${{ steps.fetch_token.outputs.token }}",
			}},
			wantErr: "skills[0].github-token must be a valid GitHub token expression",
		},
		{
			name: "object with literal github-token",
			section: []any{map[string]any{
				"skill":        "githubnext/skills@" + testSkillSHA,
				"github-token": "ghp_literal",
			}},
			wantErr: "skills[0].github-token must be a valid GitHub token expression",
		},
		{
			name: "object with non-object github-app",
			section: []any{map[string]any{
				"skill":      "githubnext/skills@" + testSkillSHA,
				"github-app": "not-an-object",
			}},
			wantErr: "skills[0].github-app must be an object",
		},
		{
			name: "object with nil github-app",
			section: []any{map[string]any{
				"skill":      "githubnext/skills@" + testSkillSHA,
				"github-app": nil,
			}},
			wantErr: "skills[0].github-app must be an object",
		},
		{
			name: "object with incomplete github-app",
			section: []any{map[string]any{
				"skill": "githubnext/skills@" + testSkillSHA,
				"github-app": map[string]any{
					"client-id": "${{ vars.APP_ID }}",
				},
			}},
			wantErr: "skills[0].github-app must include non-empty client-id/app-id and private-key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := skills.Decode(tt.section)
			require.Error(t, err)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseSpec(t *testing.T) {
	tests := []struct {
		name                               string
		spec                               string
		local, expression, remote, fullSHA bool
		repoPath, ref                      string
	}{
		{name: "local path", spec: "./skills/my-skill", local: true},
		{name: "bare expression", spec: "${{ github.sha }}", expression: true},
		{name: "expression in path without @", spec: "skills/${{ inputs.name }}", expression: true},
		{name: "expression", spec: "githubnext/skills@${{ github.sha }}", expression: true},
		{name: "malformed remote", spec: "githubnext@main"},
		{name: "unpinned remote", spec: " githubnext/skills@ ", remote: true, repoPath: "githubnext/skills"},
		{name: "SHA-pinned remote", spec: "githubnext/skills@" + testSkillSHA, remote: true, fullSHA: true, repoPath: "githubnext/skills", ref: testSkillSHA},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parsed := skills.ParseSpec(tt.spec)
			assert.Equal(t, tt.local, parsed.IsLocal)
			assert.Equal(t, tt.expression, parsed.IsExpression)
			assert.Equal(t, tt.remote, parsed.IsRemote)
			assert.Equal(t, tt.fullSHA, parsed.IsFullSHA)
			assert.Equal(t, tt.repoPath, parsed.RepoPath)
			assert.Equal(t, tt.ref, parsed.Ref)
		})
	}
}
