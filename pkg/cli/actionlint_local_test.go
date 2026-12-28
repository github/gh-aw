//go:build !integration

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func actionlintTestDir(t *testing.T) string {
	t.Helper()
	root, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	dir, err := os.MkdirTemp(root, ".actionlint-test-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	resolvedDir, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolvedDir
}

func TestRunLocalActionlint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}
	t.Setenv(localScannerTrustEnv, "true")
	dir := actionlintTestDir(t)
	script := `#!/bin/sh
if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then
  printf '1.7.12\n'
  exit 0
fi
printf '%s\n' "$PWD" "$@" > "$ACTIONLINT_TEST_ARGS"
printf '%s\n' "$ACTIONLINT_TEST_OUTPUT"
printf '%s' "$ACTIONLINT_TEST_STDERR" >&2
exit "$ACTIONLINT_TEST_EXIT"
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "actionlint"), []byte(script), 0o755))
	t.Setenv("PATH", dir)
	argsPath := filepath.Join(dir, "args.txt")
	t.Setenv("ACTIONLINT_TEST_ARGS", argsPath)
	root, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	originalVersion := actionlintVersion
	actionlintVersion = ""
	t.Cleanup(func() { actionlintVersion = originalVersion })
	files := []string{filepath.Join(dir, "test space.lock.yml")}
	require.NoError(t, os.WriteFile(files[0], []byte("on: push\njobs: {}\n"), 0o600))
	relPath, err := filepath.Rel(root, files[0])
	require.NoError(t, err)
	for _, tt := range []struct {
		name, exit, output, stderr, wantErr string
		defaultIntegrations                 bool
	}{
		{"clean", "0", "[]", "", "", false},
		{"default integrations", "0", "[]", "", "", true},
		{"findings", "1", fmt.Sprintf(`[{"message":"invalid syntax","kind":"syntax-check","filepath":%q,"line":1,"column":1}]`, relPath), "", "strict mode: actionlint found 1 errors", false},
		{"tooling failure", "2", "", "scanner unavailable\n", "actionlint failed with exit code 2", false},
		{"empty findings failure", "1", "[]", "fixture could not be read\n", "actionlint failed with exit code 1", false},
		{"empty output failure", "1", "", "scanner startup failed\n", "actionlint failed with exit code 1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ACTIONLINT_TEST_EXIT", tt.exit)
			t.Setenv("ACTIONLINT_TEST_OUTPUT", tt.output)
			t.Setenv("ACTIONLINT_TEST_STDERR", tt.stderr)
			var runErr error
			output := testutil.CaptureStderr(t, func() {
				if tt.defaultIntegrations {
					runErr = runActionlintOnFiles(context.Background(), files, true, true, nil)
				} else {
					runErr = runActionlintOnFilesWithOptions(context.Background(), files, true, true, nil, actionlintRunOptions{})
				}
			})
			if tt.wantErr == "" {
				require.NoError(t, runErr)
			} else {
				require.ErrorContains(t, runErr, tt.wantErr)
			}
			args, err := os.ReadFile(argsPath)
			require.NoError(t, err)
			wantArgs := []string{"-format", "{{json .}}"}
			if tt.defaultIntegrations {
				for _, pattern := range defaultGhAwActionlintIgnorePatterns {
					wantArgs = append(wantArgs, "-ignore", pattern)
				}
			} else {
				wantArgs = append(wantArgs, "-shellcheck=", "-pyflakes=")
			}
			want := root + "\n" + strings.Join(append(wantArgs, relPath), "\n") + "\n"
			assert.Equal(t, want, string(args))
			assert.NotContains(t, output, "Run actionlint directly: docker")
			if tt.stderr != "" {
				assert.Contains(t, output, tt.stderr)
				assert.Equal(t, 1, strings.Count(output, tt.stderr))
				assert.Contains(t, output, "tooling error")
				assert.NotContains(t, output, "actionlint found 0 errors")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runErr := runActionlintOnFilesWithOptions(ctx, files, false, true, nil, actionlintRunOptions{})
	require.ErrorContains(t, runErr, "actionlint was canceled")

	t.Run("operation summaries stay independent", func(t *testing.T) {
		ctx := context.Background()
		first, second := newActionlintStats(), newActionlintStats()
		scan := func(stats *ActionlintStats, kind string) {
			t.Helper()
			t.Setenv("ACTIONLINT_TEST_EXIT", "1")
			t.Setenv("ACTIONLINT_TEST_OUTPUT", fmt.Sprintf(`[{"message":"finding","kind":%q,"filepath":%q,"line":1,"column":1}]`, kind, relPath))
			require.ErrorContains(t, runActionlintBatch(ctx, files, false, true, stats), "strict mode: actionlint found 1 errors")
		}
		scan(first, "syntax-check")
		scan(second, "runner-label")
		firstBefore := testutil.CaptureStderr(t, func() { displayActionlintSummary(first) })
		secondBefore := testutil.CaptureStderr(t, func() { displayActionlintSummary(second) })
		t.Setenv("ACTIONLINT_TEST_EXIT", "1")
		t.Setenv("ACTIONLINT_TEST_OUTPUT", fmt.Sprintf(`[{"message":"standalone","kind":"expression","filepath":%q,"line":1,"column":1}]`, relPath))
		require.ErrorContains(t, runActionlintBatch(ctx, files, false, true, nil), "strict mode: actionlint found 1 errors")
		assert.Equal(t, firstBefore, testutil.CaptureStderr(t, func() { displayActionlintSummary(first) }))
		assert.Equal(t, secondBefore, testutil.CaptureStderr(t, func() { displayActionlintSummary(second) }))
		scan(first, "syntax-check")
		t.Setenv("ACTIONLINT_TEST_EXIT", "2")
		t.Setenv("ACTIONLINT_TEST_OUTPUT", "")
		require.ErrorContains(t, runActionlintBatch(ctx, files, false, true, second), "actionlint failed with exit code 2")

		firstSummary := testutil.CaptureStderr(t, func() { displayActionlintSummary(first) })
		assert.Contains(t, firstSummary, "Checked 2 workflow(s)")
		assert.Contains(t, firstSummary, "Found 2 issue(s)")
		assert.Contains(t, firstSummary, "syntax-check: 2")
		assert.NotContains(t, firstSummary, "runner-label")
		assert.NotContains(t, firstSummary, "tooling errors")

		secondSummary := testutil.CaptureStderr(t, func() { displayActionlintSummary(second) })
		assert.Contains(t, secondSummary, "Checked 1 workflow(s)")
		assert.Contains(t, secondSummary, "Found 1 issue(s)")
		assert.Contains(t, secondSummary, "runner-label: 1")
		assert.Contains(t, secondSummary, "1 actionlint invocation(s) also failed with tooling errors")
		assert.NotContains(t, secondSummary, "syntax-check")
	})

	t.Run("per-file validation records operation statistics", func(t *testing.T) {
		t.Setenv("ACTIONLINT_TEST_EXIT", "1")
		t.Setenv("ACTIONLINT_TEST_OUTPUT", fmt.Sprintf(`[{"message":"finding","kind":"syntax-check","filepath":%q,"line":1,"column":1}]`, relPath))
		stats := newActionlintStats()
		mdPath := strings.TrimSuffix(files[0], ".lock.yml") + ".md"
		err := validateCompiledWorkflow(context.Background(), workflow.NewCompiler(), mdPath, CompileValidationOptions{
			RunActionlintPerFile: true,
			Strict:               true,
			actionlintStats:      stats,
		})
		require.ErrorContains(t, err, "strict mode: actionlint found 1 errors")
		assert.Equal(t, 1, stats.TotalWorkflows)
		assert.Equal(t, 1, stats.TotalErrors)
		assert.Equal(t, 1, stats.ErrorsByKind["syntax-check"])
	})
}
