//go:build !integration

package cli

import (
	"errors"
	"fmt"
	"testing"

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
		{"missing companion", "gh: Not Found (HTTP 404)\n", processErr, 404},
		{"forbidden", `{"message":"secret-value"}` + "\ngh: Resource not accessible (HTTP 403)\n", processErr, 403},
		{"unauthenticated", "gh: Bad credentials (HTTP 401)\r\n", processErr, 401},
		{"existing typed status", "", fmt.Errorf("wrapped: %w", typed), 403},
		{"response body is not status", `{"message":"HTTP 404"}`, processErr, 0},
		{"error text is not status", "", errors.New("HTTP 404"), 0},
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
				require.False(t, errors.As(err, &status))
				require.ErrorIs(t, auditBOMFetchFailure(err), errAuditBOMHistorical)
				return
			}
			require.True(t, errors.As(err, &status))
			require.Equal(t, tt.status, status.HTTPStatusCode())
			require.ErrorIs(t, err, processErr)
			if tt.status == 401 || tt.status == 403 {
				require.ErrorIs(t, auditBOMFetchFailure(err), errAuditBOMAccess)
			}
		})
	}
}
