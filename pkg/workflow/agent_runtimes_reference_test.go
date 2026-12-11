//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestAgentRuntimesARCExampleCompiles(t *testing.T) {
	pagePath := filepath.Join("..", "..", "docs", "src", "content", "docs", "reference", "agent-runtimes.md")
	page, err := os.ReadFile(pagePath)
	require.NoError(t, err)

	_, section, found := strings.Cut(string(page), "## ARC with Docker-in-Docker\n")
	require.True(t, found)
	_, rest, found := strings.Cut(section, "```aw wrap\n")
	require.True(t, found)
	example, _, found := strings.Cut(rest, "\n```")
	require.True(t, found, "reference example must have a closing fence")

	dir := t.TempDir()
	path := filepath.Join(dir, "arc-runtime.md")
	require.NoError(t, os.WriteFile(path, []byte(example+"\nRun this task on the ARC runner.\n"), 0o600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))

	lock, err := os.ReadFile(filepath.Join(dir, "arc-runtime.lock.yml"))
	require.NoError(t, err)
	var workflow struct {
		Jobs map[string]struct {
			RunsOn string `yaml:"runs-on"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lock, &workflow))
	require.Equal(t, "arc-runner-set", workflow.Jobs["agent"].RunsOn)
}
