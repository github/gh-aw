//go:build !integration

package network_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func testEcosystemLookup(known ...string) func(string) bool {
	return func(id string) bool {
		return slices.Contains(known, id)
	}
}

func TestDecode(t *testing.T) {
	t.Run("nil section returns zero config", func(t *testing.T) {
		cfg, err := network.Decode(nil)
		require.NoError(t, err)
		assert.False(t, cfg.ExplicitlyDefined)
		assert.Nil(t, cfg.Allowed)
		assert.Nil(t, cfg.Blocked)
		assert.Nil(t, cfg.HostedWeb)
		assert.Nil(t, cfg.Firewall)
	})

	t.Run("defaults string shorthand", func(t *testing.T) {
		cfg, err := network.Decode("defaults")
		require.NoError(t, err)
		assert.True(t, cfg.ExplicitlyDefined)
		assert.Equal(t, []string{"defaults"}, cfg.Allowed)
	})

	t.Run("rejects unknown string shorthand", func(t *testing.T) {
		_, err := network.Decode("custom")
		require.ErrorContains(t, err, `network string shorthand must be "defaults"`)
	})

	t.Run("rejects non-string non-object section", func(t *testing.T) {
		_, err := network.Decode(true)
		require.ErrorContains(t, err, `network must be "defaults" or an object`)
	})

	t.Run("empty object sets explicitly defined with nil allowed", func(t *testing.T) {
		cfg, err := network.Decode(map[string]any{})
		require.NoError(t, err)
		assert.True(t, cfg.ExplicitlyDefined)
		assert.Nil(t, cfg.Allowed)
	})

	t.Run("object with empty allowed list keeps non-nil slice", func(t *testing.T) {
		cfg, err := network.Decode(map[string]any{"allowed": []any{}})
		require.NoError(t, err)
		assert.True(t, cfg.ExplicitlyDefined)
		assert.NotNil(t, cfg.Allowed)
		assert.Empty(t, cfg.Allowed)
	})

	t.Run("full object with allowed, blocked, allowed-input, and hosted-web object", func(t *testing.T) {
		cfg, err := network.Decode(map[string]any{
			"allowed":       []any{"defaults", "python", "api.example.com"},
			"allowed-input": true,
			"blocked":       []any{"tracker.example.com"},
			"hosted-web": map[string]any{
				"allowed":  []any{"docs.github.com"},
				"max-uses": 5,
			},
			"firewall": map[string]any{
				"log-level": "debug",
			},
		})
		require.NoError(t, err)
		assert.True(t, cfg.ExplicitlyDefined)
		assert.Equal(t, []string{"defaults", "python", "api.example.com"}, cfg.Allowed)
		assert.True(t, cfg.AllowedInput)
		assert.Equal(t, []string{"tracker.example.com"}, cfg.Blocked)
		require.NotNil(t, cfg.HostedWeb)
		assert.True(t, cfg.HostedWeb.Enabled)
		assert.Equal(t, []string{"docs.github.com"}, cfg.HostedWeb.Allowed)
		assert.Equal(t, 5, cfg.HostedWeb.MaxUses)
		assert.Nil(t, cfg.Firewall, "legacy network.firewall must be ignored during decoding")
	})

	t.Run("hosted-web false disables hosted web", func(t *testing.T) {
		cfg, err := network.Decode(map[string]any{"hosted-web": false})
		require.NoError(t, err)
		require.NotNil(t, cfg.HostedWeb)
		assert.False(t, cfg.HostedWeb.Enabled)
	})

	t.Run("rejects invalid hosted-web values", func(t *testing.T) {
		cases := []struct {
			name    string
			value   any
			wantErr string
		}{
			{name: "true", value: true, wantErr: "false or an object policy; got boolean true"},
			{name: "string", value: "true", wantErr: `false or an object policy; got string "true"`},
			{name: "array", value: []any{"docs.github.com"}, wantErr: "false or an object policy; got array"},
			{name: "null", value: nil, wantErr: "false or an object policy; got null"},
			{name: "bad max-uses", value: map[string]any{"max-uses": "bad"}, wantErr: "network.hosted-web.max-uses: expected integer, got string"},
			{name: "fractional max-uses", value: map[string]any{"max-uses": 1.5}, wantErr: "network.hosted-web.max-uses: expected integer, got number"},
			{name: "inexact float max-uses", value: map[string]any{"max-uses": float64(1 << 54)}, wantErr: "network.hosted-web.max-uses: expected integer, got number"},
			{name: "uint64 overflow max-uses", value: map[string]any{"max-uses": ^uint64(0)}, wantErr: "network.hosted-web.max-uses integer value 18446744073709551615 is out of range"},
			{name: "bad allowed item", value: map[string]any{"allowed": []any{123}}, wantErr: "network.hosted-web.allowed[0]: expected string, got number"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := network.Decode(map[string]any{"hosted-web": tc.value})
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("rejects invalid field types", func(t *testing.T) {
		_, err := network.Decode(map[string]any{"allowed": "github.com"})
		require.ErrorContains(t, err, "network.allowed: expected array of strings")

		_, err = network.Decode(map[string]any{"allowed": []any{42}})
		require.ErrorContains(t, err, "network.allowed[0]: expected string")

		_, err = network.Decode(map[string]any{"allowed-input": "yes"})
		require.ErrorContains(t, err, "network.allowed-input: expected boolean")

		_, err = network.Decode(map[string]any{"blocked": []any{false}})
		require.ErrorContains(t, err, "network.blocked[0]: expected string")
	})
}

func TestResolve(t *testing.T) {
	ecosystems := testEcosystemLookup("defaults", "python", "node", "github")
	validList := func() []string { return []string{"defaults", "github", "node", "python"} }

	t.Run("defaults when neither main nor imports declare network", func(t *testing.T) {
		got, err := network.Resolve(network.Config{}, nil, network.Options{
			Strict:           true,
			IsKnownEcosystem: ecosystems,
			ValidEcosystems:  validList,
		})
		require.NoError(t, err)
		assert.False(t, got.ExplicitlyDefined)
		assert.Equal(t, []string{"defaults"}, got.Allowed)
	})

	t.Run("preserves main domain order when no imports declare network", func(t *testing.T) {
		mainCfg, err := network.Decode(map[string]any{
			"allowed": []any{"github.com", "*.example.com", "api.trusted.com"},
		})
		require.NoError(t, err)

		got, err := network.Resolve(mainCfg, nil, network.Options{Strict: true})
		require.NoError(t, err)
		assert.Equal(t, []string{"github.com", "*.example.com", "api.trusted.com"}, got.Allowed)
	})

	t.Run("merges main and imports with unioned domains and top-level hosted-web disablement", func(t *testing.T) {
		mainCfg, err := network.Decode(map[string]any{
			"allowed":    []any{"defaults", "python"},
			"hosted-web": false,
		})
		require.NoError(t, err)

		impCfg, err := network.Decode(map[string]any{
			"allowed": []any{"node", "extra.example.com", "python"},
			"blocked": []any{"tracker.example.com"},
			"hosted-web": map[string]any{
				"allowed": []any{"docs.github.com"},
			},
		})
		require.NoError(t, err)

		got, err := network.Resolve(mainCfg, []network.Config{impCfg}, network.Options{
			Strict:           true,
			IsKnownEcosystem: ecosystems,
			ValidEcosystems:  validList,
		})
		require.NoError(t, err)
		assert.True(t, got.ExplicitlyDefined)
		assert.Equal(t, []string{"defaults", "extra.example.com", "node", "python"}, got.Allowed)
		assert.Equal(t, []string{"tracker.example.com"}, got.Blocked)
		require.NotNil(t, got.HostedWeb)
		assert.False(t, got.HostedWeb.Enabled, "top-level hosted-web: false must take precedence over imported hosted-web")
		assert.Equal(t, []string{"defaults", "python"}, mainCfg.Allowed, "main config must not be mutated")
	})

	t.Run("merges hosted-web policies with precedence rules", func(t *testing.T) {
		tests := []struct {
			name     string
			main     *network.HostedWebPolicy
			imported *network.HostedWebPolicy
			want     *network.HostedWebPolicy
		}{
			{
				name:     "copies imported policy when top-level policy is absent",
				imported: &network.HostedWebPolicy{Enabled: true, Allowed: []string{"microsoft.com"}, MaxUses: 5},
				want:     &network.HostedWebPolicy{Enabled: true, Allowed: []string{"microsoft.com"}, MaxUses: 5},
			},
			{
				name:     "top-level disablement takes precedence",
				main:     &network.HostedWebPolicy{},
				imported: &network.HostedWebPolicy{Enabled: true, Allowed: []string{"microsoft.com"}},
				want:     &network.HostedWebPolicy{},
			},
			{
				name:     "imported disablement does not override enabled top-level policy",
				main:     &network.HostedWebPolicy{Enabled: true, Allowed: []string{"archive.org"}},
				imported: &network.HostedWebPolicy{},
				want:     &network.HostedWebPolicy{Enabled: true, Allowed: []string{"archive.org"}},
			},
			{
				name:     "ignores disabled import when top-level policy is absent",
				imported: &network.HostedWebPolicy{},
				want:     nil,
			},
			{
				name:     "merges unique allowed domains while retaining top-level max uses",
				main:     &network.HostedWebPolicy{Enabled: true, Allowed: []string{"archive.org"}, MaxUses: 1},
				imported: &network.HostedWebPolicy{Enabled: true, Allowed: []string{"archive.org", "microsoft.com"}, MaxUses: 5},
				want:     &network.HostedWebPolicy{Enabled: true, Allowed: []string{"archive.org", "microsoft.com"}, MaxUses: 1},
			},
			{
				name:     "merges unique blocked domains",
				main:     &network.HostedWebPolicy{Enabled: true, Blocked: []string{"ads.example.com"}},
				imported: &network.HostedWebPolicy{Enabled: true, Blocked: []string{"ads.example.com", "track.example.com"}},
				want:     &network.HostedWebPolicy{Enabled: true, Blocked: []string{"ads.example.com", "track.example.com"}},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				mainCfg := network.Config{ExplicitlyDefined: true, Allowed: []string{"defaults"}, HostedWeb: tc.main}
				impCfg := network.Config{ExplicitlyDefined: true, Allowed: []string{"defaults"}, HostedWeb: tc.imported}
				got, err := network.Resolve(mainCfg, []network.Config{impCfg}, network.Options{})
				require.NoError(t, err)
				assert.Equal(t, tc.want, got.HostedWeb)
			})
		}
	})

	t.Run("blocked-only import preserves defaults and merges blocked domains", func(t *testing.T) {
		blockedImp, err := network.Decode(map[string]any{"blocked": []any{"tracker.example.com"}})
		require.NoError(t, err)

		got, err := network.Resolve(network.Config{}, []network.Config{blockedImp}, network.Options{})
		require.NoError(t, err)
		assert.True(t, got.ExplicitlyDefined)
		assert.Equal(t, []string{"defaults"}, got.Allowed)
		assert.Equal(t, []string{"tracker.example.com"}, got.Blocked)
	})

	t.Run("imported empty or zero-value network objects do not wipe main allowlist", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  map[string]any
		}{
			{name: "empty object", raw: map[string]any{}},
			{name: "empty allowed list", raw: map[string]any{"allowed": []any{}}},
			{name: "empty blocked list", raw: map[string]any{"blocked": []any{}}},
			{name: "allowed-input false", raw: map[string]any{"allowed-input": false}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				imp, err := network.Decode(tc.raw)
				require.NoError(t, err)
				got, err := network.Resolve(
					network.Config{Allowed: []string{"github.com"}, ExplicitlyDefined: true},
					[]network.Config{imp},
					network.Options{Strict: true},
				)
				require.NoError(t, err)
				assert.Equal(t, []string{"github.com"}, got.Allowed)
			})
		}
	})

	t.Run("strict mode rejects standalone wildcard from main or import", func(t *testing.T) {
		_, err := network.Resolve(
			network.Config{Allowed: []string{"*"}, ExplicitlyDefined: true},
			nil,
			network.Options{Strict: true},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "strict mode: wildcard '*' is not allowed")
		var vErr validationerror.ValidationError
		require.ErrorAs(t, err, &vErr)
		assert.Equal(t, "network.allowed", vErr.ValidationField())

		_, err = network.Resolve(
			network.Config{Allowed: []string{"github.com"}, ExplicitlyDefined: true},
			[]network.Config{{Allowed: []string{"*"}, ExplicitlyDefined: true}},
			network.Options{Strict: true},
		)
		require.ErrorContains(t, err, "strict mode: wildcard '*' is not allowed")

		// Allowed when strict mode is disabled.
		got, err := network.Resolve(
			network.Config{Allowed: []string{"*"}, ExplicitlyDefined: true},
			nil,
			network.Options{Strict: false, IsKnownEcosystem: ecosystems, ValidEcosystems: validList},
		)
		require.NoError(t, err)
		assert.Equal(t, []string{"*"}, got.Allowed)
	})

	t.Run("validates unknown ecosystems and invalid domain patterns", func(t *testing.T) {
		_, err := network.Resolve(
			network.Config{Allowed: []string{"defaults", "rustxxxx", "bad..example.com"}, ExplicitlyDefined: true},
			nil,
			network.Options{IsKnownEcosystem: ecosystems, ValidEcosystems: validList},
		)
		require.Error(t, err)
		require.ErrorContains(t, err, "rustxxxx")
		require.ErrorContains(t, err, "not a valid ecosystem identifier")
		require.ErrorContains(t, err, "consecutive dots")
	})

	t.Run("WithAddedAllowedDomains does not mutate original config", func(t *testing.T) {
		base := network.Config{Allowed: []string{"defaults"}, ExplicitlyDefined: true}
		updated := base.WithAddedAllowedDomains("traces.example.com")
		assert.Equal(t, []string{"defaults"}, base.Allowed)
		assert.Equal(t, []string{"defaults", "traces.example.com"}, updated.Allowed)
	})
}

func TestValidateFirewall(t *testing.T) {
	err := network.ValidateFirewall(&network.Config{
		Firewall: &network.FirewallConfig{
			Enabled:   true,
			AllowURLs: []string{"https://github.com/githubnext/*"},
		},
	})
	require.ErrorContains(t, err, "allow-urls requires ssl-bump: true")

	err = network.ValidateFirewall(&network.Config{
		Firewall: &network.FirewallConfig{
			Enabled:   true,
			SSLBump:   true,
			AllowURLs: []string{"https://github.com/githubnext/*"},
		},
	})
	require.NoError(t, err)
}

func TestHostedWebPolicyUnmarshal(t *testing.T) {
	var disabled network.HostedWebPolicy
	require.NoError(t, json.Unmarshal([]byte(`false`), &disabled))
	assert.False(t, disabled.Enabled)

	var enabled network.HostedWebPolicy
	require.NoError(t, json.Unmarshal([]byte(`{"allowed":["docs.github.com"],"max-uses":3}`), &enabled))
	assert.True(t, enabled.Enabled)
	assert.Equal(t, []string{"docs.github.com"}, enabled.Allowed)
	assert.Equal(t, 3, enabled.MaxUses)

	var malformed network.HostedWebPolicy
	require.Error(t, json.Unmarshal([]byte(`"oops"`), &malformed))

	var yamlDisabled network.HostedWebPolicy
	require.NoError(t, yaml.Unmarshal([]byte(`false`), &yamlDisabled))
	assert.False(t, yamlDisabled.Enabled)

	var yamlEnabled network.HostedWebPolicy
	require.NoError(t, yaml.Unmarshal([]byte("allowed:\n  - docs.github.com\nmax-uses: 2\n"), &yamlEnabled))
	assert.True(t, yamlEnabled.Enabled)
	assert.Equal(t, []string{"docs.github.com"}, yamlEnabled.Allowed)
	assert.Equal(t, 2, yamlEnabled.MaxUses)

	var yamlMalformed network.HostedWebPolicy
	require.Error(t, yaml.Unmarshal([]byte(`true`), &yamlMalformed))
}

func TestValidateStrictRejectsNilConfig(t *testing.T) {
	require.ErrorContains(t, network.ValidateStrict(nil), "network permissions not initialized")
}

func TestDecodeImportPreservesLegacyNullSemantics(t *testing.T) {
	empty, err := network.DecodeImport(nil)
	require.NoError(t, err)
	assert.True(t, empty.ExplicitlyDefined)

	raw := map[string]any{
		"blocked":    []any{"tracker.example.com"},
		"hosted-web": nil,
	}
	imported, err := network.DecodeImport(raw)
	require.NoError(t, err)
	assert.Equal(t, []string{"tracker.example.com"}, imported.Blocked)
	assert.Nil(t, imported.HostedWeb)

	_, err = network.Decode(raw)
	require.ErrorContains(t, err, "network.hosted-web")
}

func TestWithFirewallReturnsIndependentDeepCopy(t *testing.T) {
	orig := network.Config{
		Allowed: []string{"github.com"},
		Blocked: []string{"bad.example.com"},
		Firewall: &network.FirewallConfig{
			Enabled:   true,
			Args:      []string{"--original"},
			AllowURLs: []string{"https://github.com/org/*"},
		},
	}
	fw := &network.FirewallConfig{
		Enabled:   true,
		Version:   "v0.26.0",
		Args:      []string{"--custom"},
		SSLBump:   true,
		AllowURLs: []string{"https://example.com/*"},
	}

	updated := orig.WithFirewall(fw)
	fw.Args[0] = "--mutated"
	fw.AllowURLs[0] = "https://mutated.example.com/*"
	updated.Allowed[0] = "mutated.example.com"

	assert.Equal(t, []string{"github.com"}, orig.Allowed)
	assert.Equal(t, []string{"--original"}, orig.Firewall.Args)
	assert.Equal(t, []string{"--custom"}, updated.Firewall.Args)
	assert.Equal(t, []string{"https://example.com/*"}, updated.Firewall.AllowURLs)

	cleared := updated.WithFirewall(nil)
	assert.Nil(t, cleared.Firewall)
	assert.NotNil(t, updated.Firewall)
}
