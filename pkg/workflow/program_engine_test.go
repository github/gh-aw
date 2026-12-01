//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadProgramDefinition(t *testing.T) *EngineDefinition {
	t.Helper()
	var sample struct {
		Engine EngineDefinition `yaml:"engine"`
	}
	readConformanceFrontmatter(t, "../../.github/workflows/shared/program.md", &sample)
	require.NotNil(t, sample.Engine.Behaviors)
	return &sample.Engine
}

func TestProgramEngineDefinition(t *testing.T) {
	engine, err := NewBehaviorDefinedEngine(loadProgramDefinition(t))
	require.NoError(t, err)
	capabilities := engine.GetCapabilities()
	assert.True(t, capabilities.Program, "program capability")
	assert.True(t, capabilities.AutoMCPCLI, "work-queue and custom servers are mounted as CLIs")
	assert.False(t, capabilities.MCP, "programs use CLI wrappers, not native MCP")
	assert.True(t, engine.IsExperimental())
	assert.Empty(t, engine.GetRequiredSecretNames(&WorkflowData{}), "a program needs no model credentials")
}

// runProgramHarness runs the definition's harness script the way the execution step does:
// `node <harness> node` with the setup-action scripts next to it.
func runProgramHarness(t *testing.T, program, source string, env ...string) (code int, output, workspace string) {
	t.Helper()
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	dir := t.TempDir()
	harness := filepath.Join(dir, "program_harness.cjs")
	require.NoError(t, os.WriteFile(harness, []byte(loadProgramDefinition(t).Behaviors.HarnessScript), 0o600))
	runner, err := filepath.Abs("../../actions/setup/js/program_runner.cjs")
	require.NoError(t, err)
	require.NoError(t, os.Symlink(runner, filepath.Join(dir, "program_runner.cjs")))
	workspace = filepath.Join(dir, "workspace")
	require.NoError(t, os.MkdirAll(filepath.Join(workspace, filepath.Dir(program)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workspace, program), []byte(source), 0o600))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, harness, "node")
	cmd.Env = append([]string{
		"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "HOME=" + dir,
		"GITHUB_WORKSPACE=" + workspace, "GH_AW_PROGRAM=" + program,
	}, env...)
	combined, err := cmd.CombinedOutput()
	if exitErr := (*exec.ExitError)(nil); errors.As(err, &exitErr) {
		return exitErr.ExitCode(), string(combined), workspace
	}
	require.NoError(t, err, string(combined))
	return 0, string(combined), workspace
}

func readProgramOutput(t *testing.T, workspace string, target any) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(workspace, "out.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(content, target))
}

func TestProgramHarnessRunsProgram(t *testing.T) {
	source := `import { writeFileSync } from "node:fs";
writeFileSync("out.json", JSON.stringify({ argv: process.argv.slice(2), program: process.env.GH_AW_PROGRAM }));
process.exitCode = Number(process.env.PROGRAM_TEST_EXIT || 0);
`
	code, output, workspace := runProgramHarness(t, "programs/run.mjs", source)
	require.Zero(t, code, output)
	var result struct {
		Argv    []string `json:"argv"`
		Program string   `json:"program"`
	}
	readProgramOutput(t, workspace, &result)
	assert.Empty(t, result.Argv, "the program receives no prompt or engine arguments")
	assert.Equal(t, "programs/run.mjs", result.Program, "the program inherits the agent environment")

	code, output, _ = runProgramHarness(t, "programs/run.mjs", source, "PROGRAM_TEST_EXIT=3")
	assert.Equal(t, 3, code, "the program's exit code fails the step")
	assert.Contains(t, output, "Program exited with code 3")

	code, output, _ = runProgramHarness(t, "programs/run.py", source)
	assert.Equal(t, 1, code)
	assert.Contains(t, output, "program_path_invalid")
}

func TestProgramHarnessRunsTypeScript(t *testing.T) {
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	features, err := exec.Command(node, "-p", "Boolean(process.features.typescript)").Output()
	require.NoError(t, err)
	source := `import { writeFileSync } from "node:fs";
const typed: number = 1;
writeFileSync("out.json", JSON.stringify({ typed }));
`
	code, output, workspace := runProgramHarness(t, "programs/run.ts", source)
	if strings.TrimSpace(string(features)) != "true" {
		assert.Equal(t, 1, code)
		assert.Contains(t, output, "program_typescript_unsupported", "Node without type stripping is reported, not misparsed")
		return
	}
	require.Zero(t, code, output)
	var result struct {
		Typed int `json:"typed"`
	}
	readProgramOutput(t, workspace, &result)
	assert.Equal(t, 1, result.Typed)
}
