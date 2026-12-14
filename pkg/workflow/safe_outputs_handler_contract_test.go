//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/goccy/go-yaml"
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
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string
				Env map[string]string
			}
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(compiled), &workflow))
	var env map[string]string
	for _, step := range workflow.Jobs["safe_outputs"].Steps {
		if step.ID == "process_safe_outputs" {
			env = step.Env
		}
	}
	const key = "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"
	require.NotEmpty(t, env[key], "missing handler config on process_safe_outputs")
	cmd := nodejstest.Command(t, nodejstest.Fixture(t, "safe_outputs_handler_contract.cjs"))
	cmd.Env = []string{key + "=" + env[key]}
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}
