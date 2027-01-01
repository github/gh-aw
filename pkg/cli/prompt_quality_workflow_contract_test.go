//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkflowPromptSuccessCriteria(t *testing.T) {
	root, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	for _, tc := range []struct {
		name       string
		invariants []string
	}{
		{"eslint-monster", []string{"Before submitting outputs, check:", "assigned rule", "Claim outcome", "`noop`"}},
		{"changeset", []string{"Before calling `noop` or submitting changes, check:", "appropriate bump type", "`push_to_pull_request_branch`"}},
		{"actions-aw-linter-factory", []string{"Before the terminal safe output, verify:", "qualifying evidence", "regression coverage", "`noop`"}},
		{"daily-assign-issue-to-user", []string{"Before submitting assignments, check:", "oldest first", "at most two issues", "`noop`"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(root, ".github", "workflows", tc.name+".md"))
			require.NoError(t, err)
			parts := strings.SplitN(string(content), "---", 3)
			require.Len(t, parts, 3)
			_, criteria, found := strings.Cut(parts[2], "Success Criteria and Self-Check")
			require.True(t, found)
			criteria, _, _ = strings.Cut(criteria, "\n## ")
			for _, invariant := range tc.invariants {
				assert.Contains(t, criteria, invariant)
			}
		})
	}
}
