//go:build !integration

package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestStaticAnalysisDuplicateSearchIntegrity(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile("../../.github/workflows/static-analysis-report.md")
	require.NoError(t, err)
	parts := strings.SplitN(string(content), "---", 3)
	require.Len(t, parts, 3)

	var config struct {
		Tools struct {
			GitHub struct {
				MinIntegrity string   `yaml:"min-integrity"`
				TrustedUsers []string `yaml:"trusted-users"`
			} `yaml:"github"`
		} `yaml:"tools"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(parts[1]), &config))
	require.Equal(t, "approved", config.Tools.GitHub.MinIntegrity)
	require.Equal(t, []string{"github-actions[bot]"}, config.Tools.GitHub.TrustedUsers)
	require.Contains(t, parts[2], "If the search cannot establish whether a duplicate exists, do not create an issue.")
}
