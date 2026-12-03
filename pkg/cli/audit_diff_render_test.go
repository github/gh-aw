//go:build !integration

package cli

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderAuditDiffPrettySummary(t *testing.T) {
	output := captureAuditDiffRenderStderr(t, func() {
		renderAuditDiffPrettySummary(&AuditDiff{
			FirewallDiff: &FirewallDiff{
				NewDomains: []DomainDiffEntry{{}},
				Summary:    FirewallDiffSummary{AnomalyCount: 1},
			},
			MCPToolsDiff: &MCPToolsDiff{
				NewTools: []MCPToolDiffEntry{{}},
				Summary:  MCPToolsDiffSummary{NewToolCount: 1, AnomalyCount: 2},
			},
		})
	})

	require.Contains(t, output, "Changes: Firewall: 1 new domains | MCP tools: 1 new tools")
	require.Contains(t, output, "3 anomalies detected")
}

func captureAuditDiffRenderStderr(t *testing.T, render func()) string {
	t.Helper()
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = writer
	writerClosed := false
	defer func() {
		os.Stderr = oldStderr
		if !writerClosed {
			if err := writer.Close(); err != nil {
				t.Errorf("close stderr writer: %v", err)
			}
		}
		if err := reader.Close(); err != nil {
			t.Errorf("close stderr reader: %v", err)
		}
	}()

	render()
	require.NoError(t, writer.Close())
	writerClosed = true
	os.Stderr = oldStderr

	output, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(output)
}
