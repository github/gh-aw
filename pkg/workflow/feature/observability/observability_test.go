//go:build !integration

package observability_test

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_ThreeStatesAndErrors(t *testing.T) {
	t.Run("nil section returns unset config", func(t *testing.T) {
		cfg, err := observability.Decode(nil)
		require.NoError(t, err)
		assert.Equal(t, observability.StateUnset, cfg.State)
		assert.Empty(t, cfg.Endpoints)
	})

	t.Run("empty observability object returns unset config", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{})
		require.NoError(t, err)
		assert.Equal(t, observability.StateUnset, cfg.State)
	})

	t.Run("otlp false returns disabled state", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{"otlp": false})
		require.NoError(t, err)
		assert.Equal(t, observability.StateDisabled, cfg.State)
	})

	t.Run("otlp true is rejected", func(t *testing.T) {
		_, err := observability.Decode(map[string]any{"otlp": true})
		require.Error(t, err)
	})

	t.Run("non-object observability section is rejected", func(t *testing.T) {
		_, err := observability.Decode("bad")
		require.Error(t, err)
	})

	t.Run("non-object github-app is rejected", func(t *testing.T) {
		_, err := observability.Decode(map[string]any{
			"otlp": map[string]any{"github-app": "invalid"},
		})
		require.Error(t, err)
	})

	t.Run("non-object workload-identity is rejected", func(t *testing.T) {
		_, err := observability.Decode(map[string]any{
			"otlp": map[string]any{"workload-identity": 42},
		})
		require.Error(t, err)
	})

	t.Run("invalid if-missing policies are rejected", func(t *testing.T) {
		for _, invalid := range []any{"skip", "", 42, nil} {
			_, err := observability.Decode(map[string]any{
				"otlp": map[string]any{"if-missing": invalid},
			})
			require.ErrorContains(t, err, "observability.otlp.if-missing")
		}
	})
}

func TestDecode_EndpointFormsAndDropsMetricsURLAlias(t *testing.T) {
	t.Run("string endpoint uses top-level headers and metrics-endpoint", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint":         "https://trace.sentry.io/otlp",
				"metrics-endpoint": "https://metrics.example.com/v1/metrics",
				"headers":          map[string]any{"Authorization": "Bearer tok"},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, observability.StateConfigured, cfg.State)
		assert.Equal(t, observability.EndpointFormString, cfg.EndpointForm)
		require.Len(t, cfg.Endpoints, 1)
		assert.Equal(t, "https://trace.sentry.io/otlp", cfg.Endpoints[0].URL)
		assert.Equal(t, "https://metrics.example.com/v1/metrics", cfg.Endpoints[0].MetricsURL)
		assert.True(t, cfg.Endpoints[0].MetricsURLConfigured)

		resolved, err := observability.Resolve(cfg, nil, nil)
		require.NoError(t, err)
		require.Len(t, resolved.Endpoints, 1)
		assert.Equal(t, "x-sentry-auth=Bearer tok", resolved.Endpoints[0].Headers)
		assert.Equal(t, "Authorization=Bearer tok", resolved.Endpoints[0].MetricsHeaders)
	})

	t.Run("object and array endpoints use metrics-url and ignore undocumented metrics_url alias", func(t *testing.T) {
		objectSection := map[string]any{
			"otlp": map[string]any{
				"endpoint": map[string]any{
					"url":         "https://obj.example.com",
					"metrics_url": "https://legacy-alias.example.com/v1/metrics",
				},
			},
		}
		arraySection := map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{
						"url":         "https://arr-valid.example.com",
						"metrics-url": "https://arr-metrics.example.com/v1/metrics",
					},
					map[string]any{
						"url":         "https://arr-legacy.example.com",
						"metrics_url": "https://legacy-alias.example.com/v1/metrics",
					},
				},
			},
		}

		objCfg, err := observability.Decode(objectSection)
		require.NoError(t, err)
		require.Len(t, objCfg.Endpoints, 1)
		assert.Empty(t, objCfg.Endpoints[0].MetricsURL)
		assert.False(t, objCfg.Endpoints[0].MetricsURLConfigured)

		arrCfg, err := observability.Decode(arraySection)
		require.NoError(t, err)
		require.Len(t, arrCfg.Endpoints, 2)
		assert.Equal(t, "https://arr-metrics.example.com/v1/metrics", arrCfg.Endpoints[0].MetricsURL)
		assert.True(t, arrCfg.Endpoints[0].MetricsURLConfigured)
		assert.Empty(t, arrCfg.Endpoints[1].MetricsURL)
		assert.False(t, arrCfg.Endpoints[1].MetricsURLConfigured)

		// Main and import decoding behave identically on metrics_url.
		resolved, err := observability.Resolve(objCfg, []observability.Config{arrCfg}, nil)
		require.NoError(t, err)
		require.Len(t, resolved.Endpoints, 3)
		assert.Empty(t, resolved.Endpoints[0].MetricsURL)
		assert.Equal(t, "https://arr-metrics.example.com/v1/metrics", resolved.Endpoints[1].MetricsURL)
		assert.Empty(t, resolved.Endpoints[2].MetricsURL)
	})
}

func TestDecode_GitHubAppAuthForms(t *testing.T) {
	t.Run("credential-based github-app reuses githubapp parser", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{
					"app-id":            "${{ vars.APP_ID }}",
					"private-key":       "${{ secrets.APP_KEY }}",
					"ignore-if-missing": true,
				},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.GitHubApp)
		assert.False(t, cfg.GitHubApp.IsOIDC())
		cred := cfg.GitHubApp.CredentialConfig()
		require.NotNil(t, cred)
		assert.Equal(t, "${{ vars.APP_ID }}", cred.AppID)
		assert.Equal(t, "${{ secrets.APP_KEY }}", cred.PrivateKey)
		assert.True(t, cred.IgnoreIfMissing)
	})

	t.Run("credential-less github-app selects OIDC mode with optional audience", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{
					"audience": "api://AzureADTokenExchange",
				},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.GitHubApp)
		assert.True(t, cfg.GitHubApp.IsOIDC())
		assert.Nil(t, cfg.GitHubApp.CredentialConfig())
		assert.Equal(t, "api://AzureADTokenExchange", cfg.GitHubApp.Audience)
	})
}

func TestResolve_OptOutAndEnterpriseDefaults(t *testing.T) {
	importCfg, err := observability.Decode(map[string]any{
		"otlp": map[string]any{
			"endpoint": "https://imported.example.com",
			"attributes": map[string]any{
				"from.import": "yes",
			},
			"github-app": map[string]any{
				"app-id":      "${{ vars.APP_ID }}",
				"private-key": "${{ secrets.APP_KEY }}",
			},
		},
	})
	require.NoError(t, err)

	t.Run("unset without imports uses enterprise defaults and ignore if-missing", func(t *testing.T) {
		resolved, err := observability.Resolve(observability.Config{}, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, observability.StateUnset, resolved.State)
		assert.True(t, resolved.IsResolved())
		assert.True(t, resolved.UsesEnterpriseDefaults)
		assert.False(t, resolved.IsDisabled())
		assert.Empty(t, resolved.IfMissing)
		assert.Equal(t, "ignore", resolved.EffectiveIfMissing)
		require.Len(t, resolved.Endpoints, 1)
		assert.Equal(t, compilerenv.BuildDefaultOTLPEndpointExpression(), resolved.Endpoints[0].URL)
		assert.Equal(t, compilerenv.BuildDefaultOTLPHeadersExpression(), resolved.Endpoints[0].Headers)
	})

	t.Run("main otlp false blocks imports and enterprise defaults", func(t *testing.T) {
		mainCfg, err := observability.Decode(map[string]any{"otlp": false})
		require.NoError(t, err)

		resolved, err := observability.Resolve(mainCfg, []observability.Config{importCfg}, nil)
		require.NoError(t, err)
		assert.Equal(t, observability.StateDisabled, resolved.State)
		assert.True(t, resolved.IsDisabled())
		assert.True(t, resolved.IsResolved())
		assert.False(t, resolved.UsesEnterpriseDefaults)
		assert.Empty(t, resolved.Endpoints)
		assert.Nil(t, resolved.Attributes)
		assert.Nil(t, resolved.GitHubApp)
		assert.Empty(t, resolved.AllowedDomains())
	})

	t.Run("imported otlp false has no effect", func(t *testing.T) {
		disabledImport, err := observability.Decode(map[string]any{"otlp": false})
		require.NoError(t, err)

		resolved, err := observability.Resolve(observability.Config{}, []observability.Config{disabledImport}, nil)
		require.NoError(t, err)
		assert.Equal(t, observability.StateUnset, resolved.State)
		assert.False(t, resolved.IsDisabled())
		assert.True(t, resolved.UsesEnterpriseDefaults)
	})
}

func TestResolve_ImportPrecedenceAndLocalOnlyFields(t *testing.T) {
	mainSection := map[string]any{
		"otlp": map[string]any{
			"endpoint":         "https://main.example.com",
			"metrics-endpoint": "https://main-metrics.example.com/v1/metrics",
			"if-missing":       "warn",
			"attributes": map[string]any{
				"shared":    "main-val",
				"main.only": "m",
			},
			"resource-attributes": map[string]any{
				"res.shared": "main-res",
			},
			"workload-identity": map[string]any{
				"provider": "google",
				"audience": "projects/1/locations/global/workloadIdentityPools/p/providers/g",
			},
		},
	}
	import1Section := map[string]any{
		"otlp": map[string]any{
			"endpoint": []any{
				map[string]any{"url": "https://main.example.com", "headers": map[string]any{"X-Dup": "ignored"}},
				map[string]any{"url": "https://imp1.example.com", "headers": map[string]any{"X-Imp": "1"}},
			},
			"if-missing": "error",
			"attributes": map[string]any{
				"shared":      "imp1-val",
				"imp.ordered": "first",
			},
			"resource-attributes": map[string]any{
				"res.shared":  "imp1-res",
				"res.ordered": "first-res",
			},
			"github-app": map[string]any{
				"app-id":      "${{ vars.FIRST_APP_ID }}",
				"private-key": "${{ secrets.FIRST_APP_KEY }}",
			},
			"workload-identity": map[string]any{
				"provider":        "azure",
				"azure-tenant-id": "00000000-0000-0000-0000-000000000001",
				"azure-client-id": "00000000-0000-0000-0000-000000000002",
			},
		},
	}
	import2Section := map[string]any{
		"otlp": map[string]any{
			"endpoint": "https://imp2.example.com",
			"attributes": map[string]any{
				"imp.ordered": "second",
				"imp2.only":   "2",
			},
			"github-app": map[string]any{
				"audience": "second-audience",
			},
		},
	}

	mainCfg, err := observability.Decode(mainSection)
	require.NoError(t, err)
	imp1Cfg, err := observability.Decode(import1Section)
	require.NoError(t, err)
	imp2Cfg, err := observability.Decode(import2Section)
	require.NoError(t, err)

	resolved, err := observability.Resolve(mainCfg, []observability.Config{imp1Cfg, imp2Cfg}, nil)
	require.NoError(t, err)

	assert.Equal(t, observability.StateConfigured, resolved.State)
	assert.False(t, resolved.UsesEnterpriseDefaults)
	assert.Equal(t, "warn", resolved.IfMissing)
	assert.Equal(t, "warn", resolved.EffectiveIfMissing)

	require.Len(t, resolved.Endpoints, 3)
	assert.Equal(t, "https://main.example.com", resolved.Endpoints[0].URL)
	assert.Empty(t, resolved.Endpoints[0].Headers, "duplicate URL from import must not override main endpoint")
	assert.Equal(t, "https://main-metrics.example.com/v1/metrics", resolved.Endpoints[0].MetricsURL)
	assert.Equal(t, "https://imp1.example.com", resolved.Endpoints[1].URL)
	assert.Equal(t, "X-Imp=1", resolved.Endpoints[1].Headers)
	assert.Equal(t, "https://imp2.example.com", resolved.Endpoints[2].URL)

	assert.Equal(t, map[string]string{
		"shared":      "main-val",
		"main.only":   "m",
		"imp.ordered": "first",
		"imp2.only":   "2",
	}, resolved.Attributes)
	assert.Equal(t, map[string]string{
		"res.shared":  "main-res",
		"res.ordered": "first-res",
	}, resolved.ResourceAttributes)

	require.NotNil(t, resolved.GitHubApp)
	require.NotNil(t, resolved.GitHubApp.CredentialConfig())
	assert.Equal(t, "${{ vars.FIRST_APP_ID }}", resolved.GitHubApp.CredentialConfig().AppID)

	// Workload identity stays strictly local to main.
	require.NotNil(t, resolved.WorkloadIdentity)
	assert.Equal(t, "google", resolved.WorkloadIdentity.Provider)
}

func TestResolve_LocalOnlyFieldsNotInheritedWhenMainOmitsThem(t *testing.T) {
	impCfg, err := observability.Decode(map[string]any{
		"otlp": map[string]any{
			"if-missing": "warn",
			"workload-identity": map[string]any{
				"provider": "google",
				"audience": "projects/1/locations/global/workloadIdentityPools/p/providers/g",
			},
		},
	})
	require.NoError(t, err)

	resolved, err := observability.Resolve(observability.Config{}, []observability.Config{impCfg}, nil)
	require.NoError(t, err)
	assert.Empty(t, resolved.IfMissing)
	assert.Equal(t, "ignore", resolved.EffectiveIfMissing)
	assert.Nil(t, resolved.WorkloadIdentity)
}

func TestResolve_MetadataReferencesAndNoInputMutation(t *testing.T) {
	tests := []struct {
		name         string
		metadata     map[string]any
		attributes   map[string]any
		resource     map[string]any
		want         map[string]string
		wantResource map[string]string
		wantErr      string
	}{
		{
			name:     "resolves both attribute maps and preserves unrelated expressions",
			metadata: map[string]any{"version": "0.1.8", "category": "automation"},
			attributes: map[string]any{
				"catalogue.version":  "${{ github.aw.metadata.version }}",
				"catalogue.category": "${{ github.aw.metadata.category }}",
				"actor":              "${{ github.actor }}",
			},
			resource: map[string]any{
				"catalogue.category": "${{ github.aw.metadata.category }}",
			},
			want: map[string]string{
				"catalogue.version":  "0.1.8",
				"catalogue.category": "automation",
				"actor":              "${{ github.actor }}",
			},
			wantResource: map[string]string{"catalogue.category": "automation"},
		},
		{
			name:     "allows an empty metadata value",
			metadata: map[string]any{"owner": ""},
			attributes: map[string]any{
				"catalogue.owner": "${{ github.aw.metadata.owner }}",
			},
			want: map[string]string{"catalogue.owner": ""},
		},
		{
			name: "requires a root metadata map",
			attributes: map[string]any{
				"catalogue.version": "${{ github.aw.metadata.version }}",
			},
			wantErr: `observability.otlp.attributes.catalogue.version references metadata key "version", but the root workflow has no metadata map`,
		},
		{
			name:     "requires referenced keys to exist",
			metadata: map[string]any{"category": "automation"},
			attributes: map[string]any{
				"catalogue.version": "${{ github.aw.metadata.version }}",
			},
			wantErr: `observability.otlp.attributes.catalogue.version references missing metadata key "version"`,
		},
		{
			name:     "requires string metadata values",
			metadata: map[string]any{"version": 1},
			attributes: map[string]any{
				"catalogue.version": "${{ github.aw.metadata.version }}",
			},
			wantErr: `observability.otlp.attributes.catalogue.version references metadata key "version", which must be a string`,
		},
		{
			name:     "rejects embedded references",
			metadata: map[string]any{"version": "1.0"},
			attributes: map[string]any{
				"catalogue.version": "release-${{ github.aw.metadata.version }}",
			},
			wantErr: "observability.otlp.attributes.catalogue.version must be a whole-value reference",
		},
		{
			name:     "rejects nested selectors",
			metadata: map[string]any{"catalogue": map[string]any{"version": "1.0"}},
			attributes: map[string]any{
				"catalogue.version": "${{ github.aw.metadata.catalogue.version }}",
			},
			wantErr: "observability.otlp.attributes.catalogue.version must be a whole-value reference",
		},
		{
			name:     "preserves literal and quoted namespace mentions",
			metadata: map[string]any{"version": "1.0"},
			attributes: map[string]any{
				"literal": "github.aw.metadata.version",
				"quoted":  "${{ 'github.aw.metadata.version' }}",
			},
			resource: map[string]any{
				"literal": "github.aw.metadata.version",
				"quoted":  `${{ "github.aw.metadata.version" }}`,
			},
			want: map[string]string{
				"literal": "github.aw.metadata.version",
				"quoted":  "${{ 'github.aw.metadata.version' }}",
			},
			wantResource: map[string]string{
				"literal": "github.aw.metadata.version",
				"quoted":  `${{ "github.aw.metadata.version" }}`,
			},
		},
		{
			name:     "resolves bracket-selected metadata in attributes and resource attributes",
			metadata: map[string]any{"version": "1.0"},
			attributes: map[string]any{
				"catalogue.version": "${{ github.aw['metadata'].version }}",
			},
			resource: map[string]any{
				"catalogue.version": `${{ github['aw']['metadata']['version'] }}`,
			},
			want:         map[string]string{"catalogue.version": "1.0"},
			wantResource: map[string]string{"catalogue.version": "1.0"},
		},
		{
			name:     "rejects nested metadata access in expressions",
			metadata: map[string]any{"version": "1.0"},
			attributes: map[string]any{
				"catalogue.version": "${{ contains(github.aw.metadata.version, 'x') }}",
			},
			wantErr: "observability.otlp.attributes.catalogue.version must be a whole-value reference",
		},
		{
			name:     "reports invalid attributes deterministically",
			metadata: map[string]any{},
			attributes: map[string]any{
				"zeta":  "${{ github.aw['metadata'].version }}",
				"alpha": "${{ github.aw.metadata.missing }}",
			},
			wantErr: `observability.otlp.attributes.alpha references missing metadata key "missing"`,
		},
		{
			name:     "rejects expression-looking metadata in attributes and resource attributes",
			metadata: map[string]any{"category": "${{ secrets.TOKEN }}"},
			resource: map[string]any{
				"catalogue.category": "${{ github.aw.metadata.category }}",
			},
			wantErr: "contains GitHub Actions expression delimiters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			otlp := map[string]any{}
			if tt.attributes != nil {
				otlp["attributes"] = tt.attributes
			}
			if tt.resource != nil {
				otlp["resource-attributes"] = tt.resource
			}
			section := map[string]any{"otlp": otlp}

			cfg, err := observability.Decode(section)
			require.NoError(t, err)

			resolved, err := observability.Resolve(cfg, nil, tt.metadata)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, resolved.Attributes)
			assert.Equal(t, tt.wantResource, resolved.ResourceAttributes)

			// Verify original parser maps were never mutated.
			if tt.attributes != nil {
				for k, v := range tt.attributes {
					assert.Equal(t, v, otlp["attributes"].(map[string]any)[k])
				}
			}
			if tt.resource != nil {
				for k, v := range tt.resource {
					assert.Equal(t, v, otlp["resource-attributes"].(map[string]any)[k])
				}
			}
		})
	}
}

func TestDryRun_SuppressesAllTelemetryAndIsIdempotent(t *testing.T) {
	cfg, err := observability.Decode(map[string]any{
		"otlp": map[string]any{
			"endpoint": "https://traces.example.com",
			"attributes": map[string]any{
				"team": "core",
			},
			"github-app": map[string]any{
				"audience": "collector",
			},
		},
	})
	require.NoError(t, err)

	resolved, err := observability.Resolve(cfg, nil, nil)
	require.NoError(t, err)

	suppressed := resolved.DryRun()
	assert.True(t, suppressed.IsSuppressed())
	assert.True(t, suppressed.IsResolved())
	assert.False(t, suppressed.IsDisabled())
	assert.Empty(t, suppressed.Endpoints)
	assert.Nil(t, suppressed.Attributes)
	assert.Nil(t, suppressed.ResourceAttributes)
	assert.Nil(t, suppressed.GitHubApp)
	assert.Nil(t, suppressed.WorkloadIdentity)
	assert.Empty(t, suppressed.AllowedDomains())
	assert.NoError(t, suppressed.ValidateMetricsURLs())
	assert.NoError(t, suppressed.ValidateWorkloadIdentity())
	assert.NoError(t, suppressed.ValidateResourceAttributes())
	assert.Equal(t, suppressed, suppressed.DryRun())
}

func TestResolved_Validations(t *testing.T) {
	t.Run("rejects secrets and vars in resource attributes", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"resource-attributes": map[string]any{
					"api.key": "${{ secrets.OTLP_KEY }}",
				},
			},
		})
		require.NoError(t, err)
		resolved, err := observability.Resolve(cfg, nil, nil)
		require.NoError(t, err)
		require.ErrorContains(t, resolved.ValidateResourceAttributes(), "observability.otlp.resource-attributes.api.key")
	})

	t.Run("rejects insecure metrics URL with form-specific field name", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint":         "https://collector.example.com",
				"metrics-endpoint": "http://collector.example.com/v1/metrics",
			},
		})
		require.NoError(t, err)
		resolved, err := observability.Resolve(cfg, nil, nil)
		require.NoError(t, err)
		require.ErrorContains(t, resolved.ValidateMetricsURLs(), "observability.otlp.metrics-endpoint")
	})

	t.Run("rejects workload identity combined with imported github-app credentials", func(t *testing.T) {
		mainCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"workload-identity": map[string]any{
					"provider": "google",
					"audience": "projects/1/locations/global/workloadIdentityPools/p/providers/g",
				},
			},
		})
		require.NoError(t, err)
		impCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{
					"app-id":      "${{ vars.APP_ID }}",
					"private-key": "${{ secrets.APP_KEY }}",
				},
			},
		})
		require.NoError(t, err)
		resolved, err := observability.Resolve(mainCfg, []observability.Config{impCfg}, nil)
		require.NoError(t, err)
		require.ErrorContains(t, resolved.ValidateWorkloadIdentity(), "cannot be combined")
	})
}

func TestResolve_EndpointDedupAndEmptyMetricsURLParity(t *testing.T) {
	t.Run("deduplicates main endpoints when imports contribute, preserves main-only entries otherwise", func(t *testing.T) {
		mainCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{"url": "https://main.example/otlp", "headers": map[string]any{"X-Order": "first"}},
					map[string]any{"url": "https://main.example/otlp", "headers": map[string]any{"X-Order": "second"}},
					map[string]any{"url": "https://shared.example/otlp"},
				},
			},
		})
		require.NoError(t, err)

		mainOnly, err := observability.Resolve(mainCfg, nil, nil)
		require.NoError(t, err)
		require.Len(t, mainOnly.Endpoints, 3)

		impCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{"url": "https://shared.example/otlp"},
					map[string]any{"url": "https://import.example/otlp"},
				},
			},
		})
		require.NoError(t, err)

		merged, err := observability.Resolve(mainCfg, []observability.Config{impCfg}, nil)
		require.NoError(t, err)
		require.Len(t, merged.Endpoints, 3)
		assert.Equal(t, "https://main.example/otlp", merged.Endpoints[0].URL)
		assert.Equal(t, "X-Order=first", merged.Endpoints[0].Headers)
		assert.Equal(t, "https://shared.example/otlp", merged.Endpoints[1].URL)
		assert.Equal(t, "https://import.example/otlp", merged.Endpoints[2].URL)
	})

	t.Run("explicit empty metrics URLs are preserved in main and imports", func(t *testing.T) {
		mainCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint":         "https://main.example/otlp",
				"metrics-endpoint": "",
			},
		})
		require.NoError(t, err)

		impCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint": map[string]any{
					"url":         "https://import.example/otlp",
					"metrics-url": "",
				},
			},
		})
		require.NoError(t, err)

		resolved, err := observability.Resolve(mainCfg, []observability.Config{impCfg}, nil)
		require.NoError(t, err)
		assert.JSONEq(
			t,
			`[{"url":"https://main.example/otlp","metrics_url":""},{"url":"https://import.example/otlp","metrics_url":""}]`,
			resolved.EncodeEndpoints(),
		)
	})

	t.Run("omitted imported metrics URL remains omitted", func(t *testing.T) {
		mainCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint":         "https://main.example/otlp",
				"metrics-endpoint": "",
			},
		})
		require.NoError(t, err)

		impCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint": map[string]any{
					"url": "https://import.example/otlp",
				},
			},
		})
		require.NoError(t, err)

		resolved, err := observability.Resolve(mainCfg, []observability.Config{impCfg}, nil)
		require.NoError(t, err)
		assert.JSONEq(
			t,
			`[{"url":"https://main.example/otlp","metrics_url":""},{"url":"https://import.example/otlp"}]`,
			resolved.EncodeEndpoints(),
		)
	})
}

func TestResolved_Accessors(t *testing.T) {
	t.Run("zero value returns empty endpoint and false default check", func(t *testing.T) {
		var zero observability.Resolved
		assert.Equal(t, observability.ResolvedEndpoint{}, zero.PrimaryEndpoint())
		assert.False(t, zero.NeedsDefaultCredentialsCheck())
	})

	t.Run("enterprise defaults expose default endpoint, headers, and credentials check", func(t *testing.T) {
		resolved, err := observability.Resolve(observability.Config{}, nil, nil)
		require.NoError(t, err)
		primary := resolved.PrimaryEndpoint()
		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}", primary.URL)
		assert.Equal(t, "${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}", primary.Headers)
		assert.True(t, resolved.NeedsDefaultCredentialsCheck())
	})

	t.Run("configured endpoints expose primary endpoint and headers without default check", func(t *testing.T) {
		cfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"endpoint": []any{
					map[string]any{
						"url":     "https://primary.example.com/v1/traces",
						"headers": map[string]any{"Authorization": "Bearer tok1"},
					},
					map[string]any{
						"url":     "https://secondary.example.com/v1/traces",
						"headers": map[string]any{"X-Key": "tok2"},
					},
				},
			},
		})
		require.NoError(t, err)
		resolved, err := observability.Resolve(cfg, nil, nil)
		require.NoError(t, err)
		primary := resolved.PrimaryEndpoint()
		assert.Equal(t, "https://primary.example.com/v1/traces", primary.URL)
		assert.Equal(t, "Authorization=Bearer tok1", primary.Headers)
		assert.False(t, resolved.NeedsDefaultCredentialsCheck())
	})

	t.Run("disabled and suppressed return empty accessors and false default check", func(t *testing.T) {
		disabled, err := observability.Resolve(observability.Config{State: observability.StateDisabled}, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, observability.ResolvedEndpoint{}, disabled.PrimaryEndpoint())
		assert.False(t, disabled.NeedsDefaultCredentialsCheck())

		suppressed := (observability.Resolved{
			State:                  observability.StateConfigured,
			Endpoints:              []observability.ResolvedEndpoint{{URL: "https://traces.example.com", Headers: "Authorization=Bearer tok"}},
			UsesEnterpriseDefaults: true,
		}).DryRun()
		assert.Equal(t, observability.ResolvedEndpoint{}, suppressed.PrimaryEndpoint())
		assert.False(t, suppressed.NeedsDefaultCredentialsCheck())
	})

	t.Run("auth accessors distinguish credentials, OIDC, workload identity, disabled, and suppressed", func(t *testing.T) {
		credCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{
					"client-id":   "${{ vars.APP_ID }}",
					"private-key": "${{ secrets.APP_KEY }}",
				},
			},
		})
		require.NoError(t, err)
		credResolved, err := observability.Resolve(observability.Config{}, []observability.Config{credCfg}, nil)
		require.NoError(t, err)
		require.NotNil(t, credResolved.GitHubAppCredentials())
		assert.Equal(t, "${{ vars.APP_ID }}", credResolved.GitHubAppCredentials().AppID)
		assert.Nil(t, credResolved.ActiveGitHubAppOIDC())
		assert.Nil(t, credResolved.ActiveWorkloadIdentity())
		assert.False(t, credResolved.HasGitHubOIDCAuth())
		assert.False(t, credResolved.RequiresUserIDTokenPermission())

		oidcCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"github-app": map[string]any{"audience": "api://Collector"},
			},
		})
		require.NoError(t, err)
		oidcResolved, err := observability.Resolve(observability.Config{}, []observability.Config{oidcCfg}, nil)
		require.NoError(t, err)
		assert.Nil(t, oidcResolved.GitHubAppCredentials())
		require.NotNil(t, oidcResolved.ActiveGitHubAppOIDC())
		assert.Equal(t, "api://Collector", oidcResolved.ActiveGitHubAppOIDC().Audience)
		assert.True(t, oidcResolved.HasGitHubOIDCAuth())
		assert.True(t, oidcResolved.RequiresUserIDTokenPermission())

		wifCfg, err := observability.Decode(map[string]any{
			"otlp": map[string]any{
				"workload-identity": map[string]any{
					"provider": "google",
					"audience": "projects/1/locations/global/workloadIdentityPools/pool/providers/github",
				},
			},
		})
		require.NoError(t, err)
		wifResolved, err := observability.Resolve(wifCfg, nil, nil)
		require.NoError(t, err)
		assert.Nil(t, wifResolved.GitHubAppCredentials())
		assert.Nil(t, wifResolved.ActiveGitHubAppOIDC())
		require.NotNil(t, wifResolved.ActiveWorkloadIdentity())
		assert.True(t, wifResolved.HasGitHubOIDCAuth())
		assert.False(t, wifResolved.RequiresUserIDTokenPermission())

		suppressed := wifResolved.DryRun()
		assert.Nil(t, suppressed.GitHubAppCredentials())
		assert.Nil(t, suppressed.ActiveGitHubAppOIDC())
		assert.Nil(t, suppressed.ActiveWorkloadIdentity())
		assert.False(t, suppressed.HasGitHubOIDCAuth())
		assert.False(t, suppressed.RequiresUserIDTokenPermission())

		disabled := observability.Resolved{
			State:            observability.StateDisabled,
			GitHubApp:        oidcResolved.GitHubApp,
			WorkloadIdentity: wifResolved.WorkloadIdentity,
		}
		assert.Nil(t, disabled.GitHubAppCredentials())
		assert.Nil(t, disabled.ActiveGitHubAppOIDC())
		assert.Nil(t, disabled.ActiveWorkloadIdentity())
		assert.False(t, disabled.HasGitHubOIDCAuth())
		assert.False(t, disabled.RequiresUserIDTokenPermission())
	})
}
