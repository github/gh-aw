//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestSandboxedRunInstallerClearsShellStartupEnvironment(t *testing.T) {
	step := generateSandboxedRunAWFInstallationStep("", nil)
	var parsed []struct {
		Env map[string]string `yaml:"env"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(step, "\n")), &parsed))
	require.Len(t, parsed, 1)
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		require.Contains(t, parsed[0].Env, name)
		require.Empty(t, parsed[0].Env[name])
	}
}
