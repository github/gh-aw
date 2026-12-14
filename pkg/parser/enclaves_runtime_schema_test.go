package parser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServerEnclaveSchema(t *testing.T) {
	server := map[string]any{
		"image": "ghcr.io/example/api@sha256:" + strings.Repeat("b", 64),
		"port":  3000, "healthcheck": "/", "sensitivity": "trusted",
	}
	entry := map[string]any{"server": server, "timeout": 4740}
	validate := func(entries ...any) error {
		return ValidateMainWorkflowFrontmatterWithSchemaAndLocation(map[string]any{
			"on": "workflow_dispatch", "enclaves": entries,
		}, "workflow.md")
	}
	require.NoError(t, validate(entry))
	delete(server, "sensitivity")
	require.Error(t, validate(entry))
	server["sensitivity"] = "trusted"
	require.Error(t, validate(entry, entry))
	require.Error(t, validate(entry, map[string]any{"script": map[string]any{}, "repos": []any{map[string]any{"repo": "org/repo", "sensitivity": "public"}}}))
	for key, value := range map[string]any{
		"image": "ghcr.io/example/api:latest", "port": 65536, "healthcheck": "//other",
		"runtime": "sbx", "readiness_timeout": 301, "sensitivity": "unknown",
		"writable_paths": []any{"/etc/config"}, "limits": map[string]any{"max_requests": 0},
		"env": map[string]any{}, "receipts": nil,
	} {
		original, ok := server[key]
		server[key] = value
		require.Error(t, validate(entry), key)
		if ok {
			server[key] = original
		} else {
			delete(server, key)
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
