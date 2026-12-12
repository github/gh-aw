package parser

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnclavesServerSchema(t *testing.T) {
	validate := func(entries ...any) error {
		return ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
			"on": "workflow_dispatch", "engine": "copilot", "enclaves": entries,
		}, "workflow.md")
	}
	const image = "ghcr.io/example/content-api@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	server := map[string]any{"image": image, "port": 3000, "healthcheck": "/healthz"}
	entry := map[string]any{"server": server}
	require.NoError(t, validate(entry))
	require.NoError(t, validate(map[string]any{
		"timeout": 4740,
		"server": map[string]any{
			"image": image, "port": 65535, "healthcheck": "/", "runtime": "docker",
			"readiness_timeout": 300, "writable_paths": []any{"/app/state"}, "receipts": true,
			"limits": map[string]any{
				"max_requests": 10000, "requests_per_second": 100, "request_timeout_ms": 60000,
				"max_request_bytes": 131072, "max_response_bytes": 262144, "memory_limit": "512m",
				"cpu_limit": "0.125", "pids_limit": 4096, "tmpfs_limit": "64m",
			},
		},
	}))

	repos := []any{map[string]any{"repo": "octo-org/service", "sensitivity": "public"}}
	require.Error(t, validate(entry, entry))
	require.Error(t, validate(map[string]any{"script": nil, "repos": repos}, entry))
	require.Error(t, validate(map[string]any{"server": server, "repos": repos}))
	require.Error(t, validate(map[string]any{"server": server, "runtime": "docker"}))
	require.Error(t, validate(map[string]any{"server": server, "timeout": 4741}))
	for field := range server {
		incomplete := maps.Clone(server)
		delete(incomplete, field)
		require.Error(t, validate(map[string]any{"server": incomplete}), "missing %s", field)
	}
	for field, values := range map[string][]any{
		"image":             {"ghcr.io/example/content-api:latest", image[len("ghcr.io/"):]},
		"port":              {0, 65536},
		"healthcheck":       {"//host", "/path#frag", "/bad\\path", "health"},
		"writable_paths":    {[]any{"/etc/config"}, []any{"/app/../state"}, []any{"/data", "/data"}},
		"runtime":           {"gvisor"},
		"readiness_timeout": {301},
		"limits":            {map[string]any{"cpu_limit": "0.00"}, map[string]any{"max_requests": 10001}, map[string]any{"unknown": 1}},
		"command":           {"start"},
	} {
		for _, value := range values {
			invalid := maps.Clone(server)
			invalid[field] = value
			require.Error(t, validate(map[string]any{"server": invalid}), "%s: %v", field, value)
		}
	}
}

func TestEnclavesRuntimeSchema(t *testing.T) {
	for _, executor := range []string{"script", "agent"} {
		for _, runtime := range []string{"", "docker", "cloud-hypervisor", "gvisor", "sbx", "nvx", "unknown"} {
			t.Run(executor+"/"+runtime, func(t *testing.T) {
				entry := map[string]any{
					executor: map[string]any{},
					"repos": []any{
						map[string]any{"repo": "octo-org/private-service", "sensitivity": "confidential"},
					},
				}
				if executor == "agent" {
					entry[executor] = map[string]any{"model": "gpt-5"}
				}
				if runtime != "" {
					entry["runtime"] = runtime
				}
				err := ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
					"on": "workflow_dispatch", "engine": "copilot", "enclaves": []any{entry},
				}, "workflow.md")
				if runtime == "" || runtime == "docker" || runtime == "cloud-hypervisor" {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
				}
			})
		}
	}
}
