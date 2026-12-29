//go:build !integration

package sandbox_test

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeDockerImagePullPolicy(t *testing.T) {
	for _, tt := range []struct {
		name string
		raw  any
		want sandbox.DockerImagePullPolicy
		err  string
	}{
		{name: "absent", want: sandbox.DockerImagePullPolicyDefault},
		{name: "empty", raw: "", want: sandbox.DockerImagePullPolicyDefault},
		{name: "always", raw: "always", want: sandbox.DockerImagePullPolicyAlways},
		{name: "never", raw: "never", want: sandbox.DockerImagePullPolicyNever},
		{name: "non-string", raw: true, err: "docker-image-pull-policy must be a string"},
		{name: "unknown", raw: "if-not-present", err: `docker-image-pull-policy must be "always" or "never"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sandbox.DecodeDockerImagePullPolicy(tt.raw)
			if tt.err != "" {
				require.ErrorContains(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestClonePreservesDockerImagePullPolicy(t *testing.T) {
	cfg := sandbox.Config{DockerImagePullPolicy: sandbox.DockerImagePullPolicyNever}
	assert.Equal(t, cfg.DockerImagePullPolicy, cfg.Clone().DockerImagePullPolicy)
}

func TestDecodeShorthandAndBooleanForms(t *testing.T) {
	t.Run("nil returns zero config", func(t *testing.T) {
		cfg, err := sandbox.Decode(nil)
		require.NoError(t, err)
		assert.False(t, cfg.Configured())
	})

	t.Run("string shorthands awf and default", func(t *testing.T) {
		for _, tc := range []struct {
			input string
			want  sandbox.Type
		}{
			{"awf", sandbox.TypeAWF},
			{"default", sandbox.TypeDefault},
		} {
			cfg, err := sandbox.Decode(tc.input)
			require.NoError(t, err)
			assert.True(t, cfg.Configured())
			assert.Equal(t, tc.want, cfg.Type)
		}
	})

	t.Run("top-level boolean forms rejected", func(t *testing.T) {
		for _, val := range []bool{false, true} {
			_, err := sandbox.Decode(val)
			require.ErrorContains(t, err, "sandbox")
			require.ErrorContains(t, err, "sandbox.agent: false")
		}
	})

	t.Run("unsupported string shorthand rejected", func(t *testing.T) {
		_, err := sandbox.Decode("unknown")
		require.ErrorContains(t, err, "unsupported sandbox type")
	})

	t.Run("non-string non-object rejected", func(t *testing.T) {
		_, err := sandbox.Decode(123)
		require.ErrorContains(t, err, "sandbox must be a string or object")
	})

	t.Run("DecodeImport ignores unrelated metadata and extracts agent mounts", func(t *testing.T) {
		assert.False(t, sandbox.DecodeImport(true).Configured())
		assert.False(t, sandbox.DecodeImport("awf").Configured())
		assert.False(t, sandbox.DecodeImport(map[string]any{"agent": false}).Configured())

		got := sandbox.DecodeImport(map[string]any{
			"agent": map[string]any{
				"mounts": []any{"/a:/a:ro", "/b:/b:rw"},
			},
		})
		require.True(t, got.Configured())
		require.NotNil(t, got.Agent)
		assert.Equal(t, []string{"/a:/a:ro", "/b:/b:rw"}, got.Agent.Mounts)
	})
}

func TestDecodeAgentForms(t *testing.T) {
	t.Run("sandbox.agent: false disables agent sandbox", func(t *testing.T) {
		cfg, err := sandbox.Decode(map[string]any{"agent": false})
		require.NoError(t, err)
		require.NotNil(t, cfg.Agent)
		assert.True(t, cfg.Agent.Disabled)
		assert.True(t, cfg.AgentDisabled())
	})

	t.Run("sandbox.agent: true rejected", func(t *testing.T) {
		_, err := sandbox.Decode(map[string]any{"agent": true})
		require.ErrorContains(t, err, "sandbox.agent")
	})

	t.Run("sandbox.agent: null leaves agent unset", func(t *testing.T) {
		cfg, err := sandbox.Decode(map[string]any{"agent": nil})
		require.NoError(t, err)
		assert.Nil(t, cfg.Agent)
	})

	t.Run("sandbox.agent string shorthand", func(t *testing.T) {
		cfg, err := sandbox.Decode(map[string]any{"agent": "awf"})
		require.NoError(t, err)
		require.NotNil(t, cfg.Agent)
		assert.Equal(t, sandbox.TypeAWF, cfg.Agent.Type)
		assert.False(t, cfg.Agent.Disabled)
	})

	t.Run("guest fields must be strings", func(t *testing.T) {
		for _, field := range []string{"rootfs", "sha256", "repo", "signer-workflow"} {
			t.Run(field, func(t *testing.T) {
				guest := map[string]any{
					"rootfs":          "/var/lib/guest/rootfs.ext4",
					"sha256":          strings.Repeat("a", 64),
					"repo":            "octo/images",
					"signer-workflow": "octo/images/.github/workflows/build.yml",
				}
				guest[field] = 1234
				_, err := sandbox.Decode(map[string]any{"agent": map[string]any{"runtime": "cloud-hypervisor", "guest": guest}})
				require.ErrorContains(t, err, "sandbox.agent.guest."+field+" must be a string")
			})
		}
	})

	t.Run("sandbox.agent full object with images, targets, nvx, model-fallback, and mounts", func(t *testing.T) {
		raw := map[string]any{
			"agent": map[string]any{
				"id":                   "awf",
				"version":              "v0.30.1",
				"checksums-sha256":     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				"enclave-debug-public": true,
				"host-github-token":    "${{ secrets.HOST_TOKEN }}",
				"platform":             "ghes",
				"runtime":              "cloud-hypervisor",
				"allow-host-ports":     []any{8080, float64(9090)},
				"command":              "/usr/local/bin/awf",
				"args":                 []any{"--debug"},
				"env":                  map[string]any{"LOG": "debug"},
				"mounts":               []any{"/host/a:/a:ro", "/host/b:/b:rw"},
				"memory":               "8g",
				"model-fallback":       "${{ inputs.fallback }}",
				"token-steering":       false,
				"ca-cert":              " /etc/ssl/ca.pem ",
				"nvx": map[string]any{
					"preview":           true,
					"network-isolation": true,
					"memory-mib":        2048,
				},
				"images": map[string]any{
					"squid":              "  reg.example/squid:v1@sha256:0000  ",
					"api-proxy":          "reg.example/api:v1@sha256:1111",
					"cli-proxy":          "reg.example/cli:v1@sha256:2222",
					"build-tools":        "reg.example/bt:v1@sha256:3333",
					"doh-proxy":          "reg.example/doh:v1@sha256:4444",
					"enclave-script":     "reg.example/es:v1@sha256:5555",
					"enclave-agent":      "reg.example/ea:v1@sha256:6666",
					"enclave-mcp-server": "reg.example/em:v1@sha256:7777",
					"dind-staging":       "reg.example/ds:v1@sha256:8888",
				},
				"targets": map[string]any{
					"copilot": map[string]any{
						"auth-header":       "api-key",
						"auth-scheme":       "Bearer",
						"extra-headers":     map[string]any{"x-title": "test"},
						"extra-body-fields": map[string]any{"user": "bot"},
						"session-id":        "sess-1",
					},
				},
			},
			"mcp": map[string]any{
				"container":              "ghcr.io/github/gh-aw-mcpg",
				"version":                "v0.5.0",
				"entrypoint":             "/bin/mcpg",
				"args":                   []any{"--verbose"},
				"entrypoint-args":        []any{"--listen", "0.0.0.0:8080"},
				"env":                    map[string]any{"API_TOKEN": "secret"},
				"port":                   float64(9090),
				"agent-id":               "agent-1",
				"domain":                 "localhost",
				"mounts":                 []any{"/opt:/opt:ro"},
				"payload-dir":            "/tmp/payloads",
				"payload-path-prefix":    "/workspace/payloads",
				"payload-size-threshold": float64(65536),
				"trusted-bots":           []any{"github-actions[bot]"},
				"keepalive-interval":     300,
			},
		}

		cfg, err := sandbox.Decode(raw)
		require.NoError(t, err)
		require.NotNil(t, cfg.Agent)
		require.NotNil(t, cfg.MCP)

		assert.Equal(t, "awf", cfg.Agent.ID)
		assert.Equal(t, "v0.30.1", cfg.Agent.Version)
		assert.Equal(t, "ghes", cfg.Agent.Platform)
		assert.Equal(t, sandbox.AgentRuntimeCloudHypervisor, cfg.Agent.Runtime)
		assert.Equal(t, []int{8080, 9090}, cfg.Agent.AllowHostPorts)
		assert.Equal(t, []string{"/host/a:/a:ro", "/host/b:/b:rw"}, cfg.Agent.Mounts)
		assert.Equal(t, "8g", cfg.Agent.Memory)
		require.NotNil(t, cfg.Agent.ModelFallback)
		assert.Equal(t, "${{ inputs.fallback }}", *cfg.Agent.ModelFallback)
		require.NotNil(t, cfg.Agent.TokenSteering)
		assert.False(t, *cfg.Agent.TokenSteering)
		require.NotNil(t, cfg.Agent.EnclaveDebugPublic)
		assert.True(t, *cfg.Agent.EnclaveDebugPublic)
		assert.Equal(t, "/etc/ssl/ca.pem", cfg.Agent.CACert)
		require.NotNil(t, cfg.Agent.NVX)
		assert.True(t, cfg.Agent.NVX.PreviewEnabled)
		assert.Equal(t, 2048, cfg.Agent.NVX.MemoryMiB)
		assert.Equal(t, "reg.example/squid:v1@sha256:0000", cfg.Agent.Images["squid"])
		assert.Equal(t, "reg.example/api:v1@sha256:1111", cfg.Agent.Images["apiProxy"])
		assert.Equal(t, "reg.example/cli:v1@sha256:2222", cfg.Agent.Images["cliProxy"])
		assert.Equal(t, "reg.example/bt:v1@sha256:3333", cfg.Agent.Images["buildTools"])
		assert.Equal(t, "reg.example/doh:v1@sha256:4444", cfg.Agent.Images["dohProxy"])
		assert.Equal(t, "reg.example/es:v1@sha256:5555", cfg.Agent.Images["enclaveScript"])
		assert.Equal(t, "reg.example/ea:v1@sha256:6666", cfg.Agent.Images["enclaveAgent"])
		assert.Equal(t, "reg.example/em:v1@sha256:7777", cfg.Agent.Images["enclaveMcpServer"])
		assert.Equal(t, "reg.example/ds:v1@sha256:8888", cfg.Agent.Images["dindStaging"])
		require.Contains(t, cfg.Agent.Targets, "copilot")
		assert.Equal(t, "api-key", cfg.Agent.Targets["copilot"].AuthHeader)
		assert.Equal(t, "Bearer", cfg.Agent.Targets["copilot"].AuthScheme)
		assert.Equal(t, map[string]string{"x-title": "test"}, cfg.Agent.Targets["copilot"].ExtraHeaders)
		assert.Equal(t, map[string]string{"user": "bot"}, cfg.Agent.Targets["copilot"].ExtraBodyFields)
		assert.Equal(t, "sess-1", cfg.Agent.Targets["copilot"].SessionId)

		assert.Equal(t, "ghcr.io/github/gh-aw-mcpg", cfg.MCP.Container)
		assert.Equal(t, "v0.5.0", cfg.MCP.Version)
		assert.Equal(t, "/bin/mcpg", cfg.MCP.Entrypoint)
		assert.Equal(t, []string{"--verbose"}, cfg.MCP.Args)
		assert.Equal(t, []string{"--listen", "0.0.0.0:8080"}, cfg.MCP.EntrypointArgs)
		assert.Equal(t, map[string]string{"API_TOKEN": "secret"}, cfg.MCP.Env)
		assert.Equal(t, 9090, cfg.MCP.Port)
		assert.Equal(t, "agent-1", cfg.MCP.AgentID)
		assert.Equal(t, "localhost", cfg.MCP.Domain)
		assert.Equal(t, []string{"/opt:/opt:ro"}, cfg.MCP.Mounts)
		assert.Equal(t, "/tmp/payloads", cfg.MCP.PayloadDir)
		assert.Equal(t, "/workspace/payloads", cfg.MCP.PayloadPathPrefix)
		assert.Equal(t, 65536, cfg.MCP.PayloadSizeThreshold)
		assert.Equal(t, []string{"github-actions[bot]"}, cfg.MCP.TrustedBots)
		assert.Equal(t, 300, cfg.MCP.KeepaliveInterval)
	})

	t.Run("sandbox.mcp false and camelCase payload/keepalive keys", func(t *testing.T) {
		cfg, err := sandbox.Decode(map[string]any{"mcp": false})
		require.NoError(t, err)
		assert.Nil(t, cfg.MCP)

		cfg, err = sandbox.Decode(map[string]any{
			"mcp": map[string]any{
				"payloadDir":           "/camel/payloads",
				"payloadPathPrefix":    "/camel/prefix",
				"payloadSizeThreshold": 1234,
				"keepaliveInterval":    0,
				"keepalive-interval":   600, // ignored because keepaliveInterval existed
				"trustedBots":          []any{"ignored[bot]"},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, cfg.MCP)
		assert.Equal(t, "/camel/payloads", cfg.MCP.PayloadDir)
		assert.Equal(t, "/camel/prefix", cfg.MCP.PayloadPathPrefix)
		assert.Equal(t, 1234, cfg.MCP.PayloadSizeThreshold)
		assert.Equal(t, 0, cfg.MCP.KeepaliveInterval)
		assert.Nil(t, cfg.MCP.TrustedBots)
	})

	t.Run("legacy object format with type and config", func(t *testing.T) {
		cfg, err := sandbox.Decode(map[string]any{
			"type": "srt",
			"config": map[string]any{
				"filesystem": map[string]any{
					"allow-write": []any{"/tmp/out"},
				},
			},
		})
		require.NoError(t, err)
		assert.Equal(t, sandbox.Type("srt"), cfg.Type)
		require.NotNil(t, cfg.Config)
		require.NotNil(t, cfg.Config.Filesystem)
		assert.Equal(t, []string{"/tmp/out"}, cfg.Config.Filesystem.AllowWrite)
	})
}

func TestResolveMergesImportedMountsWithPrecedence(t *testing.T) {
	t.Run("no imports preserves unconfigured main", func(t *testing.T) {
		got := sandbox.Resolve(sandbox.Config{}, nil)
		assert.False(t, got.Configured())
	})

	t.Run("unions and deduplicates mounts across imports ahead of main without mutating inputs", func(t *testing.T) {
		mainCfg := sandbox.Config{
			Agent: &sandbox.AgentConfig{
				ID:     "awf",
				Mounts: []string{"/main:/main:ro", "/shared:/shared:ro"},
			},
		}
		imp1 := sandbox.Config{
			Agent: &sandbox.AgentConfig{
				Mounts: []string{"", "/shared:/shared:ro", "/imp1:/imp1:ro"},
			},
		}
		imp2 := sandbox.Config{
			Agent: &sandbox.AgentConfig{
				Mounts: []string{"/imp1:/imp1:ro", "/imp2:/imp2:rw"},
			},
		}

		got := sandbox.Resolve(mainCfg, []sandbox.Config{imp1, imp2})
		require.NotNil(t, got.Agent)
		assert.Equal(t, []string{
			"/shared:/shared:ro",
			"/imp1:/imp1:ro",
			"/imp2:/imp2:rw",
			"/main:/main:ro",
		}, got.Agent.Mounts)
		// Main input slice must remain untouched.
		assert.Equal(t, []string{"/main:/main:ro", "/shared:/shared:ro"}, mainCfg.Agent.Mounts)
	})

	t.Run("creates agent config when main is unconfigured and imports provide mounts", func(t *testing.T) {
		got := sandbox.Resolve(sandbox.Config{}, []sandbox.Config{
			{Agent: &sandbox.AgentConfig{Mounts: []string{"/tool:/tool:ro"}}},
		})
		require.NotNil(t, got.Agent)
		assert.Equal(t, []string{"/tool:/tool:ro"}, got.Agent.Mounts)
	})

	t.Run("does not apply imported mounts when main disables agent sandbox", func(t *testing.T) {
		mainCfg := sandbox.Config{Agent: &sandbox.AgentConfig{Disabled: true}}
		got := sandbox.Resolve(mainCfg, []sandbox.Config{
			{Agent: &sandbox.AgentConfig{Mounts: []string{"/tool:/tool:ro"}}},
		})
		require.NotNil(t, got.Agent)
		assert.True(t, got.Agent.Disabled)
		assert.Empty(t, got.Agent.Mounts)
	})
}

func TestWithDefaultsAndImmutableWritePaths(t *testing.T) {
	t.Run("unconfigured defaults to AWF", func(t *testing.T) {
		got := (sandbox.Config{}).WithDefaults("copilot")
		require.NotNil(t, got.Agent)
		assert.Equal(t, sandbox.TypeAWF, got.Agent.Type)
	})

	t.Run("migrates SRT to AWF", func(t *testing.T) {
		got := (sandbox.Config{
			Type:  "sandbox-runtime",
			Agent: &sandbox.AgentConfig{ID: "srt", Type: "sandbox-runtime"},
		}).WithDefaults("copilot")
		assert.Equal(t, sandbox.TypeAWF, got.Type)
		assert.Equal(t, "awf", got.Agent.ID)
		assert.Equal(t, sandbox.TypeAWF, got.Agent.Type)
	})

	t.Run("preserves disabled agent", func(t *testing.T) {
		got := (sandbox.Config{Agent: &sandbox.AgentConfig{Disabled: true}}).WithDefaults("copilot")
		require.NotNil(t, got.Agent)
		assert.True(t, got.Agent.Disabled)
		assert.Empty(t, got.Agent.Type)
	})

	t.Run("cloud-hypervisor seeds engine write paths and immutable WithAllowWritePaths does not mutate original", func(t *testing.T) {
		base := (sandbox.Config{
			Agent: &sandbox.AgentConfig{
				ID:      "awf",
				Runtime: sandbox.AgentRuntimeCloudHypervisor,
			},
		}).WithDefaults(string(constants.CopilotEngine))

		require.NotNil(t, base.Agent.Config)
		require.NotNil(t, base.Agent.Config.Filesystem)
		assert.Equal(t, []string{
			sandbox.DefaultAgentWorkspaceWritePath,
			sandbox.DefaultAgentLogsWritePath,
			sandbox.CloudHypervisorWorkspaceWritePath,
			sandbox.CloudHypervisorAWFHomeWritePath,
		}, base.Agent.Config.Filesystem.AllowWrite)

		extended := base.WithAllowWritePaths("/tmp/gh-aw/cache-memory", sandbox.DefaultAgentWorkspaceWritePath)
		assert.Equal(t, []string{
			sandbox.DefaultAgentWorkspaceWritePath,
			sandbox.DefaultAgentLogsWritePath,
			sandbox.CloudHypervisorWorkspaceWritePath,
			sandbox.CloudHypervisorAWFHomeWritePath,
			"/tmp/gh-aw/cache-memory",
		}, extended.Agent.Config.Filesystem.AllowWrite)
		assert.Len(t, base.Agent.Config.Filesystem.AllowWrite, 4, "WithAllowWritePaths must not mutate original config")
	})

	t.Run("WithAllowWritePaths is a no-op on docker runtime", func(t *testing.T) {
		base := (sandbox.Config{
			Agent: &sandbox.AgentConfig{ID: "awf", Runtime: sandbox.AgentRuntimeDocker},
		}).WithDefaults("claude")
		extended := base.WithAllowWritePaths("/tmp/gh-aw/cache-memory")
		assert.Nil(t, extended.Agent.Config)
	})

	t.Run("WithAgentMounts appends unique mounts without mutating original", func(t *testing.T) {
		base := sandbox.Config{
			Agent: &sandbox.AgentConfig{
				Type:   sandbox.TypeAWF,
				Mounts: []string{"/a:/a:ro"},
			},
		}
		extended := base.WithAgentMounts("/b:/b:rw", "/a:/a:ro", "", "/c:/c:ro")
		assert.Equal(t, []string{"/a:/a:ro", "/b:/b:rw", "/c:/c:ro"}, extended.Agent.Mounts)
		assert.Equal(t, []string{"/a:/a:ro"}, base.Agent.Mounts, "WithAgentMounts must not mutate original config")

		fromZero := (sandbox.Config{}).WithAgentMounts("/x:/x:ro")
		require.NotNil(t, fromZero.Agent)
		assert.Equal(t, []string{"/x:/x:ro"}, fromZero.Agent.Mounts)
	})

	t.Run("WithMCPDefaults populates missing defaults and extra mounts without mutating original", func(t *testing.T) {
		base := sandbox.Config{
			MCP: &sandbox.MCPConfig{
				Version: "v1.2.3",
				Mounts:  []string{"/custom:/custom:ro"},
			},
		}
		defaults := sandbox.MCPConfig{
			Container:  "ghcr.io/github/gh-aw-mcpg",
			Version:    "v0.0.1",
			Port:       8080,
			Mounts:     []string{"/opt:/opt:ro"},
			PayloadDir: "/tmp/gh-aw/mcp-payloads",
		}
		extended := base.WithMCPDefaults(defaults, "/safe:/safe:rw", "/custom:/custom:ro")
		require.NotNil(t, extended.MCP)
		assert.Equal(t, "ghcr.io/github/gh-aw-mcpg", extended.MCP.Container)
		assert.Equal(t, "v1.2.3", extended.MCP.Version, "existing version must be preserved")
		assert.Equal(t, 8080, extended.MCP.Port)
		assert.Equal(t, "/tmp/gh-aw/mcp-payloads", extended.MCP.PayloadDir)
		assert.Equal(t, []string{"/custom:/custom:ro", "/safe:/safe:rw"}, extended.MCP.Mounts)
		assert.Empty(t, base.MCP.Container, "WithMCPDefaults must not mutate original config")
		assert.Equal(t, []string{"/custom:/custom:ro"}, base.MCP.Mounts, "WithMCPDefaults must not mutate original mounts")

		seeded := (sandbox.Config{}).WithMCPDefaults(defaults)
		require.NotNil(t, seeded.MCP)
		assert.Equal(t, []string{"/opt:/opt:ro"}, seeded.MCP.Mounts)
		seeded.MCP.Mounts[0] = "/mutated:/mutated:ro"
		assert.Equal(t, []string{"/opt:/opt:ro"}, defaults.Mounts, "WithMCPDefaults must clone default mounts")
	})
}

func TestValidationAndStrictModeRules(t *testing.T) {
	t.Run("mount syntax errors implement validationerror.ValidationError", func(t *testing.T) {
		for _, tc := range []struct {
			mount   string
			wantErr string
		}{
			{"/host:/dest", "3 colon-separated parts"},
			{"/host:/dest:xyz", "mode must be 'ro' (read-only) or 'rw' (read-write)"},
			{":/dest:ro", "source path cannot be empty"},
			{"/host::ro", "destination path cannot be empty"},
		} {
			err := (sandbox.Config{
				Agent: &sandbox.AgentConfig{Mounts: []string{tc.mount}},
			}).Validate()
			require.ErrorContains(t, err, tc.wantErr)
			var ve validationerror.ValidationError
			require.ErrorAs(t, err, &ve, "expected validationerror.ValidationError for %q", tc.mount)
		}
	})

	t.Run("memory, allow-host-ports, runtime, deprecated config, and mcp validation errors", func(t *testing.T) {
		cases := []struct {
			name    string
			cfg     sandbox.Config
			wantErr string
		}{
			{
				name:    "invalid memory limit",
				cfg:     sandbox.Config{Agent: &sandbox.AgentConfig{Memory: "08g"}},
				wantErr: "without leading zeros",
			},
			{
				name:    "out-of-range allow-host-ports",
				cfg:     sandbox.Config{Agent: &sandbox.AgentConfig{Runtime: sandbox.AgentRuntimeDockerSudoIptables, AllowHostPorts: []int{0}}},
				wantErr: "out of range",
			},
			{
				name:    "dangerous allow-host-ports",
				cfg:     sandbox.Config{Agent: &sandbox.AgentConfig{Runtime: sandbox.AgentRuntimeDockerSudoIptables, AllowHostPorts: []int{5432}}},
				wantErr: "PostgreSQL",
			},
			{
				name:    "allow-host-ports requires docker-sudo-iptables",
				cfg:     sandbox.Config{Agent: &sandbox.AgentConfig{AllowHostPorts: []int{9000}}},
				wantErr: string(sandbox.AgentRuntimeDockerSudoIptables),
			},
			{
				name:    "unsupported runtime",
				cfg:     sandbox.Config{Agent: &sandbox.AgentConfig{Runtime: "unknown"}},
				wantErr: "unsupported sandbox runtime",
			},
			{
				name:    "deprecated sandbox.config",
				cfg:     sandbox.Config{Config: &sandbox.RuntimeConfig{}},
				wantErr: "custom sandbox config is deprecated",
			},
			{
				name:    "mcp port out of range",
				cfg:     sandbox.Config{MCP: &sandbox.MCPConfig{Port: 70000}},
				wantErr: "sandbox.mcp.port",
			},
			{
				name:    "mcp env reserved prefix",
				cfg:     sandbox.Config{MCP: &sandbox.MCPConfig{Env: map[string]string{"GH_AW_MCP_GATEWAY_ENV_0": "x"}}},
				wantErr: "reserved for internal transport",
			},
			{
				name:    "mcp env invalid identifier",
				cfg:     sandbox.Config{MCP: &sandbox.MCPConfig{Env: map[string]string{"BAD-NAME": "x"}}},
				wantErr: "sandbox.mcp.env.BAD-NAME",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.cfg.Validate()
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("strict mode rejects disabled agent and internal customization fields", func(t *testing.T) {
		require.ErrorContains(t, (sandbox.Config{
			Agent: &sandbox.AgentConfig{Disabled: true},
		}).ValidateStrict(), "sandbox.agent: false")

		// ValidateStrictCustomization alone allows disabled agent (handled separately by ValidateStrictDisabled).
		require.NoError(t, (sandbox.Config{
			Agent: &sandbox.AgentConfig{Disabled: true},
		}).ValidateStrictCustomization())

		for _, tc := range []struct {
			name    string
			cfg     sandbox.Config
			wantErr string
		}{
			{"agent command", sandbox.Config{Agent: &sandbox.AgentConfig{Command: "/bin/awf"}}, "sandbox.agent.command"},
			{"agent args", sandbox.Config{Agent: &sandbox.AgentConfig{Args: []string{"--debug"}}}, "sandbox.agent.args"},
			{"agent env", sandbox.Config{Agent: &sandbox.AgentConfig{Env: map[string]string{"A": "1"}}}, "sandbox.agent.env"},
			{"mcp container", sandbox.Config{MCP: &sandbox.MCPConfig{Container: "ghcr.io/x/y"}}, "sandbox.mcp.container"},
			{"mcp version", sandbox.Config{MCP: &sandbox.MCPConfig{Version: "v1.0.0"}}, "sandbox.mcp.version"},
			{"mcp entrypoint", sandbox.Config{MCP: &sandbox.MCPConfig{Entrypoint: "/bin/sh"}}, "sandbox.mcp.entrypoint"},
			{"mcp args", sandbox.Config{MCP: &sandbox.MCPConfig{Args: []string{"--rm"}}}, "sandbox.mcp.args"},
			{"mcp entrypoint-args", sandbox.Config{MCP: &sandbox.MCPConfig{EntrypointArgs: []string{"-c"}}}, "sandbox.mcp.entrypoint-args"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.cfg.ValidateStrict()
				require.ErrorContains(t, err, tc.wantErr)
			})
		}

		// Bare agent defaults to AWF in strict mode without mutating original.
		bare := sandbox.Config{Agent: &sandbox.AgentConfig{Version: "v0.30.0"}}
		defaulted := bare.WithStrictAgentDefault()
		assert.Equal(t, sandbox.TypeAWF, defaulted.Agent.Type)
		assert.Empty(t, bare.Agent.Type)
	})
}
