//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteLocalGrypeConfig(t *testing.T) {
	for _, content := range []string{
		"",
		"# no ignore rules\n",
		"{}\n",
		"ignore:\n  - vulnerability: CVE-2026-1234\n    reason: accepted\n    package:\n      name: example\n      version: '1.0'\n      type: apk\n",
		"ignore:\n  - vulnerability: CVE-2026-1234\n    include-aliases: true\n    namespace: example\n    fix-state: not-fixed\n    match-type: exact-direct-match\n    vex-status: not_affected\n    vex-justification: vulnerable_code_not_present\n    package:\n      name: example\n      version: '1.0'\n      language: javascript\n      type: npm\n      location: '**/package.json'\n      upstream-name: example-source\n",
	} {
		t.Run(content, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), ".grype.yaml")
			require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
			path, err := writeLocalGrypeConfig(source)
			require.NoError(t, err)
			t.Cleanup(func() { os.Remove(path) })
			require.NotEqual(t, source, path)
			actual, err := os.ReadFile(path)
			require.NoError(t, err)
			expected := content
			if expected == "" || expected == "# no ignore rules\n" {
				expected = "{}\n"
			}
			require.YAMLEq(t, expected, string(actual))
		})
	}
}

func TestWriteLocalGrypeConfigWithoutRepositoryPolicy(t *testing.T) {
	path, err := writeLocalGrypeConfig("")
	require.NoError(t, err)
	t.Cleanup(func() { os.Remove(path) })
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.YAMLEq(t, "{}", string(content))
}

func TestWriteLocalGrypeConfigRepositoryPolicy(t *testing.T) {
	source, err := filepath.Abs("../../.grype.yaml")
	require.NoError(t, err)
	path, err := writeLocalGrypeConfig(source)
	require.NoError(t, err)
	t.Cleanup(func() { os.Remove(path) })
	expected, err := os.ReadFile(source)
	require.NoError(t, err)
	actual, err := os.ReadFile(path)
	require.NoError(t, err)
	require.YAMLEq(t, string(expected), string(actual))
}

func TestWriteLocalGrypeConfigRejectsInvalidPolicy(t *testing.T) {
	for _, content := range []string{"ignore: [", "ignore: [{package: {name: [not-a-string]}}]"} {
		t.Run(content, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), ".grype.yaml")
			require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
			_, err := writeLocalGrypeConfig(source)
			require.ErrorContains(t, err, "supports only ignore policy fields")
		})
	}
}
