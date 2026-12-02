//go:build !integration

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func TestAuditBOMFetchHTTPBoundary(t *testing.T) {
	t.Parallel()
	processErr := errors.New("process exited unsuccessfully")
	typed := &auditBOMHTTPError{status: 403, cause: processErr}
	for _, tt := range []struct {
		name, output string
		err          error
		status       int
	}{
		{"missing companion", "gh: Not Found (HTTP 404)\n", &exec.ExitError{Stderr: []byte("gh: Not Found (HTTP 404)\n")}, 404},
		{"forbidden", `{"message":"secret-value"}`, &exec.ExitError{Stderr: []byte("gh: Resource not accessible (HTTP 403)\n")}, 403},
		{"unauthenticated", "", &exec.ExitError{Stderr: []byte("gh: Bad credentials (HTTP 401)\r\n")}, 401},
		{"existing typed status", "", fmt.Errorf("wrapped: %w", typed), 403},
		{"response body is not status", `{"message":"HTTP 404"}`, processErr, 0},
		{"error text is not status", "", errors.New("HTTP 404"), 0},
		{"response cannot forge diagnostic", "gh: Not Found (HTTP 404)\n", processErr, 0},
		{"unrecognized diagnostic fails closed", "HTTP 404 not found\n", processErr, 0},
		{"successful content is not diagnostic", "gh: Not Found (HTTP 404)\n", nil, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output, err := auditBOMFetchResult([]byte(tt.output), tt.err)
			if tt.err == nil {
				require.NoError(t, err)
				require.Equal(t, tt.output, string(output))
				return
			}

			require.Error(t, err)
			require.Nil(t, output)
			var status interface{ HTTPStatusCode() int }
			if tt.status == 0 {
				require.NotErrorAs(t, err, &status)
				require.ErrorIs(t, auditBOMFetchFailure(err), errAuditBOMHistorical)
				return
			}
			require.ErrorAs(t, err, &status)
			require.Equal(t, tt.status, status.HTTPStatusCode())
			require.ErrorIs(t, err, tt.err)
			if tt.status == 401 || tt.status == 403 {
				require.ErrorIs(t, auditBOMFetchFailure(err), errAuditBOMAccess)
			}
		})
	}
}

func TestAuditBOMFetchKeepsStderrOutOfContent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh is not supported on Windows")
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nprintf 'lock bytes\\n'\nprintf 'debug diagnostic\\n' >&2\n"), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, err := workflow.RunGHContext(context.Background(), "test", "api", "repos/example/contents/file")
	output, err = auditBOMFetchResult(output, err)
	require.NoError(t, err)
	require.Equal(t, "lock bytes\n", string(output))
}
