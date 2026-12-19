//go:build !integration

package workflow

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepoMemoryTemplate_DoesNotContainMarkdownHeader(t *testing.T) {
	data, err := os.ReadFile("../../actions/setup/md/repo_memory_prompt.md")
	require.NoError(t, err, "should read repo memory template file")

	templateContent := string(data)
	assert.NotContains(t, templateContent, "## Repo Memory Available", "template should not include a markdown header in <repo-memory> section")
}

func TestRepoMemoryTemplate_SingleDefaultPushGuidance(t *testing.T) {
	section := buildRepoMemoryPromptSection(&RepoMemoryConfig{
		Memories: []RepoMemoryEntry{{ID: "default", BranchName: "memory/cli-performance"}},
	})
	require.NotNil(t, section)
	require.True(t, section.IsFile)
	require.Equal(t, repoMemoryPromptFile, section.Content)

	data, err := os.ReadFile("../../actions/setup/md/" + section.Content)
	require.NoError(t, err)
	rendered := string(data)
	for key, value := range section.EnvVars {
		rendered = strings.ReplaceAll(rendered, "__"+key+"__", value)
	}

	assert.Contains(t, rendered, "`/tmp/gh-aw/repo-memory/default/`")
	assert.Contains(t, rendered, "`memory/cli-performance`")
	assert.Contains(t, rendered, "If `push_repo_memory` is exposed, call it with no arguments to validate size before finishing (the memory ID is `default`, the directory name above; never the branch-name suffix).")
	assert.NotContains(t, rendered, "__GH_AW_")
}
