//go:build !integration && !windows

package workflow

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAiderHarnessProviderRouting(t *testing.T) {
	for _, test := range []struct {
		name, provider, model, endpointProvider, modelsURL, wantModel, baseKey, keyName, wantBase string
	}{
		{"copilot", "github", "copilot/claude-sonnet-4-5", "copilot", "http://localhost:43123/models", "openai/claude-sonnet-4.5", "OPENAI_API_BASE", "OPENAI_API_KEY", "http://localhost:43123"},
		{"openai", "openai", "openai/gpt-5", "openai", "http://localhost:43124/v1/models", "openai/gpt-5", "OPENAI_API_BASE", "OPENAI_API_KEY", "http://localhost:43124/v1"},
		{"codex", "openai", "codex/gpt-5", "openai", "http://localhost:43124/v1/models", "openai/gpt-5", "OPENAI_API_BASE", "OPENAI_API_KEY", "http://localhost:43124/v1"},
		{"anthropic", "anthropic", "anthropic/claude-sonnet-4-5", "anthropic", "http://localhost:43125/v1/models", "anthropic/claude-sonnet-4-5", "ANTHROPIC_API_BASE", "ANTHROPIC_API_KEY", "http://localhost:43125"},
		{"anthropic path prefix", "anthropic", "anthropic/claude-sonnet-4-5", "anthropic", "http://localhost:43125/provider/v1/models", "anthropic/claude-sonnet-4-5", "ANTHROPIC_API_BASE", "ANTHROPIC_API_KEY", "http://localhost:43125/provider"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			fixture := filepath.Join(dir, "inspect.cjs")
			require.NoError(t, os.WriteFile(fixture, []byte(`process.stdout.write(JSON.stringify({args: process.argv.slice(2), env: process.env}));`), 0o600))
			configPath := filepath.Join(dir, ".aider.conf.yml")
			config := []byte("read: CONVENTIONS.md\n")
			require.NoError(t, os.WriteFile(configPath, config, 0o600))
			cmd := aiderHarnessCommand(t, dir, "node", fixture)
			reflectResult := map[string]any{"ok": true, "reflectData": map[string]any{
				"endpoints": []any{
					map[string]any{"provider": "other", "configured": true, "models_url": "http://localhost:1/models"},
					map[string]any{"provider": test.endpointProvider, "configured": true, "models_url": test.modelsURL},
				},
			}}
			reflectJSON, err := json.Marshal(reflectResult)
			require.NoError(t, err)
			cmd.Env = append(cmd.Env, "AWF_REFLECT_ENABLED=1", "GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
				"AIDER_MODEL="+test.model, "GH_AW_LLM_PROVIDER="+test.provider,
				"COPILOT_GITHUB_TOKEN=not-for-child", "GITHUB_COPILOT_TOKEN=not-for-child",
				"ANTHROPIC_API_KEY=not-for-child", "CODEX_API_KEY=not-for-child")
			output, err := cmd.Output()
			require.NoError(t, err)
			var result struct {
				Args []string
				Env  map[string]string
			}
			require.NoError(t, json.Unmarshal(output, &result))
			assert.Equal(t, test.wantModel, result.Env["AIDER_MODEL"])
			assert.Equal(t, test.wantBase, result.Env[test.baseKey])
			assert.Equal(t, "awf-proxy", result.Env[test.keyName])
			assert.NotContains(t, result.Env, "COPILOT_GITHUB_TOKEN")
			assert.NotContains(t, result.Env, "GITHUB_COPILOT_TOKEN")
			assert.NotContains(t, result.Env, "CODEX_API_KEY")
			assert.Equal(t, []string{"--message-file", filepath.Join(dir, "prompt with spaces.md")}, result.Args)
			preservedConfig, err := os.ReadFile(configPath)
			require.NoError(t, err)
			assert.Equal(t, config, preservedConfig)
		})
	}
}

func TestAiderHarnessRejectsInvalidConfiguration(t *testing.T) {
	for _, test := range []struct {
		name string
		env  []string
		want string
	}{
		{"model", []string{"AIDER_MODEL=missing-provider"}, "AIDER_MODEL must use provider/model format"},
		{"empty model", []string{"AIDER_MODEL=openai/"}, "AIDER_MODEL must use provider/model format"},
		{"provider", []string{"GH_AW_LLM_PROVIDER=unknown"}, "GH_AW_LLM_PROVIDER must be github, anthropic, or openai"},
		{"prompt", []string{"GH_AW_PROMPT="}, "GH_AW_PROMPT is not set"},
		{"missing prompt", []string{"GH_AW_PROMPT=/missing-aider-prompt"}, "ENOENT"},
		{"credentials", []string{"OPENAI_API_KEY=", "CODEX_API_KEY="}, "Aider provider API key is required without AWF"},
		{"copilot without AWF", []string{"GH_AW_LLM_PROVIDER=github"}, "Aider Copilot routing requires the AWF sandbox"},
		{"reflect failure", []string{"AWF_REFLECT_ENABLED=1", `GH_AW_AIDER_TEST_REFLECT={"ok":false}`}, "Unable to discover the Aider LLM endpoint from /reflect"},
		{"wrong endpoint", []string{"AWF_REFLECT_ENABLED=1", `GH_AW_AIDER_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"copilot","configured":true,"models_url":"http://localhost/models"}]}}`}, "No configured /reflect models endpoint found for provider openai"},
		{"unconfigured endpoint", []string{"AWF_REFLECT_ENABLED=1", `GH_AW_AIDER_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"openai","configured":false,"models_url":"http://localhost/models"}]}}`}, "No configured /reflect models endpoint found for provider openai"},
		{"invalid endpoint URL", []string{"AWF_REFLECT_ENABLED=1", `GH_AW_AIDER_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"openai","configured":true,"models_url":"invalid-url"}]}}`}, "Invalid models URL"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := aiderHarnessCommand(t, t.TempDir(), "must-not-spawn")
			cmd.Env = append(cmd.Env, test.env...)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			assert.Contains(t, string(output), test.want)
			assert.NotContains(t, string(output), "spawning:")
		})
	}
}

func TestAiderHarnessDirectProviderRouting(t *testing.T) {
	for _, test := range []struct{ provider, model, baseName, baseURL, keyName, wantBase string }{
		{"openai", "openai/gpt-5", "OPENAI_BASE_URL", "http://localhost:43124/proxy/v1", "OPENAI_API_KEY", "http://localhost:43124/proxy/v1"},
		{"anthropic", "anthropic/claude-sonnet-4-5", "ANTHROPIC_BASE_URL", "http://localhost:43125/v1/", "ANTHROPIC_API_KEY", "http://localhost:43125"},
	} {
		t.Run(test.provider, func(t *testing.T) {
			dir := t.TempDir()
			fixture := filepath.Join(dir, "inspect.cjs")
			require.NoError(t, os.WriteFile(fixture, []byte(`process.stdout.write(JSON.stringify(process.env));`), 0o600))
			cmd := aiderHarnessCommand(t, dir, "node", fixture)
			cmd.Env = append(cmd.Env, "AIDER_MODEL="+test.model, "GH_AW_LLM_PROVIDER="+test.provider,
				test.baseName+"="+test.baseURL, test.keyName+"=direct-provider-key")
			output, err := cmd.Output()
			require.NoError(t, err)
			var env map[string]string
			require.NoError(t, json.Unmarshal(output, &env))
			assert.Equal(t, "direct-provider-key", env[test.keyName])
			assert.Equal(t, test.wantBase, env[test.baseName])
			assert.Equal(t, test.model, env["AIDER_MODEL"])
		})
	}
}

func TestAiderTaskRoutingCompileToLaunch(t *testing.T) {
	compiled := compileAiderRoutingFixture(t, "router/balanced", "", "model-routing:\n  allowed-models: [claude-sonnet-5.5, gpt-5.4-mini, gpt-6.2-sol]\n", false)
	require.NoError(t, compiled.err)
	proxy := agentAWFConfigFromLock(t, []byte(compiled.lock))["apiProxy"].(map[string]any)
	routing := proxy["routing"].(map[string]any)
	require.Equal(t, []any{"/chat/completions"}, routing["endpoints"])
	require.Equal(t, []any{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, routing["supportedEfforts"])
	require.Equal(t, []any{"github-copilot/claude-sonnet-5.5", "github-copilot/gpt-5.4-mini", "github-copilot/gpt-6.2-sol"}, routing["candidateModels"])
	require.Equal(t, map[string]any{"goal": "cost", "mode": "balanced"}, routing["objective"])

	env := agentExecutionEnv(t, compiled.lock)
	require.Equal(t, "1", env["GH_AW_MODEL_ROUTING"])
	require.Equal(t, "1", env["AWF_REFLECT_ENABLED"])
	require.Equal(t, "github", env["GH_AW_LLM_PROVIDER"])
	require.NotContains(t, env, "AIDER_MODEL")
	harness := compiledDeclarativeHarness(t, compiled.lock, "aider_harness.cjs")

	for _, tc := range []struct {
		name, source, model, effort, endpoint, wantError string
	}{
		{name: "valid rank", source: "router", model: "claude-sonnet-5.5", effort: "medium", endpoint: "/chat/completions"},
		{name: "no route", source: "fallback", model: "gpt-5.4-mini", endpoint: "/chat/completions"},
		{name: "incompatible endpoint", model: "gpt-6.2-sol", effort: "medium", endpoint: "/responses", wantError: "not supported by this engine"},
		{name: "missing route", wantError: "did not return the required model-routing selection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fixture := filepath.Join(dir, "inspect.cjs")
			require.NoError(t, os.WriteFile(fixture, []byte(`process.stdout.write(JSON.stringify({
				args: process.argv.slice(2), model: process.env.AIDER_MODEL, omit: process.env.GH_AW_AIDER_OMIT_REASONING_EFFORT
			}));`), 0o600))
			reflect := map[string]any{
				"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
			}
			var effort any
			if tc.effort != "" {
				effort = tc.effort
			}
			if tc.model != "" {
				reflect["routing"] = map[string]any{"status": "selected", "selection": map[string]any{
					"provider": "copilot", "model": "github-copilot/" + tc.model,
					"wire_model": tc.model, "effort": effort, "endpoint": tc.endpoint,
				}}
			}
			var reflectCalls, selectorCalls atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Path == "/reflect" {
					reflectCalls.Add(1)
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(reflect)
					return
				}
				selectorCalls.Add(1)
				http.Error(w, "unexpected proxy request", http.StatusBadRequest)
			}))
			reflect["endpoints"] = []any{map[string]any{
				"provider": "copilot", "configured": true, "models_url": "http://" + server.Listener.Addr().String() + "/v1/models",
				"models": []string{"claude-sonnet-5.5", "gpt-5.4-mini", "gpt-6.2-sol"},
			}}
			server.Start()
			defer server.Close()
			cmd := aiderHarnessCommandWithSource(t, dir, harness, "node", fixture)
			cmd.Env = append(cmd.Env,
				"GH_AW_MODEL_ROUTING="+env["GH_AW_MODEL_ROUTING"],
				"AWF_REFLECT_ENABLED="+env["AWF_REFLECT_ENABLED"],
				"GH_AW_LLM_PROVIDER="+env["GH_AW_LLM_PROVIDER"],
				"AIDER_MODEL="+env["AIDER_MODEL"],
				"AIDER_REASONING_EFFORT=high", "GH_AW_TMP_DIR="+dir,
				"GH_AW_AIDER_TEST_REFLECT=", "TEST_AWF_REFLECT_URL="+server.URL+"/reflect",
			)
			output, err := cmd.Output()
			require.Equal(t, int32(1), reflectCalls.Load())
			require.Zero(t, selectorCalls.Load())
			if tc.wantError != "" {
				var exitError *exec.ExitError
				require.ErrorAs(t, err, &exitError)
				require.Contains(t, string(exitError.Stderr), tc.wantError)
				require.Empty(t, output, "the CLI fixture must not run")
				return
			}
			var exitError *exec.ExitError
			if errors.As(err, &exitError) {
				t.Fatalf("Aider harness exited: %s", exitError.Stderr)
			}
			require.NoError(t, err)
			var result struct {
				Args        []string
				Model, Omit string
			}
			require.NoError(t, json.Unmarshal(output, &result))
			require.Equal(t, "openai/"+tc.model, result.Model)
			wantArgs := []string{"--model", result.Model, "--openai-api-base", server.URL + "/v1"}
			if tc.effort != "" {
				wantArgs = append(wantArgs, "--reasoning-effort", tc.effort, "--no-check-model-accepts-settings")
				require.Empty(t, result.Omit)
			} else {
				require.Equal(t, "1", result.Omit)
			}
			require.Equal(t, append(wantArgs, "--message-file", filepath.Join(dir, "prompt with spaces.md")), result.Args)

			// Project both the AWF proxy log and the harness's applied tuple into the usage artifact.
			record := map[string]any{
				"_schema": "model-routing/v0.29.21", "event": "model_routing", "stage": "selection", "provider": "copilot",
				"selected_model": "github-copilot/" + tc.model, "wire_model": tc.model,
				"selected_effort": effort, "endpoint": tc.endpoint, "selection_source": tc.source,
			}
			if tc.source == "fallback" {
				record["fallback_reason"] = "no_route"
				record["fallback_tier"] = "lightweight"
			}
			logDir := filepath.Join(dir, "sandbox", "firewall", "logs", "api-proxy-logs")
			require.NoError(t, os.MkdirAll(logDir, 0o700))
			recordJSON, err := json.Marshal(record)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(logDir, "model-routing.jsonl"), append(recordJSON, '\n'), 0o600))
			selections := collectUnifiedSessionEventData(t, dir, "aider", "firewall.model_routing")
			require.Len(t, selections, 1)
			require.Equal(t, tc.source, selections[0]["selectionSource"])
			require.Equal(t, record["fallback_reason"], selections[0]["fallbackReason"])
			outcomes := collectUnifiedSessionEventData(t, dir, "aider", "model_routing.outcome")
			require.Len(t, outcomes, 1)
			require.Equal(t, "selected", outcomes[0]["status"])
			require.Equal(t, tc.model, outcomes[0]["wireModel"])
			require.Equal(t, tc.endpoint, outcomes[0]["effectiveEndpoint"])
			require.Equal(t, effort, outcomes[0]["appliedEffort"])
		})
	}
}

func TestAiderHarnessTierSelector(t *testing.T) {
	newInspectFixture := func(t *testing.T, dir string) string {
		t.Helper()
		fixture := filepath.Join(dir, "inspect.cjs")
		require.NoError(t, os.WriteFile(fixture, []byte(`process.stdout.write(JSON.stringify({args: process.argv.slice(2), env: process.env}));`), 0o600))
		return fixture
	}

	for _, phase := range []string{"agent", "detection"} {
		t.Run("selects compatible Chat Completions model in "+phase, func(t *testing.T) {
			var receivedReq map[string]any
			var receivedMethod, receivedPath string
			var decodeErr error
			var callCount atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				callCount.Add(1)
				receivedMethod = r.Method
				receivedPath = r.URL.Path
				decodeErr = json.NewDecoder(r.Body).Decode(&receivedReq)
				endpoints, _ := receivedReq["endpoints"].([]any)
				// Simulate AWF choosing between Responses-only gpt-6.2-sol and Chat Completions claude-sonnet-5.5.
				w.Header().Set("Content-Type", "application/json")
				for _, ep := range endpoints {
					if ep == "/chat/completions" {
						_ = json.NewEncoder(w).Encode(map[string]any{
							"status":           "selected",
							"provider":         "copilot",
							"wire_model":       "claude-sonnet-5.5",
							"endpoint":         "/chat/completions",
							"effort":           "medium",
							"tier":             "standard",
							"selection_source": "tier_fallback",
						})
						return
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "no_eligible_candidate", "provider": "copilot"})
			}))
			defer srv.Close()

			dir := t.TempDir()
			// Repository .env attempts to override model and endpoint; CLI flags must bind both.
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".env"), []byte("AIDER_MODEL=openai/wrong-model\nAIDER_OPENAI_API_BASE=https://wrong.example/v1\n"), 0o600))
			fixture := newInspectFixture(t, dir)
			cmd := aiderHarnessCommand(t, dir, "node", fixture)
			reflectJSON, err := json.Marshal(map[string]any{
				"ok": true,
				"reflectData": map[string]any{
					"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
					"endpoints": []any{
						map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
					},
				},
			})
			require.NoError(t, err)
			cmd.Env = append(cmd.Env,
				"AWF_REFLECT_ENABLED=1",
				"GH_AW_TMP_DIR="+dir,
				"GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
				"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
				"AIDER_MODEL=copilot/auto",
				"GH_AW_LLM_PROVIDER=github",
				"GH_AW_PHASE="+phase,
				"GH_AW_MODEL_ROUTING=0",
			)
			output, err := cmd.Output()
			require.NoError(t, err)
			require.Equal(t, int32(1), callCount.Load())
			require.Equal(t, http.MethodPost, receivedMethod)
			require.Equal(t, "/select-model", receivedPath)
			require.NoError(t, decodeErr)
			assert.Equal(t, "copilot", receivedReq["provider"])
			assert.Equal(t, []any{"/chat/completions"}, receivedReq["endpoints"])
			assert.Equal(t, []any{"none", "minimal", "low", "medium", "high", "xhigh", "max"}, receivedReq["supported_efforts"])

			var result struct {
				Args []string
				Env  map[string]string
			}
			require.NoError(t, json.Unmarshal(output, &result))
			assert.Equal(t, "openai/claude-sonnet-5.5", result.Env["AIDER_MODEL"])
			assert.Equal(t, "http://localhost:43123", result.Env["OPENAI_API_BASE"])
			assert.Equal(t, "awf-proxy", result.Env["OPENAI_API_KEY"])
			assert.NotContains(t, result.Env, "AIDER_REASONING_EFFORT")
			assert.NotContains(t, result.Env, "GH_AW_AIDER_OMIT_REASONING_EFFORT")
			assert.Equal(t, []string{
				"--model", "openai/claude-sonnet-5.5",
				"--openai-api-base", "http://localhost:43123",
				"--reasoning-effort", "medium",
				"--no-check-model-accepts-settings",
				"--message-file", filepath.Join(dir, "prompt with spaces.md"),
			}, result.Args)

			if phase == "detection" {
				require.NoFileExists(t, filepath.Join(dir, "agent/model-resolution.json"))
				return
			}
			records := collectUnifiedSessionModelResolution(t, dir, "aider")
			require.Len(t, records, 1)
			assert.Equal(t, map[string]any{
				"engine":           "aider",
				"role":             "main",
				"configured_model": "copilot/auto",
				"resolved_model":   "claude-sonnet-5.5",
				"provider":         "copilot",
				"status":           "resolved",
				"cause":            nil,
				"effort":           "medium",
				"tier":             "standard",
				"selection_source": "tier_fallback",
			}, records[0])
		})
	}

	t.Run("omits effort flags when selector omits effort", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":           "selected",
				"provider":         "copilot",
				"wire_model":       "gpt-5.4-mini",
				"endpoint":         "/chat/completions",
				"effort":           nil,
				"tier":             "lightweight",
				"selection_source": "tier_fallback",
			})
		}))
		defer srv.Close()

		dir := t.TempDir()
		fixture := newInspectFixture(t, dir)
		cmd := aiderHarnessCommand(t, dir, "node", fixture)
		reflectJSON, err := json.Marshal(map[string]any{
			"ok": true,
			"reflectData": map[string]any{
				"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
				"endpoints": []any{
					map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
				},
			},
		})
		require.NoError(t, err)
		cmd.Env = append(cmd.Env,
			"AWF_REFLECT_ENABLED=1",
			"GH_AW_TMP_DIR="+dir,
			"GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
			"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
			"AIDER_MODEL=copilot/auto",
			"GH_AW_LLM_PROVIDER=github",
		)
		output, err := cmd.Output()
		require.NoError(t, err)
		var result struct {
			Args []string
			Env  map[string]string
		}
		require.NoError(t, json.Unmarshal(output, &result))
		assert.Equal(t, "openai/gpt-5.4-mini", result.Env["AIDER_MODEL"])
		assert.Equal(t, "1", result.Env["GH_AW_AIDER_OMIT_REASONING_EFFORT"])
		assert.Equal(t, []string{
			"--model", "openai/gpt-5.4-mini",
			"--openai-api-base", "http://localhost:43123",
			"--message-file", filepath.Join(dir, "prompt with spaces.md"),
		}, result.Args)

		records := collectUnifiedSessionModelResolution(t, dir, "aider")
		require.Len(t, records, 1)
		assert.Equal(t, "gpt-5.4-mini", records[0]["resolved_model"])
		assert.Nil(t, records[0]["effort"])
	})

	t.Run("forwards explicit effort override from query parameter or env", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			model      string
			extraEnv   []string
			wantEffort string
		}{
			{name: "query param", model: "copilot/auto?effort=high", wantEffort: "high"},
			{name: "env override", model: "copilot/auto", extraEnv: []string{"AIDER_REASONING_EFFORT=low"}, wantEffort: "low"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var receivedReq map[string]any
				var decodeErr error
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					decodeErr = json.NewDecoder(r.Body).Decode(&receivedReq)
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status":           "selected",
						"provider":         "copilot",
						"wire_model":       "claude-sonnet-5.5",
						"endpoint":         "/chat/completions",
						"effort":           tc.wantEffort,
						"tier":             "standard",
						"selection_source": "tier_fallback",
					})
				}))
				defer srv.Close()

				dir := t.TempDir()
				fixture := newInspectFixture(t, dir)
				cmd := aiderHarnessCommand(t, dir, "node", fixture)
				reflectJSON, err := json.Marshal(map[string]any{
					"ok": true,
					"reflectData": map[string]any{
						"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
						"endpoints": []any{
							map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
						},
					},
				})
				require.NoError(t, err)
				cmd.Env = append(cmd.Env,
					"AWF_REFLECT_ENABLED=1",
					"GH_AW_TMP_DIR="+dir,
					"GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
					"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
					"AIDER_MODEL="+tc.model,
					"GH_AW_LLM_PROVIDER=github",
				)
				cmd.Env = append(cmd.Env, tc.extraEnv...)
				output, err := cmd.Output()
				require.NoError(t, err)
				require.NoError(t, decodeErr)
				assert.Equal(t, tc.wantEffort, receivedReq["effort_override"])
				var result struct {
					Args []string
					Env  map[string]string
				}
				require.NoError(t, json.Unmarshal(output, &result))
				assert.NotContains(t, result.Env, "AIDER_REASONING_EFFORT")
				assert.NotContains(t, result.Env, "GH_AW_AIDER_OMIT_REASONING_EFFORT")
				assert.Equal(t, []string{
					"--model", "openai/claude-sonnet-5.5",
					"--openai-api-base", "http://localhost:43123",
					"--reasoning-effort", tc.wantEffort,
					"--no-check-model-accepts-settings",
					"--message-file", filepath.Join(dir, "prompt with spaces.md"),
				}, result.Args)
			})
		}
	})

	t.Run("fails closed without launching on empty eligible pool or out-of-constraint endpoint", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			response  map[string]any
			wantCause string
		}{
			{
				name:      "empty eligible pool",
				response:  map[string]any{"status": "no_eligible_candidate", "provider": "copilot"},
				wantCause: "no_eligible_candidate",
			},
			{
				name: "out-of-constraint endpoint",
				response: map[string]any{
					"status":           "selected",
					"provider":         "copilot",
					"wire_model":       "gpt-6.2-sol",
					"endpoint":         "/responses",
					"effort":           "medium",
					"tier":             "standard",
					"selection_source": "tier_fallback",
				},
				wantCause: "unsupported_endpoint",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(tc.response)
				}))
				defer srv.Close()

				dir := t.TempDir()
				cmd := aiderHarnessCommand(t, dir, "must-not-spawn")
				reflectJSON, err := json.Marshal(map[string]any{
					"ok": true,
					"reflectData": map[string]any{
						"model_selector": map[string]any{"endpoint": "/select-model", "method": "POST"},
						"endpoints": []any{
							map[string]any{"provider": "copilot", "configured": true, "models_url": "http://localhost:43123/models"},
						},
					},
				})
				require.NoError(t, err)
				cmd.Env = append(cmd.Env,
					"AWF_REFLECT_ENABLED=1",
					"GH_AW_TMP_DIR="+dir,
					"GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
					"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
					"AIDER_MODEL=copilot/auto",
					"GH_AW_LLM_PROVIDER=github",
				)
				output, err := cmd.CombinedOutput()
				require.Error(t, err)
				assert.NotContains(t, string(output), "spawning:")
				records := collectUnifiedSessionModelResolution(t, dir, "aider")
				require.Len(t, records, 1)
				assert.Equal(t, "failed", records[0]["status"])
				assert.Equal(t, tc.wantCause, records[0]["cause"])
				assert.Nil(t, records[0]["resolved_model"])
			})
		}
	})

	t.Run("bypasses selector for concrete pin, older AWF, disabled catalog, shadowed auto, and non-Copilot provider", func(t *testing.T) {
		var callCount atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callCount.Add(1)
			http.Error(w, "selector should not be called", http.StatusInternalServerError)
		}))
		defer srv.Close()

		for _, tc := range []struct {
			name        string
			provider    string
			epProvider  string
			model       string
			hasSelector bool
			extraEnv    []string
			wantModel   string
		}{
			{
				name: "concrete pin", provider: "github", epProvider: "copilot",
				model: "copilot/claude-haiku-5.5", hasSelector: true, wantModel: "openai/claude-haiku-5.5",
			},
			{
				name: "older AWF without model_selector", provider: "github", epProvider: "copilot",
				model: "copilot/auto", hasSelector: false, wantModel: "openai/auto",
			},
			{
				name: "disabled model catalog", provider: "github", epProvider: "copilot",
				model: "copilot/auto", hasSelector: true, extraEnv: []string{"GH_AW_MODEL_CATALOG=false"}, wantModel: "openai/auto",
			},
			{
				name: "shadowed models.auto", provider: "github", epProvider: "copilot",
				model: "copilot/auto", hasSelector: true, extraEnv: []string{`GH_AW_MODEL_ALIASES={"auto":["copilot/claude-haiku-5.5"]}`}, wantModel: "openai/auto",
			},
			{
				name: "non-Copilot openai provider", provider: "openai", epProvider: "openai",
				model: "openai/auto", hasSelector: true, wantModel: "openai/auto",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				fixture := newInspectFixture(t, dir)
				cmd := aiderHarnessCommand(t, dir, "node", fixture)
				reflectData := map[string]any{
					"endpoints": []any{
						map[string]any{"provider": tc.epProvider, "configured": true, "models_url": "http://localhost:43123/models"},
					},
				}
				if tc.hasSelector {
					reflectData["model_selector"] = map[string]any{"endpoint": "/select-model", "method": "POST"}
				}
				reflectJSON, err := json.Marshal(map[string]any{"ok": true, "reflectData": reflectData})
				require.NoError(t, err)
				cmd.Env = append(cmd.Env,
					"AWF_REFLECT_ENABLED=1",
					"GH_AW_TMP_DIR="+dir,
					"GH_AW_AIDER_TEST_REFLECT="+string(reflectJSON),
					"TEST_AWF_REFLECT_URL="+srv.URL+"/reflect",
					"AIDER_MODEL="+tc.model,
					"GH_AW_LLM_PROVIDER="+tc.provider,
				)
				cmd.Env = append(cmd.Env, tc.extraEnv...)
				output, err := cmd.Output()
				require.NoError(t, err)
				var result struct {
					Args []string
					Env  map[string]string
				}
				require.NoError(t, json.Unmarshal(output, &result))
				assert.Equal(t, tc.wantModel, result.Env["AIDER_MODEL"])
				assert.NotContains(t, result.Env, "GH_AW_AIDER_OMIT_REASONING_EFFORT")
				assert.Equal(t, []string{"--message-file", filepath.Join(dir, "prompt with spaces.md")}, result.Args)
				assert.NoFileExists(t, filepath.Join(dir, "agent", "model-resolution.json"))
			})
		}
		assert.Zero(t, callCount.Load())
	})
}

func TestAiderEntrypointSuppressesRepoReasoningEffortWhenOmitted(t *testing.T) {
	args := loadAiderSample(t).Behaviors.Execution.Args
	require.GreaterOrEqual(t, len(args), 2)
	source := args[1]
	start := strings.Index(source, `if os.environ.get("GH_AW_AIDER_OMIT_REASONING_EFFORT") == "1":`)
	end := strings.Index(source, `emit("session.init"`)
	require.GreaterOrEqual(t, start, 0)
	require.Greater(t, end, start)

	// Run the exact entrypoint suppression block with a repository .aider.conf.yml
	// that configures reasoning-effort: high and check-model-accepts-settings: false.
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".aider.conf.yml"), []byte("reasoning-effort: high\ncheck-model-accepts-settings: false\n"), 0o600))
	script := `import os, sys, types
sent = []
class FakeModel:
    def __init__(self, extra_params=None):
        self.extra_params = extra_params
    def set_reasoning_effort(self, effort):
        self.extra_params = self.extra_params or {}
        self.extra_params.setdefault("extra_body", {})["reasoning_effort"] = effort
    def send_completion(self, messages, functions=None, stream=False, temperature=None):
        kwargs = {"model": "openai/gpt-5.4-mini"}
        if self.extra_params:
            kwargs.update(self.extra_params)
        sent.append(kwargs)
        return None, {}
aider_pkg = types.ModuleType("aider")
aider_models_mod = types.ModuleType("aider.models")
aider_models_mod.Model = FakeModel
aider_pkg.models = aider_models_mod
sys.modules["aider"] = aider_pkg
sys.modules["aider.models"] = aider_models_mod
os.environ["GH_AW_AIDER_OMIT_REASONING_EFFORT"] = "1"
` + source[start:end] + `
# Case 1: repo .aider.conf.yml calls set_reasoning_effort("high")
m1 = FakeModel()
m1.set_reasoning_effort("high")
m1.send_completion([{"role": "user", "content": "hi"}])
assert "extra_body" not in sent[-1] and "reasoning_effort" not in sent[-1], sent[-1]

# Case 2: model-settings-file injects extra_params.extra_body.reasoning_effort and another key
m2 = FakeModel({"extra_body": {"reasoning_effort": "high", "keep": True}, "reasoning_effort": "high"})
m2.send_completion([{"role": "user", "content": "hi"}])
assert sent[-1]["extra_body"] == {"keep": True} and "reasoning_effort" not in sent[-1], sent[-1]
`
	cmd := exec.Command("python3", "-c", script)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)

	// Incompatible Aider Model interface fails with an explicit compatibility error.
	badScript := `import os, sys, types
class IncompatibleModel:
    pass
aider_pkg = types.ModuleType("aider")
aider_models_mod = types.ModuleType("aider.models")
aider_models_mod.Model = IncompatibleModel
aider_pkg.models = aider_models_mod
sys.modules["aider"] = aider_pkg
sys.modules["aider.models"] = aider_models_mod
os.environ["GH_AW_AIDER_OMIT_REASONING_EFFORT"] = "1"
` + source[start:end]
	badCmd := exec.Command("python3", "-c", badScript)
	badCmd.Dir = dir
	badOut, badErr := badCmd.CombinedOutput()
	require.Error(t, badErr)
	assert.Contains(t, string(badOut), "Incompatible Aider Model API")
}
