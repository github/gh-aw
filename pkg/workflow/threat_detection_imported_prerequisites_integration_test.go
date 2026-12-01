//go:build integration

package workflow

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestImportedDetectorPrerequisites(t *testing.T) {
	dir := filepath.Join(testutil.TempDir(t, "imported-detector-*"), constants.GetWorkflowDir())
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "shared"), 0o755))
	write := func(name, content string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(file, []byte(content), 0o644))
		return file
	}
	wheels := t.TempDir()
	digest := writeDetectorFixtureWheel(t, wheels)
	write("shared/python-engine.md", fmt.Sprintf(`---
imports: [unrelated.md]
engine:
  id: python-agent
  detection-engine: python-agent
  display-name: Python Agent
  models:
    default: copilot/gpt-5.2
  version: "2.9.2"
  behaviors:
    secret-strategy: universal-llm-consumer
    execution:
      command-name: python3
      args:
        - "-c"
        - |
          import os, sys
          sys.path.insert(0, os.environ["GH_AW_PYTHON_PACKAGES"])
          from fixture_adapter import assess
          assess()
      model-env-var: MODEL
      provider-env-mode: universal-llm-consumer
    harness-script: |
      const { execFileSync } = require("node:child_process");
      const [command, ...args] = process.argv.slice(2);
      execFileSync(command, args, { stdio: "inherit" });
    installation:
      step-name: Install locked Pydantic
      package-manager: pip
      package-name: fixture-adapter
      requirements:
        - name: fixture-adapter
          version: "2.9.2"
          sha256: %s
runtimes:
  python:
    version: "3.12"
pre-agent-steps:
  - name: Prepare Python engine
    run: |
      set -eu
      site="$(python3 -m site --user-site)"
      mkdir -p "$site"
      echo "version = '$GH_AW_ENGINE_VERSION'" > "$site/detector_prepared.py"
steps:
  - name: Primary job only
    run: echo primary
---
`, digest))
	write("shared/unrelated.md", `---
runtimes:
  ruby:
    version: "3.3"
pre-agent-steps:
  - name: Nested import only
    run: echo nested
---
`)
	for _, tt := range []struct{ name, primary, detection string }{
		{"inherited", "engine:\n  model: copilot/gpt-5.2", "  threat-detection:\n    continue-on-error: false"},
		{"explicit-arc", "runner:\n  topology: arc-dind\nengine: copilot", "  threat-detection:\n    engine: python-agent\n    continue-on-error: false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := write(tt.name+".md", fmt.Sprintf(`---
on: workflow_dispatch
permissions:
  contents: read
features:
  gh-aw-detection: true
imports: [shared/python-engine.md]
%s
pre-agent-steps:
  - name: Workflow only
    run: echo workflow
safe-outputs:
  add-comment:
%s
---
Inspect the repository.
`, tt.primary, tt.detection))
			require.NoError(t, NewCompiler().CompileWorkflow(file))
			lock, err := os.ReadFile(filepath.Join(dir, tt.name+".lock.yml"))
			require.NoError(t, err)
			detection := extractJobSection(string(lock), "detection")
			require.NotEmpty(t, detection)
			require.Contains(t, detection, "steps.detection_agentic_execution.outcome == 'success'")
			require.NotContains(t, detection, "stage_threat_detection_arc_dind.sh\" collect")
			for _, name := range []string{"Primary job only", "Nested import only", "Workflow only", "Setup Ruby"} {
				require.Contains(t, extractJobSection(string(lock), "agent"), name)
				require.NotContains(t, detection, name)
			}
			require.Regexp(t, `uses: actions/setup-python@[0-9a-f]{40}`, detection)
			require.Regexp(t, `uses: actions/github-script@[0-9a-f]{40}`, detection)
			require.Contains(t, detection, "python-version: '3.12'")
			require.Contains(t, detection, "fixture-adapter==2.9.2 --hash=sha256:"+digest)
			require.Contains(t, detection, "MODEL:")
			require.Contains(t, detection, "copilot/gpt-5.2")
			require.Contains(t, detection, "GH_AW_ENGINE_VERSION: 2.9.2")
			require.Contains(t, detection, "if: always() && steps.detection_guard.outputs.run_detection == 'true'")
			require.Equal(t, 1, strings.Count(detection, "- name: Setup Node.js"))
			last := -1
			for _, marker := range []string{"- name: Setup Python", "- name: Install locked Pydantic", "name: Prepare Python engine", "stage_threat_detection_runtime.cjs"} {
				index := strings.Index(detection, marker)
				require.Greater(t, index, last, "missing or out-of-order %q", marker)
				last = index
			}
			runCompiledPythonDetector(t, lock, wheels)
		})
	}
}

// A local pure-Python wheel stands in for the engine's model dependency.
// Install it with the generated hash-checking pip step, not via PYTHONPATH.
func writeDetectorFixtureWheel(t *testing.T, dir string) string {
	t.Helper()
	const info = "fixture_adapter-2.9.2.dist-info/"
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, file := range []struct{ name, content string }{
		{info + "METADATA", "Metadata-Version: 2.1\nName: fixture-adapter\nVersion: 2.9.2\n"},
		{info + "WHEEL", "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n"},
		{info + "RECORD", ""},
		{"fixture_adapter.py", `import json, os, subprocess
from pathlib import Path
import detector_prepared

def assess():
    assert os.environ["FIXTURE_SELECTED_PYTHON"] == "1"
    assert detector_prepared.version == "2.9.2"
    prompt = Path(os.environ["GH_AW_PROMPT"]).read_text()
    evidence = json.loads(prompt.splitlines()[-1])
    assert "fixture-patch-marker" in Path(evidence["WORKFLOW_PROMPT_FILE"]).read_text()
    subprocess.run(["threat_detection_result", "--prompt-injection=false", "--secret-leak=false",
        "--malicious-patch=true", "--reason=Python fixture verified the staged prompt"], check=True)
`},
	} {
		f, err := w.Create(file.name)
		require.NoError(t, err)
		_, err = f.Write([]byte(file.content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture_adapter-2.9.2-py3-none-any.whl"), buf.Bytes(), 0o600))
	return fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
}

func runCompiledPythonDetector(t *testing.T, lock []byte, wheels string) {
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
	write := func(path, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o700))
	}
	for _, glob := range []string{"js/threat_*.cjs", "js/threat_assessment_prompt.json", "js/*threat_detection*.cjs", "js/detect_threats.cjs", "js/actions_secret_masking.cjs", "js/otlp_header_helpers.cjs", "sh/*threat_detection*.sh"} {
		files, err := filepath.Glob(filepath.Join("../../actions/setup", glob))
		require.NoError(t, err)
		for _, file := range files {
			content, err := os.ReadFile(file)
			require.NoError(t, err)
			write(filepath.Join(actions, filepath.Base(file)), strings.ReplaceAll(string(content), "/tmp/gh-aw", host))
		}
	}
	// Execute the compiled AWF payload and check the package root is covered by
	// its read-only mount. No Docker daemon, Actions services or secrets needed.
	write(filepath.Join(root, "awf"), `#!/usr/bin/env bash
set -eu
mounted=false
candidate=false
host_read_only=false
while [[ $# -gt 0 && $1 != -- ]]; do
  if [[ $1 == --mount && $2 == "$RUNNER_TEMP/gh-aw:$RUNNER_TEMP/gh-aw:ro" ]]; then mounted=true; fi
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
$mounted && [[ "$PYTHONUSERBASE" == "$RUNNER_TEMP/gh-aw/"* && "$GH_AW_PYTHON_PACKAGES" == "$RUNNER_TEMP/gh-aw/"* ]] || exit 81
shift
exec "$@"
`)
	write(filepath.Join(root, "pip.conf"), "[global]\nno-index = true\nfind-links = "+(&url.URL{Scheme: "file", Path: wheels}).String()+"\n")
	write(filepath.Join(host, "aw-input.patch"), "diff --git a/file b/file\n+fixture-patch-marker\n")
	write(filepath.Join(runner, "gh-aw-detection-activation/aw-prompts/prompt.txt"), "Inspect fixture-patch-marker")
	write(filepath.Join(host, "agent_output.json"), `{"items":[]}`)
	python, err := exec.LookPath("python3")
	require.NoError(t, err)
	cache := filepath.Join(runner, "gh-aw/tool-cache")
	pythonLocation := filepath.Join(cache, "Python/fixture")
	write(filepath.Join(pythonLocation, "bin/python3"), "#!/bin/sh\nexport FIXTURE_SELECTED_PYTHON=1\nexec "+shellEscapeArg(python)+" \"$@\"\n")
	base := []string{"PATH=" + root + ":" + os.Getenv("PATH"), "HOME=" + root, "TMPDIR=" + root, "RUNNER_TEMP=" + runner, "FIXTURE_HOST=" + host,
		"RUNNER_TOOL_CACHE=" + cache, "pythonLocation=" + pythonLocation, "GITHUB_WORKSPACE=" + root, "PIP_CONFIG_FILE=" + filepath.Join(root, "pip.conf"),
		"GITHUB_OUTPUT=" + filepath.Join(root, "outputs"), "GH_AW_DETECTION_CONTINUE_ON_ERROR=false", "RUN_DETECTION=true", "HAS_PATCH=true"}
	seen := map[string]bool{}
	for _, step := range workflow.Jobs["detection"].Steps {
		key := step.ID
		switch step.Name {
		case "Install locked Pydantic", "Prepare Python engine":
			key = step.Name
		default:
			if strings.Contains(step.Run, `> "${RUNNER_TEMP}/gh-aw/actions/python-agent_harness.cjs"`) {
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
				// Bind only known Actions-context values; leave credentials unset.
				switch k {
				case "MODEL":
					require.Contains(t, v, "copilot/gpt-5.2")
					v = "copilot/gpt-5.2"
				case "ACTIVATION_DOWNLOAD_OUTCOME":
					v = "success"
				default:
					continue
				}
			}
			env = append(env, k+"="+v)
		}
		body := strings.ReplaceAll(step.Run, "/tmp/gh-aw", host)
		body = strings.ReplaceAll(body, constants.AWFPrivilegedCommand, "awf")
		cmd := exec.CommandContext(t.Context(), "bash", "-ec", body)
		cmd.Dir, cmd.Env = root, env
		out, err := cmd.CombinedOutput()
		switch key {
		case "detection_conclusion":
			require.Contains(t, string(out), "Python fixture verified the staged prompt")
			require.Equal(t, 1, cmd.ProcessState.ExitCode())
		case "detection_agentic_execution":
			require.Contains(t, string(out), "Detection harness started", "%s", out)
			require.NoError(t, err, "%s", out)
			require.NoFileExists(t, filepath.Join(host, "threat-detection/detection_result.json"))
			require.NoFileExists(t, filepath.Join(host, "threat-detection/detection_result_full.json"))
			require.FileExists(t, filepath.Join(runner, "gh-aw/threat-detection-candidate/report.json"))
		default:
			require.NoError(t, err, "%s: %s", key, out)
		}
	}
	for _, key := range []string{"Install locked Pydantic", "Prepare Python engine", "write_harness", "detection_prepare", "detection_agentic_execution", "detection_conclusion"} {
		require.True(t, seen[key], "missing step %s", key)
	}
	outputs, err := os.ReadFile(filepath.Join(root, "outputs"))
	require.NoError(t, err)
	require.Contains(t, string(outputs), "conclusion=failure\n")
	require.Contains(t, string(outputs), "threat_kinds=malicious_patch\n")
	public, err := os.ReadFile(filepath.Join(host, "threat-detection/detection_result.json"))
	require.NoError(t, err)
	require.NotContains(t, string(public), "Python fixture")
}
