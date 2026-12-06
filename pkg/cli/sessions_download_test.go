//go:build !integration

package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

const sessionTestHeader = `{"type":"session.format","data":{"version":1},"provenance":{"component":"collector"}}` + "\n"
const sessionTestAgentEvent = `{"type":"assistant.message","data":{"content":"Session download works.\n"},"timestamp":"2026-10-02T00:00:01Z","id":"native-1","provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":0}}` + "\n"

func writeSessionTestFile(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(file), constants.DirPermSensitive))
	require.NoError(t, os.WriteFile(file, []byte(content), constants.FilePermSensitive))
}

func checkpointSessionForTest(prefix string) string {
	digest := sha256.Sum256([]byte(prefix))
	checkpoint := fmt.Sprintf(
		`{"type":"session.checkpoint","data":{"algorithm":"sha256","digest":%q,"eventCount":%d,"version":1},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl","index":%d}}`,
		hex.EncodeToString(digest[:]), strings.Count(prefix, "\n"), strings.Count(prefix, "\n"),
	)
	return prefix + checkpoint + "\n"
}

func installSessionTestGH(t *testing.T, artifacts map[string]map[string]string) string {
	t.Helper()
	root := t.TempDir()
	artifactRoot := filepath.Join(root, "artifacts")
	var names []string
	for name, files := range artifacts {
		names = append(names, name)
		require.NoError(t, os.MkdirAll(filepath.Join(artifactRoot, name), constants.DirPermSensitive))
		for file, content := range files {
			writeSessionTestFile(t, artifactRoot, filepath.Join(name, file), content)
		}
	}
	calls := filepath.Join(root, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$SESSION_TEST_CALLS"
if [ "$1" = "api" ]; then
  if [ -n "$SESSION_TEST_LIST_ERROR" ]; then
    echo "listing failed" >&2
    exit 1
  fi
  printf '%s' "$SESSION_TEST_NAMES"
  exit 0
fi
if [ "$1" != "run" ] || [ "$2" != "download" ]; then
  echo "unexpected gh command" >&2
  exit 1
fi
shift 3
while [ "$#" -gt 0 ]; do
  case "$1" in
    --name) name="$2"; shift 2 ;;
    --dir) dir="$2"; shift 2 ;;
    -R) shift 2 ;;
    *) echo "unexpected download argument" >&2; exit 1 ;;
  esac
done
if [ "$name" = "$SESSION_TEST_DOWNLOAD_ERROR" ]; then
  echo "artifact download denied" >&2
  exit 1
fi
mkdir -p "$dir"
cp -R "$SESSION_TEST_ARTIFACTS/$name/." "$dir"
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "gh"), []byte(script), constants.FilePermExecutable))
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SESSION_TEST_NAMES", strings.Join(names, "\n"))
	t.Setenv("SESSION_TEST_ARTIFACTS", artifactRoot)
	t.Setenv("SESSION_TEST_CALLS", calls)
	t.Setenv("SESSION_TEST_LIST_ERROR", "")
	t.Setenv("SESSION_TEST_DOWNLOAD_ERROR", "")
	return calls
}

func executeSessionTestCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := NewSessionsCommand()
	cmd.PersistentFlags().Bool("verbose", false, "Verbose output")
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(append([]string{"download"}, args...))
	err := cmd.Execute()
	return output.String(), err
}

func TestSessionsDownloadUsageFirst(t *testing.T) {
	content := sessionTestHeader + sessionTestAgentEvent
	calls := installSessionTestGH(t, map[string]map[string]string{
		"usage": {"aw_session.jsonl": content},
		"agent": {"agent-session.jsonl": "must not be read"},
	})
	// Published JSONL downloads do not depend on Node.js.
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(calls), "node"), []byte("#!/bin/sh\nexit 1\n"), constants.FilePermExecutable))
	output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
	require.NoError(t, err)
	require.Equal(t, content, output)
	commands, err := os.ReadFile(calls)
	require.NoError(t, err)
	require.Contains(t, string(commands), "repos/owner/repo/actions/runs/123/artifacts")
	require.Contains(t, string(commands), "--name usage")
	require.Regexp(t, `-R ([^ ]*/)?owner/repo`, string(commands))
	require.NotContains(t, string(commands), "--name agent")
}

func TestSessionsDownloadVerifiesPublishedCheckpoint(t *testing.T) {
	content := checkpointSessionForTest(sessionTestHeader + sessionTestAgentEvent)
	installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": content}})
	output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
	require.NoError(t, err)
	require.Equal(t, content, output)

	tampered := strings.Replace(content, "Session download works.", "edited content", 1)
	installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": tampered}})
	_, err = executeSessionTestCommand(t, "123", "--repo", "owner/repo")
	require.ErrorContains(t, err, "checkpoint digest does not match")

	whitespaceTampered := strings.Replace(content, `"type":"assistant.message"`, ` "type":"assistant.message"`, 1)
	installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": whitespaceTampered}})
	_, err = executeSessionTestCommand(t, "123", "--repo", "owner/repo")
	require.ErrorContains(t, err, "checkpoint digest does not match")
}

func TestLoadGraderRunPayloadDownloadsUnifiedSession(t *testing.T) {
	for _, artifact := range []string{"usage", "called-usage"} {
		t.Run(artifact, func(t *testing.T) {
			content := sessionTestHeader + sessionTestAgentEvent
			installSessionTestGH(t, map[string]map[string]string{artifact: {"aw_session.jsonl": content}})
			payload, err := loadGraderRunPayload(context.Background(), graderRunConfig{RunID: 123, Repo: "owner/repo"})
			require.NoError(t, err)
			var events []json.RawMessage
			require.NoError(t, json.Unmarshal(payload, &events))
			require.Len(t, events, 2)
		})
	}
}

func TestLoadGraderRunPayloadSurfacesDownloadErrors(t *testing.T) {
	installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": sessionTestHeader}})
	t.Setenv("SESSION_TEST_DOWNLOAD_ERROR", "usage")
	_, err := loadGraderRunPayload(context.Background(), graderRunConfig{RunID: 123, Repo: "owner/repo"})
	require.ErrorContains(t, err, "failed to download usage artifact")
}

func TestSessionsDownloadNormalizesPublishedPiObservations(t *testing.T) {
	for _, format := range []string{"jsonl", "markdown"} {
		t.Run(format, func(t *testing.T) {
			requireSessionTestNode(t)
			content := sessionTestHeader +
				`{"type":"pi.message_snapshot","data":{"sourceEngine":"p\u0069","role":"assistant","model":"reported","usage":{"input":0,"output":2}},"id":"snapshot","timestamp":0,"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":0}}` + "\n" +
				sessionTestAgentEvent +
				`{"type":"pi.tool_execution_update","data":{"toolCallId":"call","input":false,"partialResult":0},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":2}}` + "\n" +
				`{"type":"pi.agent_settled","data":{},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":3}}` + "\n" +
				`{"type":"session.result","data":{"numTurns":1,"usage":{"inputTokens":0,"outputTokens":2}},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":4}}` + "\n" +
				`{"type":"pi.future_extension","data":{"opaque":[false,0,null]},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":5}}` + "\n"
			calls := installSessionTestGH(t, map[string]map[string]string{
				"usage": {"aw_session.jsonl": content},
				"info":  {"aw_info.json": `{"engine_id":"pi"}`},
				"agent": {"agent-session.jsonl": "must not be read"},
			})
			output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo", "--format", format)
			require.NoError(t, err)
			require.NotContains(t, output, "pi.message_snapshot")
			require.NotContains(t, output, "pi.tool_execution_update")
			require.NotContains(t, output, "pi.agent_settled")
			require.Contains(t, output, "session.info")
			require.Contains(t, output, "tool.execution_update")
			require.Contains(t, output, "session.idle")
			require.Contains(t, output, "pi.future_extension")
			if format == "jsonl" {
				require.Equal(t, 1, strings.Count(output, "Session download works."))
				require.NoError(t, validateSessionJSONL([]byte(output)))
				require.Contains(t, output, `"usageSnapshot":{"input":0,"output":2}`)
				require.Contains(t, output, `"input":false,"output":0`)
				require.Contains(t, output, `"id":"snapshot","timestamp":0`)
				require.Contains(t, output, `"numTurns":1`)
			} else {
				require.Contains(t, output, "Chronological trace")
				conversationStart := strings.Index(output, "### Conversation")
				timelineStart := strings.Index(output, "<summary>Full timeline")
				require.GreaterOrEqual(t, conversationStart, 0)
				require.Greater(t, timelineStart, conversationStart)
				require.Equal(t, 1, strings.Count(output[conversationStart:timelineStart], "Session download works."))
				require.Equal(t, 1, strings.Count(output[timelineStart:], "Session download works."))
			}
			commands, err := os.ReadFile(calls)
			require.NoError(t, err)
			require.Contains(t, string(commands), "--name info")
			require.NotContains(t, string(commands), "--name agent")
		})
	}
}

func TestSessionsDownloadOpaquePiObservationsDoNotRequireNode(t *testing.T) {
	for _, event := range []string{
		`{"type":"pi.future_extension","data":{"opaque":[false,0,null]},"provenance":{"component":"agent"}}`,
		`{"type":"pi.message_snapshot","data":{"sourceEngine":"copilot","role":"assistant"},"provenance":{"component":"agent"}}`,
		`{"type":"pi.message_snapshot","data":{"sourceEngine":null,"role":"assistant"},"provenance":{"component":"agent"}}`,
		`{"type":"pi.message_snapshot","data":{"sourceEngine":["pi"],"role":"assistant"},"provenance":{"component":"agent"}}`,
	} {
		content := sessionTestHeader + event + "\n"
		calls := installSessionTestGH(t, map[string]map[string]string{
			"usage": {"aw_session.jsonl": content},
			"info":  {"aw_info.json": `{"engine_id":"pi"}`},
		})
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(calls), "node"), []byte("#!/bin/sh\nexit 1\n"), constants.FilePermExecutable))
		output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
		require.NoError(t, err)
		require.Equal(t, content, output)
		commands, err := os.ReadFile(calls)
		require.NoError(t, err)
		require.NotContains(t, string(commands), "--name info")
	}
}

func TestSessionsDownloadPiNormalizationRequiresTrustedMetadata(t *testing.T) {
	for _, engine := range []string{"copilot", "aider", ""} {
		t.Run(engine, func(t *testing.T) {
			content := sessionTestHeader + `{"type":"pi.message_snapshot","data":{"role":"assistant","model":"untrusted","sourceEngine":"pi"},"provenance":{"component":"agent"}}` + "\n"
			artifacts := map[string]map[string]string{"usage": {"aw_session.jsonl": content}}
			if engine != "" {
				artifacts["info"] = map[string]string{"aw_info.json": `{"engine_id":"` + engine + `"}`}
			}
			calls := installSessionTestGH(t, artifacts)
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(calls), "node"), []byte("#!/bin/sh\nexit 1\n"), constants.FilePermExecutable))
			output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
			require.NoError(t, err)
			require.Equal(t, content, output)
		})
	}
}

func TestSessionsDownloadReportsPiNormalizerFailure(t *testing.T) {
	content := sessionTestHeader + `{"type":"pi.message_snapshot","data":{"role":"assistant"},"provenance":{"component":"agent"}}` + "\n"
	calls := installSessionTestGH(t, map[string]map[string]string{
		"usage": {"aw_session.jsonl": content},
		"info":  {"aw_info.json": `{"engine_id":"pi"}`},
	})
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(calls), "node"), []byte("#!/bin/sh\necho 'normalizer unavailable' >&2\nexit 1\n"), constants.FilePermExecutable))
	_, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
	require.ErrorContains(t, err, `failed to normalize published session for engine "pi"`)
	require.ErrorContains(t, err, "normalizer unavailable")
}

func TestSessionsDownloadReconstructs(t *testing.T) {
	for _, usagePresent := range []bool{true, false} {
		for _, format := range []string{"jsonl", "markdown"} {
			t.Run(format+"/usage="+strconv.FormatBool(usagePresent), func(t *testing.T) {
				requireSessionTestNode(t)
				artifacts := map[string]map[string]string{
					"agent": {
						"agent-session.jsonl":               `{"type":"assistant.message","data":{"content":"Reconstructed session"},"id":"native-1","timestamp":"2026-10-02T00:00:01Z"}` + "\n",
						"aw_info.json":                      `{"engine_id":"copilot","run_id":"123"}`,
						"mcp-logs/gateway.jsonl":            `{"event":"tool_call","timestamp":"2026-10-02T00:00:02Z","tool_name":"list_issues","server_name":"github"}` + "\n",
						"agent/graders/grader_results.json": `{"run":{"id":"123","attempt":1},"results":[{"id":"quality","score":0,"passed":false}]}`,
					},
				}
				if usagePresent {
					artifacts["usage"] = map[string]string{"agent/execution.json": `{"exitCode":0}`}
				}
				calls := installSessionTestGH(t, artifacts)
				output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo", "--format", format)
				require.NoError(t, err)
				require.Contains(t, output, "Reconstructed session")
				require.Contains(t, output, "mcp.tool_call")
				require.Contains(t, output, "grader.result")
				if format == "jsonl" {
					require.NoError(t, validateSessionJSONL([]byte(output)))
					require.Contains(t, output, `"id":"native-1"`)
					require.Contains(t, output, `"component":"agent"`)
					require.Contains(t, output, `"type":"session.collection"`)
					require.Contains(t, output, `"absentComponents"`)
				} else {
					require.Contains(t, output, "<summary>Unified session</summary>")
				}
				commands, err := os.ReadFile(calls)
				require.NoError(t, err)
				if usagePresent {
					require.Less(t, strings.Index(string(commands), "--name usage"), strings.Index(string(commands), "--name agent"))
				}
			})
		}
	}
}

func TestSessionsDownloadLegacyAgentUsesInfo(t *testing.T) {
	requireSessionTestNode(t)
	calls := installSessionTestGH(t, map[string]map[string]string{
		"agent-artifacts": {
			"tmp/gh-aw/agent-stdio.log": `{"type":"assistant","message":{"content":[{"type":"text","text":"Claude reconstructed"}]}}` + "\n",
		},
		"info": {"aw_info.json": `{"engine_id":"claude"}`},
	})
	output, err := executeSessionTestCommand(t, "https://github.example.com/owner/repo/actions/runs/123")
	require.NoError(t, err)
	require.NoError(t, validateSessionJSONL([]byte(output)))
	require.Contains(t, output, "Claude reconstructed")
	commands, err := os.ReadFile(calls)
	require.NoError(t, err)
	require.Contains(t, string(commands), "--hostname github.example.com")
	require.Contains(t, string(commands), "-R github.example.com/owner/repo")
	require.Contains(t, string(commands), "--name agent-artifacts")
	require.Contains(t, string(commands), "--name info")
}

func TestSessionsDownloadWithoutEngineMetadata(t *testing.T) {
	requireSessionTestNode(t)
	for _, logFile := range []string{"sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl"} {
		t.Run(logFile, func(t *testing.T) {
			installSessionTestGH(t, map[string]map[string]string{
				"agent": {
					logFile: `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Metadata-free Pi session"}]}}` + "\n",
				},
			})
			output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo")
			require.NoError(t, err)
			require.NoError(t, validateSessionJSONL([]byte(output)))
			require.Contains(t, output, "Metadata-free Pi session")
		})
	}
}

func TestSessionsDownloadPreviousVersions(t *testing.T) {
	requireSessionTestNode(t)
	for _, test := range []struct {
		engine   string
		artifact string
		logFile  string
		metadata string
		content  string
	}{
		{"claude", "agent-stdio-log", "agent-stdio.log", "aw_info", `{"type":"assistant","message":{"content":[{"type":"text","text":"Legacy session"}]}}`},
		{"codex", "agent", "agent-stdio.log", "activation", `{"type":"item.completed","item":{"type":"agent_message","text":"Legacy session"}}`},
		{"copilot", "call-agent-artifacts", "sandbox/agent/logs/copilot-session-state/session/events.jsonl", "aw-info", `{"type":"assistant.message","data":{"content":"Legacy session"},"id":"native-copilot"}`},
		{"pi", "agent", "pi-streaming.jsonl", "info", `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Legacy session"}]}}`},
	} {
		t.Run(test.engine, func(t *testing.T) {
			// Previous versions have neither aw_session.jsonl nor agent-session.jsonl.
			calls := installSessionTestGH(t, map[string]map[string]string{
				"usage":       {"agent_usage.json": "{}"},
				test.artifact: {test.logFile: test.content + "\n"},
				test.metadata: {"aw_info.json": `{"engine_id":"` + test.engine + `"}`},
			})
			for _, format := range []string{"jsonl", "markdown"} {
				output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo", "--format", format)
				require.NoError(t, err)
				require.Contains(t, output, "Legacy session")
				if format == "jsonl" {
					require.NoError(t, validateSessionJSONL([]byte(output)))
					require.Contains(t, output, `"component":"agent"`)
				} else {
					require.Contains(t, output, "<summary>Unified session</summary>")
				}
			}
			commands, err := os.ReadFile(calls)
			require.NoError(t, err)
			require.Less(t, strings.Index(string(commands), "--name usage"), strings.Index(string(commands), "--name "+test.artifact))
			require.Contains(t, string(commands), "--name "+test.metadata)
		})
	}
}

func TestSessionsDownloadMarkdownAndOutput(t *testing.T) {
	requireSessionTestNode(t)
	content := sessionTestHeader + sessionTestAgentEvent + `{"type":"user.message","data":{"content":"private prompt"},"provenance":{"component":"agent","phase":"agent","path":"agent-session.jsonl","index":1}}` + "\n"
	installSessionTestGH(t, map[string]map[string]string{"call-usage": {"aw_session.jsonl": content}})
	for _, format := range []string{"jsonl", "markdown"} {
		t.Run(format, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "session")
			output, err := executeSessionTestCommand(t, "123", "--repo", "github.example.com/owner/repo", "--format", format, "-o", file)
			require.NoError(t, err)
			require.Empty(t, output)
			written, err := os.ReadFile(file)
			require.NoError(t, err)
			if format == "jsonl" {
				require.Equal(t, content, string(written))
			} else {
				require.Contains(t, string(written), "<summary>Unified session</summary>")
				require.Contains(t, string(written), "Session download works.")
				require.NotContains(t, string(written), "private prompt")
			}
		})
	}
}

func TestSessionsDownloadOutputFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permission bits are only enforced on Unix")
	}
	content := sessionTestHeader + sessionTestAgentEvent
	tests := []struct {
		name         string
		existingMode os.FileMode
		create       bool
		wantMode     os.FileMode
	}{
		{name: "new file", wantMode: constants.FilePermSensitive},
		{name: "restrict public file", existingMode: constants.FilePermPublic, create: true, wantMode: constants.FilePermSensitive},
		{name: "preserve restrictive file", existingMode: 0o400, create: true, wantMode: 0o400},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			installSessionTestGH(t, map[string]map[string]string{"usage": {"aw_session.jsonl": content}})
			file := filepath.Join(t.TempDir(), "session.jsonl")
			if test.create {
				require.NoError(t, os.WriteFile(file, []byte("old"), test.existingMode))
			}
			_, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo", "-o", file)
			require.NoError(t, err)
			info, err := os.Stat(file)
			require.NoError(t, err)
			require.Equal(t, test.wantMode, info.Mode().Perm())
		})
	}
}

func TestSessionsDownloadErrors(t *testing.T) {
	tests := []struct {
		name      string
		artifacts map[string]map[string]string
		env       string
		envValue  string
		want      string
	}{
		{"no artifacts", nil, "", "", "no agent artifact"},
		{"usage without session or agent", map[string]map[string]string{"usage": {"agent_usage.json": "{}"}}, "", "", "no agent artifact"},
		{"empty published session", map[string]map[string]string{"usage": {"aw_session.jsonl": ""}, "agent": {}}, "", "", "session is empty"},
		{"invalid published session", map[string]map[string]string{"usage": {"aw_session.jsonl": "invalid"}, "agent": {}}, "", "", "invalid session JSONL"},
		{"list failure", nil, "SESSION_TEST_LIST_ERROR", "1", "failed to list artifacts"},
		{"download failure", map[string]map[string]string{"usage": {}}, "SESSION_TEST_DOWNLOAD_ERROR", "usage", "artifact download denied"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			calls := installSessionTestGH(t, test.artifacts)
			if test.env != "" {
				t.Setenv(test.env, test.envValue)
			}
			file := filepath.Join(t.TempDir(), "session")
			require.NoError(t, os.WriteFile(file, []byte("existing output"), constants.FilePermSensitive))
			output, err := executeSessionTestCommand(t, "123", "--repo", "owner/repo", "-o", file)
			require.ErrorContains(t, err, test.want)
			require.Empty(t, output)
			written, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, "existing output", string(written))
			commands, err := os.ReadFile(calls)
			require.NoError(t, err)
			require.NotContains(t, string(commands), "--name agent")
		})
	}
}

func TestSessionsDownloadArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{}, {"123", "456"}, {"123", "--format", "json"}, {"not-a-run"},
		{"0"}, {"123", "--repo", "invalid"},
	} {
		_, err := executeSessionTestCommand(t, args...)
		require.Error(t, err, "%v", args)
	}

}

func TestSessionsDownloadExperimentalHelp(t *testing.T) {
	t.Parallel()
	cmd := NewSessionsCommand()
	require.Contains(t, cmd.Short, "Experimental:")
	download, _, err := cmd.Find([]string{"download"})
	require.NoError(t, err)
	require.Contains(t, download.Short, "Experimental:")
	require.Contains(t, download.Long, "Experimental:")
}

func TestSessionsDownloadStdoutOverridesRootDiagnostics(t *testing.T) {
	t.Parallel()
	root := &cobra.Command{Use: "gh aw"}
	root.SetOut(&bytes.Buffer{})
	sessions := NewSessionsCommand()
	root.AddCommand(sessions)
	download, _, err := root.Find([]string{"sessions", "download"})
	require.NoError(t, err)
	require.Same(t, os.Stdout, download.OutOrStdout())
}

func TestSessionArtifactName(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		names []string
		base  string
		want  string
	}{
		{[]string{"call-usage", "usage"}, "usage", "usage"},
		{[]string{"call-usage"}, "usage", "call-usage"},
		{[]string{"agent-artifacts"}, "agent", "agent-artifacts"},
		{[]string{"activation"}, "usage", ""},
	} {
		name, err := sessionArtifactName(test.names, test.base, "agent-artifacts")
		require.NoError(t, err)
		require.Equal(t, test.want, name)
	}
	_, err := sessionArtifactName([]string{"one-usage", "two-usage"}, "usage", "")
	require.ErrorContains(t, err, "multiple usage artifacts")

	name, err := sessionArtifactName([]string{"caller-info", "caller-aw-info"}, "info", "")
	require.NoError(t, err)
	require.Equal(t, "caller-info", name)
	name, err = sessionArtifactName([]string{"caller-info", "caller-aw-info"}, "aw-info", "aw_info")
	require.NoError(t, err)
	require.Equal(t, "caller-aw-info", name)
}

func TestValidateSessionJSONL(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		content string
		wantErr string
	}{
		{"valid", sessionTestHeader + sessionTestAgentEvent, ""},
		{"large event", sessionTestHeader + `{"type":"vendor.extension","data":{"content":"` + strings.Repeat("x", 100000) + `"}}` + "\n", ""},
		{"empty", "\n", "session is empty"},
		{"missing header", sessionTestAgentEvent, "leading session.format"},
		{"duplicate header", sessionTestHeader + sessionTestHeader, "multiple collector format"},
		{"future version", strings.Replace(sessionTestHeader, `"version":1`, `"version":2`, 1), "unsupported unified session"},
		{"string version", strings.Replace(sessionTestHeader, `"version":1`, `"version":"1"`, 1), "invalid unified session file-format"},
		{"malformed", sessionTestHeader + "{", "line 2"},
		{"legacy event", sessionTestHeader + `{"type":"assistant","data":{}}`, "namespaced type"},
		{"null data", sessionTestHeader + `{"type":"assistant.message","data":null}`, "object data"},
		{"array data", sessionTestHeader + `{"type":"assistant.message","data":[]}`, "object data"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateSessionJSONL([]byte(test.content))
			if test.wantErr == "" {
				require.NoError(t, err)
				for line := range strings.SplitSeq(strings.TrimSpace(test.content), "\n") {
					require.True(t, json.Valid([]byte(line)))
				}
			} else {
				require.ErrorContains(t, err, test.wantErr)
			}
		})
	}
	validCheckpoint := checkpointSessionForTest(sessionTestHeader + sessionTestAgentEvent)
	require.NoError(t, validateSessionJSONL([]byte(validCheckpoint)))
	tamperedCheckpoint := strings.Replace(validCheckpoint, "Session download works.", "edited content", 1)
	require.ErrorContains(t, validateSessionJSONL([]byte(tamperedCheckpoint)), "checkpoint digest does not match")
}

func TestVerifyUnifiedSessionCheckpointFixedVector(t *testing.T) {
	prefix := `{"type":"session.format","data":{"version":1},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl","index":0}}` + "\n"
	checkpoint := `{"type":"session.checkpoint","data":{"algorithm":"sha256","digest":"59ba76261e0d5232084d7f2801a7f4961e32a4f1b2eb71fd710d66c80bcef490","eventCount":1,"version":1},"provenance":{"component":"collector","phase":"conclusion","path":"usage/aw_session.jsonl","index":1}}` + "\n"
	hasCheckpoint, err := verifyUnifiedSessionCheckpoint([]byte(prefix + checkpoint))
	require.NoError(t, err)
	require.True(t, hasCheckpoint)

	for _, malformed := range []string{
		strings.Replace(checkpoint, `"type":"session.checkpoint"`, `"type":"session.checkpoint","type":"vendor.extension"`, 1),
		strings.Replace(checkpoint, `"type":"session.checkpoint"`, `"type":"session.checkpoint","\u0074ype":"vendor.extension"`, 1),
	} {
		_, err := verifyUnifiedSessionCheckpoint([]byte(prefix + malformed))
		require.ErrorContains(t, err, "duplicate type")
	}

	legacyAgy := `{"type":"session.checkpoint","data":{"step_type":"checkpoint","step_index":1},"provenance":{"component":"agent","phase":"agent","path":"agent-stdio.log","index":0}}` + "\n"
	hasCheckpoint, err = verifyUnifiedSessionCheckpoint([]byte(prefix + legacyAgy))
	require.NoError(t, err)
	require.False(t, hasCheckpoint)
	_, hasCheckpoint = sessionCheckpointPrefix([]byte(prefix + legacyAgy))
	require.False(t, hasCheckpoint)
}

func requireSessionTestNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required for session parser tests")
	}
}
