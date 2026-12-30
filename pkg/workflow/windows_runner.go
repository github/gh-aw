package workflow

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func windowsWSLBootstrapStep() actions.RunStep {
	step := actions.RunStep{Shell: "pwsh", Run: `$ErrorActionPreference = 'Stop'
$wsl = Get-Command wsl.exe -ErrorAction SilentlyContinue
if (-not $wsl) { throw 'WSL is required for Windows agentic workflows, but wsl.exe was not found.' }
& $wsl.Source --status *> $null
if ($LASTEXITCODE -ne 0) { throw 'WSL is unavailable. Enable WSL2 and install a Linux distribution on this runner.' }
& $wsl.Source --set-default-version 2
if ($LASTEXITCODE -ne 0) { throw 'WSL2 is unavailable. Enable the Windows Virtual Machine Platform feature.' }
$distros = @(& $wsl.Source --list --quiet 2>$null) | ForEach-Object { ([string]$_).Replace([string][char]0, '').Trim() } | Where-Object { $_ }
if ($distros -notcontains 'Ubuntu') {
  & $wsl.Source --install --web-download --distribution Ubuntu --no-launch
  if ($LASTEXITCODE -ne 0) { throw 'WSL could not install the Ubuntu distribution required by Windows agentic workflows.' }
}
& $wsl.Source --set-default Ubuntu
if ($LASTEXITCODE -ne 0) { throw 'WSL could not select the Ubuntu distribution.' }
# Systemd services do not keep WSL alive between steps. The runner cleans up this process at job end.
Start-Process -FilePath $wsl.Source -ArgumentList '--distribution Ubuntu --user root --exec sleep infinity' -WindowStyle Hidden
$env:WSLENV = 'GITHUB_WORKSPACE/p:RUNNER_TEMP/p:RUNNER_TOOL_CACHE/p'
& $wsl.Source --distribution Ubuntu --user root --exec bash -lc 'set -euo pipefail; test -d "$GITHUB_WORKSPACE"; test -d "$RUNNER_TEMP"; mkdir -p "$RUNNER_TEMP/gh-aw"; if [ -L /tmp/gh-aw ]; then [ "$(readlink -f /tmp/gh-aw)" = "$(readlink -f "$RUNNER_TEMP/gh-aw")" ]; elif [ -e /tmp/gh-aw ]; then echo "WSL bootstrap cannot map /tmp/gh-aw: the path already exists."; exit 1; else ln -s "$RUNNER_TEMP/gh-aw" /tmp/gh-aw; fi; export DEBIAN_FRONTEND=noninteractive; apt-get update -qq; apt-get install -y --no-install-recommends ca-certificates curl docker.io docker-compose-v2 gh git gpgv jq nodejs npm xz-utils; if ! pgrep -x dockerd >/dev/null; then nohup dockerd --host=unix:///var/run/docker.sock >"$RUNNER_TEMP/gh-aw/dockerd.log" 2>&1 </dev/null & fi; for attempt in $(seq 1 60); do docker info >/dev/null 2>&1 && exit 0; sleep 1; done; echo "WSL Docker daemon did not become ready." >&2; tail -n 50 "$RUNNER_TEMP/gh-aw/dockerd.log"; exit 1'
if ($LASTEXITCODE -ne 0) { throw 'WSL bootstrap failed to install Linux tools, start Docker, or map required paths.' }
`}
	step.Name = "Initialize WSL runtime"
	return step
}

// Pin the keyring to an audited nodejs/release-keys commit (gpg/pubring.kbx includes retired keys).
func windowsWSLNodeBootstrapStep(id string) actions.RunStep {
	step := actions.RunStep{Shell: "pwsh", Run: `$ErrorActionPreference = 'Stop'
# runner-guard:ignore RGS-006 -- downloads are written to a staging directory and never piped to a shell; the Node.js archive is only extracted after gpgv verifies the signed SHASUMS256 manifest and sha256sum matches.
# runner-guard:ignore RGS-012 -- GET-only downloads from nodejs.org and a commit-pinned nodejs/release-keys keyring; no secrets or job data are sent in the requests.
$env:WSLENV = 'RUNNER_TEMP/p:GH_AW_WSL_NODE_VERSION'
& wsl.exe --distribution Ubuntu --user root --exec bash -lc 'set -euo pipefail; version="${GH_AW_WSL_NODE_VERSION#v}"; if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then echo "Invalid WSL Node.js version." >&2; exit 1; fi; archive="node-v${version}-linux-x64.tar.xz"; staging="$(mktemp -d)"; trap ''rm -rf "$staging"'' EXIT; curl -fsSL "https://nodejs.org/dist/v${version}/$archive" -o "$staging/$archive"; curl -fsSL "https://nodejs.org/dist/v${version}/SHASUMS256.txt.asc" -o "$staging/SHASUMS256.txt.asc"; curl -fsSL "https://raw.githubusercontent.com/nodejs/release-keys/481637f813e912c4aa3622d7964ab426c97b8e8d/gpg/pubring.kbx" -o "$staging/nodejs-release-keyring.kbx"; gpgv --keyring "$staging/nodejs-release-keyring.kbx" --output "$staging/SHASUMS256.txt" "$staging/SHASUMS256.txt.asc"; cd "$staging"; grep -F "  $archive" SHASUMS256.txt | sha256sum -c -; install_dir="/usr/local/lib/nodejs/node-v${version}-linux-x64"; mkdir -p "$install_dir"; tar -xJf "$archive" -C "$install_dir" --strip-components=1; ln -sfn "$install_dir" /usr/local/lib/nodejs/current; ln -sfn "$install_dir/bin/node" /usr/local/bin/node; ln -sfn "$install_dir/bin/npm" /usr/local/bin/npm; ln -sfn "$install_dir/bin/npx" /usr/local/bin/npx'
if ($LASTEXITCODE -ne 0) { throw 'WSL could not install the pinned Linux Node.js runtime.' }
`}
	step.Name = "Setup Node.js in WSL"
	step.SetEnv("GH_AW_WSL_NODE_VERSION", actions.Literal("${{ steps."+id+".outputs.node-version }}"))
	return step
}

func isWindowsWSLRunner(runsOn any) bool { return runsOn == "windows-latest" }

func (jm *JobManager) validateWindowsStepEnvironments() error {
	for _, job := range jm.ordered {
		if _, framework := runtimeFeaturesBuiltInJobNames[job.Name]; !framework || !isWindowsWSLRunner(job.RunsOn) {
			continue
		}
		steps, err := job.steps.Fields()
		if err != nil {
			return fmt.Errorf("validating Windows step environments in job %q: %w", job.Name, err)
		}
		for i, fields := range steps {
			step := aw.ExecutionStep{Path: fmt.Sprintf("jobs.%s.steps[%d]", job.Name, i), Fields: fields}
			for child := range step.WithParallel() {
				if _, opaque := child.Fields["env"].(string); opaque && isWindowsPOSIXRunStep(child.Fields) {
					return fmt.Errorf("%s.env must be a mapping for Windows WSL environment forwarding; whole-expression env is not supported on POSIX run steps", child.Path)
				}
			}
		}
	}
	return nil
}

func windowsSteps(job *Job, workflowEnv map[string]any) (jobsteps.List, error) {
	if _, framework := runtimeFeaturesBuiltInJobNames[job.Name]; !framework || !isWindowsWSLRunner(job.RunsOn) ||
		(job.Name == string(constants.ReportExperimentsJobName) && !job.experimentsBrokerReporter) {
		return job.steps, nil
	}
	steps, err := job.steps.Fields()
	if err != nil {
		return jobsteps.List{}, fmt.Errorf("adapting Windows job %q: %w", job.Name, err)
	}
	if !slices.ContainsFunc(steps, isWindowsPOSIXRunStep) {
		return job.steps, nil
	}
	env := validWindowsEnvironmentVariableNames(buildRenderedJobEnv(job))
	// Agent sandbox exclusions do not cover arbitrary shell steps.
	for name := range workflowEnv {
		if isWindowsEnvironmentVariableName(name) && !slices.Contains(otlpSandboxExcludedEnvVarNames, strings.ToUpper(name)) {
			env = append(env, name)
		}
	}
	out := jobsteps.Generated(windowsWSLBootstrapStep(), nil)
	for i, fields := range steps {
		stepEnv := env
		for _, name := range job.steps.ExporterEnv(i) {
			if _, exists := workflowEnv[name]; exists {
				stepEnv = append(stepEnv, name)
			}
		}
		updated := windowsStepFields(fields, stepEnv)
		uses, _ := updated["uses"].(string)
		node := strings.HasPrefix(uses, "actions/setup-node@")
		id, _ := updated["id"].(string)
		if node && id == "" {
			id = "wsl_setup_node"
			updated["id"] = id
		}
		out.Append(job.steps.WithFields(i, fields, updated))
		if node {
			out.Append(jobsteps.Generated(windowsWSLNodeBootstrapStep(id), nil))
		}
		if vars, ok := updated["env"].(map[string]any); ok {
			if _, staged := vars["GH_AW_ROUTING_SUBAGENTS_AUTO"]; staged {
				// The host stager publishes admitted role/alias pairs via GITHUB_ENV.
				env = append(env, "GH_AW_ROUTED_SIZE_ALIASES")
			}
		}
	}
	if err := out.Lower(job.Name, nil, &actions.Workflow{}); err != nil {
		return jobsteps.List{}, err
	}
	return out, nil
}

func isWindowsPOSIXRunStep(fields map[string]any) bool {
	_, run := fields["run"].(string)
	shell, _ := fields["shell"].(string)
	return run && isWindowsPOSIXShell(shell)
}

func isWindowsPOSIXShell(shell string) bool {
	shell = strings.ToLower(strings.TrimSpace(shell))
	return shell == "" || shell == "bash" || strings.HasPrefix(shell, "bash ") || shell == "sh" || strings.HasPrefix(shell, "sh ")
}

func validWindowsEnvironmentVariableNames[V any](environment map[string]V) []string {
	names := make([]string, 0, len(environment))
	for name := range environment {
		if isWindowsEnvironmentVariableName(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func isWindowsEnvironmentVariableName(name string) bool {
	if name == "" {
		return false
	}
	for index, character := range name {
		if index == 0 {
			if character == '_' || character >= 'A' && character <= 'Z' || character >= 'a' && character <= 'z' {
				continue
			}
			return false
		}
		if character != '_' && (character < 'A' || character > 'Z') && (character < 'a' || character > 'z') && (character < '0' || character > '9') {
			return false
		}
	}
	return true
}

func windowsMapping(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		out[key] = windowsValue(value)
	}
	// Normalize helper imports before relocating the setup directory,
	// including in authored parallel children.
	inputs, _ := fields["with"].(map[string]any)
	if script, ok := inputs["script"].(string); ok && strings.Contains(script, "require('${{ runner.temp }}/gh-aw/actions/") {
		if with, ok := out["with"].(map[string]any); ok {
			with["script"] = windowsValue(workflowyaml.RunnerTempScript(script))
		}
	}
	return out
}

func windowsValue(value any) any {
	switch v := value.(type) {
	case string:
		v = strings.ReplaceAll(v, "gh-aw/actions", "gh-aw-setup/actions")
		return strings.ReplaceAll(v, "'gh-aw', 'actions'", "'gh-aw-setup', 'actions'")
	case map[string]any:
		return windowsMapping(v)
	case map[string]string:
		out := make(map[string]any, len(v))
		for key, text := range v {
			out[key] = windowsValue(text)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = windowsValue(child)
		}
		return out
	}
	return value
}

// Encode whole paths after runner.temp expands. Safe-job filenames can contain
// quotes and braces, which must stay literal inside the Actions format string.
func windowsRecoveryRoots(text string) string {
	var entries []json.RawMessage
	if err := json.Unmarshal([]byte(text), &entries); err != nil || entries == nil {
		// Leave non-list values on authored steps for their consumer to validate.
		return text
	}
	roots := make([]string, len(entries))
	escapeBraces := strings.NewReplacer("{", "{{", "}", "}}")
	for i, entry := range entries {
		var root string
		if err := json.Unmarshal(entry, &root); err != nil {
			return text
		}
		if root != constants.GhAwRootDir && !strings.HasPrefix(root, constants.GhAwRootDir+"/") {
			roots[i] = string(entry)
			continue
		}
		suffix := strings.TrimPrefix(root, constants.GhAwRootDir)
		suffix = escapeBraces.Replace(suffix)
		roots[i] = `${{ toJSON(format('{0}/gh-aw` + escapeActionsSingleQuotedString(suffix) + `', runner.temp)) }}`
	}
	return "[" + strings.Join(roots, ",") + "]"
}

func windowsStepFields(fields map[string]any, jobEnv []string) map[string]any {
	updated := windowsMapping(fields)
	env, _ := updated["env"].(map[string]any)
	if _, action := updated["uses"].(string); action {
		for k, v := range env {
			if text, ok := v.(string); ok {
				text = strings.ReplaceAll(text, constants.TmpGhAwDir, constants.GhAwRootDir)
				if k == "GH_AW_RECOVERY_ADDITIONAL_ROOTS" {
					text = windowsRecoveryRoots(text)
				}
				env[k] = text
			}
		}
		with, _ := updated["with"].(map[string]any)
		if paths, ok := with["path"].(string); ok && windowsArtifactPath(paths) {
			lines := strings.Split(paths, "\n")
			for i, line := range lines {
				if windowsArtifactPath(strings.TrimSpace(line)) {
					lines[i] = strings.Replace(line, constants.TmpGhAwDir, constants.GhAwRootDir, 1)
				}
			}
			with["path"] = strings.Join(lines, "\n")
		}
	}
	shell, _ := updated["shell"].(string)
	if script, ok := updated["run"].(string); ok && isWindowsPOSIXShell(shell) && !windowsRunFirst(updated) {
		name, _ := updated["name"].(string)
		script = rewriteWindowsPathOutputs(name, script)
		vars := append(validWindowsEnvironmentVariableNames(env), jobEnv...)
		updated["shell"] = "pwsh"
		updated["run"] = strings.Join(windowsWSLRunWrapper(script, vars), "\n") + "\n"
	}
	return updated
}

// The previous adapter left a leading "- run:" unwrapped.
func windowsRunFirst(fields map[string]any) bool {
	for _, key := range constants.PriorityStepFields {
		if _, exists := fields[key]; exists {
			return key == "run"
		}
	}
	return false
}

func windowsArtifactPath(value string) bool {
	return value == constants.TmpGhAwDir || strings.HasPrefix(value, constants.TmpGhAwDirSlash)
}

func rewriteWindowsPathOutputs(stepName, script string) string {
	copyCommand := fmt.Sprintf("cp %q %s", awfConfigRuntimePathExpr, constants.AWFConfigFilePath)
	guardedCopy := fmt.Sprintf(
		"if [ %q -ef %q ]; then :; else %s; fi",
		awfConfigRuntimePathExpr,
		constants.AWFConfigFilePath,
		copyCommand,
	)
	script = strings.ReplaceAll(script, copyCommand, guardedCopy)
	script = rewriteWindowsSafeCopyPaths(script)

	switch stepName {
	case "Set runtime paths":
		for _, outputPath := range []struct {
			name string
			file string
		}{
			{name: "GH_AW_SAFE_OUTPUTS", file: "outputs.jsonl"},
			{name: "GH_AW_SAFE_OUTPUTS_CONFIG_PATH", file: "config.json"},
			{name: "GH_AW_SAFE_OUTPUTS_TOOLS_PATH", file: "tools.json"},
		} {
			artifactPath := path.Join(constants.GhAwRootDirShell, "safeoutputs", outputPath.file)
			source := fmt.Sprintf(`echo "%s=%s"`, outputPath.name, artifactPath)
			target := fmt.Sprintf(`echo "%s=$(wslpath -w "%s")"`, outputPath.name, artifactPath)
			script = strings.ReplaceAll(script, source, target)
		}
		return script
	case "Setup agent output environment variable":
		var updated strings.Builder
		for _, line := range strings.SplitAfter(script, "\n") {
			trimmed := strings.TrimSpace(line)
			const prefix = `echo "GH_AW_AGENT_OUTPUT=`
			const suffix = `" >> "$GITHUB_OUTPUT"`
			if strings.HasPrefix(trimmed, prefix) && strings.HasSuffix(trimmed, suffix) {
				path := strings.TrimSuffix(strings.TrimPrefix(trimmed, prefix), suffix)
				if path == constants.TmpGhAwDir || strings.HasPrefix(path, constants.TmpGhAwDirSlash) {
					hostPath := `"` + constants.GhAwRootDirShell + strings.TrimPrefix(path, constants.TmpGhAwDir) + `"`
					replacement := `echo "GH_AW_AGENT_OUTPUT=$(wslpath -w ` + hostPath + `)" >> "$GITHUB_OUTPUT"`
					line = strings.Replace(line, trimmed, replacement, 1)
				}
			}
			updated.WriteString(line)
		}
		return updated.String()
	default:
		return script
	}
}

// The WSL bootstrap makes /tmp/gh-aw a symlink to $RUNNER_TEMP/gh-aw, and
// safe_copy.sh refuses symlinked path components, so its arguments are given
// the runner-temp paths instead.
func rewriteWindowsSafeCopyPaths(script string) string {
	const helperSuffix = "/actions/safe_copy.sh"
	if !strings.Contains(script, helperSuffix) {
		return script
	}
	var updated strings.Builder
	for _, line := range strings.SplitAfter(script, "\n") {
		if strings.Contains(line, helperSuffix) {
			line = rewriteWindowsSafeCopyLine(line)
		}
		updated.WriteString(line)
	}
	return updated.String()
}

func rewriteWindowsSafeCopyLine(line string) string {
	const tokenTerminators = " \t;\n\"'"
	var rendered strings.Builder
	for {
		index := strings.Index(line, constants.TmpGhAwDir)
		if index < 0 {
			rendered.WriteString(line)
			return rendered.String()
		}
		end := index + len(constants.TmpGhAwDir)
		previous := byte(' ')
		if index > 0 {
			previous = line[index-1]
		}
		if end < len(line) && !strings.ContainsRune("/"+tokenTerminators, rune(line[end])) {
			rendered.WriteString(line[:end])
			line = line[end:]
			continue
		}
		switch previous {
		case '"':
			rendered.WriteString(line[:index] + constants.GhAwRootDirShell)
			line = line[end:]
		case ' ', '\t':
			tokenEnd := len(line)
			if offset := strings.IndexAny(line[end:], tokenTerminators); offset >= 0 {
				tokenEnd = end + offset
			}
			rendered.WriteString(line[:index] + `"` + constants.GhAwRootDirShell + line[end:tokenEnd] + `"`)
			line = line[tokenEnd:]
		default:
			rendered.WriteString(line[:end])
			line = line[end:]
		}
	}
}

func windowsWSLRunWrapper(script string, environmentVariables []string) []string {
	encodedScript, err := encodeWindowsWSLRunScript(script)
	if err != nil {
		message := strings.ReplaceAll(err.Error(), "'", "''")
		return []string{"throw 'Failed to prepare WSL command: " + message + "'"}
	}
	wrapper := windowsWSLEnvironmentSetup(environmentVariables)
	return append(wrapper, windowsWSLScriptSetup(encodedScript)...)
}

func encodeWindowsWSLRunScript(script string) (string, error) {
	var compressedScript bytes.Buffer
	compressor, err := flate.NewWriter(&compressedScript, flate.BestCompression)
	if err != nil {
		return "", err
	}
	_, writeErr := io.WriteString(compressor, script)
	closeErr := compressor.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return base64.StdEncoding.EncodeToString(compressedScript.Bytes()), nil
}

func windowsWSLEnvironmentSetup(environmentVariables []string) []string {
	allowedEnvironmentVariables := append([]string{
		"CI",
		"GITHUB_ACTION",
		"GITHUB_ACTIONS",
		"GITHUB_API_URL",
		"GITHUB_AW_OTEL_JOB_START_MS",
		"GITHUB_AW_OTEL_PARENT_SPAN_ID",
		"GITHUB_AW_OTEL_TRACE_ID",
		"GITHUB_BASE_REF",
		"GITHUB_EVENT_NAME",
		"GITHUB_EVENT_PATH",
		"GITHUB_JOB",
		"GITHUB_REF",
		"GITHUB_REF_NAME",
		"GITHUB_REF_TYPE",
		"GITHUB_REPOSITORY",
		"GITHUB_REPOSITORY_OWNER",
		"GITHUB_RUN_ATTEMPT",
		"GITHUB_RUN_ID",
		"GITHUB_RUN_NUMBER",
		"GITHUB_SERVER_URL",
		"GITHUB_SHA",
		"GITHUB_WORKFLOW",
		"GITHUB_WORKSPACE",
		"RUNNER_ARCH",
		"RUNNER_NAME",
		"RUNNER_OS",
		"RUNNER_TEMP",
		"RUNNER_TOOL_CACHE",
		"GITHUB_ENV",
		"GITHUB_OUTPUT",
		"GITHUB_PATH",
		"GITHUB_STEP_SUMMARY",
		"GH_AW_AGENT_OUTPUT",
		"GH_AW_SAFE_OUTPUTS",
		"GH_AW_SAFE_OUTPUTS_CONFIG_PATH",
		"GH_AW_SAFE_OUTPUTS_TOOLS_PATH",
		"GH_AW_WSL_WORKING_DIRECTORY",
		"HOME",
		"TEMP",
		"TMP",
		"TMPDIR",
	}, environmentVariables...)
	slices.Sort(allowedEnvironmentVariables)
	allowedEnvironmentVariables = slices.Compact(allowedEnvironmentVariables)
	powerShellAllowedVariables := make([]string, 0, len(allowedEnvironmentVariables))
	for _, name := range allowedEnvironmentVariables {
		powerShellAllowedVariables = append(powerShellAllowedVariables, "'"+name+"'")
	}
	return []string{
		"$ErrorActionPreference = 'Stop'",
		"$allowedEnvironmentVariables = @(" + strings.Join(powerShellAllowedVariables, ", ") + ")",
		"$workingDirectory = (& wsl.exe --distribution Ubuntu --user root --exec wslpath -u (Get-Location).Path).Trim()",
		"if ($LASTEXITCODE -ne 0) { throw 'WSL could not map the step working directory.' }",
		"$env:GH_AW_WSL_WORKING_DIRECTORY = $workingDirectory",
		"$processEnvironment = [System.Environment]::GetEnvironmentVariables('Process')",
		"$environmentNames = $allowedEnvironmentVariables | Where-Object { $processEnvironment.Contains($_) }",
		// WSL drops values already in Linux form (including the working directory) if marked /p.
		"$wslEnvironment = (($environmentNames | ForEach-Object { $value = [string]$processEnvironment[$_]; if ($value -match '^(?:[A-Za-z]:[\\\\/]|\\\\\\\\)') { \"$_/p\" } else { $_ } }) -join ':')",
		"if ($wslEnvironment.Length -gt 32767) { throw 'The Windows job environment exceeds the WSL forwarding limit.' }; $env:WSLENV = $wslEnvironment",
	}
}

func windowsWSLScriptSetup(encodedScript string) []string {
	return []string{
		fmt.Sprintf("$compressedScript = [System.Convert]::FromBase64String('%s')", encodedScript),
		"$compressedStream = [System.IO.MemoryStream]::new($compressedScript)",
		"$decompressor = [System.IO.Compression.DeflateStream]::new($compressedStream, [System.IO.Compression.CompressionMode]::Decompress)",
		"$reader = [System.IO.StreamReader]::new($decompressor, [System.Text.Encoding]::UTF8)",
		"try { $scriptContent = $reader.ReadToEnd() } finally { $reader.Dispose() }",
		// WSL drops Linux directories added to the Windows runner's GITHUB_PATH by rootless installs.
		"$scriptContent = 'unset GH_AW_NODE_BIN; export PATH=\"/usr/local/lib/nodejs/current/bin:${HOME}/.local/bin:$PATH\"; cd \"$GH_AW_WSL_WORKING_DIRECTORY\"' + \"`n\" + $scriptContent",
		"$scriptDirectory = Join-Path $env:RUNNER_TEMP 'gh-aw'",
		"New-Item -ItemType Directory -Force -Path $scriptDirectory | Out-Null",
		"$hostScriptPath = Join-Path $scriptDirectory ('wsl-' + [guid]::NewGuid().ToString('N') + '.sh')",
		"[System.IO.File]::WriteAllText($hostScriptPath, $scriptContent, [System.Text.UTF8Encoding]::new($false))",
		"$wslScriptPath = (& wsl.exe --distribution Ubuntu --user root --exec wslpath -u $hostScriptPath).Trim()",
		"if ($LASTEXITCODE -ne 0) { throw 'WSL could not map the generated script path.' }",
		"$exitCode = 0",
		"try {",
		"  & wsl.exe --distribution Ubuntu --user root --exec bash --noprofile --norc -e -o pipefail $wslScriptPath",
		"  $exitCode = $LASTEXITCODE",
		"} finally {",
		"  Remove-Item -LiteralPath $hostScriptPath -Force -ErrorAction SilentlyContinue",
		"}",
		"if ($exitCode -ne 0) { exit $exitCode }",
	}
}
