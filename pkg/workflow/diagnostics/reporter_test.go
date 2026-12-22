//go:build !integration

package diagnostics

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReporterWithoutCompiler(t *testing.T) {
	var output bytes.Buffer
	var report Reporter
	report.Writer = &output
	report.Notice("notice")
	report.Warning("warning")
	report.TipOnce("first.md", "suggestion")
	report.TipOnce("second.md", "suggestion")

	require.Equal(t, "notice\nwarning\n"+Message("first.md", "info", "suggestion")+"\n", output.String())
	require.Equal(t, 1, report.BatchReport().WarningCount)
}
