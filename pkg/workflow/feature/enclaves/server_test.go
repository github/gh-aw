//go:build !integration

package enclaves_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validServer() map[string]any {
	return map[string]any{
		"image": "ghcr.io/example/api:v1@sha256:" + strings.Repeat("a", 64),
		"port":  3000, "healthcheck": "/health?ready=true",
	}
}

func TestServerContract(t *testing.T) {
	assert.Nil(t, enclaves.Config{}.Server())
	for _, runtime := range []string{"", "cloud-hypervisor", "docker"} {
		t.Run("runtime="+runtime, func(t *testing.T) {
			server := validServer()
			if runtime != "" {
				server["runtime"] = runtime
			}
			server["sensitivity"] = "trusted"
			server["readiness_timeout"] = 300
			server["writable_paths"] = []string{"/app/.cache", "/data"}
			server["receipts"] = true
			server["limits"] = map[string]any{
				"memory_limit": "8G", "tmpfs_limit": "4096m", "cpu_limit": "0.01", "pids_limit": 4096,
				"max_requests": 10000, "max_request_bytes": 131072, "max_response_bytes": 262144,
				"requests_per_second": 100, "request_timeout_ms": 60000,
			}
			cfg, err := enclaves.Decode([]any{map[string]any{"server": server, "timeout": 4740}})
			require.NoError(t, err)
			require.NoError(t, cfg.Validate())
			require.NotNil(t, cfg.Server())
			assert.Equal(t, "trusted", cfg.Server().Sensitivity)
			assert.Equal(t, runtime != "docker", cfg.HasCloudHypervisor())
			assert.Equal(t, []string{"enclave_http_request"}, cfg.EnabledTools())
			assert.False(t, cfg.GitHubDelegationEnabled())
			executor, ok := cfg.Entries[0].Executor()
			assert.True(t, ok)
			assert.Equal(t, "server", executor)

			delete(server, "sensitivity")
			want, err := json.Marshal(server)
			require.NoError(t, err)
			got, err := json.Marshal(cfg.Server().AWFConfig())
			require.NoError(t, err)
			assert.JSONEq(t, string(want), string(got))
		})
	}
}

func TestStandaloneServer(t *testing.T) {
	cfg, err := enclaves.Decode([]any{map[string]any{"server": validServer()}})
	require.NoError(t, err)
	require.NoError(t, cfg.Validate())
	entry := cfg.Entries[0]
	cfg.Entries = append(cfg.Entries, validAgentEntry())
	require.ErrorContains(t, cfg.Validate(), "only entry")
	cfg.Entries = cfg.Entries[:1]
	entry.Script = &enclaves.ScriptConfig{}
	require.ErrorContains(t, cfg.Validate(), "exactly one")
	entry.Script = nil
	entry.Repos = validScriptEntry().Repos
	require.ErrorContains(t, cfg.Validate(), "only server and timeout")

	for _, key := range []string{"script", "agent", "repos", "dynamic", "image", "runtime", "sensitivity", "env"} {
		_, err := enclaves.Decode([]any{map[string]any{"server": validServer(), key: nil}})
		require.ErrorContains(t, err, key)
	}
	for _, timeout := range []int{0, -1, 4741} {
		cfg, err := enclaves.Decode([]any{map[string]any{"server": validServer(), "timeout": timeout}})
		if err == nil {
			err = cfg.Validate()
		}
		require.ErrorContains(t, err, "timeout")
	}
}

func TestServerInvalidSettings(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"image", "ghcr.io/example/api:latest"},
		{"image", "api@sha256:" + strings.Repeat("b", 64)},
		{"port", 65536}, {"port", 0}, {"port", "3000"},
		{"healthcheck", "https://example.org"}, {"healthcheck", "//example.org"},
		{"healthcheck", "/bad path"}, {"healthcheck", "/bad#fragment"}, {"healthcheck", `/bad\path`},
		{"healthcheck", "/${VAR}"}, {"healthcheck", "/${{ github.repository }}"},
		{"healthcheck", "/`quoted`"}, {"healthcheck", `/bad"path`},
		{"sensitivity", "unknown"}, {"runtime", ""}, {"runtime", "gvisor"},
		{"readiness_timeout", 0}, {"readiness_timeout", 301}, {"receipts", nil},
		{"writable_paths", []string{"/data", "/data"}}, {"writable_paths", []string{"/tmp/data"}},
		{"writable_paths", []string{"/etc"}}, {"writable_paths", []string{"/data/../cache"}},
		{"writable_paths", []string{"/data//cache"}}, {"writable_paths", []string{"/data/."}},
		{"limits", map[string]any{"max_requests": 0}}, {"limits", map[string]any{"max_request_bytes": 131073}},
		{"limits", map[string]any{"cpu_limit": "00.000"}}, {"limits", map[string]any{"memory_limit": "1GB"}},
		{"limits", map[string]any{"unknown": 1}}, {"env", map[string]any{}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			server := validServer()
			server[tc.key] = tc.value
			cfg, err := enclaves.Decode([]any{map[string]any{"server": server}})
			if err == nil {
				err = cfg.Validate()
			}
			require.ErrorContains(t, err, tc.key)
		})
	}
}

func TestServerVMResourceBounds(t *testing.T) {
	cfg, err := enclaves.Decode([]any{map[string]any{"server": validServer()}})
	require.NoError(t, err)
	server := cfg.Server()
	server.Limits = &enclaves.ServerLimits{MemoryLimit: "262144k", TmpfsLimit: "128m", CPULimit: "8"}
	require.NoError(t, cfg.Validate())
	for _, limits := range []enclaves.ServerLimits{
		{MemoryLimit: "255m"}, {MemoryLimit: "8193m"}, {MemoryLimit: "268435457b"},
		{TmpfsLimit: "257m"}, {MemoryLimit: "256m", TmpfsLimit: "129m"},
		{CPULimit: "0.009"}, {CPULimit: "8.001"},
	} {
		server.Limits = &limits
		server.Runtime = ""
		require.ErrorContains(t, cfg.Validate(), "cloud-hypervisor")
		server.Runtime = "docker"
		require.NoError(t, cfg.Validate())
	}
}
