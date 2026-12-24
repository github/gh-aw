//go:build !integration

package workflow

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testWheelSHA256 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func pipEngineDefinition(t *testing.T, requirements string) *EngineDefinition {
	t.Helper()
	source := `
id: py-agent
display-name: Py Agent
version: "1.2.0"
behaviors:
  installation:
    package-manager: pip
    package-name: Py_Agent
    verify-command: python3 -c 'print(1)'
    requirements:
` + requirements + `
  execution:
    command-name: python3
    args: ["-I", "-c", "print(1)"]
`
	var def EngineDefinition
	require.NoError(t, yaml.Unmarshal([]byte(source), &def))
	return &def
}

func TestPipInstallationValidation(t *testing.T) {
	valid := `      - name: py-agent
        version: "1.2.0"
        sha256: ` + testWheelSHA256 + `
      - name: requests
        version: "2.32.3"
        sha256: ` + testWheelSHA256
	_, err := NewBehaviorDefinedEngine(pipEngineDefinition(t, valid))
	require.NoError(t, err)

	tests := []struct {
		name, requirements, errContains string
	}{
		{"missing engine package", `      - {name: requests, version: "2.32.3", sha256: ` + testWheelSHA256 + `}`, `must pin package "Py_Agent" at version 1.2.0`},
		{"engine version mismatch", `      - {name: py.agent, version: "1.1.0", sha256: ` + testWheelSHA256 + `}`, "but the engine version is 1.2.0"},
		{"range version", `      - {name: py-agent, version: ">=1.2.0", sha256: ` + testWheelSHA256 + `}`, "must be an exact version"},
		{"missing hash", `      - {name: py-agent, version: "1.2.0"}`, "sha256 must be 64 lowercase hex"},
		{"url name", `      - {name: "https://example.com/x.whl", version: "1.2.0", sha256: ` + testWheelSHA256 + `}`, "not a valid distribution name"},
		{"duplicate", `      - {name: py-agent, version: "1.2.0", sha256: ` + testWheelSHA256 + `}
      - {name: PY_AGENT, version: "1.2.0", sha256: ` + testWheelSHA256 + `}`, "duplicates package"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewBehaviorDefinedEngine(pipEngineDefinition(t, test.requirements))
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.errContains)
		})
	}
}

func TestPipInstallationWithoutRequirementsKeepsCustomSteps(t *testing.T) {
	def := pipEngineDefinition(t, `      []`)
	engine, err := NewBehaviorDefinedEngine(def)
	require.NoError(t, err)
	for _, step := range engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{})) {
		assert.NotContains(t, strings.Join(step, "\n"), "pip install")
	}
	assert.NotContains(t, strings.Join(engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{DisplayName: "py"}), "/tmp/log")[0], "\n"), "GH_AW_PYTHON_PACKAGES")

	def = pipEngineDefinition(t, `      - {name: py-agent, version: "1.2.0", sha256: `+testWheelSHA256+`}`)
	def.Behaviors.Installation.PackageManager = "npm"
	_, err = NewBehaviorDefinedEngine(def)
	require.ErrorContains(t, err, "'requirements' requires package-manager 'pip'")
}

func TestPipInstallationExcludeDependencies(t *testing.T) {
	for _, test := range []struct {
		name, requirements string
		excludes           []string
		wantError          string
	}{
		{"no lock", "      []", []string{"legacy"}, "requires hash-locked pip 'requirements'"},
		{"also pinned", `      - {name: py-agent, version: "1.2.0", sha256: ` + testWheelSHA256 + `}`, []string{"PY_AGENT"}, "cannot exclude pinned package"},
		{"invalid requirement", `      - {name: py-agent, version: "1.2.0", sha256: ` + testWheelSHA256 + `}`, []string{"legacy==1.0"}, "not a valid distribution name"},
		{"duplicate", `      - {name: py-agent, version: "1.2.0", sha256: ` + testWheelSHA256 + `}`, []string{"old-pkg", "Old_pkg"}, "duplicates package"},
	} {
		t.Run(test.name, func(t *testing.T) {
			def := pipEngineDefinition(t, test.requirements)
			def.Behaviors.Installation.ExcludeDependencies = test.excludes
			_, err := NewBehaviorDefinedEngine(def)
			require.ErrorContains(t, err, test.wantError)
		})
	}
}

func TestPipInstallationExcludeDependenciesRequireSupportedUV(t *testing.T) {
	def := pipEngineDefinition(t, `      - {name: py-agent, version: "1.2.0", sha256: `+testWheelSHA256+`}`)
	def.Behaviors.Installation.ExcludeDependencies = []string{"orjson"}
	compiler := NewCompiler()

	for _, test := range []struct {
		name     string
		runtimes map[string]runtimes.Entry
		wantErr  string
	}{
		{name: "missing runtime", wantErr: "explicitly pinned runtimes.uv.version"},
		{name: "unpinned runtime", runtimes: map[string]runtimes.Entry{"uv": {}}, wantErr: "explicitly pinned runtimes.uv.version"},
		{name: "latest runtime", runtimes: map[string]runtimes.Entry{"uv": {Version: "latest"}}, wantErr: "explicitly pinned runtimes.uv.version"},
		{name: "old runtime", runtimes: map[string]runtimes.Entry{"uv": {Version: "0.13.13"}}, wantErr: "found \"0.13.13\""},
		{name: "minimum runtime", runtimes: map[string]runtimes.Entry{"uv": {Version: "0.13.14"}}},
		{name: "newer runtime", runtimes: map[string]runtimes.Entry{"uv": {Version: "0.14.0"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := &WorkflowData{Engine: &EngineConfig{ID: def.ID}, EngineDefinitions: EngineDefinitions{ByID: map[string]*EngineDefinition{def.ID: def}}, Runtimes: runtimes.Resolved{Merged: test.runtimes}}
			err := compiler.validateEngineRuntimeRequirements(data)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAuthoredVerificationShellIsUnchanged(t *testing.T) {
	const script = `v=v12
case "$v" in ${{ vars.PATTERN }}) printf '%s' $'prefix\n${{ vars.VALUE }}\nsuffix' ;; esac
cat <<-'EOF'
	` + "`literal`" + ` $MODE ${{ vars.VALUE }}
EOF
cat <<EOF
$MODE ${{ vars.VALUE }}
EOF`
	step := verificationStep("Verify", script, "")
	var decoded []struct {
		Run string `yaml:"run"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(stepsToString(installation{step}.actions())), &decoded))
	require.Equal(t, script, strings.TrimSuffix(decoded[0].Run, "\n"))
	run := func(source string) string {
		command := strings.NewReplacer("${{ vars.PATTERN }}", "v*", "${{ vars.VALUE }}", "two words").Replace(source)
		cmd := exec.Command("bash", "-ec", command)
		cmd.Env = []string{"MODE=expanded"}
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return string(out)
	}
	require.Equal(t, run(script), run(decoded[0].Run))
}

func TestImportedVerificationExpressions(t *testing.T) {
	for _, manager := range []string{"npm", "pip"} {
		t.Run(manager, func(t *testing.T) {
			def := pipEngineDefinition(t, `      - {name: py-agent, version: "1.2.0", sha256: `+testWheelSHA256+`}`)
			install := def.Behaviors.Installation
			if manager == "npm" {
				install.PackageManager, install.PackageName, install.Requirements = "npm", "test-agent", nil
			}
			install.VerifyStepName = "Check version"
			install.VerifyCommand = "echo ${{ github.ref }}"
			engine, err := NewBehaviorDefinedEngine(def)
			require.NoError(t, err)
			run := NewMainEngineRun(&WorkflowData{Engine: &EngineConfig{ID: def.ID}})
			require.Contains(t, stepsToString(engine.GetInstallationSteps(run)), install.VerifyCommand)
			steps := engine.detectorPrerequisites(run, actionPinServices{}, detectionStepCondition)
			var decoded []struct {
				If  string            `yaml:"if"`
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(stepsToString(steps.actions())), &decoded))
			verify := decoded[len(decoded)-1]
			require.Equal(t, detectionStepCondition, verify.If)
			require.Equal(t, install.VerifyCommand, strings.TrimSpace(verify.Run))
			if manager == "pip" {
				require.NotEmpty(t, verify.Env["GH_AW_PYTHON_PACKAGES"])
			}
		})
	}
}

func TestPipInstallationRendering(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(pipEngineDefinition(t, `      - {name: py-agent, version: "1.2.0", sha256: `+testWheelSHA256+`}`))
	require.NoError(t, err)

	data := &WorkflowData{Engine: &EngineConfig{Version: "1.3.0"}}
	var installation strings.Builder
	for _, step := range engine.GetInstallationSteps(NewMainEngineRun(data)) {
		installation.WriteString(strings.Join(step, "\n") + "\n")
	}
	rendered := installation.String()
	assert.Contains(t, rendered, "            py-agent==1.2.0 --hash=sha256:"+testWheelSHA256)
	assert.Contains(t, rendered, "--only-binary=:all: --require-hashes")
	assert.NotContains(t, rendered, "--no-deps", "pip must resolve dependencies so an incomplete lock fails")
	assert.Contains(t, rendered, `GH_AW_PYTHON_PACKAGE_VERSION: "1.3.0"`, "engine.version overrides are verified against the lock at runtime")
	assert.Contains(t, rendered, `GH_AW_PYTHON_PACKAGES: "/tmp/gh-aw/agent/py-agent-python/site-packages"`)
	assert.Contains(t, rendered, "Verify Py Agent installation")
	assert.Empty(t, engine.GetSecretValidationStep(data))

	execution := strings.Join(engine.GetExecutionSteps(NewMainEngineRun(&WorkflowData{DisplayName: "py"}), "/tmp/log")[0], "\n")
	assert.Contains(t, execution, "GH_AW_PYTHON_PACKAGES: /tmp/gh-aw/agent/py-agent-python/site-packages")
	assert.NotContains(t, execution, "PYTHONPATH")
}

func TestSharedPythonEnginesUseHashLockedInstallation(t *testing.T) {
	for _, test := range []struct{ path, pkg, firstImport string }{
		{"../../.github/workflows/shared/aider.md", "aider-chat", "from aider import main"},
		{"../../.github/workflows/shared/langgraph.md", "langgraph", "from langchain_core.messages import"},
	} {
		t.Run(test.pkg, func(t *testing.T) {
			var frontmatter struct {
				Engine EngineDefinition `yaml:"engine"`
			}
			readConformanceFrontmatter(t, test.path, &frontmatter)
			def := &frontmatter.Engine
			require.NotNil(t, def.Behaviors.Installation)
			assert.Equal(t, "pip", def.Behaviors.Installation.PackageManager)
			assert.Equal(t, test.pkg, def.Behaviors.Installation.PackageName)
			engine, err := NewBehaviorDefinedEngine(def)
			require.NoError(t, err)
			execution := strings.Join(def.Behaviors.Execution.Args, "\n")
			target := strings.Index(execution, `sys.path.insert(0, os.environ["GH_AW_PYTHON_PACKAGES"])`)
			shim := strings.Index(execution, "_meteorjson_orjson.install()")
			engineImport := strings.Index(execution, test.firstImport)
			require.True(t, target >= 0 && target < shim && shim < engineImport, "activate the shim from the isolated target before importing the engine")
			var installation strings.Builder
			for _, step := range engine.GetInstallationSteps(NewMainEngineRun(&WorkflowData{})) {
				installation.WriteString(strings.Join(step, "\n") + "\n")
			}
			rendered := installation.String()
			assert.Contains(t, rendered, test.pkg+"=="+def.Version+" --hash=sha256:")
			assert.Contains(t, rendered, "meteorjson==3.13.0 --hash=sha256:")
			assert.Contains(t, rendered, "meteorjson-orjson==0.1.0 --hash=sha256:")
			assert.NotContains(t, rendered, "\n            orjson==")
			assert.Contains(t, rendered, "GH_AW_PYTHON_EXCLUDES: |\n            orjson\n")
			assert.Contains(t, rendered, "uv --no-config --no-cache --no-progress pip install")
			assert.Contains(t, rendered, "--excludes /tmp/gh-aw/agent/"+def.ID+"-python/excludes.txt")
			assert.Contains(t, rendered, `cd "$RUNNER_TEMP"`)
			assert.Contains(t, rendered, "--only-binary=:all: --require-hashes")
			assert.NotContains(t, rendered, "--no-deps")
		})
	}
}
