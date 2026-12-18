//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

func auditAgBOMInventoryHash(t *testing.T, data []byte) string {
	t.Helper()
	var document struct {
		Extension struct {
			Hash string `json:"inventory_sha256"`
		} `json:"x-gh-aw"`
	}
	require.NoError(t, json.Unmarshal(data, &document))
	require.Len(t, document.Extension.Hash, 64)
	return document.Extension.Hash
}

func TestAuditBOMUsesOriginalTerminalCheckpoint(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/public/schemas/session-checkpoint-vectors.json")
	require.NoError(t, err)
	var fixture struct {
		Vectors []struct {
			ID, Prefix, Digest string
			EventCount         int
		}
	}
	require.NoError(t, json.Unmarshal(data, &fixture))
	dir := t.TempDir()
	path := filepath.Join(dir, "aw_session.jsonl")
	cfg := auditRunConfig{runID: 42, outputDir: dir}
	fetch := func(context.Context, string) ([]byte, error) {
		t.Fatal("header-only session cannot authorize historical retrieval")
		return nil, nil
	}
	for _, vector := range fixture.Vectors {
		if vector.ID != "header-only" {
			continue
		}
		checkpoint, err := json.Marshal(map[string]any{
			"type":       "session.checkpoint",
			"data":       map[string]any{"algorithm": "sha256", "digest": vector.Digest, "eventCount": vector.EventCount, "version": 1},
			"provenance": map[string]any{"component": "collector", "phase": "conclusion", "path": "usage/aw_session.jsonl", "index": vector.EventCount},
		})
		require.NoError(t, err)
		finalized := append(append([]byte(vector.Prefix), checkpoint...), '\n')
		require.NoError(t, os.WriteFile(path, finalized, 0o600))
		require.NoError(t, exportAuditBOMWithFetch(t.Context(), cfg, fetch))
		verified, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
		require.NoError(t, err)
		require.Contains(t, string(verified), `"uas_integrity":"verified"`)
		require.Contains(t, string(verified), `"digest":"`+vector.Digest+`"`)
		require.Contains(t, string(verified), `"eventCount":1`)
		require.NotContains(t, string(verified), `"sbom_sha256"`)

		require.NoError(t, os.WriteFile(path, bytes.Replace(finalized, []byte(`"version":1`), []byte(`"version":9`), 1), 0o600))
		require.ErrorContains(t, exportAuditBOMWithFetch(t.Context(), cfg, fetch), "invalid UAS checkpoint evidence")
		require.NoFileExists(t, filepath.Join(dir, auditOBOMName))

		require.NoError(t, os.WriteFile(path, []byte(vector.Prefix), 0o600))
		require.NoError(t, exportAuditBOMWithFetch(t.Context(), cfg, fetch))
		legacy, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
		require.NoError(t, err)
		require.Contains(t, string(legacy), `"uas_integrity":"unverified"`)
		require.NotContains(t, string(legacy), `"uas_checkpoint"`)
		require.Equal(t, auditAgBOMInventoryHash(t, verified), auditAgBOMInventoryHash(t, legacy))
		return
	}
	t.Fatal("header-only upstream checkpoint vector is missing")
}

func TestAuditBOMAvailabilityAndUsageAreIndependent(t *testing.T) {
	t.Parallel()
	for _, engine := range []string{"copilot", "claude", "codex"} {
		t.Run(engine, func(t *testing.T) {
			info := auditBOMTestInfo()
			info["runAttempt"] = 2
			info["cacheMemory"] = true
			info["subagentModels"] = []map[string]string{{"name": "reviewer", "model": "small"}}
			dir := t.TempDir()
			inventory := `{"type":"mcp.inventory","data":{"runId":"42","runAttempt":"2","servers":[{"name":"github","availability":"available","version":"1.2.3","endpoint":"urn:gh-aw:mcp-gateway:github","tools":["read_issue","list_issues"]}]},"provenance":{"component":"mcp","phase":"agent","path":"mcp-logs/runtime-inventory.json"}}` + "\n"
			init := auditBOMTestEvent("session.init", "agent", map[string]any{"sourceEngine": engine, "sessionId": "native-session-1", "availableTools": []string{"view"}})
			auditBOMTestSession(t, dir, nil, inventory, auditBOMTestEvent("workflow.info", "workflow", info), init)
			first, err := readAuditAgBOMEvidence(t.Context(), dir, 42)
			require.NoError(t, err)
			withoutUse, err := exportAuditAgBOM(first, 42, time.Unix(100, 0))
			require.NoError(t, err)
			auditBOMTestSession(t, dir, info, inventory, init, auditBOMTestEvent("tool.execution_start", "agent", map[string]any{
				"toolName": "read_issue", "mcpServerName": "github", "arguments": "runtime-secret",
			}), auditBOMTestEvent("history.retrieval", "agent", map[string]any{"status": "success"}))
			second, err := readAuditAgBOMEvidence(t.Context(), dir, 42)
			require.NoError(t, err)
			withUse, err := exportAuditAgBOM(second, 43, time.Unix(200, 0))
			require.NoError(t, err)
			require.Equal(t, auditAgBOMInventoryHash(t, withoutUse), auditAgBOMInventoryHash(t, withUse))
			require.NotEqual(t, withoutUse, withUse)
			unused, err := auditComponentID("tool", "github", "list_issues")
			require.NoError(t, err)
			used, err := auditComponentID("tool", "github", "read_issue")
			require.NoError(t, err)
			require.Contains(t, string(withUse), `"id":"`+unused+`"`)
			var document struct {
				Extension struct {
					Usage map[string][]string
				} `json:"x-gh-aw"`
			}
			require.NoError(t, json.Unmarshal(withUse, &document))
			require.Contains(t, document.Extension.Usage["used"], used)
			require.NotContains(t, document.Extension.Usage["used"], unused)
			require.Contains(t, string(withUse), `"name":"session-history"`)
			require.Contains(t, string(withUse), `"available":true`)
			require.Contains(t, string(withUse), `"session_id":"native-session-1"`)
			require.Contains(t, string(withUse), `"name":"cache-memory"`)
			require.Contains(t, string(withUse), `"name":"reviewer"`)
			require.NotContains(t, string(withUse), "runtime-secret")
			auditBOMTestSession(t, dir, info, init, auditBOMTestEvent("session.init", "agent", map[string]any{
				"sourceEngine": engine, "availableTools": []string{"replacement"},
			}))
			changed, err := readAuditAgBOMEvidence(t.Context(), dir, 42)
			require.NoError(t, err)
			require.Equal(t, []auditInventoryChange{{Source: "agent:" + engine, Added: []string{"agent-native/replacement"}, Removed: []string{"agent-native/view"}}}, changed.changes)
		})
	}
}

const auditBOMTestSHA = "1234567890123456789012345678901234567890"
const auditBOMTestRef = "other/reusable/.github/workflows/test.lock.yml@refs/heads/release"

func auditBOMTestEvent(kind, component string, data any) string {
	event := map[string]any{"type": kind, "data": data, "provenance": map[string]string{"component": component, "phase": "agent"}}
	content, _ := json.Marshal(event)
	return string(content) + "\n"
}

func auditBOMTestSession(t *testing.T, dir string, info map[string]any, events ...string) {
	t.Helper()
	content := auditBOMTestEvent("session.format", "collector", map[string]any{"version": 1})
	if info != nil {
		content += auditBOMTestEvent("workflow.info", "workflow", info)
	}
	content += strings.Join(events, "")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "aw_session.jsonl"), []byte(content), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, runAPIResponseFileName), []byte(auditBOMTestProvenance()), 0o600))
}

func auditBOMTestProvenance() string {
	return `{"id":42,"repository":{"full_name":"caller/repo"},"path":".github/workflows/caller.yml","referenced_workflows":[{"path":"` + auditBOMTestRef + `","sha":"` + auditBOMTestSHA + `"}]}`
}

func auditBOMTestInfo() map[string]any {
	return map[string]any{"runId": "42", "workflowRef": auditBOMTestRef, "workflowSha": auditBOMTestSHA}
}

func TestAuditBOMExecutionProvenance(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		info       map[string]any
		provenance string
		wantSHA    string
	}{
		{"runtime workflow SHA not PR head", auditBOMTestInfo(), `{"id":42,"repository":{"full_name":"other/reusable"},"path":".github/workflows/test.lock.yml","head_sha":"` + strings.Repeat("a", 40) + `"}`, auditBOMTestSHA},
		{"immutable workflow ref", map[string]any{"workflow_id": strings.Replace(auditBOMTestRef, "refs/heads/release", auditBOMTestSHA, 1)}, `{"id":42,"repository":{"full_name":"other/reusable"},"path":".github/workflows/test.lock.yml"}`, auditBOMTestSHA},
		{"reusable recorded execution", map[string]any{"workflowRef": auditBOMTestRef}, `{"id":42,"head_sha":"` + strings.Repeat("b", 40) + `","referenced_workflows":[{"path":"` + auditBOMTestRef + `","sha":"` + auditBOMTestSHA + `"}]}`, auditBOMTestSHA},
		{"mutable ref has no revision", map[string]any{"workflowRef": auditBOMTestRef}, `{"id":42,"head_sha":"` + auditBOMTestSHA + `"}`, ""},
		{"unrelated reusable workflow", map[string]any{"workflowRef": auditBOMTestRef}, `{"id":42,"referenced_workflows":[{"path":"other/reusable/.github/workflows/wrong.yml@refs/heads/release","sha":"` + auditBOMTestSHA + `"}]}`, ""},
		{"wrong run cache", map[string]any{"workflowRef": auditBOMTestRef}, `{"id":41,"referenced_workflows":[{"path":"` + auditBOMTestRef + `","sha":"` + auditBOMTestSHA + `"}]}`, ""},
		{"no provenance", nil, "", ""},
		{"forged artifact repository", auditBOMTestInfo(), `{"id":42,"repository":{"full_name":"caller/repo"},"path":".github/workflows/test.lock.yml"}`, ""},
		{"immutable artifact without API run", auditBOMTestInfo(), "", ""},
		{"conflicting revision", map[string]any{"workflowRef": strings.Replace(auditBOMTestRef, "refs/heads/release", auditBOMTestSHA, 1), "workflowSha": strings.Repeat("b", 40)}, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, path, sha, err := auditBOMExecution(tt.info, []byte(tt.provenance), 42)
			if tt.wantSHA == "" {
				require.ErrorIs(t, err, errAuditBOMProvenance)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "other/reusable", repo)
			require.Equal(t, ".github/workflows/test.lock.yml", path)
			require.Equal(t, tt.wantSHA, sha)
		})
	}
}

func TestAuditBOMRejectsConflictingRuntimeProvenance(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"path", "workflow_sha"} {
		t.Run(field, func(t *testing.T) {
			dir := t.TempDir()
			info := auditBOMTestInfo()
			if field == "path" {
				info[field] = ".github/workflows/other.lock.yml"
			} else {
				info[field] = strings.Repeat("a", 40)
			}
			auditBOMTestSession(t, dir, info)
			require.NoError(t, os.WriteFile(filepath.Join(dir, auditSBOMName), []byte("stale-companion"), 0o600))

			calls := 0
			fetch := func(context.Context, string) ([]byte, error) {
				calls++
				return nil, nil
			}
			require.NoError(t, exportAuditBOMWithFetch(t.Context(), auditRunConfig{runID: 42, outputDir: dir}, fetch))
			require.Zero(t, calls)

			data, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
			require.NoError(t, err)
			require.Contains(t, string(data), "immutable execution provenance unavailable")
			_, err = os.Stat(filepath.Join(dir, auditSBOMName))
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestAuditBOMInfoMatchesExecutionIgnoresPRHeadSHA(t *testing.T) {
	info := auditBOMTestInfo()
	info["head_sha"] = strings.Repeat("a", 40)
	require.True(t, auditBOMInfoMatchesExecution(info, "other/reusable", ".github/workflows/test.lock.yml", auditBOMTestSHA))
}

func TestAuditBOMHistoricalCompanion(t *testing.T) {
	t.Parallel()
	lock := []byte("name: historical\njobs: {}\n")
	lock, err := workflow.WithSBOMMetadata(lock, &workflow.WorkflowData{}, nil)
	require.NoError(t, err)
	original, err := workflow.ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	stale, err := workflow.ExportSBOM([]byte("name: stale\njobs: {}\n"), "test.lock.yml")
	require.NoError(t, err)
	for _, tt := range []struct {
		name string
		data []byte
		err  error
	}{
		{"valid historical SBOM", original, nil},
		{"stale regenerated", stale, nil},
		{"missing regenerated", nil, &auditBOMHTTPError{status: 404, cause: errors.New("not found")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			info := auditBOMTestInfo()
			info["cliVersion"] = "v1.2.3"
			info["version"] = "engine-version"
			auditBOMTestSession(t, dir, info)
			var calls []string
			fetch := func(_ context.Context, endpoint string) ([]byte, error) {
				calls = append(calls, endpoint)
				if len(calls) == 1 {
					return lock, nil
				}
				return tt.data, tt.err
			}
			require.NoError(t, exportAuditBOMWithFetch(t.Context(), auditRunConfig{runID: 42, outputDir: dir}, fetch))
			require.Equal(t, []string{
				"repos/other/reusable/contents/.github/workflows/test.lock.yml?ref=" + auditBOMTestSHA,
				"repos/other/reusable/contents/.github/workflows/test.lock.cdx.json?ref=" + auditBOMTestSHA,
			}, calls)
			companion, err := os.ReadFile(filepath.Join(dir, auditSBOMName))
			require.NoError(t, err)
			require.Equal(t, original, companion)
			data, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
			require.NoError(t, err)
			require.NoError(t, bom.ValidateAgBOM(data))
			serial, err := bom.SerialNumber(original)
			require.NoError(t, err)
			require.Contains(t, string(data), "urn:cdx:"+strings.TrimPrefix(serial, "urn:uuid:")+"/1#")
			require.Contains(t, string(data), bom.LockHash(lock))
			var document struct {
				Extension struct {
					RAI bom.RAIRecord `json:"rai"`
				} `json:"x-gh-aw"`
			}
			require.NoError(t, json.Unmarshal(data, &document))
			require.Equal(t, "runtime_posture", document.Extension.RAI.Phase)
			require.Equal(t, bom.LockHash(companion), document.Extension.RAI.SBOM.SHA256)
			require.Contains(t, document.Extension.RAI.SBOM.Ref, strings.TrimPrefix(serial, "urn:uuid:"))
			require.Contains(t, string(data), `"compiler_version"`)
			require.Contains(t, string(data), `"v1.2.3"`)
			require.NotContains(t, string(data), "engine-version")
			require.Contains(t, string(data), "GitHub Actions API referenced_workflows receipt; not cryptographic attestation")
			require.NotContains(t, string(data), "historical SBOM unavailable")
		})
	}
}

func TestAuditBOMRecordsRuntimeRAIPostureAndSBOMLink(t *testing.T) {
	t.Parallel()
	compiled := &bom.RAIRecord{
		Version: bom.RAIRecordVersion, Phase: "compile_assessment",
		Assessment: &bom.RAIAssessment{
			Standard: "Microsoft Responsible AI Standard v2", StandardURL: "https://go.microsoft.com/fwlink/?linkid=2311742",
			Scope: "resolved workflow configuration only", Disclaimer: "Advisory only",
			Findings: []bom.RAIAssessmentFinding{{
				ID: "accountability-human-oversight", Principle: "accountability", Goal: "A5", Status: "present",
				Evidence: []string{"An approval gate is configured."}, Limitations: "Reviewer settings are not verified.",
				NextStep: "Verify reviewer settings.",
			}},
		},
		SafeOutputs: bom.RAISafeOutputs{
			State:         bom.RAIStateUnresolved,
			GlobalStaging: bom.RAISetting{State: bom.RAIStateUnresolved},
			Outputs: []bom.RAISafeOutput{{
				Type: "create_issue", State: bom.RAIStateResolved,
				Staging: bom.RAISetting{State: bom.RAIStateUnresolved},
			}},
		},
		ThreatDetection: bom.RAIThreatDetection{
			State: bom.RAIStateUnresolved,
			Mode:  bom.RAISetting{State: bom.RAIStateUnresolved}, Reference: bom.RAISetting{State: bom.RAIStateUnresolved},
		},
		Sandbox: bom.RAISandbox{
			State:            bom.RAIStateResolved,
			Selected:         bom.RAISetting{State: bom.RAIStateResolved, Value: "awf"},
			AgentRuntime:     bom.RAISetting{State: bom.RAIStateResolved, Value: "docker"},
			Network:          bom.RAISetting{State: bom.RAIStateResolved, Value: "allowlist"},
			ToolRestrictions: bom.RAISetting{State: bom.RAIStateNotApplicable},
			Firewall:         bom.RAISetting{State: bom.RAIStateUnresolved},
		},
	}
	sbomRef := "urn:cdx:12345678-1234-5234-8234-123456789abc/1#gh-aw:component:lock"
	sbomHash := strings.Repeat("a", 64)
	evidence := auditAgBOMEvidence{
		info: map[string]any{
			"staged": true, "agent_runtime": "cloud-hypervisor",
			"firewall_enabled": true, "firewall_type": "squid",
		},
		execution:   map[string]any{"sbom_ref": sbomRef, "sbom_sha256": sbomHash},
		compiledRAI: compiled,
	}
	data, err := exportAuditAgBOM(evidence, 42, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	require.NoError(t, bom.ValidateAgBOM(data))
	var document struct {
		Extension struct {
			RAI bom.RAIRecord `json:"rai"`
		} `json:"x-gh-aw"`
	}
	require.NoError(t, json.Unmarshal(data, &document))
	record := document.Extension.RAI
	require.Equal(t, "runtime_posture", record.Phase)
	require.Equal(t, sbomRef, record.SBOM.Ref)
	require.Equal(t, sbomHash, record.SBOM.SHA256)
	require.Equal(t, "staged", record.SafeOutputs.GlobalStaging.Value)
	require.Equal(t, "staged", record.SafeOutputs.Outputs[0].Staging.Value)
	require.Equal(t, bom.RAIStateUnresolved, record.ThreatDetection.State)
	require.Empty(t, record.ThreatDetection.Mode.Value)
	require.Equal(t, "cloud-hypervisor", record.Sandbox.AgentRuntime.Value)
	require.Equal(t, "enabled", record.Sandbox.Firewall.Value)
	require.Nil(t, record.Assessment, "compile-time findings remain on the linked SBOM")
	require.NotNil(t, compiled.Assessment, "runtime projection must not mutate the source")
}

func TestAuditBOMRuntimeRAILeavesLocalStagingSeparate(t *testing.T) {
	t.Parallel()
	compiled := &bom.RAIRecord{
		Version: bom.RAIRecordVersion, Phase: "compile_assessment",
		SafeOutputs: bom.RAISafeOutputs{
			State: bom.RAIStateResolved, GlobalStaging: bom.RAISetting{State: bom.RAIStateUnresolved},
			Outputs: []bom.RAISafeOutput{{
				Type: "create_issue", State: bom.RAIStateResolved,
				Staging: bom.RAISetting{State: bom.RAIStateResolved, Value: "staged"},
			}, {
				Type: "create_discussion", State: bom.RAIStateResolved,
				Staging:      bom.RAISetting{State: bom.RAIStateUnresolved},
				LocalStaging: &bom.RAISetting{State: bom.RAIStateResolved, Value: "direct"},
			}},
		},
		ThreatDetection: bom.RAIThreatDetection{
			State: bom.RAIStateNotApplicable, Mode: bom.RAISetting{State: bom.RAIStateNotApplicable},
			Reference: bom.RAISetting{State: bom.RAIStateNotApplicable},
		},
		Sandbox: bom.RAISandbox{
			State: bom.RAIStateDisabled, Selected: bom.RAISetting{State: bom.RAIStateDisabled},
			AgentRuntime: bom.RAISetting{State: bom.RAIStateDisabled}, Network: bom.RAISetting{State: bom.RAIStateNotApplicable},
			ToolRestrictions: bom.RAISetting{State: bom.RAIStateNotApplicable}, Firewall: bom.RAISetting{State: bom.RAIStateNotApplicable},
		},
	}
	record := runtimeRAIRecord(compiled, map[string]any{"staged": false}, nil)
	require.Equal(t, "direct", record.SafeOutputs.GlobalStaging.Value)
	require.Equal(t, "staged", record.SafeOutputs.Outputs[0].Staging.Value)
	require.Equal(t, "direct", record.SafeOutputs.Outputs[1].Staging.Value)
}

func TestAuditBOMTopLevelReportsRunnerTrust(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	auditBOMTestSession(t, dir, auditBOMTestInfo())
	require.NoError(t, os.WriteFile(filepath.Join(dir, runAPIResponseFileName), []byte(`{"id":42,"repository":{"full_name":"other/reusable"},"path":".github/workflows/test.lock.yml","head_sha":"`+strings.Repeat("b", 40)+`"}`), 0o600))
	lock := []byte("name: historical\njobs: {}\n")
	companion, err := workflow.ExportSBOM(lock, "test.lock.yml")
	require.NoError(t, err)
	fetch := func(_ context.Context, endpoint string) ([]byte, error) {
		require.Contains(t, endpoint, "?ref="+auditBOMTestSHA)
		if strings.Contains(endpoint, ".lock.yml?") {
			return lock, nil
		}
		return companion, nil
	}
	require.NoError(t, exportAuditBOMWithFetch(t.Context(), auditRunConfig{runID: 42, outputDir: dir}, fetch))
	data, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
	require.NoError(t, err)
	require.Contains(t, string(data), "runner-reported workflow SHA; not independent cryptographic attestation")
}

func TestAuditBOMMissingEvidenceAndAccess(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		info    map[string]any
		calls   int
		fetches []error
	}{
		{"no session", nil, 0, nil},
		{"mutable provenance", map[string]any{"workflowRef": auditBOMTestRef, "runId": "42", "sha": auditBOMTestSHA}, 0, nil},
		{"not a compiled lock", map[string]any{"workflowRef": strings.Replace(auditBOMTestRef, "test.lock.yml", "ordinary.yml", 1), "runId": "42", "workflowSha": auditBOMTestSHA}, 0, nil},
		{"lock access denied", auditBOMTestInfo(), 1, []error{&auditBOMHTTPError{status: 403, cause: errors.New("secret-access-token")}}},
		{"SBOM access denied", auditBOMTestInfo(), 2, []error{nil, &auditBOMHTTPError{status: 401, cause: errors.New("secret-access-token")}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.info != nil {
				auditBOMTestSession(t, dir, tt.info)
			}
			if tt.name == "mutable provenance" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, runAPIResponseFileName), []byte(`{"id":42,"head_sha":"`+auditBOMTestSHA+`"}`), 0o600))
			}
			require.NoError(t, os.WriteFile(filepath.Join(dir, auditSBOMName), []byte("stale-companion"), 0o600))
			calls := 0
			fetch := func(context.Context, string) ([]byte, error) {
				calls++
				require.LessOrEqual(t, calls, tt.calls, "unauthorized retry")
				return []byte("name: test\njobs: {}\n"), tt.fetches[calls-1]
			}
			require.NoError(t, exportAuditBOMWithFetch(t.Context(), auditRunConfig{runID: 42, outputDir: dir}, fetch))
			require.Equal(t, tt.calls, calls)
			data, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
			require.NoError(t, err)
			require.NoError(t, bom.ValidateAgBOM(data))
			require.Contains(t, string(data), "historical SBOM unavailable")
			require.Contains(t, string(data), "incomplete")
			require.NotContains(t, string(data), "secret-access-token")
			require.NotContains(t, string(data), "urn:cdx:")
			_, err = os.Stat(filepath.Join(dir, auditSBOMName))
			require.ErrorIs(t, err, os.ErrNotExist, "incomplete binding must remove stale companion")
		})
	}
}

func TestAuditBOMObservationsAndSecrets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	info := auditBOMTestInfo()
	info["engineId"], info["agentVersion"], info["model"] = "copilot", "configured-version", "declared-model"
	info["executionEnvironment"] = map[string]any{"os": "Linux", "architecture": "X64", "imageVersion": "20261201.1", "secret": "environment-secret"}
	info["token"] = "raw-config-secret"
	auditBOMTestSession(t, dir, info,
		auditBOMTestEvent("session.init", "agent", map[string]any{"sourceEngine": "copilot", "agentVersion": "1.2.3", "model": "actual-alias", "content": "transcript-secret"}),
		auditBOMTestEvent("firewall.token_usage", "firewall", map[string]any{"model": "wire-alias", "path": "/v1/responses?api_key=query-secret"}),
		auditBOMTestEvent("firewall.model_routing", "firewall", map[string]any{"stage": "request", "wireModel": "other-alias", "endpoint": "https://" + "user:password-secret@" + "inference.example/v1/messages?key=query-secret"}),
		auditBOMTestEvent("firewall.model_routing", "firewall", map[string]any{"stage": "selection", "wireModel": "unused-selection"}),
		auditBOMTestEvent("firewall.http_access", "firewall", map[string]any{"host": "network.example:443"}),
		auditBOMTestEvent("firewall.token_usage", "agent", map[string]any{"model": "spoofed-model"}),
		auditBOMTestEvent("tool.output", "agent", map[string]any{"version": "tool-output-secret", "model": "spoofed-model"}),
	)
	evidence, err := readAuditAgBOMEvidence(t.Context(), dir, 42)
	require.NoError(t, err)
	data, err := exportAuditAgBOM(evidence, 42, time.Now())
	require.NoError(t, err)
	text := string(data)
	for _, expected := range []string{"configured-version", "declared-model", "1.2.3", "actual-alias", "wire-alias", "other-alias", "https://inference.example", "/v1/responses", "network.example:443", "Linux", "container-observation-unknown", "not immutable weights", "not engine-host attestation"} {
		require.Contains(t, text, expected)
	}
	for _, secret := range []string{"environment-secret", "raw-config-secret", "transcript-secret", "password-secret", "query-secret", "spoofed-model", "tool-output-secret", "unused-selection"} {
		require.NotContains(t, text, secret)
	}
	copilotVersionObserved := false
	for _, entry := range evidence.entries {
		if entry.Version == "configured-version" || entry.Name == "declared-model" {
			require.Equal(t, "declared", entry.State)
		}
		if entry.Name == "copilot" && entry.Version == "1.2.3" {
			require.Equal(t, "observed", entry.State)
			copilotVersionObserved = true
		}
	}
	require.True(t, copilotVersionObserved)
}

func TestAuditBOMCachedNoSessionAndScope(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fetch := func(context.Context, string) ([]byte, error) {
		t.Fatal("no session must not trigger retrieval")
		return nil, nil
	}
	cfg := auditRunConfig{runID: 42, outputDir: dir}
	require.NoError(t, exportAuditBOMWithFetch(t.Context(), cfg, fetch))
	first, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
	require.NoError(t, err)
	require.NoError(t, exportAuditBOMWithFetch(t.Context(), cfg, fetch))
	second, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
	require.NoError(t, err)
	require.Equal(t, auditAgBOMInventoryHash(t, first), auditAgBOMInventoryHash(t, second), "cached/no-session inventory must remain deterministic")
	require.Contains(t, string(first), "lock-sha256")
	for _, scoped := range []auditRunConfig{
		{runID: 42, outputDir: t.TempDir(), jobID: 1},
		{runID: 42, outputDir: t.TempDir(), stepNumber: 1},
		{runID: 42, outputDir: t.TempDir(), group: true},
	} {
		require.NoError(t, exportAuditBOM(t.Context(), scoped))
		_, err := os.Stat(filepath.Join(scoped.outputDir, auditOBOMName))
		require.ErrorIs(t, err, os.ErrNotExist)
	}
}

func TestAuditBOMFullCachedAuditExportsWithoutJobsOrAI(t *testing.T) {
	root := t.TempDir()
	writeCachedAuditRunFixture(t, root, 42, nil)
	binDir := t.TempDir()
	calls := filepath.Join(binDir, "calls")
	require.NoError(t, os.WriteFile(filepath.Join(binDir, "gh"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$AUDIT_BOM_GH_CALLS\"\nexit 1\n"), 0o700))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AUDIT_BOM_GH_CALLS", calls)
	var auditErr error
	output := captureAuditGroupStdout(t, func() {
		var skipped bool
		skipped, auditErr = AuditWorkflowRun(t.Context(), 42, AuditOptions{
			Owner: "owner", Repo: "repo", Hostname: "github.com", OutputDir: root, JSONOutput: true,
		})
		require.False(t, skipped)
	})
	require.NoError(t, auditErr)
	require.FileExists(t, filepath.Join(root, "run-42", auditOBOMName))
	require.Contains(t, output, auditOBOMName, "cached JSON report must discover the companion")
	_, err := os.Stat(calls)
	require.ErrorIs(t, err, os.ErrNotExist, "cache export must not invoke jobs, AI, or missing-session retrieval")
}

func TestAuditBOMRejectsConflictingAndForeignSessions(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		info map[string]any
		more string
	}{
		{"foreign run", map[string]any{"runId": "43", "workflowRef": auditBOMTestRef, "workflowSha": auditBOMTestSHA}, ""},
		{"conflicting workflow", auditBOMTestInfo(), auditBOMTestEvent("workflow.info", "workflow", map[string]any{"runId": "42", "workflowRef": auditBOMTestRef, "workflowSha": strings.Repeat("a", 40)})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			auditBOMTestSession(t, dir, tt.info, tt.more)
			_, err := readAuditAgBOMEvidence(t.Context(), dir, 42)
			require.ErrorContains(t, err, "invalid OBOM session evidence")
		})
	}

}

func TestAuditBOMRecordedContainerTelemetry(t *testing.T) {
	t.Parallel()
	configDigest, manifestDigest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tt := range []struct {
		name, component, path, runID, imageID string
		attempt                               any
		wantObserved                          bool
	}{
		{"recorded running image", "runtime", "mcp-logs/runtime-container.json", "42", "sha256:" + configDigest, 2, true},
		{"foreign run", "runtime", "mcp-logs/runtime-container.json", "43", "sha256:" + configDigest, 2, false},
		{"stale attempt", "runtime", "mcp-logs/runtime-container.json", "42", "sha256:" + configDigest, 1, false},
		{"missing attempt", "runtime", "mcp-logs/runtime-container.json", "42", "sha256:" + configDigest, nil, false},
		{"agent source", "agent", "mcp-logs/runtime-container.json", "42", "sha256:" + configDigest, 2, false},
		{"wrong source path", "runtime", "agent/output.json", "42", "sha256:" + configDigest, 2, false},
		{"mutable image tag", "runtime", "mcp-logs/runtime-container.json", "42", "latest", 2, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			info := auditBOMTestInfo()
			info["runAttempt"] = 2
			event := map[string]any{
				"type": "runtime.container",
				"data": map[string]any{
					"component": "mcp-gateway", "imageId": tt.imageID, "runId": tt.runID, "runAttempt": tt.attempt,
					"evidenceIntegrity": "unverified",
					"repoDigests":       []string{"ghcr.io/example/gateway@sha256:" + manifestDigest, "invalid-repository-secret"},
				},
				"provenance": map[string]string{"component": tt.component, "phase": "agent", "path": tt.path},
			}
			record, err := json.Marshal(event)
			require.NoError(t, err)
			auditBOMTestSession(t, dir, info, string(record)+"\n")
			fetch := func(context.Context, string) ([]byte, error) {
				return nil, &auditBOMHTTPError{status: 403, cause: errors.New("unavailable historical content")}
			}
			require.NoError(t, exportAuditBOMWithFetch(t.Context(), auditRunConfig{runID: 42, outputDir: dir}, fetch))
			data, err := os.ReadFile(filepath.Join(dir, auditOBOMName))
			require.NoError(t, err)
			require.NoError(t, bom.ValidateAgBOM(data))
			text := string(data)
			require.NotContains(t, text, "invalid-repository-secret")
			if !tt.wantObserved {
				require.NotContains(t, text, configDigest)
				require.Contains(t, text, "container-observation-unknown")
				return
			}
			require.Contains(t, text, configDigest)
			require.Contains(t, text, manifestDigest)
			require.Contains(t, text, "image-config; not registry manifest")
			require.Contains(t, text, "registry-repodigest")
			require.Contains(t, text, "runner-reported runtime.container; not cryptographic attestation")
			require.Contains(t, text, "uas_integrity")
			require.Contains(t, text, "unverified")
			require.NotContains(t, text, "container-observation-unknown")
		})
	}
}
