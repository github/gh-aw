//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testFallback(t *testing.T, steps []string, fragment int, value string) jobsteps.TokenField {
	t.Helper()
	offset := strings.Index(steps[fragment], value)
	require.GreaterOrEqual(t, offset, 0)
	return jobsteps.TokenField{TokenPosition: jobsteps.TokenPosition{Fragment: fragment, Offset: offset}, Fallback: value, Minted: combineTokenExpressions(mintedToken, value)}
}

func TestCreateTokenCrossStepAlias(t *testing.T) {
	const inputs = "      - uses: example/setup@v1\n        with: &app_inputs\n          client-id: app\n"
	const mint = "      - &mint\n        id: 'create-token'\n        uses: actions/create-github-app-token@v3\n        with: *app_inputs\n"
	for _, late := range []bool{false, true} {
		jobs := NewJobManager()
		job := &Job{Name: "custom", steps: jobsteps.LegacyText([]string{inputs}, nil)}
		if !late {
			job.steps.Append(jobsteps.LegacyText([]string{mint}, nil))
		}
		require.NoError(t, jobs.AddJob(job))
		if late {
			require.NoError(t, job.steps.Insert(job.Name, 1, jobsteps.LegacyText([]string{mint}, nil)))
		}
		require.NoError(t, jobs.wireCreateTokenJobs(nil))
		require.NotNil(t, job.Permissions)
		assert.Contains(t, job.Permissions.RenderToYAML(), "id-token: write")
		assert.Equal(t, []string{inputs, mint}, job.stepFragments())
	}
}

func TestCreateTokenLateHook(t *testing.T) {
	const fallback = "${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}"
	const consumer = "      - run: echo generated\n        env:\n          GH_TOKEN: " + fallback + "\n"
	const hook = "      - id: create-token\n        uses: actions/create-github-app-token@v3\n"
	const authored = "      - id: start-mcp-gateway\n        run: echo authored\n        env:\n          GH_TOKEN: " + fallback + "\n"
	jobs := NewJobManager()
	steps := []string{consumer, authored, consumer}
	fields := tokenFields{testFallback(t, steps, 0, fallback), testFallback(t, steps, 2, fallback)}
	job := &Job{Name: "agent", steps: jobsteps.LegacyText(steps, &jobsteps.Legacy{Tokens: fields, Slots: []jobsteps.Slot{{Name: builtinPreStepsSlot, Before: 1}}})}
	require.NoError(t, jobs.AddJob(job))
	require.NoError(t, job.steps.Fill(job.Name, builtinPreStepsSlot, jobsteps.LegacyText([]string{hook}, nil)))
	disabled := &Job{Name: "custom", steps: jobsteps.LegacyText([]string{hook}, nil)}
	require.NoError(t, jobs.AddJob(disabled))
	makeDryRunJobInert(disabled, "ubuntu-latest")
	require.NoError(t, jobs.wireCreateTokenJobs(nil))
	assert.Equal(t, []string{consumer, hook, authored, strings.Replace(consumer, fallback, combineTokenExpressions(mintedToken, fallback), 1)}, job.stepFragments())
	assert.NotContains(t, disabled.Permissions.RenderToYAML(), "id-token: write")
}

func TestCreateTokenJobBindings(t *testing.T) {
	for _, jobName := range []string{"activation", "agent", "safe_outputs", "conclusion"} {
		t.Run(jobName, func(t *testing.T) {
			for _, permissions := range []string{"", "permissions: {}", "permissions: read-all", "permissions:\n      contents: read\n      id-token: none", "permissions:\n      contents: read\n      id-token: write"} {
				t.Run(permissions, func(t *testing.T) {
					compiler := newJobBuilderCompiler()

					steps := []string{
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
					}
					var bindings tokenFields
					for _, i := range []int{4, 5, 6, 7, 10} {
						_, value, found := strings.Cut(steps[i], ": ${{")
						require.True(t, found)
						bindings = append(bindings, testFallback(t, steps, i, "${{"+strings.TrimSuffix(value, "\n")))
					}
					var redaction strings.Builder
					fields := writeSecretRedactionEnvironment(&redaction, []string{"GH_AW_GITHUB_TOKEN"}, nil)
					for _, field := range fields {
						field.Fragment = 13
						bindings = append(bindings, field)
					}
					job := &Job{Name: jobName, Permissions: tokenperms.NewParser(permissions).ToPermissions(), steps: jobsteps.LegacyText(steps, &jobsteps.Legacy{Tokens: bindings})}
					fragmentCount := len(job.stepFragments())
					lastFragment := job.stepFragments()[fragmentCount-1]
					require.NoError(t, compiler.jobManager.AddJob(job))
					if err := compiler.jobManager.wireCreateTokenJobs(nil); err != nil {
						t.Fatalf("%v\n%s", err, strings.Join(job.stepFragments(), ""))
					}
					content := strings.Join(job.stepFragments(), "")
					assert.Len(t, job.stepFragments(), fragmentCount)
					assert.Equal(t, lastFragment, job.stepFragments()[fragmentCount-1], "later step fragments must remain intact")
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
					assert.Contains(t, job.stepFragments()[0], "GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}")
					assert.Contains(t, job.stepFragments()[1], "uses: actions/create-github-app-token@v2")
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
					assert.Equal(t, content, strings.Join(job.stepFragments(), ""), "wiring must be idempotent")
				})
			}
		})
	}
}

func TestCreateTokenPreservesAllReadExclusions(t *testing.T) {
	compiler := newJobBuilderCompiler()

	job := &Job{Name: "custom", steps: jobsteps.LegacyText([]string{"      - id: create-token\n        uses: actions/create-github-app-token@v2\n"}, nil)}
	require.NoError(t, extractCustomJobCoreProperties(job, job.Name, map[string]any{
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

	job := &Job{Name: "plain", Permissions: tokenperms.NewEmpty(), steps: jobsteps.LegacyText([]string{`      - run: |
          id: create-token
          env:
            GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        env:
          GH_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
      - id: create-token-other
        run: echo not a mint
`}, nil)}
	require.NoError(t, compiler.jobManager.AddJob(job))
	before := strings.Join(job.stepFragments(), "")
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	assert.Equal(t, before, strings.Join(job.stepFragments(), ""))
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

			job := &Job{Name: "agent", steps: jobsteps.LegacyText([]string{tt.step + `      - name: Start MCP Gateway
        id: start-mcp-gateway
        env:
          GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}
`}, nil)}
			require.NoError(t, compiler.jobManager.AddJob(job))
			before := strings.Join(job.stepFragments(), "")
			require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
			assert.Equal(t, before, strings.Join(job.stepFragments(), ""))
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

			tt.job.steps.Append(jobsteps.LegacyText([]string{`      - id: create-token
        uses: actions/create-github-app-token@v2
`}, nil))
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
				steps:               jobsteps.LegacyText([]string{federatedAppTokenStep(t)}, nil),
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
		steps: jobsteps.LegacyText([]string{federatedAppTokenStep(t)}, nil),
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
		job := &Job{Name: "safe_outputs", steps: jobsteps.LegacyText([]string{federatedAppTokenStep(t)}, nil)}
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
			steps:               jobsteps.LegacyText([]string{federatedAppTokenStep(t)}, nil),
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
	compiler.settings.actionCache = actioncache.NewActionCache("")
	compiler.settings.actionResolver = actioncache.NewActionResolver(compiler.settings.actionCache)
	compiler.settings.actionCache.Set(appTokenAction, "v998.0.0", strings.Repeat("a", 40))
	app := &GitHubAppConfig{AppID: "app-id", WorkloadFederation: true}
	first := workflowyaml.SharedSteps(compiler.jobRefs().buildActivationAppTokenMintStep(app, nil))
	require.Contains(t, first, strings.Repeat("a", 40))

	// A version cached between jobs must not split the mints from their check.
	compiler.settings.actionCache.Set(appTokenAction, "v999.0.0", strings.Repeat("b", 40))
	second := workflowyaml.SharedSteps(compiler.jobRefs().buildDailyAICAppTokenMintStep(app))
	store := RepoMemoryEntry{ID: "default", GitHubApp: app}
	repoJob, err := compiler.buildPushRepoMemoryJob(&WorkflowData{
		DailyAICredits: dailyaicredits.Resolved{Backend: dailyaicredits.BackendRepoMemory},
		Tools:          &ToolsConfig{Memory: memory.Config{Repo: &RepoMemoryConfig{Memories: []RepoMemoryEntry{store}}}},
	}, false)
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(strings.Join(repoJob.stepFragments(), ""), strings.Repeat("a", 40)), "both the ledger read and memory push must use the first mint pin")
	require.NoError(t, compiler.jobManager.AddJob(repoJob))
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil, compiler.federatedAppTokenPin()))
	level, _ := repoJob.ensurePermissions().Get(PermissionIdToken)
	require.Equal(t, PermissionWrite, level)

	for name, step := range map[string]string{"first": first, "second": second, "bundled": federatedAppTokenStep(t)} {
		jobs := NewJobManager()
		job := &Job{Name: name, steps: jobsteps.LegacyText([]string{step}, nil)}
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

func TestAppendedTokenBindingCannotRetargetEarlierStep(t *testing.T) {
	const fallback = "${{ secrets.GITHUB_TOKEN }}"
	const consumer = "      - run: echo ok\n        env:\n          GH_TOKEN: " + fallback + "\n"
	steps := []string{"      - id: create-token\n        uses: actions/create-github-app-token@v3\n", consumer}
	job := &Job{Name: "custom", steps: jobsteps.LegacyText(steps, nil)}
	appended := []string{consumer}
	field := testFallback(t, appended, 0, fallback)
	job.steps.Append(jobsteps.LegacyText(appended, &jobsteps.Legacy{Tokens: tokenFields{field}}))
	jobs := NewJobManager()
	require.NoError(t, jobs.AddJob(job))
	require.NoError(t, jobs.wireCreateTokenJobs(nil))
	require.Equal(t, []string{steps[0], consumer, strings.Replace(consumer, fallback, field.Minted, 1)}, job.stepFragments())
}

func TestCreateTokenManifestKeepsExplicitCredential(t *testing.T) {
	fallback := resolveSafeOutputGitHubToken("")
	cm := NewCheckoutManager([]*CheckoutConfig{{Repository: "owner/other", Path: "./other", GitHubToken: fallback}})
	job := &Job{Name: "safe_outputs", steps: jobsteps.LegacyText([]string{"      - id: create-token\n        uses: actions/create-github-app-token@v3\n"}, nil)}
	var fields tokenFields
	manifest := cm.checkoutManifestStep(getActionPin, &fields, jobsteps.TokenPosition{})
	require.Len(t, manifest, 1)
	job.steps.Append(jobsteps.LegacyText([]string{manifest[0]}, &jobsteps.Legacy{Tokens: fields}))
	jobs := NewJobManager()
	require.NoError(t, jobs.AddJob(job))
	require.NoError(t, jobs.wireCreateTokenJobs(&WorkflowData{SafeOutputs: &SafeOutputsConfig{GitHubToken: fallback}}))
	require.Len(t, job.stepFragments(), 2)
	assert.Contains(t, job.stepFragments()[1], "GH_TOKEN: "+combineTokenExpressions(mintedToken, fallback))
	assert.Contains(t, job.stepFragments()[1], "GH_AW_CHECKOUT_TOKEN_0: "+fallback)
}

func TestCreateTokenGatewayKeepsExplicitCredentials(t *testing.T) {
	const explicit = "${{ secrets.GH_AW_GITHUB_TOKEN }}"
	tools := map[string]any{
		"github": map[string]any{},
		"custom": map[string]any{"type": "http", "url": "https://example.com/mcp", "headers": map[string]any{"Authorization": "Bearer " + explicit}},
	}
	for _, override := range []bool{false, true} {
		data := &WorkflowData{}
		want := resolveGitHubToken("")
		if override {
			data.Engine = &EngineConfig{Env: map[string]string{"GITHUB_MCP_SERVER_TOKEN": want}}
		} else {
			want = combineTokenExpressions(mintedToken, want)
		}
		env := collectMCPEnvironmentVariables(tools, []string{"github", "custom"}, data, false)
		var out strings.Builder
		out.WriteString("      - id: create-token\n        uses: actions/create-github-app-token@v3\n      - name: Gateway\n")
		job := &Job{Name: "agent"}
		var fields tokenFields
		fields.writeMCPGatewayStepEnvWithCustomGatewayEnvNames(&out, env, nil, nil, nil, "", data)
		job.steps.Append(jobsteps.LegacyText([]string{out.String()}, &jobsteps.Legacy{Tokens: fields}))
		jobs := NewJobManager()
		require.NoError(t, jobs.AddJob(job))
		require.NoError(t, jobs.wireCreateTokenJobs(data))
		assert.Contains(t, job.stepFragments()[1], "GH_AW_GITHUB_TOKEN: "+explicit)
		assert.Contains(t, job.stepFragments()[1], "GITHUB_MCP_SERVER_TOKEN: "+want)
	}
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
	job := &Job{Name: "agent", steps: jobsteps.LegacyText([]string{step.String()}, &jobsteps.Legacy{Tokens: fields})}
	require.NoError(t, compiler.jobManager.AddJob(job))
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	content := strings.Join(job.stepFragments(), "")
	assert.Contains(t, content, "GH_AW_SECRET_NAMES: 'GH_AW_GITHUB_TOKEN,GH_AW_GITHUB_TOKEN_MINTED,GH_AW_GITHUB_TOKEN_MINTED_1,GH_AW_GITHUB_TOKEN_MINTED_2'")
	assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN_MINTED_1: ${{ secrets.GH_AW_GITHUB_TOKEN_MINTED_1 }}")
	assert.Contains(t, content, "SECRET_GH_AW_GITHUB_TOKEN_MINTED_2: ${{ steps.create-token.outputs.token }}")
	require.NoError(t, compiler.jobManager.wireCreateTokenJobs(nil))
	assert.Equal(t, content, strings.Join(job.stepFragments(), ""))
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
