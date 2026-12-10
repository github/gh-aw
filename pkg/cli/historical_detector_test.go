//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/detector"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const historicalResultTemplate = `{"version":2,"run":{"id":"%d","attempt":%d},"results":[{"id":"loops","status":"%s","value":%s,"unit":"count","implementation":{"id":"test","version":2}}]}`

func TestHistoricalDetectorRecordedSources(t *testing.T) {
	t.Parallel()
	dir := testutil.TempDir(t, "detector-sources-*")
	usage := filepath.Join(dir, "usage")
	graders := filepath.Join(dir, "graders")
	require.NoError(t, os.MkdirAll(graders, 0o700))
	require.NoError(t, os.MkdirAll(usage, 0o700))
	run := WorkflowRun{DatabaseID: 42, Attempt: 2}
	session := func(events string) {
		require.NoError(t, os.WriteFile(filepath.Join(usage, "aw_session.jsonl"), []byte(unifiedDetectionTestHeader+events), 0o600))
	}
	event := func(component, doc string) string {
		return fmt.Sprintf(`{"type":"grader.result","provenance":{"component":%q,"phase":"conclusion"},"data":%s}`+"\n", component, doc)
	}
	valid := fmt.Sprintf(historicalResultTemplate, 42, 2, "fail", "0")
	session(event("agent", fmt.Sprintf(historicalResultTemplate, 42, 2, "pass", "999")) + event("grader", valid))
	resultPath := filepath.Join(graders, "grader_results.json")
	require.NoError(t, os.WriteFile(resultPath, fmt.Appendf(nil, historicalResultTemplate, 42, 1, "pass", "888"), 0o600))
	got, reason, err := readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.JSONEq(t, "0", string(got.Value))

	require.NoError(t, os.WriteFile(resultPath, fmt.Appendf(nil, historicalResultTemplate, 42, 2, "observed", "888"), 0o600))
	_, reason, err = readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.NoError(t, err)
	assert.Equal(t, exclusionGraderObserved, reason)

	require.NoError(t, os.Remove(resultPath))
	session(event("grader", valid) + event("grader", valid))
	_, _, err = readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.ErrorContains(t, err, "multiple conclusion grader results")

	session(event("grader", fmt.Sprintf(historicalResultTemplate, 42, 1, "pass", "888")))
	_, reason, err = readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.NoError(t, err)
	assert.Equal(t, "unverified_run_attempt", reason)
}

func TestHistoricalDetectorCommands(t *testing.T) {
	dir := testutil.TempDir(t, "detector-cli-*")
	config := filepath.Join(dir, "detector.json")
	require.NoError(t, os.WriteFile(config, []byte(`{"grader":"loops","baseline_before":"2026-02-01T00:00:00Z","threshold":{"mode":"relative","direction":"above","threshold":0.5,"min_samples":1}}`), 0o600))
	workflows := `[{"workflows":[{"id":123,"name":"Detector","path":".github/workflows/detector.lock.yml","state":"active"}]}]`
	run := func(id int, date string) string {
		return fmt.Sprintf(`{"databaseId":%d,"workflowName":"Detector","workflowPath":".github/workflows/detector.lock.yml","status":"completed","conclusion":"success","attempt":1,"startedAt":%q}`, id, date)
	}
	baseline := run(41, "2026-01-31T00:00:00Z")
	current := run(42, "2026-02-01T00:00:00Z")
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
  "api "*"actions/workflows"*) printf '%%s\n' '%s' ;;
  "run list "*) printf '%%s\n' '[%s,%s]' ;;
  "api "*"runs/41/artifacts"*".expired == false"*|"api "*"runs/42/artifacts"*".expired == false"*) printf 'usage\nagent\n' ;;
  "api "*"runs/"*"/artifacts"*) printf 'usage\ngraders\nagent\n' ;;
  "api "*"runs/41 "*) printf '%%s\n' '%s' ;;
  "api "*"runs/42 "*) printf '%%s\n' '%s' ;;
  "run download 41 --name usage --dir "*) mkdir -p "$7/graders"; printf '%%s\n' '%s' > "$7/graders/grader_results.json" ;;
  "run download 42 --name usage --dir "*) mkdir -p "$7/graders"; printf '%%s\n' '%s' > "$7/graders/grader_results.json" ;;
  *) printf 'unexpected gh request: %%s\n' "$*" >&2; exit 1 ;;
esac
`, workflows, current, baseline, baseline, current,
		fmt.Sprintf(historicalResultTemplate, 41, 1, "pass", "2"),
		fmt.Sprintf(historicalResultTemplate, 42, 1, "fail", "5"))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	execute := func(cmd *cobra.Command, args ...string) string {
		assert.Equal(t, os.Stdout, cmd.OutOrStdout(), "detector JSON must not inherit the root command's stderr writer")
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append(args, "--detector", config, "--repo", "example/repo"))
		require.NoError(t, cmd.ExecuteContext(t.Context()))
		return out.String()
	}
	logs := execute(NewLogsCommand(), "detector", "--count", "2")
	audit := execute(NewAuditCommand(), "42", "41")
	assert.JSONEq(t, logs, audit)
	var report historicalDetectorReport
	require.NoError(t, json.Unmarshal([]byte(logs), &report))
	assert.Equal(t, detector.Detected, report.Evaluation.Status)
	assert.Equal(t, "count", report.Unit)
	assert.Empty(t, report.Exclusions)
}

func TestHistoricalDetectorRejectsMixedImplementations(t *testing.T) {
	t.Parallel()
	cfg := historicalDetectorConfig{Grader: "loops", Threshold: detector.ThresholdConfig{
		Mode: detector.Absolute, Direction: detector.Above, MinSamples: 1,
	}}
	d, cutoff, err := cfg.prepare()
	require.NoError(t, err)
	runs := []WorkflowRun{{DatabaseID: 2, Status: "completed"}, {DatabaseID: 1, Status: "completed"}}
	_, err = replayHistoricalDetector(t.Context(), cfg, d, cutoff, runs,
		func(_ context.Context, run WorkflowRun, _ string) (graderArtifactResult, string, error) {
			return graderArtifactResult{Value: json.RawMessage("1"), Implementation: graderArtifactImplementation{ID: "test", Version: int(run.DatabaseID)}}, "", nil
		})
	require.ErrorContains(t, err, "run 2")
	require.ErrorContains(t, err, "implementation, unit, or primary metric changed")
}
