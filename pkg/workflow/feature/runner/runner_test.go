//go:build !integration

package runner

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		section any
		want    Config
	}{
		{name: "nil section", section: nil, want: Config{}},
		{name: "empty object", section: map[string]any{}, want: Config{}},
		{name: "arc-dind topology", section: map[string]any{"topology": "arc-dind"}, want: Config{Topology: TopologyArcDind}},
		{name: "installation without topology", section: map[string]any{"installation": "rootless"}, want: Config{Installation: InstallationRootless}},
		{
			name:    "topology and installation",
			section: map[string]any{"topology": "arc-dind", "installation": "rootless"},
			want:    Config{Topology: TopologyArcDind, Installation: InstallationRootless},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Decode(tc.section)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg)
		})
	}

	for _, tc := range []struct {
		name      string
		section   any
		wantError string
	}{
		{name: "rejects non-object string", section: "arc-dind", wantError: "runner must be an object"},
		{name: "rejects non-object bool", section: true, wantError: "runner must be an object"},
		{name: "rejects non-string topology", section: map[string]any{"topology": true}, wantError: "runner.topology must be a string"},
		{name: "rejects nil topology", section: map[string]any{"topology": nil}, wantError: "runner.topology must be a string"},
		{name: "rejects non-string installation", section: map[string]any{"installation": true}, wantError: "runner.installation must be a string"},
		{name: "rejects nil installation", section: map[string]any{"installation": nil}, wantError: "runner.installation must be a string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := Decode(tc.section)
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	assert.NoError(t, Config{}.Validate())
	assert.NoError(t, Config{Topology: TopologyArcDind}.Validate())
	assert.NoError(t, Config{Installation: InstallationRootless}.Validate())
	assert.NoError(t, Config{Installation: InstallationPrivileged}.Validate())
	assert.NoError(t, Config{Topology: TopologyArcDind, Installation: InstallationRootless}.Validate())

	err := Config{Topology: "unknown"}.Validate()
	require.ErrorContains(t, err, "unsupported runner.topology")
	require.ErrorContains(t, err, "unknown")

	require.ErrorContains(t, Config{Installation: "unknown"}.Validate(), "unsupported runner.installation")
	require.ErrorContains(t, Config{
		Topology:     TopologyArcDind,
		Installation: InstallationPrivileged,
	}.Validate(), "not supported with runner.topology: arc-dind")
}

func TestConfigUseRootlessCLIInstallation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		config       Config
		wantRootless bool
	}{
		{"default privileged", Config{}, false},
		{"native rootless", Config{Installation: InstallationRootless}, true},
		{"native privileged", Config{Installation: InstallationPrivileged}, false},
		{"arc default", Config{Topology: TopologyArcDind}, true},
		{"arc explicit rootless", Config{Topology: TopologyArcDind, Installation: InstallationRootless}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, tc.config.Validate())
			assert.Equal(t, tc.wantRootless, tc.config.UseRootlessCLIInstallation())
		})
	}
}
