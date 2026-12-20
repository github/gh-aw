//go:build !integration

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunDefaultsGHSuccessReturnsStdoutOnly(t *testing.T) {
	stubDefaultsExecGH(t, func([]string) *exec.Cmd {
		return defaultsStreamsHelperCommand("5\n", "warning: a newer gh release is available\n", 0)
	})
	target := defaultsTarget{scope: defaultsScopeRepo, repoOwner: "github", repoName: "gh-aw"}
	value, err := fetchDefaultsVariable(target, "GH_AW_DEFAULT_MAX_TURNS")
	require.NoError(t, err)
	assert.Equal(t, "5", value, "stderr warnings must not be stored as the variable value")
}

func TestRunDefaultsGHFailureKeepsStderrForClassification(t *testing.T) {
	stubDefaultsExecGH(t, func([]string) *exec.Cmd {
		return defaultsStreamsHelperCommand("", "gh: Not Found (HTTP 404)\n", 1)
	})
	target := defaultsTarget{scope: defaultsScopeRepo, repoOwner: "github", repoName: "gh-aw"}
	value, err := fetchDefaultsVariable(target, "GH_AW_DEFAULT_MAX_TURNS")
	require.NoError(t, err, "an HTTP 404 reported on stderr must still mean the variable is unset")
	assert.Empty(t, value)
}

func defaultsStreamsHelperCommand(stdout, stderr string, exitCode int) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestDefaultsGHStreamsHelperProcess$")
	cmd.Env = append(os.Environ(),
		"GH_AW_DEFAULTS_STREAMS_HELPER=1",
		"GH_AW_DEFAULTS_STREAMS_STDOUT="+stdout,
		"GH_AW_DEFAULTS_STREAMS_STDERR="+stderr,
		"GH_AW_DEFAULTS_STREAMS_EXIT="+strconv.Itoa(exitCode),
	)
	return cmd
}

func TestDefaultsGHStreamsHelperProcess(t *testing.T) {
	if os.Getenv("GH_AW_DEFAULTS_STREAMS_HELPER") != "1" {
		return
	}
	fmt.Fprint(os.Stderr, os.Getenv("GH_AW_DEFAULTS_STREAMS_STDERR"))
	fmt.Fprint(os.Stdout, os.Getenv("GH_AW_DEFAULTS_STREAMS_STDOUT"))
	exitCode, err := strconv.Atoi(os.Getenv("GH_AW_DEFAULTS_STREAMS_EXIT"))
	if err != nil {
		os.Exit(2)
	}
	os.Exit(exitCode)
}
