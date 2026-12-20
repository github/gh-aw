//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// apiAdapterHarness runs adapter effects as the worker of the open, bound and
// completed Claim of a claim scenario fixture against the claims-scoped
// fakeGitHub. intercept, when it answers, replaces the fake's response.
type apiAdapterHarness struct {
	fake      *fakeGitHub
	x         *claimExecution
	intercept func(request apiRequest) (status int, body any, ok bool)
	requests  []apiRequest
}

// apiAdapterWrite is one non-GET request the adapter sent.
type apiAdapterWrite struct {
	Method string
	Path   string
	Body   any
}

// newAPIAdapterHarness opens the open Claim's execution; env overrides the job environment.
func newAPIAdapterHarness(t *testing.T, env map[string]string) *apiAdapterHarness {
	t.Helper()
	fixture := newClaimScenarioFixture(t, nil)
	dir := t.TempDir()
	finish := filepath.Join(dir, "finish.jsonl")
	require.NoError(t, os.WriteFile(finish, []byte(`{"version":6,"claim_handle":"`+fixture.handle(t, "open")+`","outcome":"completed"}`+"\n"), 0o644))
	policy, err := json.Marshal(claimScenarioPolicy())
	require.NoError(t, err)
	jobEnv := map[string]string{
		"GITHUB_REPOSITORY":              scenarioRepository,
		"GITHUB_SERVER_URL":              "https://github.com",
		"GITHUB_API_URL":                 "https://api.github.com",
		"GITHUB_RUN_ID":                  fixture.runs["open"],
		"GITHUB_RUN_ATTEMPT":             "1",
		"GITHUB_WORKFLOW_REF":            scenarioRepository + "/.github/workflows/scenario.yml@refs/heads/main",
		"GITHUB_SHA":                     strings.Repeat("c", 40),
		"GITHUB_REF":                     "refs/heads/main",
		"GITHUB_TOKEN":                   "scenario-token",
		"RUNNER_TEMP":                    dir,
		"GH_AW_WORK_QUEUE_ENABLED":       "true",
		"GH_AW_WORK_QUEUE_ROLE":          "worker",
		"GH_AW_WORK_QUEUE_FINISH_INTENT": finish,
		"GH_AW_WORK_QUEUE_EFFECTS":       filepath.Join(dir, "effects.jsonl"),
		"GH_AW_WORK_QUEUE_POLICY":        string(policy),
	}
	maps.Copy(jobEnv, env)
	fake := newFakeGitHub(scenarioRepository, protocol.DefaultBranch, nil, fixture.ledger)
	fake.scope = "claims"
	h := &apiAdapterHarness{fake: fake}
	rt := &runtime{
		Env: jobEnv, Out: io.Discard, Err: io.Discard,
		Now:       func() time.Time { return time.UnixMilli(50000) },
		NewUUID:   func() string { return "00000000-0000-4000-8000-000000000001" },
		NewGitHub: func(string) (gitHub, error) { return h, nil },
		openStore: func(context.Context, string, string, string) (ledgerStore, error) { return fake.store(), nil },
	}
	assignment, err := protocol.DecodeStrict([]byte(fixture.assignments["open"]))
	require.NoError(t, err)
	h.x, err = newClaimExecution(rt, assignment, h)
	require.NoError(t, err)
	return h
}

// Do records request and serves it from intercept or the fake.
func (h *apiAdapterHarness) Do(ctx context.Context, request apiRequest) (apiResponse, error) {
	h.requests = append(h.requests, request)
	if h.intercept != nil {
		if status, body, ok := h.intercept(request); ok {
			data, err := json.Marshal(body)
			if err != nil {
				return apiResponse{}, err
			}
			if status < 200 || status > 299 {
				return apiResponse{}, newHTTPError(request, status, http.Header{}, data)
			}
			return apiResponse{Status: status, Body: data}, nil
		}
	}
	return h.fake.Do(ctx, request)
}

// writes are the non-GET requests sent, bodies as generic JSON.
func (h *apiAdapterHarness) writes(t *testing.T) []apiAdapterWrite {
	t.Helper()
	writes := []apiAdapterWrite{}
	for _, request := range h.requests {
		if request.Method == http.MethodGet {
			continue
		}
		write := apiAdapterWrite{Method: request.Method, Path: request.Path}
		if request.Body != nil {
			data, err := json.Marshal(request.Body)
			require.NoError(t, err)
			write.Body, err = protocol.DecodeStrict(data)
			require.NoError(t, err)
		}
		writes = append(writes, write)
	}
	return writes
}

// apiAdapterJSON decodes a JSON literal as a generic tree with exact numbers.
func apiAdapterJSON(t *testing.T, text string) any {
	t.Helper()
	value, err := protocol.DecodeStrict([]byte(text))
	require.NoError(t, err)
	return value
}

// apiAdapterObject decodes a JSON object literal.
func apiAdapterObject(t *testing.T, text string) object {
	t.Helper()
	record, ok := apiAdapterJSON(t, text).(object)
	require.True(t, ok, text)
	return record
}

// apiAdapterRequireError asserts err's protocol code ("" for none) and message.
func apiAdapterRequireError(t *testing.T, err error, code, message string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, protocol.ErrorCode(err), err.Error())
	require.Equal(t, message, err.Error())
}

// restAdapterJSON is a valid github_rest adapter commenting on an Issue.
const restAdapterJSON = `{"mode":"prepared","effect-type":"github_rest","target-repo":"owner/repo","field-map":{"issue_number":"issue","body":"text"},"request":{"method":"POST","route":"/repos/{owner}/{repo}/issues/{issue_number}/comments","permission":"issues"}}`

// restAdapterWith is the valid adapter with edit applied.
func restAdapterWith(t *testing.T, edit func(adapter object)) object {
	t.Helper()
	adapter := apiAdapterObject(t, restAdapterJSON)
	if edit != nil {
		edit(adapter)
	}
	return adapter
}

func TestAdapterRestSuccess(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	h.x.outputType = "custom_comment"
	result, err := h.x.executeRESTAdapter(t.Context(), claimEffectRequest{Kind: "github_rest", Adapter: restAdapterWith(t, nil), Message: apiAdapterObject(t, `{"type":"github_rest","issue_number":7,"body":"from adapter"}`)}, false)
	require.NoError(t, err)
	require.Equal(t, object{"success": true, "repo": scenarioRepository, "id": "77"}, result)
	require.Equal(t, []apiAdapterWrite{{Method: http.MethodPost, Path: "/repos/owner/repo/issues/7/comments", Body: object{"body": "from adapter"}}}, h.writes(t))
	records := h.x.effectRecords()
	require.Len(t, records, 1)
	require.Equal(t, "succeeded", records[0]["outcome"])
	require.Equal(t, "custom_comment", records[0]["output_type"])
}

func TestAdapterRestStagedSendsNothing(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	result, err := h.x.executeRESTAdapter(t.Context(), claimEffectRequest{Adapter: restAdapterWith(t, nil), Message: apiAdapterObject(t, `{"type":"github_rest","issue_number":"7","body":"x"}`)}, true)
	require.NoError(t, err)
	require.Equal(t, object{"success": true, "staged": true, "claim_handle": h.x.identity.ClaimHandle}, result)
	require.Empty(t, h.writes(t))
}

func TestAdapterRestErrors(t *testing.T) {
	t.Parallel()
	message := `{"type":"github_rest","issue_number":"7","body":"x"}`
	cases := []struct {
		name      string
		adapter   any
		message   string
		env       map[string]string
		intercept func(request apiRequest) (int, any, bool)
		code      string
		error     string
		status    int
	}{
		{name: "adapter not an object", adapter: []any{}, message: message, code: "request_invalid", error: "request_invalid: Claim adapter must be an object"},
		{name: "request missing", adapter: restAdapterWith(t, func(a object) { delete(a, "request") }), message: message, code: "ledger_invalid"},
		{name: "read method", adapter: restAdapterWith(t, func(a object) { a["request"].(object)["method"] = "GET" }), message: message, error: "Trusted REST adapter requires an explicit supported mutation method"},
		{name: "unknown permission", adapter: restAdapterWith(t, func(a object) { a["request"].(object)["permission"] = "admin" }), message: message, error: "Trusted REST adapter requires an explicit native write permission"},
		{name: "foreign route", adapter: restAdapterWith(t, func(a object) { a["request"].(object)["route"] = "/user/repos" }), message: message, error: "E001: Trusted REST adapter requires a fixed repository-relative route"},
		{name: "traversing route", adapter: restAdapterWith(t, func(a object) {
			a["request"].(object)["route"] = "/repos/{owner}/{repo}/../x"
		}), message: message, error: "E001: Trusted REST adapter requires a fixed repository-relative route"},
		{name: "malformed route", adapter: restAdapterWith(t, func(a object) {
			a["request"].(object)["route"] = "/repos/{owner}/{repo}/issues/{issue_number"
		}), message: message, error: "Malformed trusted REST adapter route"},
		{name: "reserved field", adapter: restAdapterWith(t, func(a object) { a["field-map"].(object)["token"] = "t" }), message: message, error: "Trusted REST adapter has invalid or reserved effect fields"},
		{name: "no declared fields", adapter: restAdapterWith(t, func(a object) { delete(a, "field-map") }), message: message, error: "Trusted REST adapter has invalid or reserved effect fields"},
		{name: "unbound selector", adapter: restAdapterWith(t, func(a object) {
			a["request"].(object)["route"] = "/repos/{owner}/{repo}/issues/{number}/comments"
		}), message: message, error: "Trusted REST route contains an unbound selector"},
		{name: "conflicting repository", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","repo":"other/repo","issue_number":"7","body":"x"}`, error: "Explicit Claim repository conflicts with its trusted REST adapter"},
		{name: "unbound run attempt", adapter: restAdapterWith(t, nil), message: message, env: map[string]string{"GITHUB_RUN_ATTEMPT": "2"}, code: "claim_not_authorized"},
		{name: "missing declared field", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","issue_number":"7"}`, error: "Trusted REST adapter is missing a declared input field"},
		{name: "input over byte ceiling", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","issue_number":"7","body":"` + strings.Repeat("x", maxAdapterInputBytes) + `"}`, error: "Trusted REST effect input exceeds its byte ceiling"},
		{name: "traversing selector", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","issue_number":"../x","body":"x"}`, error: "Trusted REST route requires a bounded concrete selector"},
		{name: "dot selector", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","issue_number":".","body":"x"}`, error: "Trusted REST route requires a bounded concrete selector"},
		{name: "object selector", adapter: restAdapterWith(t, nil), message: `{"type":"github_rest","issue_number":{},"body":"x"}`, error: "Trusted REST route requires a bounded concrete selector"},
		{name: "native write fails", adapter: restAdapterWith(t, nil), message: message, intercept: func(request apiRequest) (int, any, bool) {
			return http.StatusBadGateway, object{"message": "down"}, request.Method == http.MethodPost
		}, status: http.StatusBadGateway},
		{name: "response without identity", adapter: restAdapterWith(t, nil), message: message, intercept: func(request apiRequest) (int, any, bool) {
			return http.StatusCreated, object{"id": "x"}, request.Method == http.MethodPost
		}, error: "Trusted REST response has no lossless native resource identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newAPIAdapterHarness(t, tc.env)
			h.intercept = tc.intercept
			_, err := h.x.executeRESTAdapter(t.Context(), claimEffectRequest{Adapter: tc.adapter, Message: apiAdapterObject(t, tc.message)}, false)
			require.Error(t, err)
			if tc.status != 0 {
				require.Equal(t, tc.status, httpStatus(err), err.Error())
				return
			}
			if tc.error == "" {
				require.Equal(t, tc.code, protocol.ErrorCode(err), err.Error())
				return
			}
			apiAdapterRequireError(t, err, tc.code, tc.error)
		})
	}
}
