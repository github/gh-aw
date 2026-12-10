//go:build !integration

package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/detector"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const historicalResultTemplate = `{"version":2,"run":{"id":"%d","attempt":%d},"results":[{"id":"loops","status":"%s","value":%s,"unit":"count","implementation":{"id":"test","version":2}}]}`

func detectorTestArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for name, content := range files {
		entry, err := writer.Create(name)
		require.NoError(t, err)
		_, err = entry.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return archive.Bytes()
}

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

	checkpointedSession := checkpointSessionForTest(unifiedDetectionTestHeader + event("grader", valid))
	require.NoError(t, os.WriteFile(filepath.Join(usage, "aw_session.jsonl"), []byte(checkpointedSession), 0o600))
	got, reason, err = readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.JSONEq(t, "0", string(got.Value))

	tampered := strings.Replace(checkpointedSession, `"value":0`, `"value":1`, 1)
	require.NoError(t, os.WriteFile(filepath.Join(usage, "aw_session.jsonl"), []byte(tampered), 0o600))
	_, _, err = readHistoricalDetectorRun(t.Context(), dir, run, "loops")
	require.ErrorContains(t, err, "checkpoint digest does not match")
}

func TestHistoricalDetectorConfigurationRequiresExplicitConfidenceBounds(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"grader":"loops","threshold":{"mode":"confidence","direction":"above","threshold":0,"min_samples":1,"alpha":0.05,"bounds":{"upper":1}}}`,
		`{"grader":"loops","threshold":{"mode":"confidence","direction":"above","threshold":0,"min_samples":1,"alpha":0.05,"bounds":{"lower":0}}}`,
		`{"grader":"loops","threshold":{"mode":"confidence","direction":"above","threshold":0,"min_samples":1,"alpha":0.05,"bounds":{"lower":null,"upper":1}}}`,
		`{"grader":"loops","threshold":{"mode":"confidence","direction":"above","threshold":0,"min_samples":1,"alpha":0.05,"bounds":{"lower":0,"upper":null}}}`,
	} {
		path := filepath.Join(t.TempDir(), "detector.json")
		require.NoError(t, os.WriteFile(path, []byte(raw), 0o600))
		_, err := loadHistoricalDetectorConfig(path)
		require.ErrorContains(t, err, "explicit lower and upper bounds")
	}
	path := filepath.Join(t.TempDir(), "detector.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"grader":"loops","threshold":{"mode":"confidence","direction":"above","threshold":0,"min_samples":1,"alpha":0.05,"bounds":{"lower":0,"upper":1}}}`), 0o600))
	_, err := loadHistoricalDetectorConfig(path)
	require.NoError(t, err)
}

func TestHistoricalDetectorScopeUsesConfiguredHost(t *testing.T) {
	t.Setenv("GITHUB_SERVER_URL", "")
	t.Setenv("GITHUB_ENTERPRISE_HOST", "")
	t.Setenv("GITHUB_HOST", "")
	t.Setenv("GH_HOST", "ghe.example.com")
	scope, err := historicalDetectorScope(t.Context(), "example/repo")
	require.NoError(t, err)
	assert.Equal(t, "ghe.example.com", scope.Host)

	scope, err = historicalDetectorScope(t.Context(), "explicit.example.com/example/repo")
	require.NoError(t, err)
	assert.Equal(t, "explicit.example.com", scope.Host)
}

func TestHistoricalDetectorRequiresCustomScriptDigest(t *testing.T) {
	t.Parallel()
	for _, implementationID := range []string{"gh-aw/custom-graders", "gh-aw/operational-value"} {
		t.Run(implementationID, func(t *testing.T) {
			raw := fmt.Sprintf(`{"version":2,"results":[{"id":"loops","status":"pass","value":1,"unit":"count","implementation":{"id":%q,"version":1}}]}`, implementationID)
			doc, err := decodeDetectorArtifact([]byte(raw))
			require.NoError(t, err)
			_, _, err = selectDetectorResult(doc, "loops")
			require.ErrorContains(t, err, "script digest")

			raw = strings.Replace(raw, `"version":1}`, `"version":1,"digest":"sha256:abc"}`, 1)
			doc, err = decodeDetectorArtifact([]byte(raw))
			require.NoError(t, err)
			result, reason, err := selectDetectorResult(doc, "loops")
			require.NoError(t, err)
			assert.Empty(t, reason)
			assert.Equal(t, "sha256:abc", result.Implementation.Digest)
		})
	}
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
	baselineZip := detectorTestArchive(t, map[string]string{
		"graders/grader_results.json": fmt.Sprintf(historicalResultTemplate, 41, 1, "pass", "2"),
	})
	baselineArchive := base64.StdEncoding.EncodeToString(baselineZip)
	currentZip := detectorTestArchive(t, map[string]string{
		"graders/grader_results.json": fmt.Sprintf(historicalResultTemplate, 42, 1, "fail", "5"),
	})
	currentArchive := base64.StdEncoding.EncodeToString(currentZip)
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
  "api "*"actions/workflows"*) printf '%%s\n' '%s' ;;
  "run list "*) printf '%%s\n' '[%s,%s]' ;;
  "api --paginate "*"runs/41/artifacts"*) printf '%%s\n' '{"id":4101,"name":"usage","size_in_bytes":%d}' ;;
  "api --paginate "*"runs/42/artifacts"*) printf '%%s\n' '{"id":4201,"name":"usage","size_in_bytes":%d}' ;;
  "api "*"runs/41 "*) printf '%%s\n' '%s' ;;
  "api "*"runs/42 "*) printf '%%s\n' '%s' ;;
  "api "*"artifacts/4101/zip"*) printf '%%s' '%s' | base64 -d ;;
  "api "*"artifacts/4201/zip"*) printf '%%s' '%s' | base64 -d ;;
  *) printf 'unexpected gh request: %%s\n' "$*" >&2; exit 1 ;;
esac
`, workflows, current, baseline, len(baselineZip), len(currentZip), baseline, current,
		baselineArchive, currentArchive)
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
	logs := execute(NewLogsCommand(), "detector", "--count", "2", "--max-storage", "1")
	audit := execute(NewAuditCommand(), "42", "41")
	assert.JSONEq(t, logs, audit)
	var report historicalDetectorReport
	require.NoError(t, json.Unmarshal([]byte(logs), &report))
	assert.Equal(t, detector.Detected, report.Evaluation.Status)
	assert.Equal(t, "count", report.Unit)
	assert.Empty(t, report.Exclusions)
}

func TestHistoricalDetectorSelectsTopLevelWorkflowCallArtifacts(t *testing.T) {
	topLevelArchive := base64.StdEncoding.EncodeToString(detectorTestArchive(t, map[string]string{
		"graders/grader_results.json": fmt.Sprintf(historicalResultTemplate, 77, 1, "pass", "5"),
	}))
	childArchive := base64.StdEncoding.EncodeToString(detectorTestArchive(t, map[string]string{
		"graders/grader_results.json": fmt.Sprintf(historicalResultTemplate, 77, 1, "pass", "999"),
	}))
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
  "api --paginate "*"runs/77/artifacts"*) printf '%%s\n%%s\n' '{"id":7001,"name":"call-900-usage","size_in_bytes":256}' '{"id":7002,"name":"call-901-usage","size_in_bytes":256}' ;;
  "api --paginate "*"attempts/1/jobs"*) printf '900\n' ;;
  "api "*"artifacts/7001/zip"*) printf '%%s' '%s' | base64 -d ;;
  "api "*"artifacts/7002/zip"*) printf '%%s' '%s' | base64 -d ;;
  *) printf 'unexpected gh request: %%s\n' "$*" >&2; exit 1 ;;
esac
`, topLevelArchive, childArchive)
	dir := testutil.TempDir(t, "detector-prefix-*")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	source := newDetectorRunSource(t.TempDir(), parser.GitHubURLComponents{Host: "github.com", Owner: "example", Repo: "repo"}, maxDetectorArtifactBytes)
	result, reason, err := source(t.Context(), WorkflowRun{DatabaseID: 77, Attempt: 1}, "loops")
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.JSONEq(t, "5", string(result.Value))
}

func TestDetectorArtifactFilteringAndExtractionLimits(t *testing.T) {
	dir := testutil.TempDir(t, "detector-artifact-filter-*")
	argsLog := filepath.Join(dir, "args.log")
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
printf '%%s\n' '{"id":12,"name":"usage","size_in_bytes":256}'
`, argsLog)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	artifacts, err := listDetectorArtifacts(t.Context(), 5, parser.GitHubURLComponents{Host: "github.com", Owner: "example", Repo: "repo"})
	require.NoError(t, err)
	require.Len(t, artifacts, 1)
	args, err := os.ReadFile(argsLog)
	require.NoError(t, err)
	assert.Contains(t, string(args), "select(.expired == false)")

	archivePath := filepath.Join(dir, "artifact.zip")
	require.NoError(t, os.WriteFile(archivePath, detectorTestArchive(t, map[string]string{
		"aw_session.jsonl":            unifiedDetectionTestHeader + `{"type":"irrelevant","data":{}}` + "\n",
		"graders/grader_results.json": "result",
		"unneeded/large-file":         "ignored",
	}), 0o600))
	runDir := t.TempDir()
	var extracted uint64
	require.NoError(t, extractDetectorArtifact(archivePath, runDir, "usage", maxDetectorExtractedBytes, &extracted))
	require.FileExists(t, filepath.Join(runDir, "usage", "aw_session.jsonl"))
	require.FileExists(t, filepath.Join(runDir, "usage", "graders", "grader_results.json"))
	assert.NoFileExists(t, filepath.Join(runDir, "usage", "unneeded", "large-file"))

	extracted = maxDetectorExtractedBytes
	require.ErrorContains(t, extractDetectorArtifact(archivePath, t.TempDir(), "usage", maxDetectorExtractedBytes, &extracted), "cumulative extracted-byte limit")

	var compressed bytes.Buffer
	writer := &detectorSizeWriter{writer: &compressed, limit: 2}
	n, err := writer.Write([]byte("zip"))
	require.ErrorContains(t, err, "compressed-byte limit")
	assert.Equal(t, 2, n)
	assert.True(t, writer.exceeded)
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

func TestHistoricalDetectorAccountsForSkippedAndCancelledRuns(t *testing.T) {
	t.Parallel()
	cfg := historicalDetectorConfig{Grader: "loops", Threshold: detector.ThresholdConfig{
		Mode: detector.Absolute, Direction: detector.Above, Threshold: 0, MinSamples: 1,
	}}
	d, cutoff, err := cfg.prepare()
	require.NoError(t, err)
	runs := []WorkflowRun{
		{DatabaseID: 1, Status: "completed", Conclusion: "skipped"},
		{DatabaseID: 2, Status: "completed", Conclusion: "cancelled"},
		{DatabaseID: 3, Status: "completed", Conclusion: "action_required"},
		{DatabaseID: 4, Status: "completed", Conclusion: "success"},
	}
	calls := 0
	report, err := replayHistoricalDetector(t.Context(), cfg, d, cutoff, runs,
		func(_ context.Context, _ WorkflowRun, _ string) (graderArtifactResult, string, error) {
			calls++
			return graderArtifactResult{ID: "loops", Value: json.RawMessage("1"), Unit: "count", Implementation: graderArtifactImplementation{ID: "test", Version: 1}}, "", nil
		})
	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.Equal(t, 1, report.Exclusions[exclusionRunSkipped])
	assert.Equal(t, 1, report.Exclusions[exclusionRunCancelled])
	assert.Equal(t, 1, report.Exclusions[exclusionRunNotDispatched])
}
