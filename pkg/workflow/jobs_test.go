//go:build !integration

package workflow

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

func TestJobManager_AddJob(t *testing.T) {
	jm := NewJobManager()

	tests := []struct {
		name    string
		job     *Job
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid job",
			job: &Job{
				Name:   "test-job",
				RunsOn: "ubuntu-latest",
			},
			wantErr: false,
		},
		{
			name: "empty job name",
			job: &Job{
				Name:   "",
				RunsOn: "ubuntu-latest",
			},
			wantErr: true,
			errMsg:  "job name cannot be empty",
		},
		{
			name: "duplicate job name",
			job: &Job{
				Name:   "test-job", // Same name as first test
				RunsOn: "windows-latest",
			},
			wantErr: true,
			errMsg:  "job 'test-job' already exists",
		},
		{
			name: "reusable workflow caller cannot set timeout-minutes",
			job: &Job{
				Name:           "call-reusable",
				Uses:           "./.github/workflows/reusable.yml",
				TimeoutMinutes: 10,
			},
			wantErr: true,
			errMsg:  "uses a reusable workflow and cannot set timeout-minutes",
		},
		{
			name: "reusable workflow caller cannot set templated timeout-minutes",
			job: &Job{
				Name:                     "call-reusable-templated",
				Uses:                     "./.github/workflows/reusable.yml",
				TimeoutMinutesExpression: "${{ inputs.timeout }}",
			},
			wantErr: true,
			errMsg:  "uses a reusable workflow and cannot set timeout-minutes",
		},
		{
			name: "cannot set timeout-minutes as both integer and expression",
			job: &Job{
				Name:                     "invalid-timeout-job",
				TimeoutMinutes:           10,
				TimeoutMinutesExpression: "${{ inputs.timeout }}",
			},
			wantErr: true,
			errMsg:  "has timeout-minutes set as both integer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := jm.AddJob(tt.job)
			if tt.wantErr {
				if err == nil {
					t.Errorf("AddJob() expected error but got nil")
					return
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("AddJob() error = %v, want error containing %v", err, tt.errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("AddJob() unexpected error = %v", err)
				}
			}
		})
	}
}

func TestJobManager_ValidateDependencies(t *testing.T) {
	tests := []struct {
		name    string
		jobs    []*Job
		wantErr bool
		errMsg  string
	}{
		{
			name: "no dependencies",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest"},
				{Name: "job2", RunsOn: "ubuntu-latest"},
			},
			wantErr: false,
		},
		{
			name: "valid dependencies",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest"},
				{Name: "job2", RunsOn: "ubuntu-latest", Needs: []string{"job1"}},
				{Name: "job3", RunsOn: "ubuntu-latest", Needs: []string{"job1", "job2"}},
			},
			wantErr: false,
		},
		{
			name: "missing dependency",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest"},
				{Name: "job2", RunsOn: "ubuntu-latest", Needs: []string{"nonexistent"}},
			},
			wantErr: true,
			errMsg:  "depends on non-existent job 'nonexistent'",
		},
		{
			name: "simple cycle",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest", Needs: []string{"job2"}},
				{Name: "job2", RunsOn: "ubuntu-latest", Needs: []string{"job1"}},
			},
			wantErr: true,
			errMsg:  "cycle detected",
		},
		{
			name: "complex cycle",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest", Needs: []string{"job2"}},
				{Name: "job2", RunsOn: "ubuntu-latest", Needs: []string{"job3"}},
				{Name: "job3", RunsOn: "ubuntu-latest", Needs: []string{"job1"}},
			},
			wantErr: true,
			errMsg:  "cycle detected",
		},
		{
			name: "self-dependency cycle",
			jobs: []*Job{
				{Name: "job1", RunsOn: "ubuntu-latest", Needs: []string{"job1"}},
			},
			wantErr: true,
			errMsg:  "cycle detected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jm := NewJobManager()
			for _, job := range tt.jobs {
				if err := jm.AddJob(job); err != nil {
					t.Fatalf("Failed to add job %s: %v", job.Name, err)
				}
			}

			err := jm.ValidateDependencies()
			if tt.wantErr {
				if err == nil {
					t.Errorf("ValidateDependencies() expected error but got nil")
					return
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("ValidateDependencies() error = %v, want error containing %v", err, tt.errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("ValidateDependencies() unexpected error = %v", err)
				}
			}
		})
	}
}

func TestJobManager_ValidateDependencies_ReportsDefinedJobsDeterministically(t *testing.T) {
	jm := NewJobManager()
	for _, job := range []*Job{
		{Name: "z-job", RunsOn: "ubuntu-latest", Needs: []string{"missing-z"}},
		{Name: "a-job", RunsOn: "ubuntu-latest", Needs: []string{"missing-a"}},
	} {
		if err := jm.AddJob(job); err != nil {
			t.Fatalf("Failed to add job %s: %v", job.Name, err)
		}
	}

	err := jm.ValidateDependencies()
	if err == nil {
		t.Fatal("ValidateDependencies() expected an error but got nil")
	}
	want := "job 'a-job' depends on non-existent job 'missing-a'; defined job IDs: [a-job, z-job]"
	if err.Error() != want {
		t.Errorf("ValidateDependencies() error = %q, want %q", err.Error(), want)
	}
}

// TestJobManager_WriteJobsYAML verifies that WriteJobsYAML correctly appends
// the jobs section to an already-populated builder (mimicking generateWorkflowBody).
func TestJobManager_WriteJobsYAML(t *testing.T) {
	tests := []struct {
		name     string
		prefix   string
		jobs     []*Job
		expected []string
	}{
		{
			name:     "appends to non-empty builder",
			prefix:   "name: \"my-workflow\"\non: issues\npermissions: {}\n\n",
			jobs:     []*Job{},
			expected: []string{"name: \"my-workflow\"", "jobs:"},
		},
		{
			name:   "jobs follow existing header content",
			prefix: "name: \"test\"\n",
			jobs: []*Job{
				{
					Name:    "build",
					RunsOn:  "ubuntu-latest",
					steps:   testStepList([]string{"      - name: Build\n        run: make build\n"}),
					Outputs: map[string]string{"sha": "${{ steps.build.outputs.sha }}"},
				},
			},
			expected: []string{
				"name: \"test\"",
				"jobs:",
				"  build:",
				"    runs-on: ubuntu-latest",
				"    outputs:",
				"      sha: ${{ steps.build.outputs.sha }}",
				"    steps:",
				"      - name: Build",
				"        run: make build",
			},
		},
		{
			name:   "multiple jobs appended to header - order and separators correct",
			prefix: "on: push\n\n",
			jobs: []*Job{
				{
					Name:   "test",
					RunsOn: "ubuntu-latest",
					steps:  testStepList([]string{"      - name: Test\n        run: echo test\n"}),
				},
				{
					Name:   "deploy",
					RunsOn: "ubuntu-latest",
					Needs:  []string{"test"},
					steps:  testStepList([]string{"      - name: Deploy\n        run: echo deploy\n"}),
				},
			},
			expected: []string{
				"on: push",
				"jobs:",
				"  deploy:",
				"    needs: test",
				"  test:",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jm := NewJobManager()
			for _, job := range tt.jobs {
				if err := jm.AddJob(job); err != nil {
					t.Fatalf("Failed to add job %s: %v", job.Name, err)
				}
			}

			// Write to a builder that already has content.
			var b strings.Builder
			b.WriteString(tt.prefix)
			jm.WriteJobsYAML(&b)
			result := b.String()

			for _, expected := range tt.expected {
				if !strings.Contains(result, expected) {
					t.Errorf("WriteJobsYAML() result does not contain %q\nFull result:\n%s", expected, result)
				}
			}
		})
	}
}

func TestReportExperimentsJobRendering(t *testing.T) {
	for _, reporter := range []bool{false, true} {
		job := &Job{
			Name:                      "report_experiments",
			RunsOn:                    "windows-latest",
			steps:                     testStepList([]string{"      - run: echo \"${RUNNER_TEMP}/gh-aw/actions/setup.sh\"\n"}),
			experimentsBrokerReporter: reporter,
		}
		manager := NewJobManager()
		if err := manager.AddJob(job); err != nil {
			t.Fatal(err)
		}
		var output strings.Builder
		manager.WriteJobsYAML(&output)
		for _, marker := range []string{"GH_AW_RUNTIME_FEATURES", "Initialize WSL runtime"} {
			if strings.Contains(output.String(), marker) != reporter {
				t.Errorf("reporter=%t: unexpected %q in job:\n%s", reporter, marker, output.String())
			}
		}
	}
}

func TestRenderStepForRunner(t *testing.T) {
	windowsStep := "    steps:\n      - name: Run script\n        run: echo \"${RUNNER_TEMP}/gh-aw/actions/setup.sh\" --verbose\n"
	got := renderStepForRunner(windowsStep, "windows-latest", "agent")
	if !strings.Contains(got, "        run: |\n") || !strings.Contains(got, "wsl.exe --distribution Ubuntu --user root --exec bash --noprofile --norc -e -o pipefail") {
		t.Fatalf("Windows step did not invoke the POSIX script through WSL:\n%s", got)
	}
	if !strings.Contains(got, "        shell: pwsh\n") {
		t.Fatalf("Windows step did not use PowerShell to launch WSL:\n%s", got)
	}
	for _, pathVariable := range []string{
		"'GITHUB_WORKSPACE'",
		"'RUNNER_TEMP'",
		"'RUNNER_TOOL_CACHE'",
		"'GITHUB_OUTPUT'",
		"'GH_AW_WSL_WORKING_DIRECTORY'",
	} {
		if !strings.Contains(got, pathVariable) {
			t.Errorf("Windows step did not map %s into WSL:\n%s", pathVariable, got)
		}
	}
	if !strings.Contains(got, "$environmentNames = $allowedEnvironmentVariables | Where-Object") ||
		strings.Contains(got, "$processEnvironment.Keys | Where-Object") {
		t.Fatalf("Windows step did not restrict WSL environment forwarding:\n%s", got)
	}
	if !strings.Contains(got, "$wslEnvironment.Length -gt 32767") ||
		!strings.Contains(got, "$env:WSLENV = $wslEnvironment") {
		t.Fatalf("Windows step did not enforce the WSL environment forwarding limit:\n%s", got)
	}
	if !strings.Contains(got, `cd "$GH_AW_WSL_WORKING_DIRECTORY"`) ||
		!strings.Contains(got, "+ \"`n\" +") ||
		strings.Contains(got, "[System.Environment]::NewLine") {
		t.Fatalf("Windows step did not preserve its working directory with LF line endings:\n%s", got)
	}
	for _, expected := range []string{
		"& $wsl.Source --status",
		"--install --web-download --distribution Ubuntu --no-launch",
		"apt-get install -y --no-install-recommends ca-certificates curl docker.io gh git gpgv jq nodejs npm xz-utils",
		"WSL is unavailable",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("Windows job lacks WSL bootstrap requirement %q:\n%s", expected, got)
		}
	}
	if script := decodeWindowsWSLRunScript(t, got); script != "echo \"${RUNNER_TEMP}/gh-aw-setup/actions/setup.sh\" --verbose" {
		t.Fatalf("WSL adapter changed the POSIX script: %q", script)
	}

	multiline := "    steps:\n      - name: Run script\n        run: |\n          SCRIPT=helper.sh\n          ./helper.sh\n          cat <<'EOF'\n          helper.sh\n          EOF\n"
	got = renderStepForRunner(multiline, "windows-latest", "agent")
	if script := decodeWindowsWSLRunScript(t, got); script != "SCRIPT=helper.sh\n./helper.sh\ncat <<'EOF'\nhelper.sh\nEOF\n" {
		t.Fatalf("WSL adapter changed the multiline POSIX script: %q", script)
	}

	withShell := "    steps:\n      - name: Run script\n        shell: pwsh\n        run: ./script.ps1\n"
	got = renderStepForRunner(withShell, "windows-latest", "agent")
	if got != withShell {
		t.Fatalf("Windows step changed its explicit shell:\n%s", got)
	}

	nodeSetup := `    steps:
      - name: Setup Node.js
        uses: actions/setup-node@v7
        with:
          node-version: '24'
      - name: Install runtime
        run: npm install -g example
`
	got = renderStepForRunner(nodeSetup, "windows-latest", "agent")
	for _, expected := range []string{
		"id: wsl_setup_node",
		"name: Setup Node.js in WSL",
		"${{ steps.wsl_setup_node.outputs.node-version }}",
		"SHASUMS256.txt.asc",
		"gpgv --keyring",
		"# runner-guard:ignore RGS-006 --",
		"# runner-guard:ignore RGS-012 --",
		"https://raw.githubusercontent.com/nodejs/release-keys/481637f813e912c4aa3622d7964ab426c97b8e8d/gpg/pubring.kbx",
		"ln -sfn \"$install_dir\" /usr/local/lib/nodejs/current",
		`export PATH="/usr/local/lib/nodejs/current/bin:$PATH"`,
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("Windows job did not bootstrap the Linux Node.js runtime (%q):\n%s", expected, got)
		}
	}
	verifyIndex := strings.Index(got, `gpgv --keyring "$staging/nodejs-release-keyring.kbx" --output "$staging/SHASUMS256.txt" "$staging/SHASUMS256.txt.asc"`)
	checksumIndex := strings.Index(got, `grep -F "  $archive" SHASUMS256.txt | sha256sum -c -`)
	if verifyIndex < 0 || checksumIndex < 0 || verifyIndex >= checksumIndex {
		t.Fatalf("Node.js signature verification must produce the manifest before checksum verification:\n%s", got)
	}

	ubuntuStep := "    steps:\n      - name: Run script\n        run: ./script.sh\n"
	if got = renderStepForRunner(ubuntuStep, "ubuntu-latest", "agent"); got != ubuntuStep {
		t.Fatalf("Non-Windows step changed:\n%s", got)
	}

	if got = renderStepForRunner(windowsStep, "windows-latest", "release"); got != windowsStep {
		t.Fatalf("Unrelated Windows job changed:\n%s", got)
	}
}

func TestWindowsWSLPathForwarding(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("PowerShell is required to run the generated WSL environment setup")
	}
	setup := strings.Join(windowsWSLEnvironmentSetup([]string{"NPM_CONFIG_USERCONFIG"}), "\n")
	// Stand in for wslpath so the generated PowerShell can run without a WSL installation.
	script := `function wsl.exe { $global:LASTEXITCODE = 0; '/mnt/d/a/repo' }
$env:NPM_CONFIG_USERCONFIG = 'C:\Users\runner\.npmrc'
$env:GITHUB_OUTPUT = 'D:/temp/output'
$env:GH_AW_SAFE_OUTPUTS = '/tmp/gh-aw/outputs.jsonl'
` + setup + `
$env:WSLENV -split ':'
`
	out, err := exec.CommandContext(t.Context(), pwsh, "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		t.Fatalf("WSL environment setup failed: %v\n%s", err, out)
	}
	entries := strings.Fields(string(out))
	for _, want := range []string{"GH_AW_WSL_WORKING_DIRECTORY", "GH_AW_SAFE_OUTPUTS", "NPM_CONFIG_USERCONFIG/p", "GITHUB_OUTPUT/p"} {
		if !slices.Contains(entries, want) {
			t.Errorf("missing WSLENV entry %q in %s", want, out)
		}
	}
}

func TestRenderStepForRunnerPreservesWorkingDirectoryAndExplicitEnvironment(t *testing.T) {
	job := `  agent:
    env:
      JOB_SETTING: value
    steps:
      - name: Run framework
        working-directory: ${{ github.workspace }}/subdirectory
        env:
          FRAMEWORK_TOKEN: ${{ secrets.FRAMEWORK_TOKEN }}
        run: pwd
`
	got := renderStepForRunner(job, "windows-latest", "agent")
	for _, expected := range []string{
		"'JOB_SETTING'",
		"'FRAMEWORK_TOKEN'",
		`cd "$GH_AW_WSL_WORKING_DIRECTORY"`,
		"wslpath -u (Get-Location).Path",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("Windows WSL wrapper lacks %q:\n%s", expected, got)
		}
	}
	for _, excluded := range []string{"'GITHUB_TOKEN'", "UNRELATED_SECRET"} {
		if strings.Contains(got, excluded) {
			t.Errorf("Windows WSL wrapper unexpectedly forwards %q:\n%s", excluded, got)
		}
	}
}

func TestTypeScriptLSPInstallPath(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run the generated installer")
	}
	fields, ok := parseWindowsStep(renderedSharedStep(generateTypeScriptLSPInstallStep(nil)) + "\n")
	if !ok {
		t.Fatal("could not parse the TypeScript LSP install step")
	}
	for _, tc := range []struct{ name, runnerOS, converter string }{
		{"Linux", "Linux", ""},
		{"WSL", "Windows", "wslpath"},
		{"Git Bash", "Windows", "cygpath"},
		{"Mismatched lock", "Linux", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			binDir := filepath.Join(temp, "gh-aw", "engine-cli", "typescript-lsp", "node_modules", ".bin")
			bin := filepath.Join(temp, "mock-bin")
			actionDir := filepath.Join(temp, "gh-aw", "actions")
			if err := os.MkdirAll(filepath.Join(actionDir, "typescript-lsp"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"sh/install_typescript_lsp.sh", "sh/release_integrity.sh", "typescript-lsp/package.json", "typescript-lsp/package-lock.json"} {
				contents, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", file))
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "Mismatched lock" && strings.HasSuffix(file, "package-lock.json") {
					contents = append(contents, ' ')
				}
				if err := os.WriteFile(filepath.Join(actionDir, strings.TrimPrefix(file, "sh/")), contents, 0600); err != nil {
					t.Fatal(err)
				}
			}
			pathFile := filepath.Join(temp, "github-path")
			npmCall := filepath.Join(temp, "npm-called")
			const mockNpm = `#!/bin/bash
[[ "$#" == 4 && "$1" == ci && "$PWD/node_modules/.bin" == "$EXPECTED_BIN_DIR" &&
   "$2" == --replace-registry-host=npmjs && "$3" == --no-audit && "$4" == --no-fund ]] || exit 1
printf 'called\n' > "$NPM_CALL"
`
			if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(mockNpm), 0700); err != nil {
				t.Fatal(err)
			}
			want := binDir
			if tc.converter != "" {
				want = `C:\runner temp\gh-aw\engine-cli\typescript-lsp\node_modules\.bin`
				const mockConverter = "#!/bin/bash\n" + `[[ "$1" == -w && "$2" == "$EXPECTED_BIN_DIR" ]] || exit 1; printf '%s\n' "$WINDOWS_BIN_DIR"` + "\n"
				if err := os.WriteFile(filepath.Join(bin, tc.converter), []byte(mockConverter), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", fields["run"].(string))
			cmd.Env = []string{"RUNNER_OS=" + tc.runnerOS, "RUNNER_TEMP=" + temp, "GITHUB_PATH=" + pathFile,
				"EXPECTED_BIN_DIR=" + binDir, "WINDOWS_BIN_DIR=" + want, "NPM_CALL=" + npmCall,
				"PATH=" + bin + ":/usr/bin:/bin"}
			output, err := cmd.CombinedOutput()
			if tc.name == "Mismatched lock" {
				if err == nil || !strings.Contains(string(output), "SHA256 verification failed for package-lock.json") {
					t.Fatalf("installer did not reject the mismatched lock: %v\n%s", err, output)
				}
				if _, err := os.Stat(npmCall); !os.IsNotExist(err) {
					t.Fatalf("mismatched lock should fail before npm, stat err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("run installer: %v\n%s", err, output)
			}
			if got, err := os.ReadFile(pathFile); err != nil || string(got) != want+"\n" {
				t.Fatalf("GITHUB_PATH = %q, err = %v; want %q", got, err, want+"\n")
			}
		})
	}
}

func TestCompileWindowsTypeScriptLSPForwardsEarlierNpmSettingsOnlyToInstaller(t *testing.T) {
	dir := t.TempDir()
	workflowFile := filepath.Join(dir, "windows-typescript.md")
	const workflow = `---
on: workflow_dispatch
permissions:
  contents: read
runs-on: windows-latest
engine: copilot
strict: false
steps:
  - name: Configure npm mirror
    shell: pwsh
    run: |
      Add-Content -Path $env:GITHUB_ENV -Value 'NPM_CONFIG_REGISTRY=https://mirror.example.com/'
      Add-Content -Path $env:GITHUB_ENV -Value "NPM_CONFIG_USERCONFIG=$env:RUNNER_TEMP\mirror.npmrc"
lsp:
  typescript:
    command: typescript-language-server
    args: ["--stdio"]
    fileExtensions:
      ".ts": typescript
---
Inspect the TypeScript code.
`
	if err := os.WriteFile(workflowFile, []byte(workflow), 0600); err != nil {
		t.Fatal(err)
	}
	if err := NewCompiler().CompileWorkflow(workflowFile); err != nil {
		t.Fatal(err)
	}
	lock, err := os.ReadFile(filepath.Join(dir, "windows-typescript.lock.yml"))
	if err != nil {
		t.Fatal(err)
	}
	const installerHeader = "      - name: Install TypeScript LSP dependencies\n"
	before, remainder, ok := strings.Cut(string(lock), installerHeader)
	if !ok || !strings.Contains(before, "'NPM_CONFIG_REGISTRY=https://mirror.example.com/'") ||
		!strings.Contains(before, "- name: Setup Scripts") {
		t.Fatal("expected setup action assets and the npm mirror step before the installer")
	}
	installer, after, _ := strings.Cut(remainder, "\n      - ")
	if !strings.Contains(installer, "shell: pwsh") ||
		!strings.Contains(decodeWindowsWSLRunScript(t, installer), `/install_typescript_lsp.sh" `+typescriptLSPManifestSHA256+` `+typescriptLSPLockSHA256) {
		t.Fatal("expected the locked TypeScript installer to run inside WSL")
	}
	lookalike := renderStepForRunner("    steps:\n"+renderedSharedStep(generateTypeScriptLSPInstallStep(nil))+"\n", "windows-latest", "agent")
	for _, name := range []string{"'NPM_CONFIG_REGISTRY'", "'NPM_CONFIG_USERCONFIG'", "'NODE_AUTH_TOKEN'"} {
		if !strings.Contains(wslArray(installer, "allowedEnvironmentVariables"), name) {
			t.Errorf("installer does not forward %s from earlier steps", name)
		}
		for line := range strings.SplitSeq(before+lookalike+after, "\n") {
			if strings.Contains(wslArray(line, "allowedEnvironmentVariables"), name) {
				t.Errorf("found %s in another step's WSL allowlist", name)
			}
		}
	}
}

func wslArray(step, name string) string {
	_, value, _ := strings.Cut(step, "$"+name+" = @(")
	value, _, _ = strings.Cut(value, "\n")
	return value
}

func TestWindowsAgentHelperMount(t *testing.T) {
	for _, tc := range []struct{ engine, tools string }{
		{"codex", "tools:\n  web-fetch:\n"},
		{"pi", ""},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			dir := t.TempDir()
			source := "---\non: workflow_dispatch\nruns-on: windows-latest\nengine: " + tc.engine + "\n" + tc.tools + "---\nRun the agent.\n"
			file := filepath.Join(dir, "windows.md")
			if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := NewCompiler().CompileWorkflow(file); err != nil {
				t.Fatal(err)
			}
			lock, err := os.ReadFile(filepath.Join(dir, "windows.lock.yml"))
			if err != nil {
				t.Fatal(err)
			}
			for step := range strings.SplitSeq(string(lock), "\n      - ") {
				if strings.Contains(step, "FromBase64String('") && strings.Contains(decodeWindowsWSLRunScript(t, step), `--mount "${RUNNER_TEMP}/gh-aw-setup/actions:${RUNNER_TEMP}/gh-aw-setup/actions:ro"`) {
					return
				}
			}
			t.Fatal("agent sandbox did not mount installed Windows helpers read-only")
		})
	}
}

func decodeWindowsWSLRunScript(t *testing.T, rendered string) string {
	t.Helper()
	const start = "FromBase64String('"
	index := strings.Index(rendered, start)
	if index < 0 {
		t.Fatalf("WSL run wrapper does not contain its encoded script:\n%s", rendered)
	}
	encoded := rendered[index+len(start):]
	end := strings.IndexByte(encoded, '\'')
	if end < 0 {
		t.Fatalf("WSL run wrapper has an unterminated encoded script:\n%s", rendered)
	}
	compressed, err := base64.StdEncoding.DecodeString(encoded[:end])
	if err != nil {
		t.Fatalf("decode compressed WSL run script: %v", err)
	}
	reader := flate.NewReader(bytes.NewReader(compressed))
	defer reader.Close()
	script, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("decompress WSL run script: %v", err)
	}
	return string(script)
}

func TestRenderStepForRunnerMapsArtifactTempPaths(t *testing.T) {
	job := `    steps:
      - name: Setup Scripts
        uses: ./actions/setup
        with:
          destination: ${{ runner.temp }}/gh-aw/actions
      - name: Load script
        uses: actions/github-script@v7
        with:
          script: |
            const { main } = require('${{ runner.temp }}/gh-aw/actions/generate_aw_info.cjs');
      - name: Set runtime paths
        run: |
          echo "GH_AW_SAFE_OUTPUTS=${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl" >> "$GITHUB_OUTPUT"
          echo "GH_AW_SAFE_OUTPUTS_CONFIG_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/config.json" >> "$GITHUB_OUTPUT"
          echo "GH_AW_SAFE_OUTPUTS_TOOLS_PATH=${RUNNER_TEMP}/gh-aw/safeoutputs/tools.json" >> "$GITHUB_OUTPUT"
      - name: Upload generated data
        uses: actions/upload-artifact@v4
        with:
          path: /tmp/gh-aw/agent_output.json
      - name: Run framework
        shell: bash
        run: |
          mkdir -p /tmp/gh-aw
`
	got := renderStepForRunner(job, "windows-latest", "agent")
	if !strings.Contains(got, "path: ${{ runner.temp }}/gh-aw/agent_output.json") {
		t.Fatalf("Windows artifact path was not mapped to runner temp:\n%s", got)
	}
	if !strings.Contains(got, `ln -s "$RUNNER_TEMP/gh-aw" /tmp/gh-aw`) {
		t.Fatalf("WSL bootstrap did not map /tmp/gh-aw to runner temp:\n%s", got)
	}
	if !strings.Contains(got, "destination: ${{ runner.temp }}/gh-aw-setup/actions") {
		t.Fatalf("Windows setup scripts were not separated from writable runtime artifacts:\n%s", got)
	}
	if !strings.Contains(got, "const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw-setup', 'actions');") ||
		!strings.Contains(got, "require(path.join(actionsDir, 'generate_aw_info.cjs'))") {
		t.Fatalf("Windows helper import did not use the runtime setup directory:\n%s", got)
	}
	if !strings.Contains(got, "uses: actions/upload-artifact@v4") {
		t.Fatalf("Windows artifact action was not preserved:\n%s", got)
	}
	if script := decodeWindowsWSLRunScript(t, got); !strings.Contains(script, `GH_AW_SAFE_OUTPUTS=$(wslpath -w "${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl")`) {
		t.Fatalf("Windows native helpers were not given host paths for runtime outputs:\n%s", script)
	}
}

func TestRewriteWindowsActionTempPathMapsNativeEnvironmentPaths(t *testing.T) {
	step := `      - name: Parse agent output
        uses: actions/github-script@v7
        env:
          GH_AW_AGENT_OUTPUT: /tmp/gh-aw/agent-stdio.log
          GH_AW_SAFE_OUTPUTS: ${{ steps.set-runtime-paths.outputs.GH_AW_SAFE_OUTPUTS }}
          GH_AW_RECOVERY_ADDITIONAL_ROOTS: '["/tmp/gh-aw/agent_output.json","${{ runner.temp }}/gh-aw","/tmp/gh-aw/team''s {log} + @.txt"]'
          GH_AW_ACTIONS_DIR: ${{ runner.temp }}/gh-aw-setup/actions
`
	got := renderStepForRunner("    steps:\n"+step+"      - run: echo hi\n", "windows-latest", "agent")
	if !strings.Contains(got, `GH_AW_AGENT_OUTPUT: ${{ runner.temp }}/gh-aw/agent-stdio.log`) {
		t.Fatalf("Native helper output path was not mapped to runner temp:\n%s", got)
	}
	var doc struct {
		Steps []struct{ Env map[string]string }
	}
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Steps) != 3 {
		t.Fatalf("Unexpected Windows steps:\n%s", got)
	}
	roots := doc.Steps[1].Env["GH_AW_RECOVERY_ADDITIONAL_ROOTS"]
	const temp = `D:\a\_temp`
	want := []string{temp + "/gh-aw/agent_output.json", temp + "/gh-aw", temp + "/gh-aw/team's {log} + @.txt"}
	suffixes := []string{"/gh-aw/agent_output.json", "/gh-aw", "/gh-aw/team''s {{log}} + @.txt"}
	for i, root := range want {
		encoded, err := json.Marshal(root)
		if err != nil {
			t.Fatal(err)
		}
		expr := `${{ toJSON(format('{0}` + suffixes[i] + `', runner.temp)) }}`
		roots = strings.ReplaceAll(roots, expr, string(encoded))
	}
	var paths []string
	if err := json.Unmarshal([]byte(strings.ReplaceAll(roots, "${{ runner.temp }}", temp)), &paths); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paths, want) {
		t.Fatalf("Recovery roots = %q, want %q", paths, want)
	}
	if !strings.Contains(got, `GH_AW_ACTIONS_DIR: ${{ runner.temp }}/gh-aw-setup/actions`) {
		t.Fatalf("Setup action path was unexpectedly rewritten:\n%s", got)
	}
	if strings.Contains(got, "GH_AW_AGENT_OUTPUT: /tmp/gh-aw") {
		t.Fatalf("Native helper retained an incompatible POSIX path:\n%s", got)
	}
}

func TestRewriteWindowsPathOutputs(t *testing.T) {
	runtimePaths := rewriteWindowsPathOutputs(
		"Set runtime paths",
		`echo "GH_AW_SAFE_OUTPUTS=${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl" >> "$GITHUB_OUTPUT"`,
	)
	if !strings.Contains(runtimePaths, `GH_AW_SAFE_OUTPUTS=$(wslpath -w "${RUNNER_TEMP}/gh-aw/safeoutputs/outputs.jsonl")`) {
		t.Fatalf("Set runtime paths did not publish a Windows-native output path:\n%s", runtimePaths)
	}

	agentOutput := rewriteWindowsPathOutputs(
		"Setup agent output environment variable",
		"if [ -f \"/tmp/gh-aw/agent_output.json\" ]; then\n  echo \"GH_AW_AGENT_OUTPUT=/tmp/gh-aw/agent_output.json\" >> \"$GITHUB_OUTPUT\"\nfi\n",
	)
	if !strings.Contains(agentOutput, `GH_AW_AGENT_OUTPUT=$(wslpath -w "${RUNNER_TEMP}/gh-aw/agent_output.json")`) {
		t.Fatalf("Agent output setup did not publish a Windows-native path:\n%s", agentOutput)
	}

	configCopy := rewriteWindowsPathOutputs(
		"Run agent",
		`cp "${RUNNER_TEMP}/gh-aw/awf-config.json" /tmp/gh-aw/awf-config.json`,
	)
	if !strings.Contains(configCopy, `if [ "${RUNNER_TEMP}/gh-aw/awf-config.json" -ef "/tmp/gh-aw/awf-config.json" ]; then :; else cp "${RUNNER_TEMP}/gh-aw/awf-config.json" /tmp/gh-aw/awf-config.json; fi`) {
		t.Fatalf("AWF config copy was not guarded against the WSL alias resolving to the same file:\n%s", configCopy)
	}
}

func TestRenderStepForRunnerGivesSafeCopyRunnerTempPaths(t *testing.T) {
	geminiStep := strings.Join((&GeminiEngine{}).GetPreBundleSteps(nil)[0], "\n") + "\n"
	detectionSteps := detectionTestSteps(buildCopyDetectionFirewallLogsStep(NewMainEngineRun(&WorkflowData{
		Network: NetworkPermissions{Firewall: &FirewallConfig{Enabled: true}},
	})))
	if len(detectionSteps) == 0 {
		t.Fatal("detection firewall copy step was not generated")
	}

	tests := []struct {
		name string
		step string
		want []string
	}{
		{
			name: "gemini error files",
			step: geminiStep,
			want: []string{`file "$file" "${RUNNER_TEMP}/gh-aw/${file##*/}"`},
		},
		{
			name: "detection firewall logs",
			step: strings.Join(detectionSteps, ""),
			want: []string{
				`tree "${RUNNER_TEMP}/gh-aw/sandbox/firewall/logs" "${RUNNER_TEMP}/gh-aw/threat-detection/sandbox/firewall/logs"`,
				`tree "${RUNNER_TEMP}/gh-aw/sandbox/firewall/audit" "${RUNNER_TEMP}/gh-aw/threat-detection/sandbox/firewall/audit"`,
			},
		},
		{
			name: "work queue finish intent",
			step: "      - name: Copy work queue claim finish intent\n        run: |\n          if [ -f \"$dir/work-queue.finish.jsonl\" ] && bash \"" + safeCopyScriptPath + "\" file \"$dir/work-queue.finish.jsonl\" " + constants.WorkQueueFinishIntentPath + "; then\n            echo copied\n          fi\n",
			want: []string{`"${RUNNER_TEMP}/gh-aw/work-queue.finish.jsonl"; then`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderStepForRunner("    steps:\n"+tt.step, "windows-latest", "agent")
			script := decodeWindowsWSLRunScript(t, got)
			for _, want := range tt.want {
				if !strings.Contains(script, want) {
					t.Errorf("WSL safe_copy arguments do not use %q:\n%s", want, script)
				}
			}
			for line := range strings.Lines(script) {
				if strings.Contains(line, "safe_copy.sh") && strings.Contains(line, constants.TmpGhAwDir) {
					t.Errorf("WSL safe_copy call still passes the symlinked /tmp/gh-aw alias:\n%s", line)
				}
			}
		})
	}
}

func TestCompileWindowsRunnerUsesWslArtifactPaths(t *testing.T) {
	tmpDir := t.TempDir()
	workflowFile := filepath.Join(tmpDir, "windows-artifacts.md")
	workflowContent := `---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write
runs-on: windows-latest
model: copilot/gpt-5.3-codex
engine:
  id: codex
  model-provider: github
network: {}
mcp-scripts:
  show-example:
    description: Print the example repository name
    run: echo example-org/gh-aw/actions/example
tools:
  bash:
    - "*"
safe-outputs:
  create-issue:
strict: false
---

# Windows artifact path regression

Compile this workflow on a Windows runner.
`
	if err := os.WriteFile(workflowFile, []byte(workflowContent), 0644); err != nil {
		t.Fatalf("write workflow: %v", err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(workflowFile); err != nil {
		t.Fatalf("compile workflow: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "windows-artifacts.lock.yml")
	lockBytes, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("read lock file: %v", err)
	}
	tools := extractWorkflowStepByName(t, string(lockBytes), "Write MCP Scripts Tool Files")
	if script := decodeWindowsWSLRunScript(t, tools); !strings.Contains(script, "echo example-org/gh-aw-setup/actions/example\n") {
		t.Fatalf("Windows setup path substitution missing from authored MCP tool: %s", script)
	}
	fallbackStep := extractWorkflowStepByName(t, string(lockBytes), "Upload agent output fallback artifact")

	wantPath := "${{ runner.temp }}/gh-aw/sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl"
	if !strings.Contains(fallbackStep, wantPath) {
		t.Fatalf("compiled Windows artifact fallback did not map the token usage path %q:\n%s", wantPath, fallbackStep)
	}
	if strings.Contains(fallbackStep, "/tmp/gh-aw/") {
		t.Fatalf("compiled Windows artifact fallback retained a host-incompatible POSIX path:\n%s", fallbackStep)
	}
}

func TestJobManager_GetJob(t *testing.T) {
	jm := NewJobManager()

	testJob := &Job{
		Name:   "test-job",
		RunsOn: "ubuntu-latest",
	}

	// Add a job
	err := jm.AddJob(testJob)
	if err != nil {
		t.Fatalf("Failed to add job: %v", err)
	}

	// Test retrieving existing job
	retrievedJob, exists := jm.GetJob("test-job")
	if !exists {
		t.Error("Expected job to exist but it doesn't")
	}
	if retrievedJob.Name != testJob.Name {
		t.Errorf("Retrieved job name = %s, want %s", retrievedJob.Name, testJob.Name)
	}

	// Test retrieving non-existent job
	_, exists = jm.GetJob("nonexistent")
	if exists {
		t.Error("Expected job to not exist but it does")
	}
}

func TestJobManager_GetAllJobs(t *testing.T) {
	jm := NewJobManager()

	jobs := []*Job{
		{Name: "job1", RunsOn: "ubuntu-latest"},
		{Name: "job2", RunsOn: "windows-latest"},
	}

	for _, job := range jobs {
		if err := jm.AddJob(job); err != nil {
			t.Fatalf("Failed to add job %s: %v", job.Name, err)
		}
	}

	allJobs := jm.GetAllJobs()

	if len(allJobs) != len(jobs) {
		t.Errorf("GetAllJobs() returned %d jobs, want %d", len(allJobs), len(jobs))
	}

	for _, originalJob := range jobs {
		retrievedJob, exists := allJobs[originalJob.Name]
		if !exists {
			t.Errorf("Job %s not found in GetAllJobs() result", originalJob.Name)
		}
		if retrievedJob.Name != originalJob.Name {
			t.Errorf("Job name mismatch: got %s, want %s", retrievedJob.Name, originalJob.Name)
		}
	}

	// Test that modifying returned map doesn't affect internal state
	allJobs["new-job"] = &Job{Name: "new-job"}

	// Original manager should not be affected
	if _, exists := jm.GetJob("new-job"); exists {
		t.Error("Internal state was modified by external change to GetAllJobs() result")
	}
}

func TestBuildCustomJobsActivationDependency(t *testing.T) {
	tests := []struct {
		name                 string
		jobs                 map[string]any
		activationJobCreated bool
		expectedDependencies map[string][]string
		description          string
	}{
		{
			name: "custom job without explicit needs should depend on activation",
			jobs: map[string]any{
				"super_linter": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{
							"name": "Run linter",
							"run":  "echo 'linting'",
						},
					},
				},
			},
			activationJobCreated: true,
			expectedDependencies: map[string][]string{
				"super_linter": {"activation"},
			},
			description: "Custom job without explicit needs should automatically depend on activation",
		},
		{
			name: "custom job with explicit needs should not get activation dependency",
			jobs: map[string]any{
				"custom_job": map[string]any{
					"runs-on": "ubuntu-latest",
					"needs":   []any{"other_job"},
					"steps": []any{
						map[string]any{
							"name": "Run custom",
							"run":  "echo 'custom'",
						},
					},
				},
			},
			activationJobCreated: true,
			expectedDependencies: map[string][]string{
				"custom_job": {"other_job"},
			},
			description: "Custom job with explicit needs should keep its own dependencies",
		},
		{
			name: "custom job without activation should have no automatic dependency",
			jobs: map[string]any{
				"custom_job": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{
							"name": "Run custom",
							"run":  "echo 'custom'",
						},
					},
				},
			},
			activationJobCreated: false,
			expectedDependencies: map[string][]string{
				"custom_job": nil,
			},
			description: "Custom job should not have activation dependency when activation job doesn't exist",
		},
		{
			name: "multiple custom jobs without explicit needs",
			jobs: map[string]any{
				"linter": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{"name": "Lint", "run": "lint"},
					},
				},
				"formatter": map[string]any{
					"runs-on": "ubuntu-latest",
					"steps": []any{
						map[string]any{"name": "Format", "run": "fmt"},
					},
				},
			},
			activationJobCreated: true,
			expectedDependencies: map[string][]string{
				"linter":    {"activation"},
				"formatter": {"activation"},
			},
			description: "Multiple custom jobs should all depend on activation",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newJobBuilderCompiler()

			data := &WorkflowData{
				Jobs: tt.jobs,
			}

			err := c.buildCustomJobs(data, tt.activationJobCreated)
			if err != nil {
				t.Fatalf("%s: buildCustomJobs() error = %v", tt.description, err)
			}

			// Verify each job has expected dependencies
			for jobName, expectedNeeds := range tt.expectedDependencies {
				job, exists := c.jobManager.jobs[jobName]
				if !exists {
					t.Fatalf("%s: job '%s' not found in job manager", tt.description, jobName)
				}

				if len(job.Needs) != len(expectedNeeds) {
					t.Errorf("%s: job '%s' has %d dependencies, expected %d. Got: %v, Expected: %v",
						tt.description, jobName, len(job.Needs), len(expectedNeeds), job.Needs, expectedNeeds)
					continue
				}

				if expectedNeeds == nil {
					if len(job.Needs) > 0 {
						t.Errorf("%s: job '%s' should have no dependencies, got: %v", tt.description, jobName, job.Needs)
					}
					continue
				}

				for i, expected := range expectedNeeds {
					if job.Needs[i] != expected {
						t.Errorf("%s: job '%s' dependency[%d] = %s, expected %s",
							tt.description, jobName, i, job.Needs[i], expected)
					}
				}
			}
		})
	}
}

func parseWindowsStep(text string) (map[string]any, bool) {
	var steps []map[string]any
	if err := yaml.Unmarshal([]byte(text), &steps); err != nil || len(steps) != 1 {
		return nil, false
	}
	return steps[0], true
}

func renderStepForRunner(text, runsOn, name string) string {
	var doc struct {
		Agent struct{ Env map[string]string }
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		panic(err)
	}
	header, body, ok := strings.Cut(text, "    steps:\n")
	if !ok {
		panic("missing steps")
	}
	job := &Job{Name: name, RunsOn: runsOn, Env: doc.Agent.Env, steps: testStepList([]string{body})}
	steps, err := windowsSteps(job)
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	b.WriteString(header + "    steps:\n")
	if err := steps.WriteYAML(&b); err != nil {
		panic(err)
	}
	return b.String()
}

func TestWindowsAuthoredScriptPaths(t *testing.T) {
	const script = "echo example-org/gh-aw/actions/example\ncat <<'EOF'\nshell: pwsh\nrun: ignored\nEOF\n"
	fields := map[string]any{"name": "Example", "run": script}
	got := windowsStepFields(fields, nil)
	if decoded := decodeWindowsWSLRunScript(t, got["run"].(string)); decoded != "echo example-org/gh-aw-setup/actions/example\ncat <<'EOF'\nshell: pwsh\nrun: ignored\nEOF\n" || fields["run"] != script {
		t.Fatalf("unexpected Windows script: %q", decoded)
	}

}

func TestWindowsBareEnvironment(t *testing.T) {
	text := renderStepForRunner("  agent:\n    steps:\n      - name: Prepare\n        env:\n        run: echo ready\n", "windows-latest", "agent")
	if script := decodeWindowsWSLRunScript(t, text); script != "echo ready" {
		t.Fatalf("unexpected script with bare env: %q", script)
	}
}

func TestWindowsLegacyAliasesAndPin(t *testing.T) {
	const pin = "      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567 # v4\n"
	text := renderStepForRunner("  agent:\n    steps:\n"+pin+`      - name: First
        env: &shared
          EXAMPLE: shared-value
        shell: pwsh
        run: Write-Output $env:EXAMPLE
      - name: Second
        env: *shared
        run: echo "$EXAMPLE"
`, "windows-latest", "agent")
	if !strings.Contains(text, pin) || strings.Count(text, "shared-value") != 2 || !strings.Contains(wslArray(text, "allowedEnvironmentVariables"), "EXAMPLE") {
		t.Fatalf("lost action pin or shared environment:\n%s", text)
	}
}

func TestWindowsHookStringEnvironment(t *testing.T) {
	env := map[string]string{"HOOK_PATH": "/tmp/gh-aw/example"}
	run := windowsStepFields(map[string]any{"run": "echo hello", "env": env}, nil)
	action := windowsStepFields(map[string]any{"uses": "example/action@v1", "env": env}, nil)
	script, _ := run["run"].(string)
	host, _ := action["env"].(map[string]any)
	if !strings.Contains(wslArray(script, "allowedEnvironmentVariables"), "HOOK_PATH") || host["HOOK_PATH"] != "${{ runner.temp }}/gh-aw/example" || env["HOOK_PATH"] != "/tmp/gh-aw/example" {
		t.Fatalf("incorrect hook environment: %v, original %v", host, env)
	}
}

func TestWindowsSetupActionAndParallelImports(t *testing.T) {
	const script = `const path = require('path');
const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');
const { main } = require('${{ runner.temp }}/gh-aw/actions/example.cjs');
`
	job := &Job{Name: "agent", RunsOn: "windows-latest"}
	job.steps.Append(jobsteps.Generated(actions.ActionStep{Uses: "github/gh-aw/actions/setup@v1 # release"}, nil))
	job.steps.Append(jobsteps.Authored(map[string]any{"parallel": []any{
		map[string]any{"uses": "actions/github-script@v7", "with": map[string]any{"script": script}},
	}}))
	job.steps.Append(jobsteps.Generated(actions.RunStep{Run: "echo ready"}, nil))
	if err := job.steps.Lower(job.Name, nil, &actions.Workflow{}); err != nil {
		t.Fatal(err)
	}
	steps, err := windowsSteps(job)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := steps.WriteYAML(&out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "uses: github/gh-aw-setup/actions/setup@v1 # release") ||
		strings.Count(text, "const actionsDir =") != 1 || !strings.Contains(text, "require(path.join(actionsDir, 'example.cjs'))") {
		t.Fatalf("Windows setup reference or nested helper import changed:\n%s", text)
	}
}
