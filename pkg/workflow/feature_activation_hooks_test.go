//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/activationhooks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveActivationHooksPinsActionSteps(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{}
	c.ensureSharedActionCacheAndResolver()

	frontmatter := map[string]any{
		"on": map[string]any{
			"workflow_dispatch": nil,
			"steps": []any{
				map[string]any{
					"name": "Run script",
					"id":   "gate",
					"uses": "actions/github-script@v8",
					"with": map[string]any{"script": "return 1;"},
				},
			},
			"permissions": map[string]any{
				"issues":               "read",
				"vulnerability-alerts": "read",
			},
			"restore-memory": true,
			"needs":          []any{"prepare", "prepare"},
		},
	}

	require.NoError(t, c.resolveActivationHooks(frontmatter, data))

	hooks := data.Triggers.ActivationHooks
	require.Len(t, hooks.Steps, 1)
	uses, _ := hooks.Steps[0]["uses"].(string)
	assert.Contains(t, uses, "actions/github-script@", "on.steps uses reference should be pinned")
	assert.NotEqual(t, "actions/github-script@v8", uses, "on.steps tag should be resolved to a commit SHA pin")
	assert.True(t, hooks.RestoreMemory)
	assert.Equal(t, []string{"prepare"}, hooks.Needs)

	perms := activationHooksPermissions(hooks.Permissions)
	require.NotNil(t, perms)
	level, ok := perms.Get(PermissionIssues)
	assert.True(t, ok)
	assert.Equal(t, PermissionRead, level)
	vulnLevel, ok := perms.Get(PermissionVulnerabilityAlerts)
	assert.True(t, ok)
	assert.Equal(t, PermissionRead, vulnLevel)
}

func TestResolveActivationHooksRejectsSandboxedRunSteps(t *testing.T) {
	c := NewCompiler()
	data := &WorkflowData{}

	frontmatter := map[string]any{
		"on": map[string]any{
			"steps": []any{
				map[string]any{
					"run":     "echo hi",
					"network": map[string]any{"allowed": []any{"example.com"}},
				},
			},
		},
	}

	err := c.resolveActivationHooks(frontmatter, data)
	require.Error(t, err)
	require.ErrorContains(t, err, "on.steps[0]")
	require.ErrorContains(t, err, "not supported in 'on.steps'")
}

func TestActivationHooksPermissionsConversion(t *testing.T) {
	assert.Nil(t, activationHooksPermissions(nil))

	empty := activationHooksPermissions(&activationhooks.Permissions{ExplicitEmpty: true})
	require.NotNil(t, empty)
	assert.Contains(t, empty.RenderToYAML(), "permissions: {}")

	readAll := activationHooksPermissions(&activationhooks.Permissions{Shorthand: "read-all"})
	require.NotNil(t, readAll)
	level, ok := readAll.Get(PermissionIssues)
	assert.True(t, ok)
	assert.Equal(t, PermissionRead, level)

	allReadOverride := activationHooksPermissions(&activationhooks.Permissions{
		All:    "read",
		Scopes: map[string]string{"issues": "write"},
	})
	require.NotNil(t, allReadOverride)
	level, ok = allReadOverride.Get(PermissionIssues)
	assert.True(t, ok)
	assert.Equal(t, PermissionWrite, level)
	prLevel, ok := allReadOverride.Get(PermissionPullRequests)
	assert.True(t, ok)
	assert.Equal(t, PermissionRead, prLevel)
}

func TestParseWorkflowFile_OnStepsUnversionedActionErrorUnwrapped(t *testing.T) {
	dir := t.TempDir()
	workflowPath := filepath.Join(dir, "unversioned-on-step.md")
	content := `---
on:
  workflow_dispatch: null
  steps:
    - name: Unpinned step
      uses: example-org/unpinned-action
engine: copilot
---

Test workflow
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o600))

	c := NewCompiler()
	_, err := c.ParseWorkflowFile(workflowPath)
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "on.steps: unversioned action"), "unexpected error prefix: %v", err)
	assert.NotContains(t, err.Error(), ":1:1: error:")
}

func TestParseWorkflowFile_OnStepsPinningSeesStepsSeededCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh requires POSIX /bin/sh")
	}

	const newerSHA = "1111111111111111111111111111111111111111"

	fakeBinDir := t.TempDir()
	fakeGH := filepath.Join(fakeBinDir, "gh")
	script := "#!/bin/sh\nprintf '" + newerSHA + "\tcommit\\n'\n"
	require.NoError(t, os.WriteFile(fakeGH, []byte(script), 0o700))
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	workflowDir := t.TempDir()
	workflowPath := filepath.Join(workflowDir, "cold-cache-order.md")
	content := `---
on:
  workflow_dispatch: null
  steps:
    - name: Pre-activation checkout
      uses: actions/checkout
steps:
  - name: Seed newer checkout pin
    uses: actions/checkout@v99
    with:
      persist-credentials: false
engine: copilot
---

Test workflow
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(content), 0o600))

	c := NewCompiler()
	cache := NewActionCache(workflowDir)
	c.actionCache = cache
	c.actionResolver = NewActionResolver(cache)

	data, err := c.ParseWorkflowFile(workflowPath)
	require.NoError(t, err)
	require.Len(t, data.Triggers.ActivationHooks.Steps, 1)
	assert.Equal(t, "actions/checkout@"+newerSHA+" # v99", data.Triggers.ActivationHooks.Steps[0]["uses"])
}
