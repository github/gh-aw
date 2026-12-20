package workqueue

import (
	"context"
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nativeEffectRig is the open Claim of the claim scenario fixture as its
// worker sees it, with the claims-scope fake GitHub behind an override table.
// It is shared by the adapter_sarif, adapter_coverage and adapter_assets tests.
type nativeEffectRig struct {
	fake      *fakeGitHub
	dir       string
	namespace string
	handle    string
	x         *claimExecution
	// overrides serve "METHOD path" requests ahead of the fake.
	overrides map[string]func(request apiRequest) (int, any)
}

// Do serves an override, recording non-GET requests like the fake, or the fake.
func (rig *nativeEffectRig) Do(ctx context.Context, request apiRequest) (apiResponse, error) {
	serve, ok := rig.overrides[request.Method+" "+request.Path]
	if !ok {
		return rig.fake.Do(ctx, request)
	}
	status, body := serve(request)
	if request.Method != http.MethodGet {
		rig.fake.writes = append(rig.fake.writes, fakeWrite{Method: request.Method, Route: request.Path, Params: request.Body})
	}
	data, err := json.Marshal(body)
	if err != nil {
		return apiResponse{}, err
	}
	if status < 200 || status > 299 {
		return apiResponse{}, newHTTPError(request, status, http.Header{}, data)
	}
	return apiResponse{Status: status, Headers: http.Header{}, Body: data}, nil
}

// newNativeEffectRig opens the execution of the fixture's open Claim; env
// extends the worker step environment.
func newNativeEffectRig(t *testing.T, env map[string]string) *nativeEffectRig {
	t.Helper()
	fixture := newClaimScenarioFixture(t, nil)
	step := fixture.step(t, "native_effect", "open", nil, env, nil)
	sc := scenario{Ledger: fixture.ledger, Policy: claimScenarioPolicy()}
	dir := t.TempDir()
	prepareScenarioStep(t, step, dir)
	rig := &nativeEffectRig{fake: newFakeGitHub(scenarioRepository, protocol.DefaultBranch, nil, fixture.ledger), dir: dir, handle: fixture.handle(t, "open"), overrides: map[string]func(apiRequest) (int, any){}}
	rig.fake.scope = "claims"
	rt := &runtime{
		Env: scenarioEnv(t, sc, step, dir), Out: io.Discard, Err: io.Discard,
		Now:       func() time.Time { return time.UnixMilli(step.Now) },
		NewUUID:   func() string { return "00000000-0000-4000-8000-000000000000" },
		NewGitHub: func(string) (gitHub, error) { return rig, nil },
		openStore: func(context.Context, string, string, string) (ledgerStore, error) { return rig.fake.store(), nil },
	}
	payload, present, err := runEventPayload(rt)
	require.NoError(t, err)
	scope, err := readClaimScopeContext(rt, payload, present)
	require.NoError(t, err)
	client, err := rt.GitHub(tokenQueue)
	require.NoError(t, err)
	rig.x, err = newClaimExecution(rt, scope.Assignment, client)
	require.NoError(t, err)
	rig.namespace = claimNamespace(rig.x.identity)
	return rig
}

// writeFile writes content at the slash path relative to the rig directory.
func (rig *nativeEffectRig) writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(rig.dir, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// writes are the recorded non-ledger API writes.
func (rig *nativeEffectRig) writes() []fakeWrite { return rig.fake.writes }

// nativeEffectJSON decodes a JSON object with exact numbers.
func nativeEffectJSON(t *testing.T, text string) object {
	t.Helper()
	value, err := protocol.DecodeStrict([]byte(text))
	require.NoError(t, err)
	record, ok := value.(object)
	require.True(t, ok, "not an object: %s", text)
	return record
}

// nativeEffectMessageError asserts err is the uncoded plainError message.
func nativeEffectMessageError(t *testing.T, err error, message string) {
	t.Helper()
	require.EqualError(t, err, message)
	assert.Empty(t, protocol.ErrorCode(err), "plain errors carry no protocol code")
}

func TestAdapterSarifConfigNumber(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		config object
		want   int64
		ok     bool
	}{
		{name: "absent falls back", config: object{}, want: 7, ok: true},
		{name: "null falls back", config: object{"max": nil}, want: 7, ok: true},
		{name: "empty string falls back", config: object{"max": ""}, want: 7, ok: true},
		{name: "zero number falls back", config: object{"max": json.Number("0")}, want: 7, ok: true},
		{name: "decimal string", config: object{"max": "12"}, want: 12, ok: true},
		{name: "zero string is zero", config: object{"max": "0"}, want: 0, ok: true},
		{name: "negative string", config: object{"max": "-3"}, want: -3, ok: true},
		{name: "json number", config: object{"max": json.Number("5")}, want: 5, ok: true},
		{name: "largest safe integer string", config: object{"max": "9007199254740991"}, want: 9007199254740991, ok: true},
		{name: "non-decimal string", config: object{"max": "abc"}, ok: false},
		{name: "fractional string", config: object{"max": "1.5"}, ok: false},
		{name: "padded string", config: object{"max": " 4"}, ok: false},
		{name: "string beyond safe range", config: object{"max": "9007199254740992"}, ok: false},
		{name: "number beyond safe range", config: object{"max": json.Number("9007199254740992")}, ok: false},
		{name: "fractional number", config: object{"max": json.Number("2.5")}, ok: false},
		{name: "boolean", config: object{"max": true}, ok: false},
		{name: "array", config: object{"max": []any{json.Number("1")}}, ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := configNumber(tt.config, "max", 7)
			assert.Equal(t, tt.ok, ok)
			if tt.ok {
				assert.Equal(t, tt.want, got)
			}
		})
	}
}

// sarifTestConfig and sarifTestMessage are a valid code scanning effect.
const (
	sarifTestConfig  = `{"target-ref":"refs/heads/main","workflow_filename":"scan"}`
	sarifTestMessage = `{"type":"create_code_scanning_alert","file":"src/a.go","line":3,"column":5,"severity":"info","message":"finding <x> & y"}`
)

func TestAdapterSarifUploadsFinding(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	result, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: nativeEffectJSON(t, sarifTestConfig), Message: nativeEffectJSON(t, sarifTestMessage)}, false)
	require.NoError(t, err)
	revision := strings.Repeat("c", 40)
	assert.Equal(t, object{"success": true, "sarif_id": "sarif-1", "repo": scenarioRepository, "ref": "refs/heads/main", "commit_sha": revision}, result)

	writes := rig.writes()
	require.Len(t, writes, 1)
	assert.Equal(t, http.MethodPost, writes[0].Method)
	assert.Equal(t, "/repos/owner/repo/code-scanning/sarifs", writes[0].Route)
	params, ok := writes[0].Params.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, revision, params["commit_sha"])
	assert.Equal(t, "refs/heads/main", params["ref"])
	assert.Equal(t, "GitHub Agentic Workflows Security Scanner", params["tool_name"])
	assert.Equal(t, true, params["validate"])
	gunzipped, ok := params["sarif"].(map[string]any)
	require.True(t, ok, "SARIF upload must be gzip+base64: %v", params["sarif"])
	var report sarifReport
	require.NoError(t, json.Unmarshal([]byte(gunzipped["gunzipped"].(string)), &report))
	assert.Equal(t, "2.1.0", report.Version)
	require.Len(t, report.Runs, 1)
	run := report.Runs[0]
	assert.Equal(t, "GitHub Agentic Workflows Security Scanner", run.Tool.Driver.Name)
	assert.Equal(t, "gh-aw/claims/"+rig.namespace+"/1", run.AutomationDetails.ID)
	require.Len(t, run.Results, 1)
	finding := run.Results[0]
	assert.Equal(t, "scan-security-finding", finding.RuleID)
	assert.Equal(t, "note", finding.Level, "severity info is SARIF level note")
	assert.Equal(t, "finding <x> & y", finding.Message.Text)
	require.Len(t, finding.Locations, 1)
	location := finding.Locations[0].PhysicalLocation
	assert.Equal(t, "src/a.go", location.ArtifactLocation.URI)
	assert.Equal(t, int64(3), location.Region.StartLine)
	assert.Equal(t, int64(5), location.Region.StartColumn)
	assert.Contains(t, gunzipped["gunzipped"], `"finding <x> & y"`, "SARIF text is not HTML-escaped")

	records := rig.x.effectRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "sarif", records[0]["kind"])
	assert.Equal(t, "succeeded", records[0]["outcome"])
	assert.NotContains(t, records[0], "status", "a complete upload is verified")
}

func TestAdapterSarifCustomDriverRuleAndDefaults(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	config := nativeEffectJSON(t, `{"target-ref":"refs/tags/v1","driver":"Custom Scanner","max":"4"}`)
	message := nativeEffectJSON(t, `{"type":"create_code_scanning_alert","file":"a.go","line":1,"severity":"warning","message":"m","ruleIdSuffix":"xss"}`)
	rig.x.ordinal = 4
	result, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: config, Message: message}, false)
	require.NoError(t, err)
	assert.Equal(t, "refs/tags/v1", result["ref"])
	params := rig.writes()[0].Params.(map[string]any)
	assert.Equal(t, "Custom Scanner", params["tool_name"])
	var report sarifReport
	require.NoError(t, json.Unmarshal([]byte(params["sarif"].(map[string]any)["gunzipped"].(string)), &report))
	run := report.Runs[0]
	assert.Equal(t, "gh-aw/claims/"+rig.namespace+"/4", run.AutomationDetails.ID)
	assert.Equal(t, "workflow-xss", run.Results[0].RuleID)
	assert.Equal(t, "warning", run.Results[0].Level)
	assert.Equal(t, int64(1), run.Results[0].Locations[0].PhysicalLocation.Region.StartColumn, "column defaults to 1")
}

func TestAdapterSarifPendingProcessingIsUnverified(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	rig.fake.object("sarif")["status"] = "pending"
	result, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: nativeEffectJSON(t, sarifTestConfig), Message: nativeEffectJSON(t, sarifTestMessage)}, false)
	require.NoError(t, err)
	assert.Equal(t, "sarif-1", result["sarif_id"])
	records := rig.x.effectRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "unverified", records[0]["status"])
}

func TestAdapterSarifStaged(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	// A staged preview returns before the per-Claim limit and the finding checks.
	config := nativeEffectJSON(t, `{"target-ref":"refs/heads/main","max":"abc"}`)
	message := nativeEffectJSON(t, `{"type":"create_code_scanning_alert","file":"../a.go"}`)
	result, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: config, Message: message}, true)
	require.NoError(t, err)
	assert.Equal(t, object{"success": true, "staged": true, "claim_handle": rig.handle}, result)
	assert.Empty(t, rig.writes())
	assert.Empty(t, rig.x.effectRecords())
}

func TestAdapterSarifErrors(t *testing.T) {
	t.Parallel()
	const (
		destination = "Queue code scanning requires its trusted repository destination"
		trusted     = "Queue code scanning requires a trusted ref and immutable native revision"
		limit       = "Queue code scanning exceeds the trusted per-Claim limit"
		malformed   = "Queue code scanning finding is malformed"
	)
	finding := func(fields string) string {
		return `{"type":"create_code_scanning_alert","file":"src/a.go","line":3,"severity":"error","message":"m"` + fields + `}`
	}
	tests := []struct {
		name     string
		env      map[string]string
		config   string
		message  string
		ordinal  int64
		override func(rig *nativeEffectRig)
		want     string
		writes   int
	}{
		{name: "invalid target repository", config: `{"target-repo":"not a repo","target-ref":"refs/heads/main"}`, want: destination},
		{name: "invalid job repository", env: map[string]string{"GITHUB_REPOSITORY": "owner"}, config: `{"target-ref":"refs/heads/main"}`, want: destination},
		{name: "missing target ref", config: `{}`, want: trusted},
		{name: "untrusted ref", config: `{"target-ref":"refs/pull/1/merge"}`, want: trusted},
		{name: "non-string ref", config: `{"target-ref":1}`, want: trusted},
		{name: "mutable revision", env: map[string]string{"GITHUB_SHA": "main"}, config: sarifTestConfig, want: trusted},
		{name: "explicit repository conflict", config: sarifTestConfig, message: finding(`,"repo":"other/repo"`), want: "Queue code scanning explicit repository conflicts with its trusted adapter"},
		{name: "non-decimal max", config: `{"target-ref":"refs/heads/main","max":"abc"}`, want: limit},
		{name: "max beyond safe range", config: `{"target-ref":"refs/heads/main","max":"9007199254740992"}`, want: limit},
		{name: "negative max", config: `{"target-ref":"refs/heads/main","max":-1}`, want: limit},
		{name: "ordinal beyond max", config: `{"target-ref":"refs/heads/main","max":2}`, ordinal: 3, want: limit},
		{name: "ordinal beyond default max", config: sarifTestConfig, ordinal: 129, want: limit},
		{name: "traversing file", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"../a.go","line":3,"severity":"error","message":"m"}`, want: malformed},
		{name: "absolute file", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"/a.go","line":3,"severity":"error","message":"m"}`, want: malformed},
		{name: "backslash file", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"a\\b.go","line":3,"severity":"error","message":"m"}`, want: malformed},
		{name: "zero line", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"a.go","line":0,"severity":"error","message":"m"}`, want: malformed},
		{name: "unknown severity", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"a.go","line":1,"severity":"critical","message":"m"}`, want: malformed},
		{name: "empty text", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"a.go","line":1,"severity":"error","message":""}`, want: malformed},
		{name: "text too long", config: sarifTestConfig, message: `{"type":"create_code_scanning_alert","file":"a.go","line":1,"severity":"error","message":"` + strings.Repeat("x", 2049) + `"}`, want: malformed},
		{name: "zero column", config: sarifTestConfig, message: finding(`,"column":0`), want: malformed},
		{name: "ref moved", env: map[string]string{"GITHUB_SHA": strings.Repeat("d", 40)}, config: sarifTestConfig, want: "Trusted code scanning ref differs from the immutable worker revision"},
		{name: "upload without receipt", config: sarifTestConfig, override: func(rig *nativeEffectRig) {
			rig.overrides["POST /repos/owner/repo/code-scanning/sarifs"] = func(apiRequest) (int, any) { return http.StatusAccepted, map[string]any{} }
		}, want: "Queue code scanning has no exact service receipt", writes: 1},
		{name: "processing failed", config: sarifTestConfig, override: func(rig *nativeEffectRig) {
			rig.fake.object("sarif")["status"] = "failed"
		}, want: "Queue code scanning SARIF sarif-1 failed processing", writes: 1},
		{name: "processing errors", config: sarifTestConfig, override: func(rig *nativeEffectRig) {
			rig.overrides["GET /repos/owner/repo/code-scanning/sarifs/sarif-1"] = func(apiRequest) (int, any) {
				return http.StatusOK, map[string]any{"processing_status": "complete", "errors": []any{"bad location"}}
			}
		}, want: "Queue code scanning SARIF sarif-1 failed processing", writes: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rig := newNativeEffectRig(t, tt.env)
			if tt.override != nil {
				tt.override(rig)
			}
			rig.x.ordinal = tt.ordinal
			message := tt.message
			if message == "" {
				message = finding("")
			}
			_, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: nativeEffectJSON(t, tt.config), Message: nativeEffectJSON(t, message)}, false)
			nativeEffectMessageError(t, err, tt.want)
			assert.Len(t, rig.writes(), tt.writes)
		})
	}
}

func TestAdapterSarifUploadHTTPFailure(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	rig.overrides["POST /repos/owner/repo/code-scanning/sarifs"] = func(apiRequest) (int, any) {
		return http.StatusForbidden, map[string]any{"message": "Advanced Security must be enabled"}
	}
	_, err := rig.x.executeSARIF(t.Context(), claimEffectRequest{Config: nativeEffectJSON(t, sarifTestConfig), Message: nativeEffectJSON(t, sarifTestMessage)}, false)
	require.Error(t, err)
	assert.Equal(t, http.StatusForbidden, httpStatus(err))
	records := rig.x.effectRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "unknown", records[0]["outcome"], "a failed upload stays an attempted effect")
}
