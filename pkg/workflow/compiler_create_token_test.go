//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/model"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func registerTestFallback(t *testing.T, job *Job, fragment int, value string) {
	t.Helper()
	offset := strings.Index(job.Steps[fragment], value)
	require.GreaterOrEqual(t, offset, 0)
	job.tokenFields = append(job.tokenFields, tokenField{tokenPosition{fragment, offset}, value, combineTokenExpressions(mintedToken, value)})
}

func TestCreateTokenLateHook(t *testing.T) {
	const fallback = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	const consumer = "      - run: echo generated\n        env:\n          GH_TOKEN: " + fallback + "\n"
	const hook = "      - id: create-token\n        uses: actions/create-github-app-token@v3\n"
	const authored = "      - id: start-mcp-gateway\n        run: echo authored\n        env:\n          GH_TOKEN: " + fallback + "\n"
	jobs := NewJobManager()
	job := &Job{Name: "agent", Steps: []string{consumer, authored, consumer}, stepSlots: []jobStepSlot{{name: builtinPreStepsSlot, before: 1}}}
	registerTestFallback(t, job, 0, fallback)
	registerTestFallback(t, job, 2, fallback)
	require.NoError(t, jobs.AddJob(job))
	require.NoError(t, job.insertStepsAtSlot(builtinPreStepsSlot, []string{hook}))
	disabled := &Job{Name: "custom", Steps: []string{hook}}
	require.NoError(t, jobs.AddJob(disabled))
	makeDryRunJobInert(disabled, "ubuntu-latest")
	require.NoError(t, jobs.wireCreateTokenJobs(nil))
	assert.Equal(t, []string{consumer, hook, authored, strings.Replace(consumer, fallback, combineTokenExpressions(mintedToken, fallback), 1)}, job.Steps)
	assert.NotContains(t, disabled.Permissions.RenderToYAML(), "id-token: write")
}

func TestCreateTokenJobBindings(t *testing.T) {
	for _, jobName := range []string{"activation", "agent", "safe_outputs", "conclusion"} {
		t.Run(jobName, func(t *testing.T) {
			for _, permissions := range []string{"", "permissions: {}", "permissions: read-all", "permissions:\n      contents: read\n      id-token: none", "permissions:\n      contents: read\n      id-token: write"} {
				t.Run(permissions, func(t *testing.T) {
					compiler := newJobBuilderCompiler()

					job := &Job{Name: jobName, Permissions: tokenperms.NewParser(permissions).ToPermissions(), Steps: []string{
						"      - run: echo before\n        env:\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n",
						"      - id: 'create-token'\n        uses: actions/create-github-app-token@v2\n",
						"      - name: Start MCP Gateway\n        id: start-mcp-gateway\n        run: echo after\n",
						"        env:\n",
						"          GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}\n",
						"          GH_AW_GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN }}\n",
						"          GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n",
						"          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n",
						"          GITHUB_TOKEN: ${{ secrets.CUSTOM_TOKEN }}\n",
						"          COPILOT_GITHUB_TOKEN: ${{ secrets.COPILOT_GITHUB_TOKEN }}\n",
						"      - name: Build checkout manifest for safe-outputs handlers\n        uses: actions/github-script@v8\n        env:\n          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n",
						"      - name: Redact secrets in logs\n        id: redact_secrets\n",
						"        env:\n",
						"          GH_AW_SECRET_NAMES: 'GH_AW_GITHUB_TOKEN'\n",
						"          SECRET_GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}\n",
						"      - run: echo explicit\n        env:\n          GH_TOKEN: ${{ steps.other.outputs.token || secrets.GITHUB_TOKEN }}\n",
						"      - run: echo authored\n        env:\n          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}\n",
						"      - run: |\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n",
					}}
					for _, i := range []int{4, 5, 6, 7, 10} {
						_, value, found := strings.Cut(job.Steps[i], ": ${{")
						require.True(t, found)
						registerTestFallback(t, job, i, "${{"+strings.TrimSuffix(value, "\n"))
					}
					var redaction strings.Builder
					fields := writeSecretRedactionEnvironment(&redaction, []string{"GH_AW_GITHUB_TOKEN"}, nil)
					for _, field := range fields {
						field.fragment = 13
						job.tokenFields = append(job.tokenFields, field)
					}
					fragmentCount := len(job.Steps)
					lastFragment := job.Steps[fragmentCount-1]
					require.NoError(t, compiler.jobManager.AddJob(job))
					if err := compiler.jobManager.wireCreateTokenJobs(nil); err != nil {
						t.Fatalf("%v\n%s", err, strings.Join(job.Steps, ""))
					}
					content := strings.Join(job.Steps, "")
					assert.Len(t, job.Steps, fragmentCount)
					assert.Equal(t, lastFragment, job.Steps[fragmentCount-1], "later step fragments must remain intact")
					assert.Contains(t, content, "GH_AW_GITHUB_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN }}")
					assert.Contains(t, content, "GH_AW_GITHUB_MCP_SERVER_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN }}")
					assert.Contains(t, content, "GITHUB_MCP_SERVER_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}")
					assert.Equal(t, 2, strings.Count(content, "GH_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"))
					assert.Contains(t, content, "GH_AW_SECRET_NAMES: 'GH_AW_GITHUB_TOKEN,GH_AW_GITHUB_TOKEN_MINTED'")
					assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}")
					assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN_MINTED: ${{ steps.create-token.outputs.token }}")
					assert.Contains(t, content, "GITHUB_TOKEN: ${{ secrets.CUSTOM_TOKEN }}")
					assert.Contains(t, content, "COPILOT_GITHUB_TOKEN: ${{ secrets.COPILOT_GITHUB_TOKEN }}")
					assert.Contains(t, content, "GH_TOKEN: ${{ steps.other.outputs.token || secrets.GITHUB_TOKEN }}")
					assert.Contains(t, content, "GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}")
					assert.Contains(t, job.Steps[0], "GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}")
					assert.Contains(t, job.Steps[1], "uses: actions/create-github-app-token@v2")
					assert.Contains(t, content, "run: |\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}")
					if strings.Contains(permissions, "id-token: none") {
						assert.NotContains(t, job.Permissions.RenderToYAML(), "id-token: write")
					} else {
						assert.Contains(t, job.Permissions.RenderToYAML(), "id-token: write")
					}
					if strings.Contains(permissions, "contents: read") || permissions == "permissions: read-all" {
						assert.Contains(t, job.Permissions.RenderToYAML(), "contents: read")
					}
					require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
					assert.Equal(t, content, strings.Join(job.Steps, ""), "wiring must be idempotent")
				})
			}
		})
	}
}

func TestCreateTokenPreservesAllReadExclusions(t *testing.T) {
	compiler := newJobBuilderCompiler()

	job := &Job{Name: "custom", Steps: []string{"      - id: create-token\n        uses: actions/create-github-app-token@v2\n"}}
	require.NoError(t, compiler.extractCustomJobCoreProperties(job, job.Name, map[string]any{
		"permissions": map[string]any{"all": "read"},
	}))
	require.NoError(t, compiler.jobManager.AddJob(job))
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	block := job.Permissions.RenderToYAML()
	assert.Contains(t, block, "contents: read")
	assert.Contains(t, block, "id-token: write")
	assert.NotContains(t, block, "discussions:")
}

func TestCreateTokenNonMintingJobUnchanged(t *testing.T) {
	compiler := newJobBuilderCompiler()

	job := &Job{Name: "plain", Permissions: tokenperms.NewEmpty(), Steps: []string{`      - run: |
          id: create-token
          env:
            GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        env:
          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
      - id: create-token-other
        run: echo not a mint
`}}
	require.NoError(t, compiler.jobManager.AddJob(job))
	before := strings.Join(job.Steps, "")
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	assert.Equal(t, before, strings.Join(job.Steps, ""))
	assert.Equal(t, "permissions: {}", job.Permissions.RenderToYAML())
}

func TestCreateTokenIDRequiresTrustedAction(t *testing.T) {
	for _, tt := range []struct {
		name string
		step string
	}{
		{
			name: "run step",
			step: `      - id: create-token
        run: echo "token=example" >> "$GITHUB_OUTPUT"
`,
		},
		{
			name: "third-party action",
			step: `      - id: create-token
        uses: tibdex/github-app-token@v3
`,
		},
		{
			name: "lookalike action",
			step: `      - id: create-token
        uses: actions/create-github-app-token-fork@v3
`,
		},
		{
			name: "official action with different id",
			step: `      - id: other-token
        uses: actions/create-github-app-token@v3
`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			job := &Job{Name: "agent", Steps: []string{tt.step + `      - name: Start MCP Gateway
        id: start-mcp-gateway
        env:
          GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
`}}
			require.NoError(t, compiler.jobManager.AddJob(job))
			before := strings.Join(job.Steps, "")
			require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
			assert.Equal(t, before, strings.Join(job.Steps, ""))
			assert.Empty(t, job.Permissions)
		})
	}
}

func TestCreateTokenOIDCOptOuts(t *testing.T) {
	none := string(PermissionNone)
	for _, tt := range []struct {
		name string
		data *WorkflowData
		job  *Job
	}{
		{name: "safe outputs", data: &WorkflowData{SafeOutputs: &SafeOutputsConfig{IDToken: &none}}, job: &Job{Name: "agent"}},
		{name: "workflow permissions", data: &WorkflowData{Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIdToken: PermissionNone})}, job: &Job{Name: "agent"}},
		{name: "job permissions", data: &WorkflowData{}, job: &Job{Name: "agent", Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIdToken: PermissionNone})}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			tt.job.Steps = []string{`      - id: create-token
        uses: actions/create-github-app-token@v2
`}
			require.NoError(t, compiler.jobManager.AddJob(tt.job))
			require.NoError(t, compiler.jobManager.wireCreateTokenJobs(tt.data))
			assert.NotContains(t, tt.job.Permissions.RenderToYAML(), "id-token: write")
		})
	}
}

func TestFederatedAppTokenOIDCRestrictions(t *testing.T) {
	tests := []struct {
		name        string
		permissions string
		wantErr     string
	}{
		{name: "explicit none", permissions: "permissions:\n  id-token: none", wantErr: "conflicting permission restrictions"},
		{name: "explicit read", permissions: "permissions:\n  id-token: read", wantErr: "conflicting permission restrictions"},
		{name: "read-all", permissions: "permissions: read-all", wantErr: "conflicting permission restrictions"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()
			authored := tokenperms.NewParser(tt.permissions).ToPermissions()
			job := &Job{
				Name:                "safe_outputs",
				Permissions:         tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{PermissionIdToken: PermissionWrite}),
				AuthoredPermissions: authored,
				Steps:               []string{federatedAppTokenStep(t)},
			}
			require.NoError(t, compiler.jobManager.AddJob(job))
			require.ErrorContains(t, compiler.jobManager.wireCreateTokenJobs(&WorkflowData{}), tt.wantErr)
		})
	}
}

func TestFederatedAppTokenHonorsGlobalSafeOutputOIDCDenial(t *testing.T) {
	none := string(PermissionNone)
	compiler := newJobBuilderCompiler()
	job := &Job{
		Name:  "agent",
		Steps: []string{federatedAppTokenStep(t)},
	}
	require.NoError(t, compiler.jobManager.AddJob(job))
	data := &WorkflowData{
		Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{ID: "awf"}},
		SafeOutputs: &SafeOutputsConfig{
			IDToken: &none,
		},
	}
	require.ErrorContains(t, compiler.jobManager.wireCreateTokenJobs(data), "conflicting permission restrictions")
}

func TestFederatedAppTokenPreservesInheritedPermissions(t *testing.T) {
	t.Run("omitted permissions inherit", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		job := &Job{Name: "safe_outputs", Steps: []string{federatedAppTokenStep(t)}}
		require.NoError(t, compiler.jobManager.AddJob(job))
		data := &WorkflowData{Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
			PermissionContents: PermissionRead,
		})}
		require.NoError(t, compiler.jobManager.wireCreateTokenJobs(data))
		assert.Equal(t, PermissionRead, job.Permissions.Permissions[PermissionContents])
		assert.Equal(t, PermissionWrite, job.Permissions.Permissions[PermissionIdToken])
	})

	t.Run("explicit empty permissions do not inherit", func(t *testing.T) {
		compiler := newJobBuilderCompiler()
		empty := tokenperms.NewEmpty()
		job := &Job{
			Name:                "safe_outputs",
			Permissions:         empty.Clone(),
			AuthoredPermissions: empty,
			Steps:               []string{federatedAppTokenStep(t)},
		}
		require.NoError(t, compiler.jobManager.AddJob(job))
		data := &WorkflowData{Permissions: tokenperms.NewFromMap(map[PermissionScope]PermissionLevel{
			PermissionContents: PermissionRead,
		})}
		require.NoError(t, compiler.jobManager.wireCreateTokenJobs(data))
		assert.NotContains(t, job.Permissions.Permissions, PermissionContents)
		assert.Equal(t, PermissionWrite, job.Permissions.Permissions[PermissionIdToken])
	})
}

func TestFederatedAppTokenRequiresAgentSandboxOIDCExclusion(t *testing.T) {
	for _, data := range []*WorkflowData{
		{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Disabled: true}}},
		{Sandbox: SandboxConfig{Agent: &AgentSandboxConfig{Version: "v0.25.2"}}},
	} {
		job := &Job{Name: "agent"}
		require.ErrorContains(t, validateFederatedAppTokenMint(job, data), "enabled AWF sandbox")
	}
}

func TestFederatedAppTokenRecognizedWithCachedVersion(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.actionCache = actioncache.NewActionCache("")
	compiler.actionResolver = actioncache.NewActionResolver(compiler.actionCache)
	compiler.actionCache.Set(appTokenAction, "v998.0.0", strings.Repeat("a", 40))
	app := &GitHubAppConfig{AppID: "app-id", WorkloadFederation: true}
	first := strings.Join(compiler.buildActivationAppTokenMintStep(app, nil), "")
	require.Contains(t, first, strings.Repeat("a", 40))

	// A version cached between jobs must not split the mints from their check.
	compiler.actionCache.Set(appTokenAction, "v999.0.0", strings.Repeat("b", 40))
	second := strings.Join(compiler.buildDailyAICAppTokenMintStep(app), "")
	for name, step := range map[string]string{"first": first, "second": second, "bundled": federatedAppTokenStep(t)} {
		jobs := NewJobManager()
		job := &Job{Name: name, Steps: []string{step}}
		require.NoError(t, jobs.AddJob(job))
		require.NoError(t, jobs.wireCreateTokenJobs(nil, compiler.federatedAppTokenPin()))
		level, _ := job.ensurePermissions().Get(PermissionIdToken)
		assert.Equal(t, PermissionWrite, level, name)
	}
}

func federatedAppTokenStep(t *testing.T) string {
	t.Helper()
	pin, _, _ := strings.Cut(getActionPin(appTokenAction), " ")
	return fmt.Sprintf(`      - id: federated-app-token
        uses: %s
        with:
          client-id: ${{ vars.APP_CLIENT_ID }}
          skip-token-revoke: false
`, pin)
}

func TestCreateTokenPreservesExplicitAndJobScopedBindings(t *testing.T) {
	tests := []struct {
		name         string
		jobName      string
		value        string
		safeOutputs  *SafeOutputsConfig
		engineConfig *EngineConfig
	}{
		{
			name:    "job token only",
			jobName: "agent",
			value:   "${{ secrets.GITHUB_TOKEN }}",
		},
		{
			name:    "explicit safe output handler token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					BaseSafeOutputConfig: BaseSafeOutputConfig{
						GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
					},
				},
			},
		},
		{
			name:    "explicit safe output global token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			},
		},
		{
			name:    "explicit safe output mentions token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				Mentions: &MentionsConfig{
					GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
				},
			},
		},
		{
			name:    "explicit safe output review token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				CreatePullRequests: &CreatePullRequestsConfig{
					Review: &CreatePullRequestReviewConfig{
						GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
					},
				},
			},
		},
		{
			name:    "explicit safe output dispatch-repository tool token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				DispatchRepository: &DispatchRepositoryConfig{
					Tools: map[string]*DispatchRepositoryToolConfig{
						"deploy": {GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
					},
				},
			},
		},
		{
			name:    "explicit safe output custom job token",
			jobName: "safe_outputs",
			value:   "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			safeOutputs: &SafeOutputsConfig{
				Jobs: map[string]*SafeJobConfig{
					"notify": {GitHubToken: "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"},
				},
			},
		},
		{
			name:         "engine environment override",
			jobName:      "agent",
			value:        "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}",
			engineConfig: &EngineConfig{Env: map[string]string{"GITHUB_MCP_SERVER_TOKEN": "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compiler := newJobBuilderCompiler()

			job := &Job{Name: tt.jobName, Steps: []string{fmt.Sprintf(`      - id: create-token
        uses: actions/create-github-app-token@v2
      - name: Start MCP Gateway
        id: start-mcp-gateway
        env:
          GITHUB_MCP_SERVER_TOKEN: %s
`, tt.value)}}
			if tt.jobName == "safe_outputs" {
				job.Steps = append(job.Steps, fmt.Sprintf(`      - name: Build checkout manifest for safe-outputs handlers
        uses: actions/github-script@v8
        env:
          GH_TOKEN: %s
`, tt.value))
			}
			data := &WorkflowData{SafeOutputs: tt.safeOutputs, Engine: tt.engineConfig}
			if isDefaultCreateTokenFallback(tt.value) && !isExplicitCreateTokenBinding(job.Name, data, "GITHUB_MCP_SERVER_TOKEN", tt.value) {
				registerTestFallback(t, job, 0, tt.value)
			}
			if tt.jobName == "safe_outputs" {
				registerTestFallback(t, job, 1, tt.value)
			}
			require.NoError(t, compiler.jobManager.AddJob(job))
			require.NoError(t, compiler.jobManager.wireCreateTokenJobs(data))
			assert.Contains(t, job.Steps[0], "GITHUB_MCP_SERVER_TOKEN: "+tt.value)
			assert.NotContains(t, job.Steps[0], "steps.create-token.outputs.token")
			if tt.jobName == "safe_outputs" {
				assert.Contains(t, job.Steps[1], "GH_TOKEN: "+combineTokenExpressions("${{ steps.create-token.outputs.token }}", tt.value))
			}
		})
	}
}

func TestCreateTokenIgnoresAuthoredSafeOutputs(t *testing.T) {
	compiler := newJobBuilderCompiler()

	value := "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	job := &Job{Name: "safe_outputs", Steps: []string{fmt.Sprintf(`      - id: create-token
        uses: actions/create-github-app-token@v2
      - name: Start MCP Gateway
        id: start-mcp-gateway
        env:
          GITHUB_MCP_SERVER_TOKEN: %s
`, value)}}
	registerTestFallback(t, job, 0, value)
	require.NoError(t, compiler.jobManager.AddJob(job))
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(&WorkflowData{
		Document: WorkflowDocument{
			Source: model.NewSourceDocument(&aw.Document{Frontmatter: map[string]any{
				"safe-outputs": map[string]any{
					"create-pull-request": map[string]any{
						"github-token": value,
					},
				},
			}}),
		},
	}))
	assert.Contains(t, strings.Join(job.Steps, ""), "steps.create-token.outputs.token")
}

func TestCreateTokenRedactionFallbackCollision(t *testing.T) {
	compiler := newJobBuilderCompiler()

	var step strings.Builder
	step.WriteString(`      - id: create-token
        uses: actions/create-github-app-token@v2
      - name: Redact secrets in logs
        id: redact_secrets
        env:
`)
	fields := writeSecretRedactionEnvironment(&step, []string{"GH_AW_GITHUB_TOKEN", "GH_AW_GITHUB_TOKEN_MINTED", "GH_AW_GITHUB_TOKEN_MINTED_1"}, nil)
	job := &Job{Name: "agent", Steps: []string{step.String()}, tokenFields: fields}
	require.NoError(t, compiler.jobManager.AddJob(job))
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	content := strings.Join(job.Steps, "")
	assert.Contains(t, content, "GH_AW_SECRET_NAMES: 'GH_AW_GITHUB_TOKEN,GH_AW_GITHUB_TOKEN_MINTED,GH_AW_GITHUB_TOKEN_MINTED_1,GH_AW_GITHUB_TOKEN_MINTED_2'")
	assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN_MINTED_1: ${{ secrets.GH_AW_GITHUB_TOKEN_MINTED_1 }}")
	assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN_MINTED_2: ${{ steps.create-token.outputs.token }}")
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	assert.Equal(t, content, strings.Join(job.Steps, ""))
}

func TestCreateTokenBareCompile(t *testing.T) {
	workflowFile := writeStepTokenWorkflow(t, "create-token", `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
checkout:
  - repository: owner/other
    path: ./other
    github-token: ${{ secrets.CROSS_REPO_PAT }}
pre-steps:
  - id: create-token
    uses: actions/create-github-app-token@v3
    with:
      app-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
      owner: ${{ github.repository_owner }}
      repositories: ${{ github.event.repository.name }}
      permission-contents: read
safe-outputs:
  add-comment:
jobs:
  activation:
    pre-steps:
      - id: create-token
        uses: actions/create-github-app-token@v3
        with:
          app-id: ${{ vars.APP_ID }}
          private-key: ${{ secrets.APP_PRIVATE_KEY }}
          owner: ${{ github.repository_owner }}
          repositories: ${{ github.event.repository.name }}
          permission-contents: read
  safe_outputs:
    pre-steps:
      - id: create-token
        uses: actions/create-github-app-token@v3
        with:
          app-id: ${{ vars.APP_ID }}
          private-key: ${{ secrets.APP_PRIVATE_KEY }}
          owner: ${{ github.repository_owner }}
          repositories: ${{ github.event.repository.name }}
          permission-contents: read
---

# Minted token compilation
`)
	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowFile))
	lockPath := stringutil.MarkdownToLockFile(workflowFile)
	content, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	assert.Contains(t, string(content), "\npermissions: {}\n", "compiled workflows do not leave inherited token scopes")
	for _, name := range []string{"activation", "agent", "safe_outputs"} {
		job := extractJobSection(string(content), name)
		require.NotEmpty(t, job)
		assert.Contains(t, job, "id: create-token")
		assert.Contains(t, job, "id-token: write")
		if name == "activation" {
			assert.Contains(t, job, "GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}")
		}
		if name == "agent" {
			assert.Contains(t, job, "steps.create-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN")
		}
	}
	agent := extractJobSection(string(content), "agent")
	assert.Contains(t, agent, "GH_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}")
	assert.Contains(t, agent, "GITHUB_MCP_SERVER_TOKEN: ${{ steps.create-token.outputs.token || secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN || secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}")
	assert.Contains(t, agent, "SECRET_GH_AW_GITHUB_TOKEN_MINTED: ${{ steps.create-token.outputs.token }}")
	assert.Contains(t, agent, "GH_AW_CHECKOUT_TOKEN_0: ${{ secrets.CROSS_REPO_PAT }}")
	conclusion := extractJobSection(string(content), "conclusion")
	require.NotEmpty(t, conclusion)
	assert.NotContains(t, conclusion, "steps.create-token.")
	assert.Contains(t, conclusion, "Report admission conclusion")
	assert.Contains(t, conclusion, "id-token: write")
	require.NoError(t, compiler.CompileWorkflow(workflowFile))
	recompiled, err := os.ReadFile(lockPath)
	require.NoError(t, err)
	assert.Equal(t, string(content), string(recompiled), "bare compilation should not drift")
}
