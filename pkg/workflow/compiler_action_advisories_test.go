//go:build !integration

package workflow

import (
	"context"
	"errors"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tjActionsSHA = "0e58ed8671d6b60d0890c21b07f8835ace038e67"

func TestCompilerLintKnownVulnerableActions(t *testing.T) {
	content := `name: Vulnerable
on: workflow_dispatch
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: tj-actions/changed-files@` + tjActionsSHA + ` # v45.0.7
`
	t.Run("advisory match fails compilation", func(t *testing.T) {
		fetch := func(context.Context, string) ([]actioncache.GitHubActionAdvisory, error) {
			v := actioncache.GitHubActionAdvisoryVulnerability{VulnerableVersionRange: "< 46.0.1", FirstPatchedVersion: "46.0.1"}
			v.Package.Ecosystem = "actions"
			v.Package.Name = "tj-actions/changed-files"
			return []actioncache.GitHubActionAdvisory{{GHSAID: "GHSA-mrrh-fwg8-r2c3", Severity: "high", Vulnerabilities: []actioncache.GitHubActionAdvisoryVulnerability{v}}}, nil
		}
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.settings.actionAdvisories = actioncache.NewActionAdvisoryChecker(fetch)
		err := compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md")
		require.ErrorContains(t, err, "[known-vulnerable-actions]")
		require.ErrorContains(t, err, "GHSA-mrrh-fwg8-r2c3 (high severity")
		require.ErrorContains(t, err, "uses: tj-actions/changed-files@v46.0.1")
	})
	t.Run("lookup failure only warns", func(t *testing.T) {
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.settings.actionAdvisories = actioncache.NewActionAdvisoryChecker(func(context.Context, string) ([]actioncache.GitHubActionAdvisory, error) {
			return nil, errors.New("offline")
		})
		_, err := compiler.settings.actionAdvisories.LookupIndex(t.Context(), nil, "steps:\n  - uses: example/lint@v1.2.3\n")
		require.ErrorContains(t, err, "example/lint: offline")
		output := testutil.CaptureStderr(t, func() {
			require.NoError(t, compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
		})
		assert.Contains(t, output, "Skipped GitHub Security Advisory checks")
		assert.Contains(t, output, "tj-actions/changed-files: offline")
	})
	t.Run("disabled without checker", func(t *testing.T) {
		require.NoError(t, newJobBuilderCompiler(WithLint(true)).lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md"))
	})
}

func TestActionAdvisoryIndexRecommendsVersionOutsideEveryRange(t *testing.T) {
	advisory := func(ghsa, versionRange, patched string) actioncache.GitHubActionAdvisory {
		vulnerability := actioncache.GitHubActionAdvisoryVulnerability{VulnerableVersionRange: versionRange, FirstPatchedVersion: patched}
		vulnerability.Package.Ecosystem = "actions"
		vulnerability.Package.Name = "owner/action"
		return actioncache.GitHubActionAdvisory{GHSAID: ghsa, Severity: "high", Vulnerabilities: []actioncache.GitHubActionAdvisoryVulnerability{vulnerability}}
	}
	content := `name: Vulnerable
on: workflow_dispatch
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    steps:
      - uses: owner/action@v1.0.0
`
	lint := func(advisories ...actioncache.GitHubActionAdvisory) error {
		compiler := newJobBuilderCompiler(WithLint(true))
		compiler.settings.actionAdvisories = actioncache.NewActionAdvisoryChecker(func(context.Context, string) ([]actioncache.GitHubActionAdvisory, error) {
			return advisories, nil
		})
		return compiler.lintCompiledWorkflow(&WorkflowData{}, content, "vulnerable.md")
	}

	err := lint(advisory("GHSA-aaaa", "< 2.0.0", "2.0.0"), advisory("GHSA-bbbb", ">= 2.0.0, < 3.0.0", "3.0.0"))
	require.ErrorContains(t, err, "uses: owner/action@v3.0.0", "v2.0.0 is affected by another advisory")
	assert.NotContains(t, err.Error(), "@v2.0.0")

	err = lint(advisory("GHSA-aaaa", "< 2.0.0", "2.0.0"), advisory("GHSA-bbbb", ">= 2.0.0", ""))
	require.ErrorContains(t, err, "No patched version clear of all known advisories is known")
	assert.NotContains(t, err.Error(), "uses: owner/action@")
}
