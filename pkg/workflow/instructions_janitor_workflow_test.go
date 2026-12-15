//go:build !integration

package workflow

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestInstructionsJanitorPrefixAuditPermission(t *testing.T) {
	source, err := os.ReadFile("../../.github/workflows/instructions-janitor.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(source), "---", 3)
	require.Len(t, parts, 3)
	var frontmatter struct {
		Tools struct {
			Bash []any `yaml:"bash"`
		} `yaml:"tools"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &frontmatter))

	const command = "python3 scripts/check-instruction-prefixes.py .github/aw/*.md"
	require.Contains(t, parts[2], command)
	data := &WorkflowData{EngineConfig: &EngineConfig{ID: "claude"}, Tools: NewTools(map[string]any{"bash": frontmatter.Tools.Bash})}
	engine, err := NewCompiler().getAgenticEngine("claude")
	require.NoError(t, err)
	require.True(t, promptToolAvailable(data, promptToolRequirement{command: command}, engine.GetCapabilities()))
	require.False(t, promptToolAvailable(data, promptToolRequirement{command: "python3 another-script.py"}, engine.GetCapabilities()))

	lock, err := os.ReadFile("../../.github/workflows/instructions-janitor.lock.yml")
	require.NoError(t, err)
	require.Contains(t, string(lock), "Bash(python3 scripts/check-instruction-prefixes.py:*)")
}
