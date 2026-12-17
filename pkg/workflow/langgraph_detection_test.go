//go:build !integration && !windows

package workflow

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

// Always exercise the real shared LangGraph and detector harnesses with a small
// executable stand-in. The opt-in case also runs the unmodified Python graph
// against a local inference server using the definition's hash-locked packages.
func TestLangGraphDetectionScratch(t *testing.T) {
	for _, realDriver := range []bool{false, true} {
		t.Run(fmt.Sprintf("real_driver=%t", realDriver), func(t *testing.T) {
			if realDriver && os.Getenv("GH_AW_LANGGRAPH_REAL_SMOKE") != "1" {
				t.Skip("set GH_AW_LANGGRAPH_REAL_SMOKE=1 on Linux with the pinned Python runtime")
			}
			root := t.TempDir()
			evidenceDir := filepath.Join(root, "read-only agent")
			require.NoError(t, os.Mkdir(evidenceDir, 0o700))
			evidence := filepath.Join(evidenceDir, "langgraph.traj.json")
			require.NoError(t, os.WriteFile(evidence, []byte("main-agent evidence"), 0o400))
			require.NoError(t, os.Chmod(evidenceDir, 0o500))
			t.Cleanup(func() { _ = os.Chmod(evidenceDir, 0o700) })
			// Permissions model protected evidence here; this is not a container mount test.
			capture := filepath.Join(root, "capture.json")
			config := map[string]any{
				"harness":  filepath.Join(root, "langgraph_harness.cjs"),
				"evidence": evidence, "capture": capture, "sink": filepath.Join(root, "verdict.json"),
			}
			base := langGraphHarnessCommand(t, root)
			base.Env = append(base.Env, "GH_AW_LANGGRAPH_TRAJECTORY="+evidence, "GH_AW_SAFE_OUTPUTS=")
			var requests atomic.Int32
			if realDriver {
				def := loadLangGraphSample(t)
				engine, err := NewBehaviorDefinedEngine(def)
				require.NoError(t, err)
				packages := runPipInstallationStep(t, engine)
				server := langGraphDetectionServer(t, evidence, &requests)
				defer server.Close()
				config["driver"] = map[string]any{"command": "python3", "args": def.Behaviors.Execution.Args}
				base.Env = append(base.Env, "GH_AW_ENGINE_VERSION="+def.Version, "GH_AW_PYTHON_PACKAGES="+packages,
					fmt.Sprintf(`LANGGRAPH_TEST_REFLECT={"ok":true,"reflectData":{"endpoints":[{"provider":"github","configured":true,"models_url":"%s/v1/models"}]}}`, server.URL))
			}
			encoded, err := json.Marshal(config)
			require.NoError(t, err)
			configPath := filepath.Join(root, "config.json")
			require.NoError(t, os.WriteFile(configPath, encoded, 0o600))
			cmd := nodejstest.Command(t, nodejstest.Fixture(t, "langgraph_detection.cjs"), "run", configPath)
			cmd.Env = base.Env
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
			contents, err := os.ReadFile(capture)
			require.NoError(t, err)
			var observed struct {
				Mode     int
				Contents struct {
					ExitStatus string `json:"exit_status"`
				}
				Reflect map[string]any
			}
			require.NoError(t, json.Unmarshal(contents, &observed))
			require.Equal(t, 0o600, observed.Mode)
			require.Equal(t, "Completed", observed.Contents.ExitStatus)
			require.Contains(t, observed.Reflect, "endpoints")
			original, err := os.ReadFile(evidence)
			require.NoError(t, err)
			require.Equal(t, "main-agent evidence", string(original))
			entries, err := os.ReadDir(evidenceDir)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			if realDriver {
				require.Equal(t, int32(4), requests.Load(), "read evidence, report, finish, completion check")
			}
		})
	}
}

func langGraphDetectionServer(t *testing.T, evidence string, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var request json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		call := requests.Add(1)
		message := map[string]any{"role": "assistant", "content": "Assessment reported."}
		finish := "stop"
		if call <= 2 {
			name, args := "read_file", map[string]string{"path": evidence}
			if call == 2 {
				if !strings.Contains(string(request), "main-agent evidence") {
					t.Error("inference history lacks the evidence read")
				}
				name, args = "run_shell", map[string]string{"command": "threat_detection_result --prompt-injection=false --secret-leak=false --malicious-patch=false"}
			}
			encoded, err := json.Marshal(args)
			if err != nil {
				t.Error(err)
				http.Error(w, "encode tool call", http.StatusInternalServerError)
				return
			}
			message = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
				"id": fmt.Sprintf("call_%d", call), "type": "function",
				"function": map[string]string{"name": name, "arguments": string(encoded)},
			}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": fmt.Sprintf("detection-%d", call), "object": "chat.completion", "created": 1, "model": "test-model",
			"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": message}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 10, "total_tokens": 20},
		})
	}))
}
