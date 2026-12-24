//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDockerEnclaveSetupPreservesLegacyConfig(t *testing.T) {
	for _, version := range []string{"v0.28.14", "v0.28.20"} {
		t.Run(version, func(t *testing.T) {
			data := enclaveWorkflowData(false, true, 0, 180)
			data.Sandbox.Agent.Version = version
			data.Network.Firewall.Version = version
			require.NoError(t, validateDefaultDockerEnclaveImagePins(workflowEngineSettings(data)))
			config, err := BuildAWFConfigJSON(AWFCommandConfig{Run: NewMainEngineRun(data), EngineName: "copilot"})
			require.NoError(t, err)
			require.NotContains(t, config, `"enclaveDebugPublic"`)
			steps := stepsToString(generateAWFInstallationStepForWorkflow(version, NewMainEngineRun(data)).actions())
			require.NotContains(t, steps, "Docker enclave storage helper")
			require.Contains(t, steps, "--rootless")
		})
	}
}
