//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestSafeOutputsHandlerConfigContract(t *testing.T) {
	compiled := compileWorkflowAndReadLock(t, `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  report-incomplete: false
  create-issue:
    max: 3
    title-prefix: "[triage]"
    labels: [bug, triage]
  add-comment:
    github-app:
      app-id: ${{ vars.COMMENT_APP_ID }}
      private-key: ${{ secrets.COMMENT_APP_PRIVATE_KEY }}
  dismiss-review:
    staged: true
    max: 2
  mentions:
    allowed-collaborators: false
    allowed: [octocat]
---
Triage incoming reports.
`)
	env := stepEnv(t, lockJobs(t, compiled)["safe_outputs"], "process_safe_outputs")
	const key = "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"
	payload, ok := env[key].(string)
	require.True(t, ok, "expected %s to be a string", key)
	require.NotEmpty(t, payload)
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "safe_outputs_handler_contract.cjs"))
	cmd.Env = []string{key + "=" + payload}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
