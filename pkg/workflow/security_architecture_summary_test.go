//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSecurityArchitectureSummaryImplementationPaths(t *testing.T) {
	specPath := findRepoFile(t, filepath.Join("specs", "security-architecture-spec-summary.md"))
	content, err := os.ReadFile(specPath)
	require.NoError(t, err)

	_, section, found := strings.Cut(string(content), "### Implementation Files\n")
	require.True(t, found, "implementation files section must exist")
	section, _, found = strings.Cut(section, "\n### ")
	require.True(t, found, "implementation files section must have an ending heading")

	pathPattern := regexp.MustCompile("`([^`]+)`")
	count := 0
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		paths := pathPattern.FindAllStringSubmatch(line, -1)
		require.NotEmpty(t, paths, "implementation entry must contain a path: %s", line)
		for _, match := range paths {
			count++
			path := filepath.Join(filepath.Dir(filepath.Dir(specPath)), filepath.FromSlash(match[1]))
			info, err := os.Stat(path)
			require.NoError(t, err, "implementation path %s", match[1])
			require.False(t, info.IsDir(), "implementation path %s must be a file", match[1])
		}
	}
	require.Positive(t, count, "implementation files section must list paths")
}
