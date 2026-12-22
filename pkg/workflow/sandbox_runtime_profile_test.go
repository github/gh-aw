//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSandboxRuntimeProfiles verifies that every supported runtime resolves to exactly
// one profile and that the omitted runtime keeps the secure Docker default.
func TestSandboxRuntimeProfiles(t *testing.T) {
	t.Run("omitted runtime resolves to the docker profile", func(t *testing.T) {
		profile := resolveSandboxRuntimeProfile(&AgentSandboxConfig{ID: "awf"})

		assert.Equal(t, AgentRuntimeDocker, profile.Runtime)
		assert.True(t, profile.NetworkIsolation, "default profile must keep network isolation")
		assert.True(t, profile.Rootless, "default profile must run AWF rootless")
		assert.False(t, profile.LegacySecurity, "default profile must not enable legacy security")
		assert.False(t, profile.SupportsHostAccess, "default profile must not allow host access")
	})

	t.Run("every supported runtime has a profile", func(t *testing.T) {
		profileNames := make([]string, 0, len(sandboxRuntimeProfiles))
		for runtime := range sandboxRuntimeProfiles {
			profileNames = append(profileNames, string(runtime))
		}
		require.ElementsMatch(t, sandbox.SupportedRuntimeNames(), profileNames)

		for _, name := range sandbox.SupportedRuntimeNames() {
			runtime := AgentRuntime(name)
			profile := resolveSandboxRuntimeProfile(&AgentSandboxConfig{Runtime: runtime})
			assert.Equal(t, runtime, profile.Runtime, "runtime %q must resolve to its own profile", runtime)
			assert.True(t, profile.NetworkIsolation, "runtime %q must keep network isolation", runtime)
			assert.NotEmpty(t, profile.AWFCommand, "runtime %q must define an AWF command", runtime)
		}
	})

	t.Run("only docker-sudo-iptables is privileged with host access", func(t *testing.T) {
		profile := resolveSandboxRuntimeProfile(&AgentSandboxConfig{Runtime: AgentRuntimeDockerSudoIptables})

		assert.True(t, profile.LegacySecurity)
		assert.True(t, profile.SupportsHostAccess)
		assert.False(t, profile.Rootless)

		for runtime, other := range sandboxRuntimeProfiles {
			if runtime == AgentRuntimeDockerSudoIptables {
				continue
			}
			assert.False(t, other.LegacySecurity, "runtime %q must not use legacy security", runtime)
			assert.False(t, other.SupportsHostAccess, "runtime %q must not allow host access", runtime)
		}
	})

}

func TestSandboxRuntimeNetworking(t *testing.T) {
	for _, tt := range []struct {
		name                 string
		agent                *AgentSandboxConfig
		isolated, standalone bool
	}{
		{"absent", nil, false, false},
		{"disabled", &AgentSandboxConfig{Disabled: true, Runtime: AgentRuntimeNVX}, false, false},
		{"default", &AgentSandboxConfig{}, true, false},
		{"legacy", &AgentSandboxConfig{Runtime: AgentRuntimeDockerSudoIptables}, false, false},
		{"cloud", &AgentSandboxConfig{Runtime: AgentRuntimeCloudHypervisor}, true, false},
		{"nvx", &AgentSandboxConfig{Runtime: AgentRuntimeNVX}, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			profile := activeSandboxProfile(tt.agent)
			assert.Equal(t, tt.isolated, profile.isolatedAgent())
			assert.Equal(t, tt.isolated, profile.isolateSidecars(runPhaseAgent))
			assert.Equal(t, tt.standalone, profile.isolateSidecars(runPhaseDetection))
			assert.Equal(t, tt.standalone, profile.isolateSidecars(runPhaseEvals))
		})
	}
}

func TestValidateSandboxRuntimeProfile(t *testing.T) {
	newWorkflowData := func(agent *AgentSandboxConfig) *WorkflowData {
		return &WorkflowData{
			Tools:   NewTools(map[string]any{"github": map[string]any{"mode": "remote"}}),
			Sandbox: SandboxConfig{Agent: agent},
		}
	}

	t.Run("unsupported runtime fails compilation", func(t *testing.T) {
		err := validateSandboxConfig(newWorkflowData(&AgentSandboxConfig{ID: "awf", Runtime: AgentRuntime("podman")}))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported sandbox runtime")
		assert.Contains(t, err.Error(), string(AgentRuntimeDockerSudoIptables))
	})

	t.Run("services with published ports require docker-sudo-iptables", func(t *testing.T) {
		workflowData := newWorkflowData(&AgentSandboxConfig{ID: "awf"})
		workflowData.ServicePortExpressions = `POSTGRES_PORT: ${{ job.services.postgres.ports['5432'] }}`

		err := validateSandboxConfig(workflowData)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "services")
		assert.Contains(t, err.Error(), string(AgentRuntimeDockerSudoIptables))
	})

	t.Run("services with published ports are allowed with docker-sudo-iptables", func(t *testing.T) {
		workflowData := newWorkflowData(&AgentSandboxConfig{ID: "awf", Runtime: AgentRuntimeDockerSudoIptables})
		workflowData.ServicePortExpressions = `POSTGRES_PORT: ${{ job.services.postgres.ports['5432'] }}`

		assert.NoError(t, validateSandboxConfig(workflowData))
	})
}
