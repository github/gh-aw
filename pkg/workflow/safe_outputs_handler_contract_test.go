//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/require"
)

func TestDispatchWorkflowRefInputContract(t *testing.T) {
	dir := filepath.Join(t.TempDir(), constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(dir, 0755))
	worker := filepath.Join(dir, "worker.md")
	require.NoError(t, os.WriteFile(worker, []byte(`---
on:
  workflow_dispatch:
    inputs:
      ref:
        description: Release identifier
        type: string
        required: true
      dispatch_ref:
        description: Worker data
        type: string
        required: true
      DISPATCH_REF_2:
        description: More worker data
        type: string
---
Process the release.
`), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(worker))

	legacy := filepath.Join(dir, "legacy.md")
	require.NoError(t, os.WriteFile(legacy, []byte("---\non:\n  workflow_dispatch:\n    inputs:\n      message:\n        type: string\n---\nProcess the message.\n"), 0644))
	require.NoError(t, NewCompiler().CompileWorkflow(legacy))

	for _, tc := range []struct {
		name     string
		dispatch string
	}{
		{"implicit allowlist", "dispatch-workflow: [worker, legacy]"},
		{"allowlisted override", "dispatch-workflow:\n    workflows: [worker, legacy]\n    allowed-refs: [main, branches/*]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caller := filepath.Join(dir, "caller.md")
			require.NoError(t, os.WriteFile(caller, []byte("---\non: workflow_dispatch\nsafe-outputs:\n  "+tc.dispatch+"\n---\nDispatch the worker.\n"), 0644))
			require.NoError(t, NewCompiler().CompileWorkflow(caller))
			lock, err := os.ReadFile(filepath.Join(dir, "caller.lock.yml"))
			require.NoError(t, err)
			jobs := lockJobs(t, string(lock))
			handlerConfig := stepEnv(t, jobs["safe_outputs"], "process_safe_outputs")["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"].(string)
			// Resolve the default branch expression as GitHub Actions would.
			handlerConfig = strings.ReplaceAll(handlerConfig, safeoutputs.DefaultDispatchWorkflowAllowedRef, "refs/heads/main")
			var toolsMeta string
			for _, step := range jobs["agent"]["steps"].([]any) {
				if env, ok := step.(map[string]any)["env"].(map[string]any); ok {
					if toolsMeta, ok = env["GH_AW_TOOLS_META_JSON"].(string); ok {
						break
					}
				}
			}
			require.NotEmpty(t, toolsMeta)
			cmd := nodejstest.Command(t, nodejstest.Fixture(t, "dispatch_workflow_ref_input_contract.cjs"), tc.name)
			cmd.Env = []string{"GH_AW_TOOLS_META_JSON=" + toolsMeta, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG=" + handlerConfig}
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
		})
	}
}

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
