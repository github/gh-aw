//go:build !integration

package workflow

import (
	"os"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/require"
)

func TestSplitGolden(t *testing.T) {
	golden, err := os.ReadFile("testdata/split/caller-v1.golden")
	require.NoError(t, err)
	doc := yamlFinalization{
		split: &splitPlan{runner: "runs-on: ubuntu-latest", permissions: map[string]string{"contents": "read"}},
		data:  &WorkflowData{}, content: "jobs:\n  activation:\n    needs: split_contract\n    if: \"${{ needs.split_contract.result == 'success' }}\"\n    permissions: {contents: read}\n",
	}
	doc.inventory.secrets = []string{"BOT_TOKEN"}
	require.NoError(t, doc.assembleSplit("name: Doctor\nrun-name: Check health\nconcurrency: doctor\npermissions: {}\non:\n  push: {branches: [main]}\n"))
	require.True(t, strings.HasPrefix(doc.content, "on:\n    workflow_call:\n"))
	header, err := (&LockMetadata{SchemaVersion: LockSchemaV4, SplitMetadata: doc.header.split}).ToJSON()
	require.NoError(t, err)
	callee := []byte("# gh-aw-metadata: " + header + "\n" + doc.content)
	require.Equal(t, string(golden), string(fixtureCaller(t, callee, "v1.0.0")))
	require.Equal(t, "compatible", CompareSplitCaller(golden, fixtureCaller(t, callee, "v2.0.0")))
	_, err = NewSplitCallerPlan(callee, "central/ops", ".github/workflows/doctor.lock.yml", "main", "v2", []string{"issues"})
	require.ErrorContains(t, err, "not enabled")
	_, err = NewSplitCallerPlan([]byte(strings.ReplaceAll(string(callee), "contents: read", "contents: write")), "central/ops", ".github/workflows/doctor.lock.yml", "main", "v2", nil)
	require.ErrorContains(t, err, "signature")
	for _, change := range []struct{ from, to string }{
		{"needs: split_contract", "needs: [other]"},
		{"'success' }}", "'success' || always() }}"},
		{"'success' }}", "'success' && (true) || (always()) }}"},
		{"${{ inputs.split_format_version }}", "'1'"},
		{"permissions: {}", "permissions: {contents: read}"},
	} {
		broken := strings.Replace(string(callee), change.from, change.to, 1)
		_, err = NewSplitCallerPlan([]byte(broken), "central/ops", ".github/workflows/doctor.lock.yml", "main", "v2", nil)
		require.Error(t, err, change.to)
	}
}

func TestSplitSemanticComparison(t *testing.T) {
	golden, err := os.ReadFile("testdata/split/caller-v1.golden")
	require.NoError(t, err)
	before := strings.Replace(string(golden), "run-name: Check health", "run-name: |-\n  # text ${{ github.ref }}", 1)
	compare := func(old, new, reason string) {
		t.Helper()
		require.Equal(t, reason, CompareSplitCaller([]byte(before), []byte(strings.ReplaceAll(before, old, new))))
	}
	compare("- main", `- "main" # maintainer note`, "compatible")
	compare("# text", "# changed", "trigger_compilation_changed")
	compare("github.ref", "github.sha", "trigger_compilation_changed")
	compare("- main", "- next\n            - main", "trigger_compilation_changed")
	compare(`"split_signature"`, `"not_signature"`, "invalid_split_metadata")
	compare(`"schema_version":"v4"`, `"schema_version":"v3"`, "invalid_split_metadata")
	compare(`"split_events"`, `"missing_events"`, "invalid_split_metadata")
	compare(`["push"]`, `["issues"]`, "invalid_split_metadata")
	compare(`["push"]`, `["push","push"]`, "invalid_split_metadata")
	compare(`"split_format_version":1`, `"split_format_version":2`, "split_format_incompatible")
	compare("sha256:f", "sha256:b", "split_signature_changed")
	compare("permissions: {}", "permissions: {}\n---\non: push", "invalid_caller_yaml")
}

func TestSplitScheduleAndPinnedRef(t *testing.T) {
	callee := compileSplitFixture(t, "v1.0.0", "  schedule: daily", "", "Check.")
	pin := strings.Repeat("a", 40)
	plan, err := NewSplitCallerPlan(callee, "central/ops", ".github/workflows/doctor.lock.yml", pin, "v1", nil)
	require.NoError(t, err)
	const path = ".github/workflows/doctor.md"
	for _, target := range []string{"org/repo", "different/consumer", "org/repo"} {
		caller, err := plan.Render(target, path)
		require.NoError(t, err)
		cron, err := parser.ScatterSchedule("FUZZY:DAILY", target+"/"+path)
		require.NoError(t, err)
		require.Contains(t, string(caller), cron)
		require.Contains(t, string(caller), "doctor.lock.yml@"+pin)
	}
}
