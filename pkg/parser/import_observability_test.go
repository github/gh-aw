package parser

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExtractOTLPAttributesFromObsMap verifies extractOTLPAttributesFromObsMap
// correctly extracts string-valued OTLP custom attributes from a raw
// observability map, and returns nil for absent/malformed/empty input.
func TestExtractOTLPAttributesFromObsMap(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		obs      map[string]any
		expected map[string]string
	}{
		{
			name:     "nil map returns nil",
			obs:      nil,
			expected: nil,
		},
		{
			name:     "empty map returns nil",
			obs:      map[string]any{},
			expected: nil,
		},
		{
			name:     "missing otlp key returns nil",
			obs:      map[string]any{"other": "value"},
			expected: nil,
		},
		{
			name:     "otlp value not a map returns nil",
			obs:      map[string]any{"otlp": "not-a-map"},
			expected: nil,
		},
		{
			name:     "otlp map missing attributes returns nil",
			obs:      map[string]any{"otlp": map[string]any{"other": "value"}},
			expected: nil,
		},
		{
			name:     "attributes value not a map returns nil",
			obs:      map[string]any{"otlp": map[string]any{"attributes": "not-a-map"}},
			expected: nil,
		},
		{
			name:     "empty attributes map returns empty result",
			obs:      map[string]any{"otlp": map[string]any{"attributes": map[string]any{}}},
			expected: map[string]string{},
		},
		{
			name: "string attributes are extracted",
			obs: map[string]any{
				"otlp": map[string]any{
					"attributes": map[string]any{
						"env":     "prod",
						"service": "gh-aw",
					},
				},
			},
			expected: map[string]string{"env": "prod", "service": "gh-aw"},
		},
		{
			name: "non-string attribute values are silently ignored",
			obs: map[string]any{
				"otlp": map[string]any{
					"attributes": map[string]any{
						"env":     "prod",
						"count":   42,
						"enabled": true,
						"nested":  map[string]any{"a": "b"},
						"list":    []any{"x", "y"},
						"missing": nil,
					},
				},
			},
			expected: map[string]string{"env": "prod"},
		},
		{
			name: "empty string key is ignored",
			obs: map[string]any{
				"otlp": map[string]any{
					"attributes": map[string]any{
						"":     "should-be-ignored",
						"real": "value",
					},
				},
			},
			expected: map[string]string{"real": "value"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := extractOTLPAttributesFromObsMap(tt.obs)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestMergeObservabilityConfigsIncludesResourceAttributes(t *testing.T) {
	configs := []string{
		`{"otlp":{"resource-attributes":{"shared.key":"first","first.only":"one"}}}`,
		`{"otlp":{"resource-attributes":{"shared.key":"second","second.only":"two"}}}`,
	}

	merged := mergeObservabilityConfigs(configs)
	require.NotEmpty(t, merged)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(merged), &result))
	otlp := result["otlp"].(map[string]any)
	assert.Equal(t, map[string]any{
		"shared.key":  "first",
		"first.only":  "one",
		"second.only": "two",
	}, otlp["resource-attributes"])
}

func TestMergeObservabilityConfigsKeepsMetricsURLSeparateFromTraceEndpoints(t *testing.T) {
	configs := []string{
		`{"otlp":{"endpoint":[{"url":"https://trace-a.example/v1/traces","metrics-url":"https://metrics-a.example/v1/metrics"},{"url":"https://trace-b.example/v1/traces"}],"metrics-endpoint":"https://metrics-default.example/v1/metrics"}}`,
		`{"otlp":{"endpoint":[{"url":"https://trace-a.example/v1/traces","metrics-url":"https://metrics-duplicate.example/v1/metrics"},{"url":"https://trace-c.example/v1/traces","metrics-url":"https://metrics-c.example/v1/metrics"}],"metrics-endpoint":"https://later-default.example/v1/metrics"}}`,
	}

	merged := mergeObservabilityConfigs(configs)
	require.NotEmpty(t, merged)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(merged), &result))
	otlp := result["otlp"].(map[string]any)
	endpoints := otlp["endpoint"].([]any)
	require.Len(t, endpoints, 3)
	assert.Equal(t, "https://metrics-a.example/v1/metrics", endpoints[0].(map[string]any)["metrics-url"])
	assert.NotContains(t, endpoints[1].(map[string]any), "metrics-url")
	assert.Equal(t, "https://metrics-c.example/v1/metrics", endpoints[2].(map[string]any)["metrics-url"])
	assert.NotContains(t, otlp, "metrics-endpoint")

	stringEndpointConfig := mergeObservabilityConfigs([]string{
		`{"otlp":{"endpoint":"https://trace-string.example/v1/traces","metrics-endpoint":"https://metrics-string.example/v1/metrics"}}`,
	})
	require.NotEmpty(t, stringEndpointConfig)
	require.NoError(t, json.Unmarshal([]byte(stringEndpointConfig), &result))
	stringEndpoints := result["otlp"].(map[string]any)["endpoint"].([]any)
	require.Len(t, stringEndpoints, 1)
	assert.Equal(t, "https://metrics-string.example/v1/metrics", stringEndpoints[0].(map[string]any)["metrics-url"])
}
