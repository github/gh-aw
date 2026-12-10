//go:build !integration

package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

const historicalRelativeConfig = `{"mode":"relative","direction":"above","threshold":0.25,"baselineSize":1,"minSamples":2}`

func writeHistoricalRun(t *testing.T, root string, id int, day int, branch, value, status string) string {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprintf("run-%d", id))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "usage", "graders"), 0o700))
	run := fmt.Sprintf(`{"id":%d,"html_url":"https://github.com/example/repo/actions/runs/%d","path":".github/workflows/sample.lock.yml","run_attempt":1,"event":"schedule","head_branch":%q,"created_at":"2026-01-%02dT00:00:00Z"}`, id, id, branch, day)
	require.NoError(t, os.WriteFile(filepath.Join(dir, runAPIResponseFileName), []byte(run), 0o600))
	if value != "" {
		artifact := fmt.Sprintf(`{"version":2,"run":{"id":"%d","attempt":1},"results":[{"id":"tokens","value":1000,"status":"pass"},{"id":"cost","unit":"USD","value":%s,"status":%q,"implementation":{"id":"test/cost","version":1}}]}`, id, value, status)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usage", "graders", "grader_results.json"), []byte(artifact), 0o600))
	}
	return dir
}

func executeHistoricalCommand(cmd *cobra.Command, config string, dirs ...string) (string, error) {
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(append([]string{"detect", "--grader", "cost", "--config", config}, dirs...))
	err := cmd.Execute()
	return out.String(), err
}

func TestHistoricalDetectorReplay(t *testing.T) {
	root := t.TempDir()
	before := writeHistoricalRun(t, root, 12, 1, "main", "4", "pass")
	after := writeHistoricalRun(t, root, 13, 1, "main", "8", "fail")
	last := writeHistoricalRun(t, root, 11, 2, "main", "10", "pass")
	absent := writeHistoricalRun(t, root, 44, 1, "main", "", "")
	failed := writeHistoricalRun(t, root, 45, 1, "main", "null", "error")
	logs, err := executeHistoricalCommand(NewLogsCommand(), historicalRelativeConfig, last, after, before, failed, absent)
	require.NoError(t, err)
	audit, err := executeHistoricalCommand(NewAuditCommand(), historicalRelativeConfig, absent, before, last, failed, after)
	require.NoError(t, err)
	require.Equal(t, logs, audit)
	var report struct {
		Result struct {
			Status       string
			BaselineMean float64
			Mean         float64
			Missing      int
		}
	}
	require.NoError(t, json.Unmarshal([]byte(logs), &report))
	require.Equal(t, "detected", report.Result.Status)
	require.InDelta(t, 4.0, report.Result.BaselineMean, 0)
	require.InDelta(t, 9.0, report.Result.Mean, 0)
	require.Equal(t, 2, report.Result.Missing)
}

func TestHistoricalDetectorRejectsIncomparableHistory(t *testing.T) {
	root := t.TempDir()
	main := writeHistoricalRun(t, root, 10, 1, "main", "0", "observed")
	dev := writeHistoricalRun(t, root, 11, 2, "dev", "10", "pass")
	for _, test := range []struct {
		name string
		dirs []string
		want string
	}{
		{"branch", []string{main, dev}, "single cohort"},
		{"duplicate", []string{main, main}, "duplicate run"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executeHistoricalCommand(NewLogsCommand(), historicalRelativeConfig, test.dirs...)
			require.ErrorContains(t, err, test.want)
		})
	}
	other := writeHistoricalRun(t, root, 12, 2, "main", "10", "pass")
	path := filepath.Join(other, "usage", "graders", "grader_results.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"version":2,"results":[{"id":"cost","value":10,"status":"pass","implementation":{"id":"new","version":2}}]}`), 0o600))
	_, err := executeHistoricalCommand(NewAuditCommand(), historicalRelativeConfig, main, other)
	require.ErrorContains(t, err, "grader implementation")
	require.NoError(t, os.WriteFile(path, []byte(`{"version":2,"run":{"id":"12","attempt":2},"results":[]}`), 0o600))
	_, err = executeHistoricalCommand(NewAuditCommand(), historicalRelativeConfig, other)
	require.ErrorContains(t, err, "attempt")
	_, err = executeHistoricalCommand(NewLogsCommand(), `{"typo":true}`, other)
	require.ErrorContains(t, err, "unknown field")
}

func TestHistoricalDetectorSessionAndArtifactPrecedence(t *testing.T) {
	dir := writeHistoricalRun(t, t.TempDir(), 10, 1, "main", "", "")
	const config = `{"mode":"absolute","direction":"below","minSamples":1,"threshold":1}`
	const header = `{"type":"session.format","data":{"version":1},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl","index":0}}` + "\n"
	const info = `{"type":"workflow.info","data":{"runId":"10","runAttempt":1,"repository":"example/repo"},"provenance":{"component":"workflow","phase":"activation","path":"activation/aw_info.json","index":0}}` + "\n"
	const recorded = `{"version":2,"run":{"id":"10","attempt":1,"graderCount":1},"results":[{"id":"cost","status":"observed","value":0,"unit":"USD","passed":null,"implementation":{"id":"test/cost","version":1},"evidence":{"mode":"observed","interpretation":"lower-bound","sampleSize":2}}]}`
	sessionPath := filepath.Join(dir, "usage", "aw_session.jsonl")
	writeSession := func(payload string) {
		event := `{"type":"grader.result","data":` + payload + `,"provenance":{"component":"grader","phase":"conclusion","path":"usage/graders/grader_results.json","index":0}}` + "\n"
		require.NoError(t, os.WriteFile(sessionPath, []byte(header+info+event), 0o600))
	}
	writeSession(recorded)
	output, err := executeHistoricalCommand(NewAuditCommand(), config, dir)
	require.NoError(t, err)
	require.Contains(t, output, `"status":"detected"`)
	require.Contains(t, output, `"source":"usage/aw_session.jsonl:3"`)

	for _, test := range []struct{ data, message string }{
		{`{"version":99,"results":[]}`, "unsupported grader result schema"},
		{`{"version":2,"results":[{"id":"cost","status":"pass","value":"2"}]}`, "finite numeric value"},
		{`{"version":2,"results":[{"id":"cost","status":"pass","value":1e999}]}`, "finite numeric value"},
		{`{"version":2,"results":[{"id":"cost","status":"pass","value":null}]}`, "no numeric value"},
		{`{"version":2,"run":{"id":"11"},"results":[]}`, "selected run and attempt"},
	} {
		writeSession(test.data)
		_, err := executeHistoricalCommand(NewLogsCommand(), config, dir)
		require.ErrorContains(t, err, test.message)
	}
	writeSession(`{"version":2,"run":{"id":"10","attempt":1,"passed":2}}`)
	output, err = executeHistoricalCommand(NewLogsCommand(), config, dir)
	require.NoError(t, err)
	require.Contains(t, output, `"missing":1`)

	writeSession(recorded)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "graders"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "graders", "grader_results.json"), []byte(`{"version":2,"results":[{"id":"cost","status":"pass","value":2}]}`), 0o600))
	output, err = executeHistoricalCommand(NewLogsCommand(), config, dir)
	require.NoError(t, err)
	require.Contains(t, output, `"mean":2`)
	require.Contains(t, output, `"source":"graders/grader_results.json"`)
}

func TestHistoricalDetectorRejectsChangedRecordedConfig(t *testing.T) {
	root := t.TempDir()
	first := writeHistoricalRun(t, root, 1, 1, "main", "1", "observed")
	second := writeHistoricalRun(t, root, 2, 2, "main", "4", "observed")
	for i, dir := range []string{first, second} {
		manifest := fmt.Sprintf(`{"version":2,"graders":[{"id":"cost","config":{"window":%d}}]}`, i+1)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usage", "graders", "grader_manifest.json"), []byte(manifest), 0o600))
	}
	_, err := executeHistoricalCommand(NewAuditCommand(), historicalRelativeConfig, first, second)
	require.ErrorContains(t, err, "recorded config")
}
