//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

type outcomeConformanceCase struct {
	Name      string                     `json:"name"`
	Item      CreatedItemReport          `json:"item"`
	Responses map[string]json.RawMessage `json:"responses"`
	Errors    map[string]int             `json:"errors"`
	Expected  OutcomeEvaluation          `json:"expected"`
	ZeroTouch *bool                      `json:"zero_touch"`
}

func TestOutcomeConformance(t *testing.T) {
	var cases []outcomeConformanceCase
	content, err := os.ReadFile("testdata/outcome_conformance.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(content, &cases))
	spec, err := os.ReadFile(filepath.Join("..", "..", "specs", "safe-output-lifecycle.md"))
	require.NoError(t, err)
	countMatch := regexp.MustCompile(`\b(\d+)-case fixture corpus\b`).FindSubmatch(spec)
	require.Len(t, countMatch, 2, "adoption specification must state the fixture corpus count")
	expectedCount, err := strconv.Atoi(string(countMatch[1]))
	require.NoError(t, err)
	require.Len(t, cases, expectedCount, "adoption fixture count must match specs/safe-output-lifecycle.md")
	checkOutcomeConformance(t, cases)
}

// Lean remains optional for ordinary Go development; the pilot CI invokes the
// verifier, which supplies a freshly computed oracle and requires this test.
func TestOutcomeLeanDifferential(t *testing.T) {
	path := os.Getenv("GH_AW_LEAN_ORACLE")
	if path == "" {
		t.Skip("run node specs/outcomes/lean/check.mjs to generate the Lean oracle")
	}
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	var cases []outcomeConformanceCase
	require.NoError(t, json.Unmarshal(content, &cases))
	require.NotEmpty(t, cases, "Lean must classify at least the shared corpus")
	for _, tc := range cases {
		require.NotNil(t, tc.ZeroTouch, "differential oracle must include zero-touch for %s", tc.Name)
	}
	checkOutcomeConformance(t, cases)
}

func TestOutcomeConformanceAPIErrors(t *testing.T) {
	checkOutcomeConformance(t, []outcomeConformanceCase{
		{
			Name:     "primary 404 is deletion evidence",
			Item:     CreatedItemReport{Type: "create_pull_request", Number: 1},
			Errors:   map[string]int{"pulls/1": 404},
			Expected: outcomeEvidence(OutcomeStatusRejected, EvidenceStrong, "deleted"),
		},
		{
			Name:     "primary 503 is not deletion evidence",
			Item:     CreatedItemReport{Type: "create_pull_request", Number: 1},
			Errors:   map[string]int{"pulls/1": 503},
			Expected: outcomeEvidence(OutcomeStatusError, EvidenceWeak, "evaluation_error"),
		},
	})
}

func checkOutcomeConformance(t *testing.T, cases []outcomeConformanceCase) {
	t.Helper()
	oldGet, oldArray := outcomeEvidenceGHAPIGet, outcomeEvidenceGHAPIGetArray
	oldPR, oldPRArray := outcomeEvalPRGHAPIGet, outcomeEvalPRGHAPIGetArray
	oldClose, oldCloseArray := closeStickyGHAPIGet, closeStickyGHAPIGetArray
	oldUpdate, oldReview, oldReviewArray := outcomeUpdateGHAPIGet, outcomeReviewGHAPIGet, outcomeReviewGHAPIGetArray
	oldGeneric, oldWorkflow := genericOutcomeGHAPIGet, workflowOutcomeGHAPIGet
	t.Cleanup(func() {
		outcomeEvidenceGHAPIGet, outcomeEvidenceGHAPIGetArray = oldGet, oldArray
		outcomeEvalPRGHAPIGet, outcomeEvalPRGHAPIGetArray = oldPR, oldPRArray
		closeStickyGHAPIGet, closeStickyGHAPIGetArray = oldClose, oldCloseArray
		outcomeUpdateGHAPIGet, outcomeReviewGHAPIGet, outcomeReviewGHAPIGetArray = oldUpdate, oldReview, oldReviewArray
		genericOutcomeGHAPIGet, workflowOutcomeGHAPIGet = oldGeneric, oldWorkflow
	})
	for index, tc := range cases {
		t.Run(fmt.Sprintf("fixture-%03d", index), func(t *testing.T) {
			t.Logf("oracle fixture: %s", tc.Name)
			read := func(endpoint string, target any) error {
				if status := tc.Errors[endpoint]; status != 0 {
					return fmt.Errorf("HTTP %d %s", status, http.StatusText(status))
				}
				raw, ok := tc.Responses[endpoint]
				if !ok {
					return fmt.Errorf("unavailable fixture endpoint %s", endpoint)
				}
				return json.Unmarshal(raw, target)
			}
			get := func(_ context.Context, endpoint, repo string) (map[string]any, error) {
				if repo != "acme/repo" || tc.Responses["repos/"+repo+"/"+endpoint] != nil {
					endpoint = "repos/" + repo + "/" + endpoint
				}
				var value map[string]any
				err := read(endpoint, &value)
				return value, err
			}
			array := func(_ context.Context, endpoint, _ string) ([]map[string]any, error) {
				var value []map[string]any
				err := read(endpoint, &value)
				return value, err
			}
			outcomeEvidenceGHAPIGet, outcomeEvidenceGHAPIGetArray = get, array
			outcomeEvalPRGHAPIGet, outcomeEvalPRGHAPIGetArray = get, array
			closeStickyGHAPIGet, closeStickyGHAPIGetArray = get, array
			outcomeUpdateGHAPIGet, outcomeReviewGHAPIGet, outcomeReviewGHAPIGetArray = get, get, array
			genericOutcomeGHAPIGet, workflowOutcomeGHAPIGet = get, get
			evaluator := outcomeEvaluators[tc.Item.Type]
			if evaluator == nil {
				evaluator = evalGenericSticky
			}
			report := evaluator(context.Background(), tc.Item, "acme/repo")
			require.Equal(t, tc.Expected, normalizeOutcomeEvaluation(report))
			if tc.ZeroTouch != nil {
				require.Equal(t, *tc.ZeroTouch, report.ZeroTouch)
			}
		})
	}
}

func TestOutcomeAPIArrayPagination(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in\n*--paginate*--slurp*) printf '%s' '[[{\"id\":1}],[{\"id\":2}]]' ;;\n*) exit 1 ;;\nesac\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	items, err := ghAPIGetArray(context.Background(), "issues/1/comments", "acme/repo")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.InDelta(t, 1, items[0]["id"], 0)
	require.InDelta(t, 2, items[1]["id"], 0)
}
