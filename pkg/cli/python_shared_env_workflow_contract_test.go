//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/stretchr/testify/require"
)

const portableVenvCommand = "uv venv --python 3.12 --python-preference only-managed --seed /tmp/gh-aw/python/venv"

const sharedPythonInstallPrefix = "/tmp/gh-aw/python/venv/bin/pip install --quiet --require-hashes --no-deps --only-binary :all: -r /tmp/gh-aw/python/requirements-"

// Each shared component installs its own hash-pinned dependency closure additively into the shared
// portable environment, so nothing is resolved at run time.
var sharedPythonPackageInstalls = map[string]string{
	"python-dataviz.md":         sharedPythonInstallPrefix + "dataviz.txt",
	"python-nlp.md":             sharedPythonInstallPrefix + "nlp.txt",
	"trending-charts-simple.md": sharedPythonInstallPrefix + "charts.txt",
}

var sharedRequirementLine = regexp.MustCompile(`(?m)^\s*([a-z0-9-]+)==(\S+)((?: --hash=sha256:[0-9a-f]{64})+)$`)

// Shared Python imports write into the same /tmp/gh-aw/python/venv, so every component that can
// create it first must provision the same uv-managed CPython. Otherwise a runner-CPython venv
// created by one import is reused by the others and fails to load native wheels in the sandbox.
func TestSharedPythonImportsUsePortableManagedPython(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)

	for sharedWorkflow, packageInstall := range sharedPythonPackageInstalls {
		t.Run(sharedWorkflow, func(t *testing.T) {
			t.Parallel()
			content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "shared", sharedWorkflow))
			require.NoError(t, err)
			workflowContent := string(content)

			require.Contains(t, workflowContent, "UV_PYTHON_INSTALL_DIR: /tmp/gh-aw/python/uv-python")
			require.Contains(t, workflowContent, portableVenvCommand)
			require.Contains(t, workflowContent, packageInstall)
			require.NotContains(t, workflowContent, "python3 -m venv")
			// Recreating the shared environment would discard a sibling import's packages.
			require.NotContains(t, workflowContent, "rm -rf /tmp/gh-aw/python/venv")
			require.NotContains(t, workflowContent, "uv pip install")
		})
	}
}

// The shared venv receives every component's closure with --no-deps, so a package shared by two
// components must carry the same pin and hashes in both, or one install would silently replace it.
func TestSharedPythonRequirementsAreHashPinnedAndConsistent(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)

	pins := map[string]string{}
	for sharedWorkflow := range sharedPythonPackageInstalls {
		content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "shared", sharedWorkflow))
		require.NoError(t, err)
		matches := sharedRequirementLine.FindAllStringSubmatch(string(content), -1)
		require.NotEmpty(t, matches, "%s has no hash-pinned requirements", sharedWorkflow)
		for _, m := range matches {
			pin := m[2] + m[3]
			if prev, ok := pins[m[1]]; ok {
				require.Equal(t, prev, pin, "%s pins %s differently from a sibling import", sharedWorkflow, m[1])
			}
			pins[m[1]] = pin
		}
	}
}

// Consumers compile the shared setup steps into their own job, so the compiled lock files must
// carry the same contract as the markdown sources: a hand-edited lock file that reverts to
// runner CPython, or that recreates the shared environment, has to fail here.
func TestCompiledConsumersOnlyCreatePortableSharedVenv(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)

	workflowsDir := filepath.Join(repoRoot, ".github", "workflows")
	lockFiles, err := filepath.Glob(filepath.Join(workflowsDir, "*.lock.yml"))
	require.NoError(t, err)

	// Discover consumers from the compiled output itself rather than a hardcoded list, so a new
	// workflow importing a shared Python component is covered without updating this test.
	consumers := 0
	for _, lockFile := range lockFiles {
		content, err := os.ReadFile(lockFile)
		require.NoError(t, err)
		lockContent := string(content)

		imported := strings.Contains(lockContent, "/tmp/gh-aw/python/venv/bin/pip install --quiet")
		if !imported {
			continue
		}
		consumers++

		t.Run(filepath.Base(lockFile), func(t *testing.T) {
			t.Parallel()
			require.NotContains(t, lockContent, "python3 -m venv /tmp/gh-aw/python/venv")
			require.NotContains(t, lockContent, "rm -rf /tmp/gh-aw/python/venv")
			require.GreaterOrEqual(t, strings.Count(lockContent, portableVenvCommand), 1)
			require.NotContains(t, lockContent, "pip install --quiet numpy pandas")
			require.NotContains(t, lockContent, "pip install --quiet nltk scikit-learn")
			require.NotContains(t, lockContent, "uv pip install")
			require.Equal(t, strings.Count(lockContent, "/tmp/gh-aw/python/venv/bin/pip install"),
				strings.Count(lockContent, sharedPythonInstallPrefix), "shared venv installs must be hash-pinned")
		})
	}

	// Guard against the discovery loop silently matching nothing.
	require.NotZero(t, consumers, "expected compiled consumers of the shared Python components")
}
