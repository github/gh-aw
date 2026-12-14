//go:build !integration

package workflow

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

type slackNodeResult struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Calls  int             `json:"calls"`
}

func runSlackNode(t *testing.T, plan *connectors.Plan, capability, operation string, args map[string]any, body string, status int, staged bool) (slackNodeResult, error) {
	t.Helper()
	_, err := nodejs.Executable()
	require.NoError(t, err, "Slack bundled-host tests require Node.js")
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	encoded, err := plan.Encode()
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{
		"plan": encoded, "capability": capability, "operation": operation,
		"arguments": args, "response": body, "status": status, "staged": staged,
	})
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "slack_node_harness.cjs"), runtime)
	command.Env = []string{}
	command.Stdin = strings.NewReader(string(input))
	output, executionError := command.CombinedOutput()
	var result slackNodeResult
	require.NoError(t, json.Unmarshal(output, &result), "%s", output)
	return result, executionError
}

func TestSlackBundledNodeReadContract(t *testing.T) {
	config := slackDocumentationPlan(t)
	body := `{"ok":true,"has_more":false,"messages":[{"ts":"1515449522.000016","text":"Untrusted fixture"}],"response_metadata":{"next_cursor":""},"private":"excluded"}`
	result, err := runSlackNode(t, config.Agent, "mcp", "read-thread", slackDocumentationArguments(), body, 200, false)
	require.NoError(t, err, "%s", result.Error)
	require.Equal(t, 1, result.Calls)
	var actual connectors.Result
	require.NoError(t, json.Unmarshal(result.Result, &actual))
	require.True(t, actual.Untrusted)
	require.JSONEq(t, `{"has-more":false,"messages":[{"ts":"1515449522.000016","text":"Untrusted fixture"}]}`, string(actual.Data))
}

func TestSlackBundledNodeCursorEvidence(t *testing.T) {
	config := slackDocumentationPlan(t)
	for _, cursor := range []string{`""`, `null`, `"next"`, `" "`, `false`, `0`, `[]`, `{}`} {
		t.Run(cursor, func(t *testing.T) {
			body := `{"ok":true,"has_more":false,"messages":[{"ts":"1515449522.000016"}],"response_metadata":{"next_cursor":` + cursor + `}}`
			result, err := runSlackNode(t, config.Agent, "mcp", "read-thread", slackDocumentationArguments(), body, 200, false)
			if cursor == `""` || cursor == `null` {
				require.NoError(t, err, "%s", result.Error)
			} else {
				require.Error(t, err)
				require.Contains(t, result.Error, "optional evidence")
			}
			require.Equal(t, 1, result.Calls)
		})
	}
}

func TestSlackBundledNodeCompletePageByteBound(t *testing.T) {
	config := slackDocumentationPlan(t)
	body := `{"ok":true,"has_more":false,"messages":[{"ts":"1515449522.000016"}]}`
	body += strings.Repeat(" ", 65536-len(body))
	result, err := runSlackNode(t, config.Agent, "mcp", "read-thread", slackDocumentationArguments(), body, 200, false)
	require.NoError(t, err, "%s", result.Error)
	result, err = runSlackNode(t, config.Agent, "mcp", "read-thread", slackDocumentationArguments(), body+" ", 200, false)
	require.Error(t, err)
	require.Contains(t, result.Error, "byte bound")
	require.Equal(t, 1, result.Calls)
}

func TestSlackBundledNodeReplyAndStaging(t *testing.T) {
	config := slackDocumentationPlan(t)
	args := slackDocumentationArguments()
	args["text"] = "Reviewed."
	staged, err := runSlackNode(t, config.SafeOutputs, "safe-output", "reply-in-thread", args, "", 200, true)
	require.NoError(t, err, "%s", staged.Error)
	require.Equal(t, 0, staged.Calls)
	require.Contains(t, string(staged.Result), `"staged":true`)
	body := `{"ok":true,"channel":"C123ABC456","ts":"1515449599.000001","message":{"thread_ts":"1515449522.000016"},"private":"excluded"}`
	result, err := runSlackNode(t, config.SafeOutputs, "safe-output", "reply-in-thread", args, body, 200, false)
	require.NoError(t, err, "%s", result.Error)
	require.Equal(t, 1, result.Calls)
	var actual connectors.Result
	require.NoError(t, json.Unmarshal(result.Result, &actual))
	require.JSONEq(t, `{"channel":"C123ABC456","message-id":"1515449599.000001","thread-id":"1515449522.000016"}`, string(actual.Data))
}

func TestSlackBundledNodeUnicodeTextLimit(t *testing.T) {
	config := slackDocumentationPlan(t)
	for _, character := range []string{"x", "\u00e9", "\U0001f600"} {
		args := slackDocumentationArguments()
		args["text"] = strings.Repeat(character, 4000)
		_, err := config.SafeOutputs.PrepareSafeOutput("reply-in-thread", args)
		require.NoError(t, err)
		result, err := runSlackNode(t, config.SafeOutputs, "safe-output", "reply-in-thread", args, "", 200, true)
		require.NoError(t, err, "%s", result.Error)
		require.Equal(t, 0, result.Calls)
		args["text"] = strings.Repeat(character, 4001)
		_, err = config.SafeOutputs.PrepareSafeOutput("reply-in-thread", args)
		require.Error(t, err)
		result, err = runSlackNode(t, config.SafeOutputs, "safe-output", "reply-in-thread", args, "", 200, true)
		require.Error(t, err)
		require.Equal(t, 0, result.Calls)
	}
}

func TestSlackBundledNodeWriteErrorsNeverRetry(t *testing.T) {
	config := slackDocumentationPlan(t)
	for _, failure := range []struct {
		body   string
		status int
	}{
		{`{"ok":false,"error":"internal_error"}`, 200},
		{`{"ok":true,"channel":"COTHER","ts":"1515449599.000001","message":{"thread_ts":"1515449522.000016"}}`, 200},
		{`{"ok":true,"channel":"C123ABC456","ts":"1515449599.000001","message":{"thread_ts":"1515449522.000017"}}`, 200},
		{`{"ok":false,"error":"ratelimited"}`, 429},
		{`{"ok":false}`, 503},
		{"", 307},
	} {
		args := slackDocumentationArguments()
		args["text"] = "Reviewed."
		result, err := runSlackNode(t, config.SafeOutputs, "safe-output", "reply-in-thread", args, failure.body, failure.status, false)
		require.Error(t, err)
		require.NotEmpty(t, result.Error)
		require.Equal(t, 1, result.Calls)
	}
}
