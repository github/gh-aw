//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPRDescriptionCavemanWorkflowSubAgentModelContract(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	workflowPath := filepath.Join(repoRoot, ".github", "workflows", "pr-description-caveman.md")
	content, err := os.ReadFile(workflowPath)
	require.NoError(t, err, "Should read pr-description-caveman workflow")

	text := string(content)
	assert.Contains(t, text, "## agent: `chunk-analyzer`", "Workflow should define the chunk-analyzer sub-agent")
	// Pi resolves sub-agent size aliases through GH_AW_PI_MODEL_ALIASES, so the
	// chunk analyzer uses the portable 'small' alias instead of a pinned model.
	assert.Contains(t, text, "id: pi", "Workflow should run on the Pi engine, which resolves sub-agent model aliases")
	assert.Contains(t, text, "model: small", "chunk-analyzer sub-agent should use the 'small' size alias")
	assert.NotContains(t, text, "model: claude-haiku-4.5", "chunk-analyzer sub-agent should not pin a specific model")
}
