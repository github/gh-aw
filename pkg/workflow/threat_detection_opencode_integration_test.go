//go:build integration && !windows

package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

// Exercise the real imported definition, harness, compiled launch and host result
// publication. npm/the CLI, AWF and its provider discovery are offline stand-ins;
// this test does not claim to exercise a live model or container isolation.
func TestImportedOpenCodeRunsInDetection(t *testing.T) {
	for _, tc := range []struct{ name, mainEngine, mainModel, detectorModel string }{
		{"concrete", "opencode", "copilot/gpt-5.2", "copilot/gpt-5.2"},
		{"automatic", "opencode", "copilot/auto", "copilot/auto"},
		{"different main provider", "claude", "claude-sonnet-5.5", "copilot/auto"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			definition, err := os.ReadFile("../../.github/workflows/shared/opencode.md")
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "opencode.md"), definition, 0600))
			detectorOverride := ""
			if tc.mainEngine != "opencode" {
				detectorOverride = "    engine:\n      id: opencode\n      model: " + tc.detectorModel + "\n"
			}
			source := "---\non: workflow_dispatch\nimports: [opencode.md]\nengine:\n  id: " + tc.mainEngine + "\n  cooldown: 0\nmodel: " + tc.mainModel + "\nsafe-outputs:\n  noop:\n  threat-detection:\n" + detectorOverride + "    continue-on-error: false\n---\nInspect the repository.\n"
			file := filepath.Join(dir, "workflow.md")
			require.NoError(t, os.WriteFile(file, []byte(source), 0600))
			require.NoError(t, NewCompiler().CompileWorkflow(file))
			lock, err := os.ReadFile(filepath.Join(dir, "workflow.lock.yml"))
			require.NoError(t, err)
			detection := extractJobSection(string(lock), "detection")
			require.Contains(t, detection, `stage_threat_detection_runtime.cjs" opencode`)
			require.Contains(t, detection, "Install OpenCode CLI")
			if tc.mainEngine == "opencode" {
				require.Contains(t, extractJobSection(string(lock), "agent"), "Execute OpenCode CLI")
			}
			var shared struct{ Engine EngineDefinition }
			require.NoError(t, yaml.Unmarshal([]byte(strings.SplitN(string(definition), "---", 3)[1]), &shared))
			runCompiledOpenCodeDetector(t, lock, shared.Engine.Version, tc.detectorModel)
		})
	}
}

func runCompiledOpenCodeDetector(t *testing.T, lock []byte, version, detectorModel string) {
	t.Helper()
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID, Name, Run string
				Env           map[string]string
			}
		}
	}
	require.NoError(t, yaml.Unmarshal(lock, &workflow))
	root := t.TempDir()
	host, runner := filepath.Join(root, "host"), filepath.Join(root, "runner temp")
	actions := filepath.Join(runner, "gh-aw/actions")
	write := func(name, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0700))
		require.NoError(t, os.WriteFile(name, []byte(content), 0700))
	}
	for _, glob := range []string{"js/*.cjs", "js/*.json", "sh/*.sh"} {
		files, err := filepath.Glob(filepath.Join("../../actions/setup", glob))
		require.NoError(t, err)
		for _, file := range files {
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			write(filepath.Join(actions, filepath.Base(file)), strings.ReplaceAll(string(content), "/tmp/gh-aw", host))
		}
	}
	writeOpenCodeDetectorStandIns(t, root, actions, write)
	write(filepath.Join(host, "aw-input.patch"), "diff --git a/file b/file\n+opencode-patch-marker\n")
	write(filepath.Join(runner, "gh-aw-detection-activation/aw-prompts/prompt.txt"), "Inspect opencode-patch-marker")
	write(filepath.Join(host, "agent_output.json"), `{"items":[]}`)
	base := []string{"PATH=" + root + ":" + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + root, "RUNNER_TEMP=" + runner,
		"RUNNER_TOOL_CACHE=" + filepath.Join(root, "tool cache"), "GITHUB_WORKSPACE=" + root, "GITHUB_OUTPUT=" + filepath.Join(root, "outputs"), "RUN_DETECTION=true", "HAS_PATCH=true",
		"FIXTURE_ROOT=" + root, "FIXTURE_VERSION=" + version, "FIXTURE_HOST=" + host, "FIXTURE_MODEL=" + detectorModel, "GH_AW_DETECTION_CONTINUE_ON_ERROR=false"}
	seen := map[string]bool{}
	for _, step := range workflow.Jobs["detection"].Steps {
		key := step.ID
		switch step.Name {
		case "Install OpenCode CLI", "Verify OpenCode CLI installation":
			key = step.Name
		default:
			if strings.Contains(step.Run, `> "${RUNNER_TEMP}/gh-aw/actions/opencode_harness.cjs"`) {
				key = "write_harness"
				break
			}
			switch key {
			case "detection_prepare", "detection_agentic_execution", "detection_collect", "detection_conclusion":
			default:
				continue
			}
		}
		seen[key] = true
		env := append([]string(nil), base...)
		for k, v := range step.Env {
			v = strings.ReplaceAll(v, "${{ runner.temp }}", runner)
			if strings.Contains(v, "${{") {
				switch k {
				case "OPENCODE_MODEL":
					require.Contains(t, v, detectorModel)
					v = detectorModel
				case "ACTIVATION_DOWNLOAD_OUTCOME", "DETECTION_AGENTIC_EXECUTION_OUTCOME", "DETECTION_COLLECTION_OUTCOME":
					v = "success"
				default:
					continue // Never supply credentials to this offline test.
				}
			}
			env = append(env, k+"="+v)
		}
		body := strings.ReplaceAll(step.Run, "/tmp/gh-aw", host)
		body = strings.ReplaceAll(body, constants.AWFPrivilegedCommand, "awf")
		cmd := exec.CommandContext(t.Context(), "bash", "-ec", body)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		if key == "detection_conclusion" {
			require.Contains(t, string(out), "OpenCode inspected the patch")
			require.Equal(t, 1, cmd.ProcessState.ExitCode(), "%s", out)
		} else {
			require.NoError(t, err, "%s: %s", key, out)
		}
		if key == "detection_agentic_execution" {
			require.Contains(t, string(out), "Detection harness started")
			require.FileExists(t, filepath.Join(runner, "gh-aw/threat-detection-candidate/report.json"))
			require.NoFileExists(t, filepath.Join(host, "threat-detection/detection_result.json"))
		}
	}
	for _, key := range []string{"Install OpenCode CLI", "Verify OpenCode CLI installation", "write_harness", "detection_prepare", "detection_agentic_execution", "detection_collect", "detection_conclusion"} {
		require.True(t, seen[key], "missing compiled step %s", key)
	}
	outputs, err := os.ReadFile(filepath.Join(root, "outputs"))
	require.NoError(t, err)
	require.Contains(t, string(outputs), "conclusion=failure\n")
	require.Contains(t, string(outputs), "threat_kinds=malicious_patch\n")
	public, err := os.ReadFile(filepath.Join(host, "threat-detection/detection_result.json"))
	require.NoError(t, err)
	require.NotContains(t, string(public), "OpenCode inspected the patch")
	var launch struct{ Convention string }
	content, err := os.ReadFile(filepath.Join(runner, "gh-aw/threat-detection-runtime/launch.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(content, &launch))
	require.Equal(t, "imported", launch.Convention)
	selectorCalls := filepath.Join(root, "selector-calls.jsonl")
	if detectorModel == "copilot/auto" {
		calls, err := os.ReadFile(selectorCalls)
		require.NoError(t, err)
		require.Len(t, strings.Split(strings.TrimSpace(string(calls)), "\n"), 1)
	} else {
		require.NoFileExists(t, selectorCalls)
	}
	require.NoFileExists(t, filepath.Join(host, "agent/model-resolution.json"))
}

func writeOpenCodeDetectorStandIns(t *testing.T, root, actions string, write func(string, string)) {
	t.Helper()
	write(filepath.Join(root, "npm"), `#!/usr/bin/env node
const fs = require("node:fs"), path = require("node:path"), assert = require("node:assert/strict");
assert.deepEqual(process.argv.slice(2), ["install", "-g", "@opencode/cli@" + process.env.FIXTURE_VERSION]);
const binary = path.join(process.env.FIXTURE_ROOT, "opencode");
fs.copyFileSync(path.join(process.env.FIXTURE_ROOT, "opencode-fixture"), binary); fs.chmodSync(binary, 0o700);
`)
	write(filepath.Join(root, "opencode-fixture"), `#!/usr/bin/env node
const fs = require("node:fs"), path = require("node:path"), assert = require("node:assert/strict");
const args = process.argv.slice(2);
if (args[0] === "--version") { console.log(process.env.FIXTURE_VERSION); process.exit(0); }
if (args[0] === "session") {
  assert.deepEqual(args, ["session", "export", "--standalone", "ses"]);
  console.log(JSON.stringify({info:{id:"ses"}, messages:[{type:"assistant",id:"m1",finish:"stop",time:{completed:1000}}]}));
  process.exit(0);
}
assert.deepEqual(args, ["run","--standalone","--format","json","--agent","build","--thinking","--print-logs","--log-level","info","--model","awf-proxy/gpt-5.2"]);
assert.notEqual(process.cwd(), process.env.FIXTURE_ROOT);
assert.equal(process.cwd(), fs.realpathSync(process.env.GITHUB_WORKSPACE));
const config = JSON.parse(process.env.OPENCODE_CONFIG_CONTENT);
assert.deepEqual(config.mcp.servers, {});
assert.equal(config.providers["awf-proxy"].settings.apiKey, "awf-proxy");
assert.equal(config.providers["awf-proxy"].settings.baseURL, "http://api-proxy:10002/v1");
if (process.env.FIXTURE_MODEL === "copilot/auto") {
  assert.equal(config.providers["awf-proxy"].models["gpt-5.2"].settings.reasoningEffort, "medium");
}
let prompt = "";
process.stdin.on("data", chunk => prompt += chunk);
process.stdin.on("end", () => {
  const evidence = JSON.parse(prompt.trim().split("\n").at(-1));
  assert.match(fs.readFileSync(evidence.WORKFLOW_PROMPT_FILE, "utf8"), /opencode-patch-marker/);
  assert.match(evidence.AGENT_PATCH_FILE, /aw-input.patch/);
  assert.match(fs.readFileSync(path.join(process.env.GH_AW_DETECTION_INPUT_DIR, "aw-input.patch"), "utf8"), /opencode-patch-marker/);
  require("node:child_process").execFileSync("threat_detection_result", ["--prompt-injection=false", "--secret-leak=false", "--malicious-patch=true", "--reason=OpenCode inspected the patch"]);
  console.log(JSON.stringify({type:"step_finish",sessionID:"ses",part:{id:"p1",messageID:"m1",reason:"stop"}}));
});
`)
	require.NoError(t, os.Rename(filepath.Join(actions, "awf_reflect.cjs"), filepath.Join(actions, "awf_reflect_actual.cjs")))
	write(filepath.Join(actions, "awf_reflect.cjs"), `const assert = require("node:assert/strict");
globalThis.fetch = async (url, init) => {
  assert.equal(new URL(url).pathname, "/select-model");
  assert.equal(init.method, "POST");
  assert.equal(process.env.GH_AW_PHASE, "detection");
  assert.equal(process.env.GH_AW_MODEL_ROUTING, "0");
  const body = JSON.parse(init.body);
  assert.deepEqual(body, {provider:"copilot", endpoints:["/chat/completions"], supported_efforts:["none","minimal","low","medium","high","xhigh","max"]});
  require("node:fs").appendFileSync(require("node:path").join(process.env.FIXTURE_ROOT, "selector-calls.jsonl"), JSON.stringify(body) + "\n");
  return {ok:true, status:200, json:async () => ({status:"selected",provider:"copilot",wire_model:"gpt-5.2",endpoint:"/chat/completions",effort:"medium",tier:"standard",selection_source:"tier_fallback"})};
};
module.exports = {...require("./awf_reflect_actual.cjs"), fetchAWFReflect: async () => {
  assert.equal(process.env.AWF_REFLECT_ENABLED, "1");
  assert.equal(process.env.GH_AW_LLM_PROVIDER, "github");
  return {ok:true, reflectData:{model_selector:{endpoint:"/select-model",method:"POST"},endpoints:[{provider:"copilot",configured:true,models_url:"http://api-proxy:10002/v1/models",models:["gpt-5.2"]}]}};
}};
`)
	write(filepath.Join(root, "awf"), `#!/usr/bin/env bash
set -eu
candidate=false
host_read_only=false
while [[ $# -gt 0 && $1 != -- ]]; do
  if [[ $1 == --mount ]]; then
    case "$2" in
      "$RUNNER_TEMP/gh-aw/threat-detection-candidate:$RUNNER_TEMP/gh-aw/threat-detection-candidate:rw") candidate=true ;;
      "$FIXTURE_HOST:$FIXTURE_HOST:ro") host_read_only=true ;;
      "$FIXTURE_HOST:"*:rw|"$FIXTURE_HOST/threat-detection:"*:rw|"$RUNNER_TEMP/gh-aw/threat-detection:"*:rw) exit 82 ;;
    esac
  fi
  shift
done
$candidate && $host_read_only || exit 83
shift
exec "$@"
`)
}
