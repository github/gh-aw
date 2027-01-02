//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func deliveredFixtureRun(t *testing.T, manifest string) ProcessedRun {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run-42")
	require.NoError(t, os.Mkdir(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, safeOutputItemsManifestFilename), []byte(manifest), 0o600))
	return ProcessedRun{Run: WorkflowRun{
		DatabaseID: 42, Attempt: 1, WorkflowPath: ".github/workflows/test.lock.yml",
		Repository: "acme/repo", LogsPath: dir,
	}}
}

func TestLifecycleRetainedEvidenceDoesNotCrossAttempts(t *testing.T) {
	run := deliveredFixtureRun(t, `{"type":"add_comment","status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
	_, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(run.Run.LogsPath, safeOutputItemsManifestFilename)))
	run.Run.Attempt++
	report, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	assert.Empty(t, report.Delivery.Items)
	assert.Equal(t, "unavailable", report.Delivery.Coverage)
}

func TestLifecycleSessionMirrorsAndCollectionWarnings(t *testing.T) {
	manifest := `{"type":"add_comment","status":"success","timestamp":"2026-11-01T00:00:00Z"}`
	run := deliveredFixtureRun(t, manifest)
	first, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	require.Len(t, first.Records, 1)
	require.NoError(t, os.Remove(filepath.Join(run.Run.LogsPath, safeOutputItemsManifestFilename)))
	session := unifiedDetectionTestHeader +
		`{"type":"workflow.info","provenance":{"component":"workflow"},"data":{"runId":42,"runAttempt":1,"repository":"acme/repo","serverUrl":"https://github.com"}}` + "\n" +
		`{"type":"safe_output.result","provenance":{"component":"safe_output","phase":"safe_outputs","path":"safe-output-items.jsonl"},"data":` + manifest + "}\n"
	path := filepath.Join(run.Run.LogsPath, "aw_session.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(session), 0o600))
	replay, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	require.Len(t, replay.Records, 1)
	assert.Equal(t, first.Records[0].ID, replay.Records[0].ID)
	require.NoError(t, os.WriteFile(path, []byte(session+`{"type":"session.collection_warning","data":{"path":"safe-output-items.jsonl","code":"invalid_json"}}`+"\n"), 0o600))
	partial, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	assert.Len(t, partial.Delivery.Items, 1)
	assert.Equal(t, "partial", partial.Delivery.Coverage)
	require.NoError(t, os.WriteFile(path, []byte(session+unifiedDetectionTestHeader), 0o600))
	_, err = collectRunLifecycle(t.Context(), run, nil, false, false)
	require.ErrorContains(t, err, "repeated format headers")
}

func TestLifecycleManifestAdoptionWhenSessionLacksWorkflowInfo(t *testing.T) {
	installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/pulls/42) printf '%s' '{"html_url":"https://github.com/acme/repo/pull/42","state":"closed","merged":true,"merged_at":"2026-11-02T00:00:00Z","merged_by":{"login":"alice","type":"User"},"user":{"login":"github-actions[bot]"}}' ;;
repos/acme/repo/collaborators/alice/permission) printf '%s' '{"permission":"write"}' ;;
*) exit 1 ;;
esac`)
	run := deliveredFixtureRun(t, `{"type":"create_pull_request","number":42,"status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
	usage := filepath.Join(run.Run.LogsPath, "usage")
	require.NoError(t, os.Mkdir(usage, 0o700))
	session := unifiedDetectionTestHeader +
		`{"type":"safe_output.result","provenance":{"component":"safe_output","phase":"safe_outputs","path":"unverified-items.jsonl"},"data":{"type":"create_pull_request","number":99,"status":"success","timestamp":"2026-11-01T00:00:00Z"}}` + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(usage, "aw_session.jsonl"), []byte(session), 0o600))
	report, err := collectRunOutcomes(t.Context(), run, nil, false)
	require.NoError(t, err)
	assert.Equal(t, "partial", report.Coverage)
	assert.Equal(t, "partial", report.Delivery.Coverage)
	assert.Contains(t, report.EvalError, "missing workflow.info")
	require.Len(t, report.Records, 1, "unverified session items must be discarded")
	assert.Equal(t, "https://github.com/acme/repo/pull/42", report.Records[0].TargetURL)
	adoption := report.Records[0].Adoption
	require.Equal(t, "available", adoption.Coverage, adoption.Error)
	assert.Equal(t, "explicit_human", adoption.AcceptanceKind)
	assert.Equal(t, "github-api", adoption.Source)
	assert.True(t, adoption.HumanVerified)
}

func TestLifecycleCacheRejectsTruncationAndHonorsLockCancellation(t *testing.T) {
	run := deliveredFixtureRun(t, `{"type":"add_comment","status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
	_, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	path := lifecycleStorePath(run.Run.LogsPath)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(content, []byte(`{"schema_version":`)...), 0o600))
	_, err = loadLifecycleCache(run.Run.LogsPath)
	require.ErrorContains(t, err, "decode retained lifecycle evidence")
	unlock, err := lockLifecycleCache(t.Context(), run.Run.LogsPath)
	require.NoError(t, err)
	defer unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = lockLifecycleCache(ctx, run.Run.LogsPath)
	require.ErrorIs(t, err, context.Canceled)
}

func TestLifecycleLogsBudgetUsesTargetHostAndStopsBeforeRequest(t *testing.T) {
	calls := installOutcomeAPIFixture(t, "exit 1\n")
	original := fetchRateLimitForHostFunc
	t.Cleanup(func() { fetchRateLimitForHostFunc = original })
	fetchRateLimitForHostFunc = func(_ context.Context, host string) (rateLimitResource, error) {
		assert.Equal(t, "ghe.example.com", host)
		return rateLimitResource{Limit: 5000, Used: 100, Reset: time.Now().Add(time.Hour).Unix()}, nil
	}
	ctx, cancel := lifecycleLogsContext(t.Context(), 1, 1, 100)
	defer cancelLogsDownload(cancel)
	networkCtx, ok := ctx.Value(lifecycleNetworkContextKey{}).(context.Context)
	require.True(t, ok)
	deadline, ok := networkCtx.Deadline()
	require.True(t, ok)
	assert.WithinDuration(t, time.Now().Add(time.Second), deadline, 100*time.Millisecond)
	for _, request := range []func(context.Context, string, []string) ([]byte, error){requestLifecycleAPI, requestBoundedLifecycleAPI} {
		_, err := request(ctx, "ghe.example.com/acme/repo", []string{"api", "repos/acme/repo/issues/42"})
		require.ErrorIs(t, err, errLogsAPIRateLimitReached)
	}
	_, err := os.Stat(calls)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLifecycleDeliveryDoesNotQueryDisposition(t *testing.T) {
	calls := installOutcomeAPIFixture(t, "exit 1\n")
	var rows []string
	for _, status := range []string{"success", "failed", "skipped", "staged", "deferred", "cancelled"} {
		rows = append(rows, `{"type":"create_issue","status":"`+status+`","number":42,"timestamp":"2026-11-01T00:00:00Z"}`)
	}
	run := deliveredFixtureRun(t, strings.Join(rows, "\n"))
	report, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	assert.Empty(t, report.Items)
	require.Len(t, report.Delivery.Items, 1)
	assert.Equal(t, "complete", report.Delivery.Coverage)
	_, err = os.Stat(calls)
	require.ErrorIs(t, err, os.ErrNotExist)
	retained, err := loadLifecycleCache(run.Run.LogsPath)
	require.NoError(t, err)
	assert.Len(t, retained, 1)
	info, err := os.Stat(lifecycleStorePath(run.Run.LogsPath))
	require.NoError(t, err)
	assert.Zero(t, info.Mode().Perm()&0o077)
}

func TestLifecyclePullRequestFallbackIssueIsNotPRAdoption(t *testing.T) {
	calls := installOutcomeAPIFixture(t, "exit 1\n")
	run := deliveredFixtureRun(t, `{"type":"create_pull_request","number":42,"repo":"acme/repo","url":"https://github.com/acme/repo/issues/42","status":"success","metadata":{"fallback_used":true},"timestamp":"2026-11-01T00:00:00Z"}`)
	delivery, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	require.Len(t, delivery.Delivery.Items, 1)
	assert.Equal(t, "complete", delivery.Delivery.Coverage)
	assert.Equal(t, "create_pull_request_fallback_issue", delivery.Delivery.Items[0].Type)
	assert.Equal(t, "https://github.com/acme/repo/issues/42", delivery.Delivery.Items[0].TargetURL)

	for _, retainedOnly := range []bool{false, true} {
		if retainedOnly {
			require.NoError(t, os.Remove(filepath.Join(run.Run.LogsPath, safeOutputItemsManifestFilename)))
		}
		report, err := collectRunOutcomes(t.Context(), run, nil, false)
		require.NoError(t, err)
		require.Len(t, report.Items, 1)
		assert.Equal(t, "complete", report.Coverage)
		assert.Equal(t, "create_pull_request_fallback_issue", report.Items[0].Type)
		assert.Equal(t, "not_applicable", report.Items[0].Adoption.State)
		assert.Empty(t, report.Items[0].Adoption.AcceptanceKind)
		assert.Zero(t, report.Summary.Accepted)
		assert.Equal(t, 1, report.Summary.NotApplicable)
		assert.Equal(t, delivery.Delivery.Items[0].ID, report.Items[0].ItemID)
		assert.Empty(t, retainedLifecycleDue(map[string]lifecycle.Record{report.Records[0].ID: report.Records[0]}, "acme/repo", "github.com", time.Now()))
	}
	_, err = os.Stat(calls)
	require.ErrorIs(t, err, os.ErrNotExist, "fallback issues must not query PR or issue adoption")
}

func TestLifecyclePullRequestFallbackIssueRequiresBoundIdentity(t *testing.T) {
	t.Run("missing issue number", func(t *testing.T) {
		item := CreatedItemReport{
			Type: "create_pull_request", URL: "https://github.com/acme/repo/issues/invalid",
			Timestamp: "2026-11-01T00:00:00Z", Metadata: map[string]any{"fallback_used": true},
		}
		_, err := lifecycleFromItem(WorkflowRun{}, item, "acme/repo", "github.com")
		require.ErrorContains(t, err, "fallback issue requires a valid issue number")
	})
	t.Run("missing execution result URL", func(t *testing.T) {
		item := CreatedItemReport{
			Type: "create_pull_request", Number: 42, Repo: "acme/repo",
			Timestamp: "2026-11-01T00:00:00Z", Metadata: map[string]any{"fallback_used": true},
		}
		_, err := lifecycleFromItem(WorkflowRun{}, item, "acme/repo", "github.com")
		require.ErrorContains(t, err, "fallback issue requires an execution result URL")
	})
	for _, tc := range []struct {
		name, url string
		marker    any
	}{
		{"missing marker", "https://github.com/acme/repo/issues/42", nil},
		{"false marker", "https://github.com/acme/repo/issues/42", false},
		{"string marker", "https://github.com/acme/repo/issues/42", "true"},
		{"wrong host", "https://other.example/acme/repo/issues/42", true},
		{"wrong repository", "https://github.com/acme/other/issues/42", true},
		{"wrong number", "https://github.com/acme/repo/issues/43", true},
		{"pull URL with fallback marker", "https://github.com/acme/repo/pull/42", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := CreatedItemReport{
				Type: "create_pull_request", Number: 42, Repo: "acme/repo", URL: tc.url,
				Timestamp: "2026-11-01T00:00:00Z", EvidenceID: "result:1",
				Metadata: map[string]any{"fallback_used": tc.marker},
			}
			_, err := lifecycleFromItem(WorkflowRun{DatabaseID: 42, Attempt: 1}, item, "acme/repo", "github.com")
			require.Error(t, err)
			if tc.name == "wrong host" {
				assert.Contains(t, err.Error(), "host")
			} else {
				assert.Contains(t, err.Error(), "delivered proposal URL conflicts with its repository or number")
			}
		})
	}
	for _, tc := range []struct {
		name, repo, url string
	}{
		{"case-insensitive host and repository", "acme/repo", "https://GITHUB.COM/Acme/Repo/issues/42"},
		{"redirected issue repository", "failure-owner/failure-repo", "https://github.com/failure-owner/failure-repo/issues/42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := CreatedItemReport{
				Type: "create_pull_request", Number: 42, Repo: tc.repo, URL: tc.url,
				Timestamp: "2026-11-01T00:00:00Z", EvidenceID: "result:1",
				Metadata: map[string]any{"fallback_used": true},
			}
			record, err := lifecycleFromItem(WorkflowRun{DatabaseID: 42, Attempt: 1}, item, "acme/repo", "github.com")
			require.NoError(t, err)
			assert.Equal(t, "create_pull_request_fallback_issue", record.Type)
			expectedURL := strings.Replace(tc.url, "GITHUB.COM", "github.com", 1)
			assert.Equal(t, expectedURL, record.TargetURL)
		})
	}
}

func TestLifecyclePullRequestFallbackIssueFromSessionOnly(t *testing.T) {
	calls := installOutcomeAPIFixture(t, "exit 1\n")
	run := deliveredFixtureRun(t, "")
	require.NoError(t, os.Remove(filepath.Join(run.Run.LogsPath, safeOutputItemsManifestFilename)))
	session := unifiedDetectionTestHeader +
		`{"type":"workflow.info","provenance":{"component":"workflow"},"data":{"runId":42,"runAttempt":1,"repository":"acme/repo","serverUrl":"https://github.com"}}` + "\n" +
		`{"type":"safe_output.result","timestamp":"2026-11-01T00:00:00Z","provenance":{"component":"safe_output","phase":"safe_outputs","path":"safe-output-items.jsonl"},"data":{"type":"create_pull_request","number":42,"repo":"acme/repo","url":"https://github.com/acme/repo/issues/42","status":"success","metadata":{"fallback_used":true}}}` + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(run.Run.LogsPath, "aw_session.jsonl"), []byte(session), 0o600))

	report, err := collectRunOutcomes(t.Context(), run, nil, false)
	require.NoError(t, err)
	assert.Equal(t, "complete", report.Delivery.Coverage)
	require.Len(t, report.Delivery.Items, 1)
	assert.Equal(t, "create_pull_request_fallback_issue", report.Delivery.Items[0].Type)
	assert.Equal(t, "https://github.com/acme/repo/issues/42", report.Delivery.Items[0].TargetURL)
	require.Len(t, report.Items, 1)
	assert.Equal(t, "not_applicable", report.Items[0].Adoption.State)
	assert.Zero(t, report.Summary.Accepted)
	_, err = os.Stat(calls)
	require.ErrorIs(t, err, os.ErrNotExist, "session-only fallback issues must not query adoption")
}

func TestLifecycleProposalRequiresDecisionEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, decision, state, coverage, kind string
	}{
		{"human", `"closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"alice","type":"User"}`, "accepted", "available", "explicit_human"},
		{"bot", `"closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"stale[bot]","type":"Bot"}`, "accepted", "available", "automation"},
		{"bot without login", `"closed_at":"2026-11-02T00:00:00Z","closed_by":{"type":"Bot"}`, "unknown", "available", ""},
		{"missing clock", `"closed_by":{"login":"alice","type":"User"}`, "unknown", "available", ""},
		{"publisher", `"closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"publisher","type":"User"}`, "unknown", "available", ""},
		{"missing actor", `"closed_at":"2026-11-02T00:00:00Z"`, "unknown", "available", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/issues/42) printf '%s' '{"html_url":"https://github.com/acme/repo/issues/42","state":"closed","state_reason":"completed","user":{"login":"publisher"},`+tc.decision+`}' ;;
repos/acme/repo/collaborators/alice/permission) printf '%s' '{"permission":"write"}' ;;
*) exit 1 ;;
esac`)
			run := deliveredFixtureRun(t, `{"type":"create_issue","number":42,"status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
			report, err := collectRunOutcomes(t.Context(), run, nil, false)
			require.NoError(t, err)
			require.Len(t, report.Items, 1)
			assert.Equal(t, tc.state, report.Items[0].Adoption.State)
			assert.Equal(t, tc.coverage, report.Items[0].Adoption.Coverage)
			assert.Equal(t, tc.kind, report.Items[0].Adoption.AcceptanceKind)
			assert.Equal(t, tc.kind == "explicit_human", report.Items[0].Adoption.HumanVerified)
		})
	}
}

func TestLifecycleProposalRecordsAutomationResolution(t *testing.T) {
	for _, tc := range []struct {
		name, output, pull, issue, state, signal, actor string
	}{
		{
			name: "merged pull request", output: "create_pull_request",
			pull:  `{"html_url":"https://github.com/acme/repo/pull/42","state":"closed","merged":true,"merged_at":"2026-11-02T00:00:00Z","merged_by":{"login":"github-actions[bot]","type":"Bot"},"user":{"login":"github-actions[bot]"}}`,
			state: "accepted", signal: "merged", actor: "github-actions[bot]",
		},
		{
			name: "closed pull request", output: "create_pull_request",
			pull:  `{"html_url":"https://github.com/acme/repo/pull/42","state":"closed","merged":false,"closed_at":"2026-11-02T00:00:00Z","user":{"login":"github-actions[bot]"}}`,
			issue: `{"closed_by":{"login":"stale[bot]","type":"Bot"}}`,
			state: "rejected", signal: "closed_without_merge", actor: "stale[bot]",
		},
		{
			name: "issue closed as not planned", output: "create_issue",
			issue: `{"html_url":"https://github.com/acme/repo/issues/42","state":"closed","state_reason":"not_planned","closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"stale[bot]","type":"Bot"}}`,
			state: "rejected", signal: "closed_not_planned", actor: "stale[bot]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/pulls/42) printf '%s' '`+tc.pull+`' ;;
repos/acme/repo/issues/42) printf '%s' '`+tc.issue+`' ;;
*) exit 1 ;;
esac`)
			run := deliveredFixtureRun(t, `{"type":"`+tc.output+`","number":42,"status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
			report, err := collectRunOutcomes(t.Context(), run, nil, false)
			require.NoError(t, err)
			require.Len(t, report.Items, 1)
			adoption := report.Items[0].Adoption
			require.NotNil(t, adoption)
			assert.Equal(t, tc.state, adoption.State)
			assert.Equal(t, tc.signal, adoption.Signal)
			assert.Equal(t, "automation", adoption.AcceptanceKind)
			assert.Equal(t, lifecycle.Actor{Login: tc.actor, Type: "Bot"}, adoption.Actor)
			assert.False(t, adoption.HumanVerified)
			assert.Equal(t, tc.state == "accepted", report.Summary.AcceptedAutomation == 1)
			assert.Equal(t, tc.state == "rejected", report.Summary.Rejected == 1)
			assert.Zero(t, report.Summary.AcceptedHuman)
			assert.Zero(t, report.Summary.Lifecycle)
			retained, err := loadLifecycleCache(run.Run.LogsPath)
			require.NoError(t, err)
			require.Len(t, retained, 1)
			for _, record := range retained {
				assert.True(t, adoption.Equal(record.Adoption), "retained adoption must keep the automation actor and resolution")
			}
		})
	}
}

func TestLifecycleReviewPublicationIsNotRejectedByParentClosure(t *testing.T) {
	for _, tc := range []struct{ reviewState, adoption, survival string }{
		{"CHANGES_REQUESTED", "accepted", "unknown"},
		{"DISMISSED", "rejected", "reversed"},
	} {
		t.Run(tc.reviewState, func(t *testing.T) {
			installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/pulls/42) printf '%s' '{"state":"closed","merged":false}' ;;
repos/acme/repo/pulls/42/reviews) printf '%s' '[[{"id":7,"state":"`+tc.reviewState+`","submitted_at":"2026-11-01T00:00:00Z"}]]' ;;
*) exit 1 ;;
esac`)
			run := deliveredFixtureRun(t, `{"type":"submit_pull_request_review","number":42,"status":"success","metadata":{"review_id":7},"timestamp":"2026-11-01T00:00:00Z"}`)
			report, err := collectRunOutcomes(t.Context(), run, nil, false)
			require.NoError(t, err)
			require.Len(t, report.Items, 1)
			require.NotNil(t, report.Items[0].Adoption)
			assert.Equal(t, tc.adoption, report.Items[0].Adoption.State)
			assert.Equal(t, tc.survival, report.Items[0].Survival.State)
			_, err = loadLifecycleCache(run.Run.LogsPath)
			require.NoError(t, err)
		})
	}
}

func TestLifecycleRetentionReopeningAndDeliveryReplay(t *testing.T) {
	response := filepath.Join(t.TempDir(), "issue.json")
	t.Setenv("GH_AW_LIFECYCLE_RESPONSE", response)
	installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/issues/42) cat "$GH_AW_LIFECYCLE_RESPONSE" ;;
repos/acme/repo/collaborators/alice/permission) printf '%s' '{"permission":"write"}' ;;
*) exit 1 ;;
esac`)
	run := deliveredFixtureRun(t, `{"type":"create_issue","number":42,"status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
	require.NoError(t, os.WriteFile(response, []byte(`{"html_url":"https://github.com/acme/repo/issues/42","state":"closed","state_reason":"completed","closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"alice","type":"User"}}`), 0o600))
	first, err := collectRunOutcomes(t.Context(), run, nil, false)
	require.NoError(t, err)
	require.Equal(t, 1, first.Summary.AcceptedHuman)
	replay, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	require.Equal(t, first.Records[0].Adoption, replay.Records[0].Adoption)
	require.NoError(t, os.Remove(filepath.Join(run.Run.LogsPath, safeOutputItemsManifestFilename)))
	require.NoError(t, os.WriteFile(response, []byte(`{"html_url":"https://github.com/acme/repo/issues/42","state":"open"}`), 0o600))
	refreshed, err := collectRunOutcomes(t.Context(), run, nil, false)
	require.NoError(t, err)
	require.Len(t, refreshed.Items, 1)
	assert.Equal(t, first.Items[0].ItemID, refreshed.Items[0].ItemID)
	assert.Equal(t, "reopened", refreshed.Items[0].ReversalSignal)
	assert.Equal(t, "reversed", refreshed.Items[0].Survival.State)
	assert.Empty(t, refreshed.Items[0].ReversedAt, "polling time is not a reversal event clock")
}

func TestLifecycleCachedJSONLRoundTripAndConflict(t *testing.T) {
	run := deliveredFixtureRun(t, `{"type":"add_comment","status":"success","timestamp":"2026-11-01T00:00:00Z"}`)
	report, err := collectRunLifecycle(t.Context(), run, nil, false, false)
	require.NoError(t, err)
	cachePath := filepath.Join(t.TempDir(), "logs.jsonl")
	writer := newCachedLogsJSONLWriter(cachePath)
	require.NoError(t, cacheLogsLifecycles(writer, []OutcomesData{report}))
	cache, err := loadCachedLogsJSONL(cachePath)
	require.NoError(t, err)
	require.Len(t, cache.lifecycles, 1)
	var record lifecycle.Record
	for _, item := range cache.lifecycles {
		record = item
	}
	assert.Equal(t, report.Records[0], record)
	record.Delivery.State = "requested"
	require.NoError(t, writer.AppendLifecycle(record))
	_, err = loadCachedLogsJSONL(cachePath)
	require.ErrorContains(t, err, "invalid lifecycle")
}

func TestLifecycleEpisodeBudgetCountsPagination(t *testing.T) {
	rows := make([]map[string]int, 100)
	for i := range rows {
		rows[i] = map[string]int{"id": i}
	}
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	calls := installOutcomeAPIFixture(t, "printf '%s' '"+string(body)+"'\n")
	report := &EpisodeRetrieval{Host: "github.com", Repositories: []string{"acme/repo"}, MaxAPIRequests: 1}
	ctx := context.WithValue(t.Context(), lifecycleAPIBudgetKey{}, &lifecycleAPIBudget{report: report})
	_, err = ghAPIGetArray(ctx, "issues/42/events", "github.com/acme/repo")
	require.ErrorContains(t, err, errEpisodeAPILimit.Error())
	assert.Equal(t, 1, report.APIRequests)
	assert.Len(t, outcomeAPICalls(t, calls), 1)
	assert.Contains(t, report.StopReasons, "api_request_limit")
	_, err = ghAPIGet(ctx, "issues/42", "github.com/other/repo")
	require.ErrorContains(t, err, "outside the episode")
	assert.Len(t, outcomeAPICalls(t, calls), 1)
}

func TestLifecycleSessionAttemptEncodings(t *testing.T) {
	for _, tt := range []struct {
		name   string
		fields string
		valid  bool
	}{
		{"camel number", `"runAttempt":1`, true},
		{"camel string", `"runAttempt":"1"`, true},
		{"snake number", `"run_attempt":1`, true},
		{"snake string", `"run_attempt":"1"`, true},
		{"matching aliases", `"runAttempt":"1","run_attempt":1`, true},
		{"different attempt", `"runAttempt":"2"`, false},
		{"conflicting aliases", `"runAttempt":1,"run_attempt":"2"`, false},
		{"invalid string", `"runAttempt":"bad"`, false},
		{"fraction", `"runAttempt":1.5`, false},
		{"zero", `"runAttempt":0`, false},
		{"negative", `"runAttempt":-1`, false},
		{"null", `"runAttempt":null`, false},
		{"missing", `"other":1`, false},
		{"overflow", `"runAttempt":"99999999999999999999999"`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manifest := `{"type":"add_comment","status":"success","timestamp":"2026-11-01T00:00:00Z"}`
			run := deliveredFixtureRun(t, manifest)
			session := unifiedDetectionTestHeader +
				`{"type":"workflow.info","provenance":{"component":"workflow"},"data":{"runId":42,` + tt.fields + `,"repository":"acme/repo","serverUrl":"https://github.com"}}` + "\n" +
				`{"type":"safe_output.result","provenance":{"component":"safe_output","phase":"safe_outputs","path":"safe-output-items.jsonl"},"data":` + manifest + "}\n"
			require.NoError(t, os.WriteFile(filepath.Join(run.Run.LogsPath, "aw_session.jsonl"), []byte(session), 0o600))
			items, found, err := readLifecycleItems(t.Context(), run)
			if !tt.valid {
				require.Error(t, err)
				assert.False(t, found)
				assert.Empty(t, items)
				return
			}
			require.NoError(t, err)
			assert.True(t, found)
			require.Len(t, items, 1)
			assert.Equal(t, "add_comment", items[0].Type)
		})
	}
}

func TestLifecycleSessionRunIdentityEncodings(t *testing.T) {
	for _, tt := range []struct {
		fields string
		valid  bool
	}{
		{`"runId":9007199254740993`, true},
		{`"runId":"9007199254740993"`, true},
		{`"run_id":9007199254740993`, true},
		{`"run_id":"9007199254740993"`, true},
		{`"runId":9007199254740993,"run_id":"9007199254740993"`, true},
		{`"runId":9007199254740992`, false},
		{`"runId":9007199254740992,"run_id":"9007199254740993"`, false},
		{`"runId":9.5`, false},
		{`"runId":null`, false},
		{`"runId":"99999999999999999999999"`, false},
	} {
		t.Run(tt.fields, func(t *testing.T) {
			run := deliveredFixtureRun(t, "")
			run.Run.DatabaseID = 9007199254740993
			session := unifiedDetectionTestHeader +
				`{"type":"workflow.info","provenance":{"component":"workflow"},"data":{` + tt.fields + `,"runAttempt":1,"repository":"acme/repo","serverUrl":"https://github.com"}}` + "\n" +
				`{"type":"workflow.job_result","provenance":{"component":"workflow"},"data":{"jobId":"safe_outputs","result":"skipped"}}` + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(run.Run.LogsPath, "aw_session.jsonl"), []byte(session), 0o600))
			items, found, err := readLifecycleItems(t.Context(), run)
			assert.Empty(t, items)
			if !tt.valid {
				require.Error(t, err)
				assert.False(t, found)
				return
			}
			require.NoError(t, err)
			assert.True(t, found)
		})
	}
}
