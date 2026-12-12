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

const serverImage = "ghcr.io/example/services/content-api@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestServerDecode(t *testing.T) {
	input := []any{map[string]any{
		"timeout": 600,
		"server": map[string]any{
			"image": serverImage, "port": 3000, "healthcheck": "/healthz?full=true",
			"readiness_timeout": 30, "writable_paths": []string{"/data", "/tmp-cache/uploads"},
			"runtime": "cloud-hypervisor", "receipts": true,
			"limits": map[string]any{
				"memory_limit": "512m", "cpu_limit": "1", "pids_limit": 128, "tmpfs_limit": "64m",
				"max_requests": 500, "max_request_bytes": 65536, "max_response_bytes": 131072,
				"requests_per_second": 10, "request_timeout_ms": 10000,
			},
		},
	}}
	cfg, err := enclaves.Decode(input)
	require.NoError(t, err)
	require.NoError(t, cfg.Validate())
	require.True(t, cfg.HasServer())
	assert.False(t, cfg.HasCloudHypervisor())
	assert.False(t, cfg.GitHubDelegationEnabled())
	assert.Equal(t, []string{"enclave_http_request"}, cfg.EnabledTools())
	kind, ok := cfg.Entries[0].Executor()
	require.True(t, ok)
	assert.Equal(t, "server", kind)
	want, err := json.Marshal(input)
	require.NoError(t, err)
	got, err := json.Marshal(cfg.Entries)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(got))
}

func TestServerValidation(t *testing.T) {
	entry := &enclaves.Entry{Server: &enclaves.Server{Image: serverImage, Port: 80, Healthcheck: "/"}}
	cfg := enclaves.Config{Entries: []*enclaves.Entry{entry}}
	require.NoError(t, cfg.Validate())
	assert.False(t, cfg.HasCloudHypervisor())
	entry.Server.Runtime = "docker"
	require.NoError(t, cfg.Validate())
	for _, other := range []*enclaves.Entry{entry, validAgentEntry(), validScriptEntry()} {
		mixed := enclaves.Config{Entries: []*enclaves.Entry{other, entry}}
		require.ErrorContains(t, mixed.Validate(), "only one entry")
	}
	for _, test := range []struct {
		field string
		edit  func(*enclaves.Entry)
	}{
		{"exactly one", func(e *enclaves.Entry) { e.Script = &enclaves.ScriptConfig{} }},
		{"exactly one", func(e *enclaves.Entry) { e.Agent = validAgentEntry().Agent }},
		{"only supports server", func(e *enclaves.Entry) { e.Repos = validScriptEntry().Repos }},
		{"only supports server", func(e *enclaves.Entry) { e.Runtime = "docker" }},
		{"server.image", func(e *enclaves.Entry) { e.Server.Image = "ghcr.io/example/api:latest" }},
		{"server.port", func(e *enclaves.Entry) { e.Server.Port = 65536 }},
		{"server.runtime", func(e *enclaves.Entry) { e.Server.Runtime = "gvisor" }},
	} {
		server := *entry.Server
		candidate := &enclaves.Entry{Server: &server}
		test.edit(candidate)
		require.ErrorContains(t, (enclaves.Config{Entries: []*enclaves.Entry{candidate}}).Validate(), test.field)
	}
}

func TestServerPaths(t *testing.T) {
	server := &enclaves.Server{Image: serverImage, Port: 3000}
	cfg := enclaves.Config{Entries: []*enclaves.Entry{{Server: server}}}
	for _, target := range []string{"//host", "/a/..//host", "/%2E//host", "/a/.%2e//host", "/x#fragment", "/a b", `/a\b`, "health"} {
		server.Healthcheck = target
		require.ErrorContains(t, cfg.Validate(), "server.healthcheck", target)
	}

	for _, target := range []string{"/a//b", "/%2F", "/a/../ready?url=//host"} {
		server.Healthcheck = target
		require.NoError(t, cfg.Validate(), target)
	}
	for _, paths := range [][]string{{"/"}, {"/tmp/cache"}, {"/busybox"}, {"/usr/bin"}, {"/data/../cache"}, {"/data//cache"}, {"/data/."}, {"/data", "/data"}, {"/" + strings.Repeat("a", 256)}} {
		server.WritablePaths = paths
		require.ErrorContains(t, cfg.Validate(), "server.writable_paths", paths)
	}
}

func TestServerBounds(t *testing.T) {
	validate := func(field string, value any) error {
		t.Helper()
		server := map[string]any{"image": serverImage, "port": 80, "healthcheck": "/"}
		entry := map[string]any{"server": server}
		switch field {
		case "timeout":
			entry[field] = value
		case "readiness_timeout":
			server[field] = value
		default:
			server["limits"] = map[string]any{field: value}
		}
		cfg, err := enclaves.Decode([]any{entry})
		require.NoError(t, err)
		return cfg.Validate()
	}
	for field, max := range map[string]int{
		"timeout": 4740, "readiness_timeout": 300, "pids_limit": 4096,
		"max_requests": 10000, "max_request_bytes": 131072, "max_response_bytes": 262144,
		"requests_per_second": 100, "request_timeout_ms": 60000,
	} {
		t.Run(field, func(t *testing.T) {
			require.NoError(t, validate(field, 1))
			require.NoError(t, validate(field, max))
			require.ErrorContains(t, validate(field, 0), field)
			require.ErrorContains(t, validate(field, max+1), field)
		})
	}
	for _, field := range []string{"memory_limit", "tmpfs_limit"} {
		require.NoError(t, validate(field, "999999999G"))
		for _, size := range []string{"", "0m", "1gb", "1000000000b"} {
			require.ErrorContains(t, validate(field, size), field)
		}
	}
	require.NoError(t, validate("cpu_limit", "0.001"))
	for _, cpu := range []string{"", "0", "00.000", "0.0001", "100"} {
		require.ErrorContains(t, validate("cpu_limit", cpu), "cpu_limit")
	}
}
