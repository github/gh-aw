//go:build !integration

package observability_test

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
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

func TestGoogleWIFAudiences(t *testing.T) {
	const resource = "projects/123/locations/global/workloadIdentityPools/pool/providers/github"
	for _, input := range []string{
		resource,
		"https://iam.googleapis.com/" + resource,
		"//iam.googleapis.com/" + resource,
	} {
		githubAudience, stsAudience := observability.GoogleWIFAudiences(input)
		if githubAudience != "https://iam.googleapis.com/"+resource {
			t.Fatalf("unexpected GitHub audience for %q: %s", input, githubAudience)
		}
		if stsAudience != "//iam.googleapis.com/"+resource {
			t.Fatalf("unexpected STS audience for %q: %s", input, stsAudience)
		}
	}
	if githubAudience, stsAudience := observability.GoogleWIFAudiences("  "); githubAudience != "" || stsAudience != "" {
		t.Fatalf("expected empty audiences for blank provider, got %q and %q", githubAudience, stsAudience)
	}
}
