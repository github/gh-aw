package observability_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const determinismTestIterations = 10
const authPlaceholder = "******"

func resolveTestOTLPEndpoints(frontmatter map[string]any) []observability.ResolvedEndpoint {
	if frontmatter == nil {
		return nil
	}
	cfg, err := observability.Decode(frontmatter["observability"])
	if err != nil || len(cfg.Endpoints) == 0 {
		return nil
	}
	resolved, err := observability.Resolve(cfg, nil, nil)
	if err != nil || resolved.UsesEnterpriseDefaults {
		return nil
	}
	return resolved.Endpoints
}

func TestFormal_EndpointFormNormalization(t *testing.T) {
	t.Run("string object and array normalize to ordered entries", func(t *testing.T) {
		stringForm := map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": "https://string.example.com:4317",
				},
			},
		}
		assert.Equal(t,
			[]observability.ResolvedEndpoint{{URL: "https://string.example.com:4317"}},
			resolveTestOTLPEndpoints(stringForm),
		)

		objectForm := map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": map[string]any{"url": "https://object.example.com:4317"},
				},
			},
		}
		assert.Equal(t,
			[]observability.ResolvedEndpoint{{URL: "https://object.example.com:4317"}},
			resolveTestOTLPEndpoints(objectForm),
		)

		arrayForm := map[string]any{
			"observability": map[string]any{
				"otlp": map[string]any{
					"endpoint": []any{
						map[string]any{"url": "https://first.example.com:4317"},
						map[string]any{"url": "https://second.example.com:4317"},
					},
				},
			},
		}
		assert.Equal(t,
			[]observability.ResolvedEndpoint{
				{URL: "https://first.example.com:4317"},
				{URL: "https://second.example.com:4317"},
			},
			resolveTestOTLPEndpoints(arrayForm),
		)
	})

	t.Run("empty and absent normalize to empty", func(t *testing.T) {
		assert.Empty(t, resolveTestOTLPEndpoints(nil))
		assert.Empty(t, resolveTestOTLPEndpoints(map[string]any{}))
		assert.Empty(t, resolveTestOTLPEndpoints(map[string]any{"observability": map[string]any{}}))
	})
}

func TestFormal_HeaderMapDeterminism(t *testing.T) {
	headers := map[string]any{"z": "3", "a": "1", "m": "2"}
	want := "a=1,m=2,z=3"

	for range determinismTestIterations {
		assert.Equal(t, want, observability.NormalizeHeadersForEndpoint(headers, "https://example.com:4317"))
	}
}

func TestFormal_SentryAuthHeaderRewrite(t *testing.T) {
	normalizedSentryHeaders := observability.NormalizeHeadersForEndpoint("Authorization="+authPlaceholder, "https://o0.ingest.sentry.io/api/0/envelope/")
	normalizedNonSentryHeaders := observability.NormalizeHeadersForEndpoint("Authorization="+authPlaceholder, "https://otlp.example.com:4317")
	normalizedSentryMixedHeaders := observability.NormalizeHeadersForEndpoint(
		map[string]any{"Authorization": authPlaceholder, "X-Tenant": "acme"},
		"https://o0.ingest.sentry.io/api/0/envelope/",
	)

	assert.Equal(t, "x-sentry-auth="+authPlaceholder, normalizedSentryHeaders)
	assert.Equal(t, "Authorization="+authPlaceholder, normalizedNonSentryHeaders)
	assert.Equal(t, "x-sentry-auth="+authPlaceholder+",X-Tenant=acme", normalizedSentryMixedHeaders)
}

func TestFormal_IfMissingPolicyValidation(t *testing.T) {
	assert.Equal(t, "error", observability.NormalizeIfMissingMode("error"))
	assert.Equal(t, "warn", observability.NormalizeIfMissingMode("WARN"))
	assert.Equal(t, "ignore", observability.NormalizeIfMissingMode(" Ignore "))
}

func TestFormal_StaticDomainExtraction(t *testing.T) {
	assert.Equal(t, "traces.example.com", observability.ExtractEndpointDomain("https://traces.example.com:4317"))
	assert.Empty(t, observability.ExtractEndpointDomain(""))
	assert.Empty(t, observability.ExtractEndpointDomain("${{ secrets.OTLP_ENDPOINT }}"))
}

func TestFormal_ExpressionProducesNoAllowlistEntry(t *testing.T) {
	assert.Empty(t, observability.ExtractEndpointDomain("${{ secrets.OTLP_ENDPOINT }}"))
}

func TestFormal_TopLevelHeadersApplyToStringFormOnly(t *testing.T) {
	stringForm := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint": "https://string.example.com:4317",
				"headers":  "Authorization=" + authPlaceholder,
			},
		},
	}
	entries := resolveTestOTLPEndpoints(stringForm)
	require.Len(t, entries, 1)
	assert.Equal(t, "Authorization="+authPlaceholder, entries[0].Headers)

	objectForm := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint": map[string]any{
					"url":     "https://object.example.com:4317",
					"headers": "X-Per-Entry=v",
				},
				"headers": "Authorization=" + authPlaceholder,
			},
		},
	}
	objectEntries := resolveTestOTLPEndpoints(objectForm)
	require.Len(t, objectEntries, 1)
	assert.Equal(t, "X-Per-Entry=v", objectEntries[0].Headers)
}

func TestFormal_FanOutPreservesDeclarationOrder(t *testing.T) {
	frontmatter := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{"url": "https://one.example.com:4317"},
					map[string]any{"url": "https://two.example.com:4317"},
					map[string]any{"url": "https://three.example.com:4317"},
				},
			},
		},
	}

	entries := resolveTestOTLPEndpoints(frontmatter)
	require.Len(t, entries, 3)
	assert.Equal(t, "https://one.example.com:4317", entries[0].URL)
	assert.Equal(t, "https://two.example.com:4317", entries[1].URL)
	assert.Equal(t, "https://three.example.com:4317", entries[2].URL)
}

func TestFormal_EmptyURLEntriesDiscarded(t *testing.T) {
	frontmatter := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{"url": ""},
					map[string]any{"url": "https://valid.example.com:4317"},
				},
			},
		},
	}

	assert.Equal(t, []observability.ResolvedEndpoint{{URL: "https://valid.example.com:4317"}}, resolveTestOTLPEndpoints(frontmatter))
}

func TestFormal_StringHeaderFormPreservedForNonSentry(t *testing.T) {
	assert.Equal(t,
		"Authorization="+authPlaceholder,
		observability.NormalizeHeadersForEndpoint("Authorization="+authPlaceholder, "https://otlp.example.com:4317"),
	)
}

func TestFormal_NilAndEmptyHeadersYieldEmptyString(t *testing.T) {
	assert.Empty(t, observability.NormalizeHeadersForEndpoint(nil, "https://example.com:4317"))
	assert.Empty(t, observability.NormalizeHeadersForEndpoint("", "https://example.com:4317"))
	assert.Empty(t, observability.NormalizeHeadersForEndpoint(map[string]any{}, "https://example.com:4317"))
}

func TestFormal_AbsentObservabilityProducesNoEndpoints(t *testing.T) {
	assert.Empty(t, resolveTestOTLPEndpoints(nil))
	assert.Empty(t, resolveTestOTLPEndpoints(map[string]any{}))
	assert.Empty(t, resolveTestOTLPEndpoints(map[string]any{"observability": nil}))
}

// P17 — CustomAttributesResourceAttributesIndependent
// collectOTLPCustomAttributes and collectOTLPResourceAttributes must read from
// their respective `otlp.attributes` and `otlp.resource-attributes` keys
// independently; writing to one must not affect the other.
func TestFormal_CustomAttributesResourceAttributesIndependent(t *testing.T) {
	frontmatter := map[string]any{
		"observability": map[string]any{
			"otlp": map[string]any{
				"attributes": map[string]any{
					"span.key": "span-value",
				},
				"resource-attributes": map[string]any{
					"resource.key": "resource-value",
				},
			},
		},
	}

	cfg, err := observability.Decode(frontmatter["observability"])
	require.NoError(t, err)
	customAttrs := cfg.Attributes
	resourceAttrs := cfg.ResourceAttributes

	// Each collector returns only its own entries.
	require.Len(t, customAttrs, 1)
	assert.Equal(t, "span-value", customAttrs["span.key"])
	assert.NotContains(t, customAttrs, "resource.key")

	require.Len(t, resourceAttrs, 1)
	assert.Equal(t, "resource-value", resourceAttrs["resource.key"])
	assert.NotContains(t, resourceAttrs, "span.key")

	// Absent sibling does not bleed into the other field.
	onlyCustom, err := observability.Decode(map[string]any{
		"otlp": map[string]any{
			"attributes": map[string]any{"k": "v"},
		},
	})
	require.NoError(t, err)
	assert.Nil(t, onlyCustom.ResourceAttributes)

	onlyResource, err := observability.Decode(map[string]any{
		"otlp": map[string]any{
			"resource-attributes": map[string]any{"k": "v"},
		},
	})
	require.NoError(t, err)
	assert.Nil(t, onlyResource.Attributes)
}

// P18 — MergePrecedenceBaseWinsOverOverride
// Merging attributes must give main values priority over imported values when
// the same key exists in both maps. Disjoint keys from both maps must appear in
// the result.
func TestFormal_MergePrecedenceBaseWinsOverOverride(t *testing.T) {
	resolved, err := observability.Resolve(
		observability.Config{
			State: observability.StateConfigured,
			Attributes: map[string]string{
				"shared.key":    "base-value",
				"base-only.key": "base-only-value",
			},
		},
		[]observability.Config{{
			State: observability.StateConfigured,
			Attributes: map[string]string{
				"shared.key":        "override-value",
				"override-only.key": "override-only-value",
			},
		}},
		nil,
	)
	require.NoError(t, err)

	// Base wins on collision.
	assert.Equal(t, "base-value", resolved.Attributes["shared.key"])
	// Disjoint keys from both sides are present.
	assert.Equal(t, "base-only-value", resolved.Attributes["base-only.key"])
	assert.Equal(t, "override-only-value", resolved.Attributes["override-only.key"])
	assert.Len(t, resolved.Attributes, 3)
}

// P19 — MergeOfEmptyMapsYieldsNil
// Merging nil or empty attribute maps must return nil (not an allocated empty
// map), so callers can rely on nil as a sentinel for "no attributes configured".
func TestFormal_MergeOfEmptyMapsYieldsNil(t *testing.T) {
	for _, tc := range []struct {
		main, imp map[string]string
	}{
		{nil, nil},
		{map[string]string{}, nil},
		{nil, map[string]string{}},
		{map[string]string{}, map[string]string{}},
	} {
		resolved, err := observability.Resolve(
			observability.Config{State: observability.StateConfigured, Attributes: tc.main},
			[]observability.Config{{State: observability.StateConfigured, Attributes: tc.imp}},
			nil,
		)
		require.NoError(t, err)
		assert.Nil(t, resolved.Attributes)
	}
}
