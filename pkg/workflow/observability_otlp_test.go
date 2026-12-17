//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOTLPMetricsHeadersUseMetricsDestination(t *testing.T) {
	headers := map[string]any{"Authorization": "example"}
	for name, otlp := range map[string]map[string]any{
		"string": {"endpoint": "https://trace.sentry.io", "metrics-endpoint": "https://collector.example", "headers": headers},
		"object": {"endpoint": map[string]any{"url": "https://trace.sentry.io", "metrics-url": "https://collector.example", "headers": headers}},
		"array":  {"endpoint": []any{map[string]any{"url": "https://collector.example", "metrics-url": "https://trace.sentry.io", "headers": headers}}},
	} {
		t.Run(name, func(t *testing.T) {
			entries := resolveTestOTLPEndpoints(map[string]any{"observability": map[string]any{"otlp": otlp}})
			require.Len(t, entries, 1)
			if name == "array" {
				assert.Equal(t, "Authorization=example", entries[0].Headers)
				assert.Equal(t, "x-sentry-auth=example", entries[0].MetricsHeaders)
			} else {
				assert.Equal(t, "x-sentry-auth=example", entries[0].Headers)
				assert.Equal(t, "Authorization=example", entries[0].MetricsHeaders)
			}
		})
	}
}

func TestCompileOTLPOptOut(t *testing.T) {
	const source = `---
on:
  schedule:
    - cron: "0 12 * * *"
  workflow_dispatch:
engine: claude
permissions:
  contents: read
network:
  allowed: [defaults]
env:
  KEEP: preserved
`
	for _, tc := range []struct {
		name, config string
		disabled     bool
		importedOff  bool
	}{
		{name: "defaults"},
		{name: "disabled", config: "observability: { otlp: false }\n", disabled: true},
		{name: "disabled with import", config: "observability: { otlp: false }\nimports: [shared.md]\n", disabled: true},
		{name: "imported opt-out has no effect", config: "imports: [shared.md]\n", importedOff: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			importedConfig := `---
observability:
  otlp:
    endpoint: https://imported.example.com
    headers: ${{ secrets.IMPORTED_OTLP_HEADERS }}
---
`
			if tc.importedOff {
				importedConfig = `---
observability:
  otlp: false
---
`
			}
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(importedConfig), 0600))
			path := filepath.Join(dir, "telemetry.md")
			require.NoError(t, os.WriteFile(path, []byte(source+tc.config+"---\nSay hello.\n"), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(path))
			lock, err := os.ReadFile(filepath.Join(dir, "telemetry.lock.yml"))
			require.NoError(t, err)

			var workflow struct {
				Env map[string]string `yaml:"env"`
			}
			require.NoError(t, yaml.Unmarshal(lock, &workflow))
			assert.Equal(t, "preserved", workflow.Env["KEEP"])
			for _, key := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS", "GH_AW_OTLP_ENDPOINTS", "GH_AW_OTLP_IF_MISSING"} {
				if tc.disabled {
					assert.NotContains(t, workflow.Env, key)
				} else {
					assert.Contains(t, workflow.Env, key)
				}
			}
			if tc.disabled {
				assert.NotContains(t, string(lock), "secrets.GH_AW_DEFAULT_OTLP_")
				assert.NotContains(t, string(lock), "secrets.IMPORTED_OTLP_HEADERS")
				assert.NotContains(t, string(lock), "imported.example.com")
				assert.NotContains(t, string(lock), "Check OTLP telemetry configuration")
				assert.Contains(t, workflow.Env, "GH_AW_OTEL_METRICS")
				assert.Contains(t, string(lock), "/tmp/gh-aw/otel.jsonl")
				assert.Contains(t, string(lock), "otel-metrics.jsonl")
				assert.Contains(t, string(lock), "Generate observability summary")
				assert.Contains(t, string(lock), "Emit OTLP job conclusion before artifacts")
			} else if tc.importedOff {
				assert.Contains(t, workflow.Env, "OTEL_EXPORTER_OTLP_ENDPOINT")
				assert.NotContains(t, string(lock), "imported.example.com")
			}
		})
	}
}

// TestExtractOTLPEndpointDomain verifies hostname extraction from OTLP endpoint URLs.
func TestExtractOTLPEndpointDomain(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		expected string
	}{
		{
			name:     "empty endpoint returns empty string",
			endpoint: "",
			expected: "",
		},
		{
			name:     "GitHub Actions expression returns empty string",
			endpoint: "${{ secrets.OTLP_ENDPOINT }}",
			expected: "",
		},
		{
			name:     "inline expression returns empty string",
			endpoint: "https://${{ secrets.HOST }}:4317",
			expected: "",
		},
		{
			name:     "HTTPS URL without port",
			endpoint: "https://traces.example.com",
			expected: "traces.example.com",
		},
		{
			name:     "HTTPS URL with port",
			endpoint: "https://traces.example.com:4317",
			expected: "traces.example.com",
		},
		{
			name:     "HTTP URL with path",
			endpoint: "http://otel-collector.internal:4318/v1/traces",
			expected: "otel-collector.internal",
		},
		{
			name:     "gRPC URL",
			endpoint: "grpc://traces.example.com:4317",
			expected: "traces.example.com",
		},
		{
			name:     "subdomain",
			endpoint: "https://otel.collector.corp.example.com:4317",
			expected: "otel.collector.corp.example.com",
		},
		{
			name:     "invalid URL (no scheme) returns empty string",
			endpoint: "traces.example.com:4317",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := observability.ExtractEndpointDomain(tt.endpoint)
			assert.Equal(t, tt.expected, got, "ExtractEndpointDomain(%q)", tt.endpoint)
		})
	}
}

func TestHasOTLPGitHubOIDCAuth(t *testing.T) {
	assert.True(t, hasOTLPGitHubOIDCAuth(&WorkflowData{
		Observability: observability.Resolved{
			State: observability.StateConfigured,
			WorkloadIdentity: &observability.WorkloadIdentity{
				Provider: "google",
				Audience: "//iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/pool/providers/github",
			},
		},
	}))

	assert.True(t, hasOTLPGitHubOIDCAuth(&WorkflowData{
		Observability: observability.Resolved{
			State:     observability.StateConfigured,
			Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
			GitHubApp: &observability.GitHubAppAuth{},
		},
	}))

	assert.False(t, hasOTLPGitHubOIDCAuth(&WorkflowData{
		Observability: observability.Resolved{
			State: observability.StateConfigured,
		},
	}))

	assert.False(t, hasOTLPGitHubOIDCAuth(&WorkflowData{
		Observability: observability.Resolved{
			State: observability.StateConfigured,
			GitHubApp: &observability.GitHubAppAuth{
				Credentials: &GitHubAppConfig{
					AppID:      "${{ vars.APP_ID }}",
					PrivateKey: "${{ secrets.APP_PRIVATE_KEY }}",
				},
			},
		},
	}))

	assert.False(t, hasOTLPGitHubOIDCAuth(&WorkflowData{
		Observability: (observability.Resolved{
			State:     observability.StateConfigured,
			Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
			GitHubApp: &observability.GitHubAppAuth{Audience: "collector"},
		}).DryRun(),
	}))
}

func TestObservabilityGitHubAppCredentials(t *testing.T) {
	data := resolveTestObservability(t, nil, map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{
					"app-id":      "${{ vars.APP_ID }}",
					"private-key": "${{ secrets.APP_PRIVATE_KEY }}",
				},
			},
		},
	})
	got := resolvedObservability(data).GitHubAppCredentials()
	require.NotNil(t, got)
	assert.Equal(t, "${{ vars.APP_ID }}", got.AppID)
	assert.Equal(t, "${{ secrets.APP_PRIVATE_KEY }}", got.PrivateKey)
}

func TestInjectOTLPConfig_Protocol(t *testing.T) {
	t.Parallel()
	for _, configuredEnv := range []string{"", "env:\n  OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf"} {
		t.Run(configuredEnv, func(t *testing.T) {
			compiler := NewCompiler()
			data := resolveTestObservability(t, &WorkflowData{Env: WorkflowEnv{YAML: configuredEnv}}, nil)
			compiler.injectOTLPConfig(data)
			assert.Equal(t, 1, strings.Count(data.Env.YAML, "OTEL_EXPORTER_OTLP_PROTOCOL:"))
			if configuredEnv == "" {
				assert.Contains(t, data.Env.YAML, "OTEL_EXPORTER_OTLP_PROTOCOL: ${{ vars.OTEL_EXPORTER_OTLP_PROTOCOL }}")
			} else {
				assert.Contains(t, data.Env.YAML, "OTEL_EXPORTER_OTLP_PROTOCOL: http/protobuf")
				assert.NotContains(t, data.Env.YAML, "vars.OTEL_EXPORTER_OTLP_PROTOCOL")
			}
		})
	}
}

func TestInjectOTLPConfig_MetricsDefaultsOnAndAllowsOverrides(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		env         string
		wantValue   string
		wantDefault bool
	}{
		{name: "default on", wantValue: "GH_AW_OTEL_METRICS: ${{ vars.GH_AW_OTEL_METRICS || 'true' }}", wantDefault: true},
		{name: "explicit opt out", env: "env:\n  GH_AW_OTEL_METRICS: 'false'", wantValue: "GH_AW_OTEL_METRICS: 'false'"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := resolveTestObservability(t, &WorkflowData{Env: WorkflowEnv{YAML: test.env}}, nil)
			NewCompiler().injectOTLPConfig(data)
			assert.Equal(t, 1, strings.Count(data.Env.YAML, "GH_AW_OTEL_METRICS:"))
			assert.Contains(t, data.Env.YAML, test.wantValue)
			if test.wantDefault {
				assert.NotContains(t, data.Env.YAML, "GH_AW_OTEL_METRICS: 'false'")
			}
		})
	}
}

func TestInjectOTLPConfig_OrderedDefaults(t *testing.T) {
	compiler := NewCompiler()
	local := &WorkflowData{Observability: observability.Resolved{State: observability.StateDisabled}}
	compiler.injectOTLPConfig(local)
	require.Equal(t, WorkflowEnv{YAML: "env:\n  GH_AW_OTEL_METRICS: ${{ vars.GH_AW_OTEL_METRICS || 'true' }}"}, local.Env)
	local.Env.YAML = "env:\n  GH_AW_OTEL_METRICS: 'false'\n"
	compiler.injectOTLPConfig(local)
	require.Equal(t, "env:\n  GH_AW_OTEL_METRICS: 'false'\n", local.Env.YAML)

	const authored = `env:
  OTEL_SERVICE_NAME: 'shared: service'
  OTEL_EXPORTER_OTLP_ENDPOINT: https://authored.example.com
  OTEL_RESOURCE_ATTRIBUTES: 'key=value'`
	sources := map[string]string{
		"OTEL_SERVICE_NAME":           "shared.md",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "(main workflow)",
		"OTEL_RESOURCE_ATTRIBUTES":    "(main workflow)",
	}
	data := &WorkflowData{
		Env: WorkflowEnv{YAML: authored, Sources: maps.Clone(sources)},
		Observability: observability.Resolved{
			State: observability.StateConfigured,
			Endpoints: []observability.ResolvedEndpoint{
				{URL: "https://a.example.com", Headers: "x=a"},
				{URL: "https://b.example.com", Headers: "x=b"},
			},
			EffectiveIfMissing: "warn",
			Attributes:         map[string]string{"team": "O'Brien"},
		},
	}
	const expected = authored + `
  OTEL_EXPORTER_OTLP_PROTOCOL: ${{ vars.OTEL_EXPORTER_OTLP_PROTOCOL }}
  GH_AW_OTEL_METRICS: ${{ vars.GH_AW_OTEL_METRICS || 'true' }}
  OTEL_EXPORTER_OTLP_HEADERS: x=a
  GH_AW_OTLP_ALL_HEADERS: x=a,x=b
  GH_AW_OTLP_LOGS_ENABLED: ${{ vars.GH_AW_OTLP_LOGS_ENABLED }}
  GH_AW_OTLP_LOGS_MAX_BYTES: ${{ vars.GH_AW_OTLP_LOGS_MAX_BYTES }}
  GH_AW_OTLP_ENDPOINTS: '[{"url":"https://a.example.com","headers":"x=a"},{"url":"https://b.example.com","headers":"x=b"}]'
  GH_AW_OTLP_IF_MISSING: warn
  GH_AW_OTLP_ATTRIBUTES: '{"team":"O''Brien"}'`
	for range 2 {
		compiler.injectOTLPConfig(data)
		require.Equal(t, WorkflowEnv{YAML: expected, Sources: sources}, data.Env)
	}
	view := readWorkflowEnv(data.Env)
	assert.Equal(t, "shared: service", view.values["OTEL_SERVICE_NAME"])
	attributes, ok := view.values["GH_AW_OTLP_ATTRIBUTES"].(string)
	require.True(t, ok)
	assert.JSONEq(t, `{"team":"O'Brien"}`, attributes)
	assert.Contains(t, view.names, "GH_AW_OTLP_ALL_HEADERS")
	data.Observability = data.Observability.DryRun()
	data.Env = WorkflowEnv{}
	compiler.injectOTLPConfig(data)
	assert.Empty(t, data.Env)
}

// TestInjectOTLPConfig verifies that injectOTLPConfig correctly modifies WorkflowData.
func TestInjectOTLPConfig(t *testing.T) {
	newCompiler := func() *Compiler { return &Compiler{} }

	t.Run("falls back to enterprise defaults when OTLP is not configured", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{}, nil)
		c.injectOTLPConfig(wd)
		assert.Empty(t, wd.Network.Allowed, "Allowed should remain empty for expression endpoints")
		assert.True(t, isOTLPDefaultCredentialsCheckNeeded(wd), "enterprise defaults should be flagged")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: ${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: ${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}")
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_IF_MISSING: ignore", "unset enterprise defaults must be a no-op")
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_LOGS_ENABLED: ${{ vars.GH_AW_OTLP_LOGS_ENABLED }}")
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_LOGS_MAX_BYTES: ${{ vars.GH_AW_OTLP_LOGS_MAX_BYTES }}")
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTEL_METRICS: ${{ vars.GH_AW_OTEL_METRICS || 'true' }}")
	})

	t.Run("preserves explicit session log opt out without duplicate keys", func(t *testing.T) {
		wd := resolveTestObservability(t, &WorkflowData{
			Env: WorkflowEnv{YAML: "env:\n  GH_AW_OTLP_LOGS_ENABLED: 'false'\n  GH_AW_OTLP_LOGS_MAX_BYTES: '4096'"},
		}, nil)
		newCompiler().injectOTLPConfig(wd)
		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "GH_AW_OTLP_LOGS_ENABLED:"))
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_LOGS_ENABLED: 'false'")
		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "GH_AW_OTLP_LOGS_MAX_BYTES:"))
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_LOGS_MAX_BYTES: '4096'")
	})

	t.Run("injects env vars when endpoint is a secret expression", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "${{ secrets.OTLP_ENDPOINT }}"},
			},
		})
		c.injectOTLPConfig(wd)

		// Slices.Network.Allowed should NOT be populated (can't resolve expression)
		assert.Empty(t, wd.Network.Allowed, "Allowed should be empty for expression endpoints")

		// Env should contain the OTEL vars
		require.NotEmpty(t, wd.Env.YAML, "Env should be set")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: ${{ secrets.OTLP_ENDPOINT }}", "should contain endpoint var")
		assert.Contains(t, wd.Env.YAML, "OTEL_SERVICE_NAME: gh-aw", "should contain service name")
	})

	t.Run("injects if-missing env var when if-missing is set to ignore", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint":   "${{ secrets.OTLP_ENDPOINT }}",
					"if-missing": "ignore",
				},
			},
		})
		c.injectOTLPConfig(wd)
		require.NotEmpty(t, wd.Env.YAML)
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_IF_MISSING: ignore")
	})

	t.Run("injects if-missing env var when if-missing is set to warn", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint":   "${{ secrets.OTLP_ENDPOINT }}",
					"if-missing": "warn",
				},
			},
		})
		c.injectOTLPConfig(wd)
		require.NotEmpty(t, wd.Env.YAML)
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_IF_MISSING: warn")
	})

	t.Run("allows Google workload identity hosts even for expression endpoints", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "${{ secrets.OTLP_ENDPOINT }}",
					"workload-identity": map[string]any{
						"provider": "google",
						"audience": "projects/123/locations/global/workloadIdentityPools/pool/providers/github",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Network.Allowed, "sts.googleapis.com")
		assert.Contains(t, wd.Network.Allowed, "iamcredentials.googleapis.com")
	})

	t.Run("adds domain to new NetworkPermissions and injects env vars for static URL", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Network.Allowed, "traces.example.com", "should contain OTLP domain")

		require.NotEmpty(t, wd.Env.YAML, "Env should be set")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com:4317")
		assert.Contains(t, wd.Env.YAML, "OTEL_SERVICE_NAME: gh-aw")
		assert.True(t, strings.HasPrefix(wd.Env.YAML, "env:"), "Env should start with 'env:'")
	})

	t.Run("injects OTEL_RESOURCE_ATTRIBUTES with gh-aw context and engine id", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{Engine: &EngineConfig{ID: "copilot"}}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(
			t,
			wd.Env.YAML,
			"OTEL_RESOURCE_ATTRIBUTES: 'gh-aw.workflow.name=unknown,gh-aw.repository=${{ github.repository }},gh-aw.run.id=${{ github.run_id }},github.run_id=${{ github.run_id }},gh-aw.engine.id=copilot'",
		)
	})

	t.Run("injects OTEL_RESOURCE_ATTRIBUTES without engine id when unavailable", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(
			t,
			wd.Env.YAML,
			"OTEL_RESOURCE_ATTRIBUTES: 'gh-aw.workflow.name=unknown,gh-aw.repository=${{ github.repository }},gh-aw.run.id=${{ github.run_id }},github.run_id=${{ github.run_id }}'",
		)
		assert.NotContains(t, wd.Env.YAML, "gh-aw.engine.id=")
	})

	t.Run("percent-encodes OTEL_RESOURCE_ATTRIBUTES engine id value", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{Engine: &EngineConfig{ID: `copilot,eq=uals\slash`}}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(
			t,
			wd.Env.YAML,
			`gh-aw.engine.id=copilot%2Ceq%3Duals%5Cslash`,
		)
	})

	t.Run("percent-encodes OTEL_RESOURCE_ATTRIBUTES workflow name value", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{DisplayName: "triage weekly,run\\v2"}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, `gh-aw.workflow.name=triage%20weekly%2Crun%5Cv2`)
	})

	t.Run("percent-encodes apostrophes in OTEL_RESOURCE_ATTRIBUTES values", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{DisplayName: "owner's workflow"}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "OTEL_RESOURCE_ATTRIBUTES:", "resource attributes should be injected")
		assert.Contains(
			t,
			wd.Env.YAML,
			"OTEL_RESOURCE_ATTRIBUTES: 'gh-aw.workflow.name=owner%27s%20workflow,gh-aw.repository=${{ github.repository }},gh-aw.run.id=${{ github.run_id }},github.run_id=${{ github.run_id }}'",
			"resource attributes should remain fully single-quoted after percent-encoding",
		)
	})

	t.Run("appends custom OTLP resource attributes", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Engine:      &EngineConfig{ID: "copilot"},
			DisplayName: "triage weekly",
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com:4317",
					"resource-attributes": map[string]any{
						"my.actor":       "${{ github.actor }}",
						"my.target repo": "owner/repo,weekly",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(
			t,
			wd.Env.YAML,
			"OTEL_RESOURCE_ATTRIBUTES: 'gh-aw.workflow.name=triage%20weekly,gh-aw.repository=${{ github.repository }},gh-aw.run.id=${{ github.run_id }},github.run_id=${{ github.run_id }},gh-aw.engine.id=copilot,my.actor=${{ github.actor }},my.target%20repo=owner%2Frepo%2Cweekly'",
		)
	})

	t.Run("appends domain to existing NetworkPermissions.Allowed", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Network: NetworkPermissions{
				Allowed: []string{"api.github.com", "pypi.org"},
			},
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com:4317"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Network.Allowed, "api.github.com", "existing domains should remain")
		assert.Contains(t, wd.Network.Allowed, "pypi.org", "existing domains should remain")
		assert.Contains(t, wd.Network.Allowed, "traces.example.com", "OTLP domain should be appended")
	})

	t.Run("appends OTEL vars to existing Env block", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Env: WorkflowEnv{YAML: "env:\n  MY_VAR: hello"},
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "MY_VAR: hello", "existing env var should remain")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com")
		assert.Contains(t, wd.Env.YAML, "OTEL_SERVICE_NAME: gh-aw")
		// Should still be a single env: block
		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "env:"), "should have exactly one env: key")
	})

	t.Run("preserves user-defined OTEL_SERVICE_NAME and does not inject duplicate", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Env: WorkflowEnv{YAML: "env:\n  OTEL_SERVICE_NAME: my-service"},
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "OTEL_SERVICE_NAME: my-service", "user-defined service name should be preserved")
		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "OTEL_SERVICE_NAME:"), "OTEL_SERVICE_NAME should appear exactly once")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com", "endpoint should still be injected")
	})

	t.Run("preserves user-defined OTEL_EXPORTER_OTLP_ENDPOINT and does not inject duplicate", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Env: WorkflowEnv{YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://user-collector.example.com"},
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://user-collector.example.com", "user-defined endpoint should be preserved")
		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT:"), "OTEL_EXPORTER_OTLP_ENDPOINT should appear exactly once")
	})

	t.Run("preserves user-defined GH_AW_OTLP_ENDPOINTS and does not inject duplicate", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			Env: WorkflowEnv{YAML: "env:\n  GH_AW_OTLP_ENDPOINTS: '[]'"},
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Equal(t, 1, strings.Count(wd.Env.YAML, "GH_AW_OTLP_ENDPOINTS:"), "GH_AW_OTLP_ENDPOINTS should appear exactly once")
	})

	t.Run("OTEL_SERVICE_NAME includes sanitized workflow ID when available", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, &WorkflowData{
			WorkflowID: "Repo Triage/Weekly",
		}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://otel.corp.com"},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "OTEL_SERVICE_NAME: gh-aw.repo-triage-weekly", "service name should include sanitized workflow ID")
	})

	t.Run("injects OTEL_EXPORTER_OTLP_HEADERS when headers are configured", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers":  "Authorization=Bearer tok,X-Tenant=acme",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: Authorization=Bearer tok,X-Tenant=acme", "headers var should be injected")
	})

	t.Run("injects OTEL_EXPORTER_OTLP_HEADERS for secret expression", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers":  "${{ secrets.OTLP_HEADERS }}",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: ${{ secrets.OTLP_HEADERS }}", "headers var should support secret expressions")
	})

	t.Run("does not inject OTEL_EXPORTER_OTLP_HEADERS when headers not configured", func(t *testing.T) {
		c := newCompiler()
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)
		assert.NotContains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS", "headers var should not appear when unconfigured")
	})
}

// TestIsOTLPHeadersPresent verifies that isOTLPHeadersPresent correctly detects
// whether OTEL_EXPORTER_OTLP_HEADERS is present in the workflow env block.
func TestIsOTLPHeadersPresent(t *testing.T) {
	tests := []struct {
		name     string
		data     *WorkflowData
		expected bool
	}{
		{
			name:     "nil WorkflowData returns false",
			data:     nil,
			expected: false,
		},
		{
			name:     "empty Env returns false",
			data:     &WorkflowData{},
			expected: false,
		},
		{
			name: "Env without OTEL_EXPORTER_OTLP_HEADERS returns false",
			data: &WorkflowData{
				Env: WorkflowEnv{YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com\n  OTEL_SERVICE_NAME: gh-aw"},
			},
			expected: false,
		},
		{
			name: "Env with OTEL_EXPORTER_OTLP_HEADERS returns true",
			data: &WorkflowData{
				Env: WorkflowEnv{
					YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com\n  OTEL_SERVICE_NAME: gh-aw\n  OTEL_EXPORTER_OTLP_HEADERS: Authorization=Bearer tok",
				},
			},
			expected: true,
		},
		{
			name: "Env with secret expression headers returns true",
			data: &WorkflowData{
				Env: WorkflowEnv{
					YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: ${{ secrets.OTLP_ENDPOINT }}\n  OTEL_SERVICE_NAME: gh-aw\n  OTEL_EXPORTER_OTLP_HEADERS: ${{ secrets.OTLP_HEADERS }}",
				},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isOTLPHeadersPresent(tt.data)
			assert.Equal(t, tt.expected, got, "isOTLPHeadersPresent")
		})
	}
}

// TestGenerateOTLPHeadersMaskStep verifies that generateOTLPHeadersMaskStep
// emits a step that delegates to mask_otlp_headers.sh.
func TestGenerateOTLPHeadersMaskStep(t *testing.T) {
	step := generateOTLPHeadersMaskStep()

	assert.Contains(t, step, "- name: Mask OTLP telemetry headers", "should have the masking step name")
	assert.Contains(t, step, "mask_otlp_headers.sh", "should delegate to the mask_otlp_headers.sh script")
	assert.Contains(t, step, "${RUNNER_TEMP}/gh-aw/actions/", "should reference the runtime actions directory")
}

// TestInjectOTLPConfig_HeadersPresenceAfterInjection verifies that
// isOTLPHeadersPresent returns the expected value after injectOTLPConfig runs.
func TestInjectOTLPConfig_HeadersPresenceAfterInjection(t *testing.T) {
	t.Run("isOTLPHeadersPresent returns true after headers are injected", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers":  "Authorization=Bearer tok",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.True(t, isOTLPHeadersPresent(wd), "isOTLPHeadersPresent should return true after headers are injected")
	})

	t.Run("isOTLPHeadersPresent returns false when no headers are configured", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.False(t, isOTLPHeadersPresent(wd), "isOTLPHeadersPresent should return false when no headers are configured")
	})
}

// TestIsOTLPAttributesPresent verifies that isOTLPAttributesPresent correctly detects
// whether GH_AW_OTLP_ATTRIBUTES is present in the workflow env block.
func TestIsOTLPAttributesPresent(t *testing.T) {
	tests := []struct {
		name     string
		data     *WorkflowData
		expected bool
	}{
		{
			name:     "nil WorkflowData returns false",
			data:     nil,
			expected: false,
		},
		{
			name:     "empty Env returns false",
			data:     &WorkflowData{},
			expected: false,
		},
		{
			name: "Env without GH_AW_OTLP_ATTRIBUTES returns false",
			data: &WorkflowData{
				Env: WorkflowEnv{YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com\n  OTEL_SERVICE_NAME: gh-aw"},
			},
			expected: false,
		},
		{
			name: "Env with GH_AW_OTLP_ATTRIBUTES returns true",
			data: &WorkflowData{
				Env: WorkflowEnv{
					YAML: `env:
  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com
  OTEL_SERVICE_NAME: gh-aw
  GH_AW_OTLP_ATTRIBUTES: '{"langfuse.session.id":"abc"}'`,
				},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isOTLPAttributesPresent(tt.data)
			assert.Equal(t, tt.expected, got, "isOTLPAttributesPresent")
		})
	}
}

// TestGenerateOTLPAttributesMaskStep verifies that generateOTLPAttributesMaskStep
// emits a step that delegates to mask_otlp_attributes.sh.
func TestGenerateOTLPAttributesMaskStep(t *testing.T) {
	step := generateOTLPAttributesMaskStep()

	assert.Contains(t, step, "- name: Mask OTLP custom attribute values", "should have the masking step name")
	assert.Contains(t, step, "mask_otlp_attributes.sh", "should delegate to the mask_otlp_attributes.sh script")
	assert.Contains(t, step, "${RUNNER_TEMP}/gh-aw/actions/", "should reference the runtime actions directory")
}

// TestInjectOTLPConfig_AttributesPresenceAfterInjection verifies that
// isOTLPAttributesPresent returns true after injectOTLPConfig injects attributes.
func TestInjectOTLPConfig_AttributesPresenceAfterInjection(t *testing.T) {
	t.Run("isOTLPAttributesPresent returns true after attributes are injected", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"attributes": map[string]any{
						"langfuse.session.id": "my-session",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.True(t, isOTLPAttributesPresent(wd), "isOTLPAttributesPresent should return true after attributes are injected")
	})

	t.Run("isOTLPAttributesPresent returns false when no attributes are configured", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.False(t, isOTLPAttributesPresent(wd), "isOTLPAttributesPresent should return false when no attributes are configured")
	})
}

func TestOTELServiceName(t *testing.T) {
	t.Run("uses workflow-specific service name when workflow ID is present", func(t *testing.T) {
		got := otelServiceName(&WorkflowData{WorkflowID: "Repo Triage/Weekly"})
		assert.Equal(t, "gh-aw.repo-triage-weekly", got, "should use WorkflowID as service name suffix when present")
	})

	t.Run("falls back to workflow name when workflow ID is empty", func(t *testing.T) {
		got := otelServiceName(&WorkflowData{DisplayName: "Repo Triage/Weekly"})
		assert.Equal(t, "gh-aw.repo-triage-weekly", got, "should fall back to workflow name when WorkflowID is empty")
	})

	t.Run("workflow ID takes precedence over workflow name", func(t *testing.T) {
		got := otelServiceName(&WorkflowData{
			WorkflowID:  "Unique Workflow ID",
			DisplayName: "Shared Display Name",
		})
		assert.Equal(t, "gh-aw.unique-workflow-id", got, "should prefer WorkflowID over workflow name when both are present")
	})

	t.Run("falls back when workflow ID and name are empty", func(t *testing.T) {
		got := otelServiceName(&WorkflowData{})
		assert.Equal(t, "gh-aw", got, "should return default service name when WorkflowID and name are empty")
	})

	t.Run("falls back when workflow data is nil", func(t *testing.T) {
		got := otelServiceName(nil)
		assert.Equal(t, "gh-aw", got, "should return default service name when workflow data is nil")
	})
}

// TestInjectOTLPConfig_OTLPEndpointField verifies that downstream readers
// (buildMCPGatewayConfig, mcp_setup_gateway) obtain the primary endpoint
// through the observability slice adapter after injectOTLPConfig runs.
func TestInjectOTLPConfig_OTLPEndpointField(t *testing.T) {
	c := &Compiler{}

	t.Run("sets OTLPEndpoint when endpoint is configured", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com:4318",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Equal(t, "https://traces.example.com:4318", observabilityPrimaryEndpoint(wd).URL, "primary endpoint should match the resolved endpoint")
	})

	t.Run("sets OTLPEndpoint from enterprise defaults when OTLP is not configured", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{"name": "no-otlp"})
		c.injectOTLPConfig(wd)
		primary := observabilityPrimaryEndpoint(wd)
		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}", primary.URL, "primary endpoint should prefer the enterprise default secret and fall back to the variable")
		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}", primary.Headers, "primary headers should fall back to the enterprise default secret")
	})

	t.Run("sets OTLPEndpoint from imported observability", func(t *testing.T) {
		wd := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{{
				Path: "shared/otlp.md",
				Frontmatter: map[string]any{
					"observability": map[string]any{
						"otlp": map[string]any{
							"endpoint": "${{ secrets.GH_AW_OTEL_ENDPOINT }}",
							"headers":  "${{ secrets.GH_AW_OTEL_HEADERS }}",
						},
					},
				},
			}},
		}
		require.NoError(t, c.resolveObservability(nil, wd, imports))
		c.injectOTLPConfig(wd)
		assert.Equal(t, "${{ secrets.GH_AW_OTEL_ENDPOINT }}", observabilityPrimaryEndpoint(wd).URL, "primary endpoint should be set from imported observability")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT:", "env var should be injected")
	})
}

// TestInjectOTLPConfig_OTLPHeadersField verifies that buildMCPGatewayConfig
// reads normalized headers through the observability slice adapter after
// injectOTLPConfig runs.
func TestInjectOTLPConfig_OTLPHeadersField(t *testing.T) {
	c := &Compiler{}

	t.Run("sets OTLPHeaders when headers are configured (map form)", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers":  map[string]any{"Authorization": "Bearer tok", "X-Tenant": "acme"},
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Equal(t, "Authorization=Bearer tok,X-Tenant=acme", observabilityPrimaryEndpoint(wd).Headers, "primary headers should be set from map form")
	})

	t.Run("sets OTLPHeaders when headers are configured (string form)", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers":  "Authorization=Bearer tok",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Equal(t, "Authorization=Bearer tok", observabilityPrimaryEndpoint(wd).Headers, "primary headers should be set from string form")
	})

	t.Run("OTLPHeaders is empty when no headers are configured", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{"endpoint": "https://traces.example.com"},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Empty(t, observabilityPrimaryEndpoint(wd).Headers, "primary headers should be empty when no headers are configured")
	})
}

func TestNormalizeOTLPHeadersForEndpoint(t *testing.T) {
	t.Run("rewrites Authorization header for sentry URL", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			map[string]any{"Authorization": "Bearer tok"},
			"https://o123.ingest.sentry.io/api/123/envelope/",
		)
		assert.Equal(t, "x-sentry-auth=Bearer tok", gotHeaders, "Sentry endpoints should use x-sentry-auth")
	})

	t.Run("rewrites Authorization header for known sentry endpoint expression", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			"Authorization=Bearer tok,X-Tenant=acme",
			"${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
		)
		assert.Equal(t, "x-sentry-auth=Bearer tok,X-Tenant=acme", gotHeaders, "Sentry-named endpoint expressions should use x-sentry-auth")
	})

	t.Run("rewrites Authorization header for sentry URL with additional headers", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			"Authorization=Bearer tok,X-Tenant=acme",
			"https://o123.ingest.sentry.io/api/123/envelope/",
		)
		assert.Equal(t, "x-sentry-auth=Bearer tok,X-Tenant=acme", gotHeaders, "Sentry endpoints should rewrite Authorization while preserving additional headers")
	})

	t.Run("preserves Authorization header for non-standard sentry endpoint expressions", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			"Authorization=Bearer tok,X-Tenant=acme",
			"${{ secrets.TEAM_SENTRY_PROXY_ENDPOINT }}",
		)
		assert.Equal(t, "Authorization=Bearer tok,X-Tenant=acme", gotHeaders, "Only the known Sentry endpoint expression should use x-sentry-auth")
	})

	t.Run("preserves Authorization header for grafana endpoint", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			map[string]any{"Authorization": "Bearer tok", "X-Scope-OrgID": "tenant"},
			"https://otlp-gateway-prod-us-central-0.grafana.net/otlp",
		)
		assert.Equal(t, "Authorization=Bearer tok,X-Scope-OrgID=tenant", gotHeaders, "Non-Sentry endpoints should keep Authorization")
	})

	t.Run("preserves Authorization header when sentry appears outside URL host", func(t *testing.T) {
		gotHeaders := observability.NormalizeHeadersForEndpoint(
			"Authorization=Bearer tok,X-Tenant=acme",
			"https://otlp-gateway-prod-us-central-0.grafana.net/sentry/proxy",
		)
		assert.Equal(t, "Authorization=Bearer tok,X-Tenant=acme", gotHeaders, "Only Sentry hosts should use x-sentry-auth")
	})
}

// TestInjectOTLPConfig_MapHeaders verifies that the map form for headers is supported.
func TestInjectOTLPConfig_MapHeaders(t *testing.T) {
	t.Run("injects OTEL_EXPORTER_OTLP_HEADERS from map form", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers": map[string]any{
						"Authorization": "Bearer ${{ secrets.TOKEN }}",
						"X-Tenant":      "acme",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: Authorization=Bearer ${{ secrets.TOKEN }},X-Tenant=acme",
			"headers should be serialised as sorted key=value pairs")
	})

	t.Run("map form with single header", func(t *testing.T) {
		c := &Compiler{}
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"headers": map[string]any{
						"api-key": "${{ secrets.API_KEY }}",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: api-key=${{ secrets.API_KEY }}")
	})
}

// TestCollectAllOTLPEndpoints verifies that endpoint entries are correctly parsed from
// the polymorphic `endpoint` field (string, object, or array).
func TestCollectAllOTLPEndpoints(t *testing.T) {
	tests := []struct {
		name        string
		frontmatter map[string]any
		wantEntries []observability.ResolvedEndpoint
	}{
		{
			name:        "empty frontmatter returns empty slice",
			frontmatter: map[string]any{},
			wantEntries: nil,
		},
		{
			name: "string form: single URL",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": "https://traces.example.com:4317",
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://traces.example.com:4317"},
			},
		},
		{
			name: "string form: single URL with top-level headers",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": "https://traces.example.com:4317",
						"headers":  "Authorization=Bearer tok",
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://traces.example.com:4317", Headers: "Authorization=Bearer tok"},
			},
		},
		{
			name: "string form: single URL with top-level headers (map form)",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": "https://traces.example.com:4317",
						"headers":  map[string]any{"Authorization": "Bearer tok"},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://traces.example.com:4317", Headers: "Authorization=Bearer tok"},
			},
		},
		{
			name: "object form: single endpoint with per-endpoint headers",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": map[string]any{
							"url":     "https://traces.example.com:4317",
							"headers": map[string]any{"X-API-Key": "key1"},
						},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://traces.example.com:4317", Headers: "X-API-Key=key1"},
			},
		},
		{
			name: "object form: single endpoint without headers",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": map[string]any{
							"url": "https://traces.example.com:4317",
						},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://traces.example.com:4317"},
			},
		},
		{
			name: "array form: multiple endpoints",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": []any{
							map[string]any{"url": "https://primary.example.com:4317"},
							map[string]any{"url": "https://secondary.example.com:4317", "headers": map[string]any{"X-API-Key": "key2"}},
						},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://primary.example.com:4317"},
				{URL: "https://secondary.example.com:4317", Headers: "X-API-Key=key2"},
			},
		},
		{
			name: "array form: sentry endpoint rewrites Authorization while grafana keeps it",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": []any{
							map[string]any{
								"url":     "${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
								"headers": map[string]any{"Authorization": "Bearer sentry-token"},
							},
							map[string]any{
								"url":     "${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}",
								"headers": map[string]any{"Authorization": "Bearer grafana-token"},
							},
						},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}", Headers: "x-sentry-auth=Bearer sentry-token"},
				{URL: "${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}", Headers: "Authorization=Bearer grafana-token"},
			},
		},
		{
			name: "array form: entries with empty URL are skipped",
			frontmatter: map[string]any{
				"observability": map[string]any{
					"otlp": map[string]any{
						"endpoint": []any{
							map[string]any{"url": ""},
							map[string]any{"url": "https://valid.example.com:4317"},
						},
					},
				},
			},
			wantEntries: []observability.ResolvedEndpoint{
				{URL: "https://valid.example.com:4317"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveTestOTLPEndpoints(tt.frontmatter)
			assert.Equal(t, tt.wantEntries, got, "endpoint entries")
		})
	}
}

// TestEncodeOTLPEndpoints verifies JSON serialisation of endpoint entries.
func TestEncodeOTLPEndpoints(t *testing.T) {
	t.Run("empty slice returns empty string", func(t *testing.T) {
		assert.Empty(t, observability.EncodeEndpoints(nil))
		assert.Empty(t, observability.EncodeEndpoints([]observability.ResolvedEndpoint{}))
	})

	t.Run("single entry without headers", func(t *testing.T) {
		encoded := observability.EncodeEndpoints([]observability.ResolvedEndpoint{{URL: "https://traces.example.com:4317"}})
		assert.JSONEq(t, `[{"url":"https://traces.example.com:4317"}]`, encoded)
	})

	t.Run("single entry with headers", func(t *testing.T) {
		encoded := observability.EncodeEndpoints([]observability.ResolvedEndpoint{{URL: "https://traces.example.com:4317", Headers: "Authorization=Bearer tok"}})
		assert.JSONEq(t, `[{"url":"https://traces.example.com:4317","headers":"Authorization=Bearer tok"}]`, encoded)
	})

	t.Run("multiple entries", func(t *testing.T) {
		encoded := observability.EncodeEndpoints([]observability.ResolvedEndpoint{
			{URL: "https://primary.example.com:4317", Headers: "Authorization=Bearer tok1"},
			{URL: "https://secondary.example.com:4317", Headers: "Authorization=Bearer tok2"},
		})
		assert.JSONEq(t, `[{"url":"https://primary.example.com:4317","headers":"Authorization=Bearer tok1"},{"url":"https://secondary.example.com:4317","headers":"Authorization=Bearer tok2"}]`, encoded)
	})
}

func TestEncodeOTLPMetricsURLPresence(t *testing.T) {
	for _, form := range []string{"string", "object", "array"} {
		for _, tc := range []struct {
			name       string
			configured bool
			value      string
			expected   string
		}{
			{"omitted", false, "", `[{"url":"https://collector.example"}]`},
			{"empty", true, "", `[{"url":"https://collector.example","metrics_url":""}]`},
			{"configured", true, "https://metrics.example", `[{"url":"https://collector.example","metrics_url":"https://metrics.example"}]`},
		} {
			t.Run(form+"/"+tc.name, func(t *testing.T) {
				otlp := map[string]any{}
				endpoint := map[string]any{"url": "https://collector.example"}
				if tc.configured {
					endpoint["metrics-url"] = tc.value
				}
				switch form {
				case "string":
					otlp["endpoint"] = "https://collector.example"
					if tc.configured {
						otlp["metrics-endpoint"] = tc.value
					}
				case "object":
					otlp["endpoint"] = endpoint
				case "array":
					otlp["endpoint"] = []any{endpoint}
				}
				entries := resolveTestOTLPEndpoints(map[string]any{"observability": map[string]any{"otlp": otlp}})
				assert.JSONEq(t, tc.expected, observability.EncodeEndpoints(entries))
			})
		}
	}
}

// TestAllOTLPHeaders verifies that allOTLPHeaders concatenates headers from all entries.
func TestAllOTLPHeaders(t *testing.T) {
	t.Run("empty entries returns empty string", func(t *testing.T) {
		assert.Empty(t, observability.AllHeaders(nil))
	})

	t.Run("entries without headers returns empty string", func(t *testing.T) {
		entries := []observability.ResolvedEndpoint{{URL: "https://a.example.com"}, {URL: "https://b.example.com"}}
		assert.Empty(t, observability.AllHeaders(entries))
	})

	t.Run("single entry with headers", func(t *testing.T) {
		entries := []observability.ResolvedEndpoint{{URL: "https://a.example.com", Headers: "Authorization=Bearer tok"}}
		assert.Equal(t, "Authorization=Bearer tok", observability.AllHeaders(entries))
	})

	t.Run("multiple entries with headers are comma-joined", func(t *testing.T) {
		entries := []observability.ResolvedEndpoint{
			{URL: "https://a.example.com", Headers: "Authorization=Bearer tok1"},
			{URL: "https://b.example.com", Headers: "X-API-Key=key2"},
		}
		assert.Equal(t, "Authorization=Bearer tok1,X-API-Key=key2", observability.AllHeaders(entries))
	})

	t.Run("entries without headers are skipped", func(t *testing.T) {
		entries := []observability.ResolvedEndpoint{
			{URL: "https://a.example.com", Headers: "Authorization=Bearer tok1"},
			{URL: "https://b.example.com"},
			{URL: "https://c.example.com", Headers: "X-API-Key=key3"},
		}
		assert.Equal(t, "Authorization=Bearer tok1,X-API-Key=key3", observability.AllHeaders(entries))
	})
}

// TestInjectOTLPConfig_MultipleEndpoints verifies the multi-endpoint injection path.
func TestInjectOTLPConfig_MultipleEndpoints(t *testing.T) {
	c := &Compiler{}

	t.Run("injects GH_AW_OTLP_ENDPOINTS for array endpoint", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{"url": "https://primary.example.com:4317"},
						map[string]any{"url": "https://secondary.example.com:4317"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		require.NotEmpty(t, wd.Env.YAML, "Env should be set")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://primary.example.com:4317", "first endpoint should be set as primary")
		// GH_AW_OTLP_ENDPOINTS must be single-quoted so YAML parsers treat the
		// leading '[' as a string, not a sequence node.
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ENDPOINTS: '[", "multi-endpoint env var should be single-quoted")
		assert.Contains(t, wd.Env.YAML, "primary.example.com", "primary endpoint should appear in GH_AW_OTLP_ENDPOINTS")
		assert.Contains(t, wd.Env.YAML, "secondary.example.com", "secondary endpoint should appear in GH_AW_OTLP_ENDPOINTS")
	})

	t.Run("escapes single quotes in GH_AW_OTLP_ENDPOINTS", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{
							"url":     "https://primary.example.com:4317",
							"headers": map[string]any{"Authorization": "Bearer O'Reilly"},
						},
						map[string]any{"url": "https://secondary.example.com:4317"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ENDPOINTS:", "multi-endpoint env var should be injected")
		assert.Contains(
			t,
			wd.Env.YAML,
			"GH_AW_OTLP_ENDPOINTS: '[{\"url\":\"https://primary.example.com:4317\",\"headers\":\"Authorization=Bearer O''Reilly\"}",
			"single quotes must be escaped inside GH_AW_OTLP_ENDPOINTS YAML single-quoted scalar",
		)
	})

	t.Run("adds all static endpoint domains to firewall allowlist", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{"url": "https://primary.example.com:4317"},
						map[string]any{"url": "https://secondary.example.com:4317"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Network.Allowed, "primary.example.com")
		assert.Contains(t, wd.Network.Allowed, "secondary.example.com")
	})

	t.Run("sets GH_AW_OTLP_ALL_HEADERS when multiple endpoints have headers", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{"url": "https://primary.example.com:4317", "headers": map[string]any{"Authorization": "Bearer tok1"}},
						map[string]any{"url": "https://secondary.example.com:4317", "headers": map[string]any{"Authorization": "Bearer tok2"}},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ALL_HEADERS:", "all-headers env var should be injected for multiple endpoints")
		assert.True(t, isOTLPHeadersPresent(wd), "isOTLPHeadersPresent should detect GH_AW_OTLP_ALL_HEADERS")
	})

	t.Run("rewrites sentry auth header without changing grafana auth header", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{
							"url":     "${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}",
							"headers": map[string]any{"Authorization": "${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}"},
						},
						map[string]any{
							"url":     "${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}",
							"headers": map[string]any{"Authorization": "${{ secrets.GH_AW_OTEL_GRAFANA_AUTHORIZATION }}"},
						},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: x-sentry-auth=${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}", "primary Sentry endpoint should use x-sentry-auth with the configured header value")
		assert.Contains(t, wd.Env.YAML, `GH_AW_OTLP_ENDPOINTS: '[{"url":"${{ secrets.GH_AW_OTEL_SENTRY_ENDPOINT }}","headers":"x-sentry-auth=${{ secrets.GH_AW_OTEL_SENTRY_AUTHORIZATION }}"},{"url":"${{ secrets.GH_AW_OTEL_GRAFANA_ENDPOINT }}","headers":"Authorization=${{ secrets.GH_AW_OTEL_GRAFANA_AUTHORIZATION }}"}]'`, "fan-out endpoints should preserve per-vendor auth headers")
	})

	t.Run("does not set GH_AW_OTLP_ALL_HEADERS for single endpoint (string form)", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com:4317",
					"headers":  map[string]any{"Authorization": "Bearer tok"},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.NotContains(t, wd.Env.YAML, "GH_AW_OTLP_ALL_HEADERS", "all-headers var should not be set for single endpoint")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS:", "standard headers var should still be set")
	})

	t.Run("does not set GH_AW_OTLP_ALL_HEADERS for single endpoint (object form)", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": map[string]any{
						"url":     "https://traces.example.com:4317",
						"headers": map[string]any{"Authorization": "Bearer tok"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.NotContains(t, wd.Env.YAML, "GH_AW_OTLP_ALL_HEADERS", "all-headers var should not be set for single endpoint")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS:", "standard headers var should still be set")
	})

	t.Run("expression-only endpoints do not add to firewall allowlist", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{"url": "${{ secrets.OTLP_ENDPOINT1 }}"},
						map[string]any{"url": "${{ secrets.OTLP_ENDPOINT2 }}"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		assert.Empty(t, wd.Network.Allowed, "expression endpoints should not add to firewall allowlist")
	})

	t.Run("object form: injects single endpoint with per-endpoint headers", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": map[string]any{
						"url":     "https://traces.example.com:4317",
						"headers": map[string]any{"Authorization": "Bearer tok"},
					},
				},
			},
		})
		c.injectOTLPConfig(wd)

		require.NotEmpty(t, wd.Env.YAML)
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com:4317")
		assert.Contains(t, wd.Env.YAML, "OTEL_EXPORTER_OTLP_HEADERS: Authorization=Bearer tok")
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ENDPOINTS:")
		assert.Contains(t, wd.Network.Allowed, "traces.example.com")
	})
}

// TestIsOTLPHeadersPresent_AllHeaders verifies that isOTLPHeadersPresent detects
// GH_AW_OTLP_ALL_HEADERS in addition to OTEL_EXPORTER_OTLP_HEADERS.
func TestIsOTLPHeadersPresent_AllHeaders(t *testing.T) {
	t.Run("detects GH_AW_OTLP_ALL_HEADERS", func(t *testing.T) {
		wd := &WorkflowData{
			Env: WorkflowEnv{
				YAML: "env:\n  OTEL_EXPORTER_OTLP_ENDPOINT: https://traces.example.com\n  GH_AW_OTLP_ALL_HEADERS: Authorization=Bearer tok1,Authorization=Bearer tok2",
			},
		}
		assert.True(t, isOTLPHeadersPresent(wd), "should detect GH_AW_OTLP_ALL_HEADERS")
	})
}

func TestValidateOTLPResourceAttributes(t *testing.T) {
	tests := []struct {
		name          string
		workflowData  *WorkflowData
		errorContains string
	}{
		{
			name: "allows safe expressions",
			workflowData: &WorkflowData{
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
					ResourceAttributes: map[string]string{
						"my.actor": "${{ github.actor }}",
					},
				},
			},
		},
		{
			name: "rejects secrets expressions",
			workflowData: &WorkflowData{
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
					ResourceAttributes: map[string]string{
						"api.key": "${{ secrets.OTLP_KEY }}",
					},
				},
			},
			errorContains: "observability.otlp.resource-attributes.api.key must not reference secrets.* or vars.*",
		},
		{
			name: "rejects vars expressions",
			workflowData: &WorkflowData{
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
					ResourceAttributes: map[string]string{
						"tenant": "${{ vars.OTLP_TENANT }}",
					},
				},
			},
			errorContains: "observability.otlp.resource-attributes.tenant must not reference secrets.* or vars.*",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateOTLPResourceAttributes(tt.workflowData)
			if tt.errorContains == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.ErrorContains(t, err, tt.errorContains)
		})
	}
}

// TestInjectOTLPConfig_CustomAttributes verifies that injectOTLPConfig injects the
// GH_AW_OTLP_ATTRIBUTES env var when observability.otlp.attributes is configured.
func TestInjectOTLPConfig_CustomAttributes(t *testing.T) {
	c := &Compiler{}

	t.Run("injects GH_AW_OTLP_ATTRIBUTES when attributes are configured via slice", func(t *testing.T) {
		wd := &WorkflowData{
			Observability: observability.Resolved{
				State:     observability.StateConfigured,
				Endpoints: []observability.ResolvedEndpoint{{URL: "https://traces.example.com"}},
				Attributes: map[string]string{
					"langfuse.session.id": "{{ gh-aw.episode.id }}",
					"langfuse.user.id":    "{{ github.actor }}",
				},
			},
		}
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ATTRIBUTES", "should inject GH_AW_OTLP_ATTRIBUTES env var")
		assert.Contains(t, wd.Env.YAML, "langfuse.session.id", "should include the attribute key")
		assert.Contains(t, wd.Env.YAML, "gh-aw.episode.id", "should include the template value")
	})

	t.Run("injects GH_AW_OTLP_ATTRIBUTES after resolving frontmatter", func(t *testing.T) {
		wd := resolveTestObservability(t, &WorkflowData{}, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
					"attributes": map[string]any{
						"session.id": "{{ gh-aw.episode.id }}",
						"user.id":    "{{ github.actor }}",
					},
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.Contains(t, wd.Env.YAML, "GH_AW_OTLP_ATTRIBUTES", "should inject GH_AW_OTLP_ATTRIBUTES env var")
		assert.Contains(t, wd.Env.YAML, "session.id", "should include the attribute key")
	})

	t.Run("does not inject GH_AW_OTLP_ATTRIBUTES when no attributes are configured", func(t *testing.T) {
		wd := resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://traces.example.com",
				},
			},
		})
		c.injectOTLPConfig(wd)
		assert.NotContains(t, wd.Env.YAML, "GH_AW_OTLP_ATTRIBUTES", "should not inject GH_AW_OTLP_ATTRIBUTES when no attributes are set")
	})
}

// TestEncodeOTLPCustomAttributes verifies serialisation to JSON.
func TestEncodeOTLPCustomAttributes(t *testing.T) {
	t.Run("nil returns empty string", func(t *testing.T) {
		assert.Empty(t, observability.EncodeAttributes(nil))
	})

	t.Run("empty map returns empty string", func(t *testing.T) {
		assert.Empty(t, observability.EncodeAttributes(map[string]string{}))
	})

	t.Run("non-empty map is valid JSON", func(t *testing.T) {
		encoded := observability.EncodeAttributes(map[string]string{
			"langfuse.session.id": "{{ gh-aw.episode.id }}",
		})
		assert.NotEmpty(t, encoded)
		assert.Contains(t, encoded, "langfuse.session.id")
		assert.True(t, strings.HasPrefix(encoded, "{"), "should be a JSON object")
	})
}

// TestValidateOTLPWorkloadIdentity verifies the workload identity configuration validation.
func TestValidateOTLPWorkloadIdentity(t *testing.T) {
	newData := func(workloadIdentity map[string]any, extra map[string]any) *WorkflowData {
		otlp := map[string]any{}
		if workloadIdentity != nil {
			otlp["workload-identity"] = workloadIdentity
		}
		maps.Copy(otlp, extra)
		return resolveTestObservability(t, nil, map[string]any{
			"observability": map[string]any{"otlp": otlp},
		})
	}

	t.Run("no workload identity is valid", func(t *testing.T) {
		assert.NoError(t, validateOTLPWorkloadIdentity(newData(nil, nil)))
	})

	t.Run("valid configuration", func(t *testing.T) {
		assert.NoError(t, validateOTLPWorkloadIdentity(newData(map[string]any{
			"provider": "google",
			"audience": "projects/123/locations/global/workloadIdentityPools/pool/providers/github",
		}, nil)))
	})

	t.Run("unsupported provider is rejected", func(t *testing.T) {
		err := validateOTLPWorkloadIdentity(newData(map[string]any{
			"provider": "aws",
			"audience": "some-audience",
		}, nil))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "provider must be google")
	})

	t.Run("missing audience is rejected", func(t *testing.T) {
		err := validateOTLPWorkloadIdentity(newData(map[string]any{
			"provider": "google",
		}, nil))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "audience is required")
	})

	t.Run("combining with github app credentials is rejected", func(t *testing.T) {
		err := validateOTLPWorkloadIdentity(newData(map[string]any{
			"provider": "google",
			"audience": "projects/123/locations/global/workloadIdentityPools/pool/providers/github",
		}, map[string]any{
			"github-app": map[string]any{
				"app-id":      "123",
				"private-key": "${{ secrets.APP_KEY }}",
			},
		}))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot be combined")
	})
}
