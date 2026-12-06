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
		If  string            `yaml:"if"`
		Env map[string]string `yaml:"env"`
		Run string            `yaml:"run"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(strings.Join(step, "\n")), &parsed))
	require.Len(t, parsed, 1)
	require.Equal(t, "always()", parsed[0].If)
	firstCommand, _, _ := strings.Cut(parsed[0].Run, "\n")
	require.Equal(t, "export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", firstCommand)
	eventDirInit := "mkdir \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\""
	require.Contains(t, parsed[0].Run, eventDirInit)
	require.Less(t, strings.Index(parsed[0].Run, eventDirInit), strings.Index(parsed[0].Run, "--sandboxed-run"))
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		require.Contains(t, parsed[0].Env, name)
		require.Empty(t, parsed[0].Env[name])
	}
}
