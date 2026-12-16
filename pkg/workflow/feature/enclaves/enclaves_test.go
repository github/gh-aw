//go:build !integration

package enclaves_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validScriptEntry() *enclaves.Entry {
	return &enclaves.Entry{
		Script:  &enclaves.ScriptConfig{},
		Timeout: 30,
		Repos: []*enclaves.Repository{
			{Repo: "octo-org/private-service", Sensitivity: "confidential"},
		},
	}
}

func validAgentEntry() *enclaves.Entry {
	return &enclaves.Entry{
		Agent:   &enclaves.AgentConfig{Model: "gpt-5"},
		Timeout: 120,
		Repos: []*enclaves.Repository{
			{Repo: "octo-org/private-service", Sensitivity: "confidential"},
		},
	}
}

func validDynamicEntry() *enclaves.Entry {
	return &enclaves.Entry{
		Agent: &enclaves.AgentConfig{
			Model:            "gpt-5",
			MaxTaskBytes:     4096,
			MaxModelRequests: 8,
			MaxModelTokens:   1024,
		},
		Dynamic: &enclaves.DynamicPolicy{
			AllowedOwners:       []string{"octo-org"},
			AllowedRepositories: []string{"octo-org/private-service"},
			Sensitivity:         "confidential",
			GitHubPolicy:        enclaves.DynamicGitHubPolicy,
			MaxRepositories:     4,
			Quotas: &enclaves.DynamicQuotas{
				MaxInvocations:      8,
				MaxOutputBytes:      32768,
				MaxExecutionSeconds: 900,
			},
			AuditLabels: []string{"dynamic-enclave", "issues"},
			ExpiresAt:   "2999-01-01T00:00:00Z",
		},
		Timeout:        120,
		MemoryLimit:    "512m",
		CPULimit:       "1",
		PIDsLimit:      128,
		TmpfsLimit:     "64m",
		MaxOutputBytes: 8192,
		MaxInvocations: 8,
	}
}

func TestDecode(t *testing.T) {
	t.Run("nil and empty return zero config", func(t *testing.T) {
		cfg, err := enclaves.Decode(nil)
		require.NoError(t, err)
		assert.False(t, cfg.Enabled())
		assert.Empty(t, cfg.Entries)

		cfg, err = enclaves.Decode([]any{})
		require.NoError(t, err)
		assert.False(t, cfg.Enabled())
	})

	t.Run("decodes script explicit null marker and timeout", func(t *testing.T) {
		cfg, err := enclaves.Decode([]any{
			map[string]any{
				"script": nil,
				"repos": []any{
					map[string]any{"repo": "octo-org/private-service", "sensitivity": "confidential"},
				},
				"timeout": 45,
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Entries, 1)
		require.NotNil(t, cfg.Entries[0].Script)
		assert.Equal(t, 45, cfg.Entries[0].Timeout)
		require.Len(t, cfg.Entries[0].Repos, 1)
		assert.Equal(t, "octo-org/private-service", cfg.Entries[0].Repos[0].Repo)
		require.NoError(t, cfg.Validate())
	})

	t.Run("decodes agent github tools", func(t *testing.T) {
		cfg, err := enclaves.Decode([]any{
			map[string]any{
				"agent": map[string]any{
					"model": "gpt-5",
					"tools": map[string]any{
						"github": map[string]any{
							"allowed":       []any{"list_issues", "issue_read"},
							"allowed-repos": []any{"octo-org/private-service"},
							"min-integrity": "none",
						},
					},
				},
				"repos": []any{
					map[string]any{"repo": "octo-org/private-service", "sensitivity": "confidential"},
				},
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Entries, 1)
		tools := cfg.Entries[0].GitHubTools()
		require.NotNil(t, tools)
		assert.Equal(t, []string{"list_issues", "issue_read"}, tools.Allowed)
		assert.Equal(t, []string{"octo-org/private-service"}, tools.AllowedRepos)
		assert.Equal(t, "none", tools.MinIntegrity)
		require.NoError(t, cfg.Validate())
	})

	t.Run("decodes dynamic agent policy", func(t *testing.T) {
		cfg, err := enclaves.Decode([]any{
			map[string]any{
				"agent": map[string]any{
					"model":              "gpt-5",
					"max-task-bytes":     4096,
					"max-model-requests": 8,
					"max-model-tokens":   1024,
				},
				"dynamic": map[string]any{
					"allowed-owners":       []any{"octo-org"},
					"allowed-repositories": []any{"octo-org/private-service"},
					"sensitivity":          "confidential",
					"github-policy":        enclaves.DynamicGitHubPolicy,
					"max-repositories":     4,
					"quotas": map[string]any{
						"max-invocations":       8,
						"max-output-bytes":      32768,
						"max-execution-seconds": 900,
					},
					"audit-labels": []any{"dynamic-enclave", "issues"},
					"expires-at":   "2999-01-01T00:00:00Z",
				},
				"timeout":          120,
				"memory-limit":     "512m",
				"cpu-limit":        "1",
				"pids-limit":       128,
				"tmpfs-limit":      "64m",
				"max-output-bytes": 8192,
				"max-invocations":  8,
			},
		})
		require.NoError(t, err)
		require.Len(t, cfg.Entries, 1)
		require.NotNil(t, cfg.Entries[0].Dynamic)
		assert.Equal(t, []string{"octo-org"}, cfg.Entries[0].Dynamic.AllowedOwners)
		assert.Equal(t, enclaves.DynamicGitHubPolicy, cfg.Entries[0].Dynamic.GitHubPolicy)
		require.NoError(t, cfg.Validate())
	})

	t.Run("rejects malformed shapes with decode error", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			section any
		}{
			{"scalar", "invalid"},
			{"object instead of list", map[string]any{"script": nil}},
			{"invalid timeout type", []any{map[string]any{"script": nil, "timeout": "fast"}}},
			{"scalar allowed-repos", []any{map[string]any{
				"agent": map[string]any{
					"model": "gpt-5",
					"tools": map[string]any{
						"github": map[string]any{
							"allowed":       []any{"list_issues"},
							"allowed-repos": "all",
						},
					},
				},
			}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := enclaves.Decode(tc.section)
				require.ErrorContains(t, err, "invalid enclaves configuration")
			})
		}
	})
}

func TestValidateStaticEntries(t *testing.T) {
	t.Run("valid script and agent pair", func(t *testing.T) {
		cfg := enclaves.Config{Entries: []*enclaves.Entry{validScriptEntry(), validAgentEntry()}}
		require.NoError(t, cfg.Validate())
	})

	tests := []struct {
		name string
		cfg  enclaves.Config
		want string
	}{
		{
			name: "nil entry",
			cfg:  enclaves.Config{Entries: []*enclaves.Entry{nil}},
			want: "enclaves[0] must be an object",
		},
		{
			name: "missing discriminator",
			cfg:  enclaves.Config{Entries: []*enclaves.Entry{{Repos: validScriptEntry().Repos}}},
			want: "must contain exactly one of script or agent",
		},
		{
			name: "ambiguous discriminator",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Script: &enclaves.ScriptConfig{},
				Agent:  &enclaves.AgentConfig{Model: "gpt-5"},
				Repos:  validScriptEntry().Repos,
			}}},
			want: "must contain exactly one of script or agent",
		},
		{
			name: "duplicate executor type",
			cfg:  enclaves.Config{Entries: []*enclaves.Entry{validScriptEntry(), validScriptEntry()}},
			want: `duplicate executor type "script"`,
		},
		{
			name: "missing agent model",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{},
				Repos: validScriptEntry().Repos,
			}}},
			want: "agent.model is required",
		},
		{
			name: "both agent.github and agent.tools.github",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model:  "gpt-5",
					GitHub: &enclaves.AgentGitHubConfig{CLI: enclaves.GitHubIssuesProfile},
					Tools:  &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{Allowed: []string{"list_issues"}}},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: "cannot both be set",
		},
		{
			name: "invalid github cli profile",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model:  "gpt-5",
					GitHub: &enclaves.AgentGitHubConfig{CLI: "read-only"},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: `agent.github.cli must be "issues-read-v1"`,
		},
		{
			name: "empty repos without dynamic",
			cfg:  enclaves.Config{Entries: []*enclaves.Entry{{Script: &enclaves.ScriptConfig{}}}},
			want: "must declare either non-empty static repos or a dynamic repository policy",
		},
		{
			name: "nil repo entry",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Script: &enclaves.ScriptConfig{},
				Repos:  []*enclaves.Repository{nil},
			}}},
			want: "enclaves[0].repos[0] must be an object",
		},
		{
			name: "invalid repo slug traversal",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Script: &enclaves.ScriptConfig{},
				Repos:  []*enclaves.Repository{{Repo: "octo-org/a..b", Sensitivity: "public"}},
			}}},
			want: "bare owner/repository slug",
		},
		{
			name: "duplicate repo case-insensitive",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Script: &enclaves.ScriptConfig{},
				Repos: []*enclaves.Repository{
					{Repo: "octo-org/Service", Sensitivity: "confidential"},
					{Repo: "Octo-Org/service", Sensitivity: "confidential"},
				},
			}}},
			want: "duplicate repository",
		},
		{
			name: "invalid sensitivity",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Script: &enclaves.ScriptConfig{},
				Repos:  []*enclaves.Repository{{Repo: "octo-org/service", Sensitivity: "secret"}},
			}}},
			want: "must be public, trusted, internal, confidential, or sealed",
		},
		{
			name: "inconsistent sensitivity across enclave types",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{
				validScriptEntry(),
				{
					Agent: &enclaves.AgentConfig{Model: "gpt-5"},
					Repos: []*enclaves.Repository{{Repo: "octo-org/private-service", Sensitivity: "sealed"}},
				},
			}},
			want: "must use the same sensitivity across enclave types",
		},
		{
			name: "github cli non-public repo limit",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model:  "gpt-5",
					GitHub: &enclaves.AgentGitHubConfig{CLI: enclaves.GitHubIssuesProfile},
				},
				Repos: []*enclaves.Repository{
					{Repo: "octo-org/a", Sensitivity: "confidential"},
					{Repo: "octo-org/b", Sensitivity: "internal"},
				},
			}}},
			want: "supports at most one non-public repository",
		},
		{
			name: "github tools empty allowed",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model: "gpt-5",
					Tools: &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{}},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: "must contain at least one supported tool",
		},
		{
			name: "github tools unsupported tool",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model: "gpt-5",
					Tools: &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{Allowed: []string{"search_issues"}}},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: "unsupported tool",
		},
		{
			name: "github tools invalid min-integrity",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model: "gpt-5",
					Tools: &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{
						Allowed:      []string{"list_issues"},
						MinIntegrity: "bogus",
					}},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: "min-integrity must be one of",
		},
		{
			name: "github tools allowed-repos outside enclave repos",
			cfg: enclaves.Config{Entries: []*enclaves.Entry{{
				Agent: &enclaves.AgentConfig{
					Model: "gpt-5",
					Tools: &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{
						Allowed:      []string{"list_issues"},
						AllowedRepos: []string{"octo-org/other"},
					}},
				},
				Repos: validScriptEntry().Repos,
			}}},
			want: "must be declared in enclaves[0].repos",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			require.ErrorContains(t, err, tt.want)
		})
	}

	t.Run("github cli treats trusted and public as public", func(t *testing.T) {
		cfg := enclaves.Config{Entries: []*enclaves.Entry{{
			Agent: &enclaves.AgentConfig{
				Model:  "gpt-5",
				GitHub: &enclaves.AgentGitHubConfig{CLI: enclaves.GitHubIssuesProfile},
			},
			Repos: []*enclaves.Repository{
				{Repo: "octo-org/trusted-repo", Sensitivity: "trusted"},
				{Repo: "octo-org/public-repo", Sensitivity: "public"},
				{Repo: "octo-org/private-repo", Sensitivity: "confidential"},
			},
		}}}
		require.NoError(t, cfg.Validate())
	})
}

func TestValidateDynamicPolicy(t *testing.T) {
	require.NoError(t, enclaves.Config{Entries: []*enclaves.Entry{validDynamicEntry()}}.Validate())

	tests := []struct {
		name   string
		mutate func(*enclaves.Entry)
		want   string
	}{
		{
			name:   "script with dynamic",
			mutate: func(e *enclaves.Entry) { e.Agent = nil; e.Script = &enclaves.ScriptConfig{} },
			want:   "only supported for agent entries",
		},
		{
			name:   "both repos and dynamic",
			mutate: func(e *enclaves.Entry) { e.Repos = validScriptEntry().Repos },
			want:   "either static repos or dynamic, not both",
		},
		{
			name:   "neither owners nor repositories",
			mutate: func(e *enclaves.Entry) { e.Dynamic.AllowedOwners = nil; e.Dynamic.AllowedRepositories = nil },
			want:   "must declare allowed-owners or allowed-repositories",
		},
		{
			name:   "uppercase owner rejected",
			mutate: func(e *enclaves.Entry) { e.Dynamic.AllowedOwners = []string{"Octo-Org"} },
			want:   "canonical lowercase ASCII owner",
		},
		{
			name:   "traversal selector rejected",
			mutate: func(e *enclaves.Entry) { e.Dynamic.AllowedRepositories = []string{"octo-org/../secret"} },
			want:   "canonical dynamic selector",
		},
		{
			name:   "invalid sensitivity",
			mutate: func(e *enclaves.Entry) { e.Dynamic.Sensitivity = "unknown" },
			want:   "dynamic.sensitivity must be",
		},
		{
			name:   "invalid github policy",
			mutate: func(e *enclaves.Entry) { e.Dynamic.GitHubPolicy = "github-repository-read-v2" },
			want:   "dynamic.github-policy must be",
		},
		{
			name:   "missing quotas",
			mutate: func(e *enclaves.Entry) { e.Dynamic.Quotas = nil },
			want:   "dynamic.quotas must declare positive",
		},
		{
			name:   "invalid expires-at",
			mutate: func(e *enclaves.Entry) { e.Dynamic.ExpiresAt = "not-a-timestamp" },
			want:   "absolute RFC3339 timestamp",
		},
		{
			name:   "zero cpu limit",
			mutate: func(e *enclaves.Entry) { e.CPULimit = "0" },
			want:   "cpu-limit must be a positive finite value",
		},
		{
			name:   "timeout exceeds max",
			mutate: func(e *enclaves.Entry) { e.Timeout = enclaves.MaxDynamicTimeoutSeconds + 1 },
			want:   "timeout must be at most 4740 seconds",
		},
		{
			name: "dynamic with mismatched github tools",
			mutate: func(e *enclaves.Entry) {
				e.Agent.Tools = &enclaves.AgentToolsConfig{GitHub: &enclaves.AgentGitHubToolConfig{Allowed: []string{"list_issues"}}}
			},
			want: "agent.tools.github.allowed must match",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := validDynamicEntry()
			tt.mutate(entry)
			err := enclaves.Config{Entries: []*enclaves.Entry{entry}}.Validate()
			require.ErrorContains(t, err, tt.want)
		})
	}
}

func TestConfigQueries(t *testing.T) {
	var zero enclaves.Config
	assert.False(t, zero.Enabled())
	assert.False(t, zero.HasCloudHypervisor())
	assert.False(t, zero.GitHubIssuesEnabled())
	assert.False(t, zero.DynamicPolicyEnabled())
	assert.False(t, zero.GitHubDelegationEnabled())
	assert.False(t, zero.HasTrustedSensitivity())
	assert.Nil(t, zero.AgentRepositories())
	assert.Empty(t, zero.EnabledTools())

	nilEntries := enclaves.Config{Entries: []*enclaves.Entry{nil}}
	assert.True(t, nilEntries.Enabled())
	assert.False(t, nilEntries.HasCloudHypervisor())
	assert.False(t, nilEntries.HasTrustedSensitivity())
	assert.Empty(t, nilEntries.EnabledTools())

	script := validScriptEntry()
	script.Runtime = enclaves.RuntimeCloudHypervisor
	agent := validAgentEntry()
	agent.Repos[0].Sensitivity = "trusted"
	agent.Agent.Tools = &enclaves.AgentToolsConfig{
		GitHub: &enclaves.AgentGitHubToolConfig{Allowed: []string{"issue_read"}},
	}
	cfg := enclaves.Config{Entries: []*enclaves.Entry{script, agent}}
	assert.True(t, cfg.HasCloudHypervisor())
	assert.True(t, cfg.GitHubIssuesEnabled())
	assert.True(t, cfg.GitHubDelegationEnabled())
	assert.True(t, cfg.HasTrustedSensitivity())
	assert.Equal(t, []string{"enclave_run_script", "enclave_run_agent"}, cfg.EnabledTools())
	assert.Equal(t, []string{"octo-org/private-service"}, agent.GitHubAllowedRepos())
	assert.Equal(t, agent.Repos, cfg.AgentRepositories())
}
