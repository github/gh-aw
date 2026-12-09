//go:build !integration

package workflow

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDocumentedAzureMCPWorkloadIdentityCompiles(t *testing.T) {
	guide, err := os.ReadFile("../../docs/src/content/docs/guides/mcps.md")
	require.NoError(t, err)
	_, section, found := strings.Cut(string(guide), "### Azure shared imports (OIDC, Azure DevOps, Azure MCP)")
	require.True(t, found)
	_, example, found := strings.Cut(section, "```aw wrap\n---\n")
	require.True(t, found)
	example, _, found = strings.Cut(example, "\n---")
	require.True(t, found)
	importPath := "github/gh-aw/.github/workflows/shared/azure-auth.md@41416537474696087cf5b7ed53fd5f9f50077d5c"
	require.Contains(t, example, importPath)
	example = strings.Replace(example, importPath, "shared/azure-auth.md", 1)

	shared, err := os.ReadFile("../../.github/workflows/shared/azure-auth.md")
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "shared"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared", "azure-auth.md"), shared, 0600))
	file := filepath.Join(dir, "azure.md")
	content := "---\non: workflow_dispatch\nengine: copilot\nstrict: true\n" + example + "\n---\nList Azure resource groups.\n"
	require.NoError(t, os.WriteFile(file, []byte(content), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(file))
	lock, err := os.ReadFile(filepath.Join(dir, "azure.lock.yml"))
	require.NoError(t, err)

	compiled := string(lock)
	stage := strings.Index(compiled, "name: Stage Azure MCP workload identity token")
	gateway := strings.Index(compiled, "id: start-mcp-gateway")
	cleanup := strings.Index(compiled, "name: Remove Azure MCP workload identity token")
	require.True(t, stage >= 0 && stage < gateway && gateway < cleanup, "token must be staged before gateway startup and removed afterward")
	assert.Contains(t, compiled, `if: "! true"`, "the CLI login is skipped in MCP mode")
	assert.Contains(t, compiled, `if: always() && steps.azure-mcp-oidc.outputs.token-dir != ''`)
	assert.Contains(t, compiled, `"AZURE_TOKEN_CREDENTIALS": "WorkloadIdentityCredential"`)
	assert.Contains(t, example, `entrypointArgs: ["--read-only", "--tool", "subscription_list", "--tool", "group_list"]`)
	placeholder, env := replaceMCPExpressions("${{ steps.azure-mcp-oidc.outputs.token-dir }}", false)
	require.Len(t, env, 1)
	assert.Contains(t, compiled, placeholder+`:/run/azure-oidc:ro`)
	for key := range env {
		assert.Contains(t, compiled, key+`: "${{ steps.azure-mcp-oidc.outputs.token-dir }}"`)
		assert.Contains(t, compiled, "MCP_GATEWAY_ALLOWED_MOUNT_ROOTS=\"${"+key+"}:ro,")
	}
}

func TestAzureMCPTokenRefreshAndCleanup(t *testing.T) {
	shared, err := os.ReadFile("../../.github/workflows/shared/azure-auth.md")
	require.NoError(t, err)
	frontmatter, _, found := strings.Cut(strings.TrimPrefix(string(shared), "---\n"), "\n---")
	require.True(t, found)
	var config map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(frontmatter), &config))
	steps := config["pre-agent-steps"].([]any)
	stage := steps[1].(map[string]any)["run"].(string)
	cleanup := config["post-steps"].([]any)[0].(map[string]any)["run"].(string)

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"value":"assertion-%d"}`, requests.Add(1))
	}))
	defer server.Close()
	dir := t.TempDir()
	output := filepath.Join(dir, "output")
	bashEnv := filepath.Join(dir, "bash-env")
	require.NoError(t, os.WriteFile(bashEnv, []byte("sleep() { command sleep 0.1; }\n"), 0600))
	cmd := exec.Command("bash", "-e", "-c", stage)
	cmd.Env = append(os.Environ(), "RUNNER_TEMP="+dir, "GITHUB_OUTPUT="+output, "ACTIONS_ID_TOKEN_REQUEST_TOKEN=test", "ACTIONS_ID_TOKEN_REQUEST_URL="+server.URL+"?test=1", "BASH_ENV="+bashEnv)
	stageOutput, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", stageOutput)
	data, err := os.ReadFile(output)
	require.NoError(t, err)
	values := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		require.True(t, ok)
		values[key] = value
	}
	tokenDir := values["token-dir"]
	t.Cleanup(func() {
		cmd := exec.Command("bash", "-e", "-c", cleanup)
		cmd.Env = append(os.Environ(), "TOKEN_DIR="+tokenDir, "REFRESH_PID="+values["refresh-pid"], "REFRESH_START="+values["refresh-start"])
		_ = cmd.Run()
	})
	require.Eventually(t, func() bool {
		token, err := os.ReadFile(filepath.Join(tokenDir, "token"))
		return err == nil && string(token) != "assertion-1"
	}, 5*time.Second, 50*time.Millisecond)
	info, err := os.Stat(filepath.Join(tokenDir, "token"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0444), info.Mode().Perm())
	cmd = exec.Command("bash", "-e", "-c", cleanup)
	cmd.Env = append(os.Environ(), "TOKEN_DIR="+tokenDir, "REFRESH_PID="+values["refresh-pid"], "REFRESH_START="+values["refresh-start"])
	cleanupOutput, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", cleanupOutput)
	_, err = os.Stat(filepath.Dir(tokenDir))
	require.True(t, os.IsNotExist(err))
	time.Sleep(300 * time.Millisecond)
	count := requests.Load()
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, count, requests.Load(), "refresh must stop after cleanup")
}

func TestMCPAuthoredExpressionsCompile(t *testing.T) {
	for _, engine := range []string{"copilot", "claude", "codex", "gemini", "agy"} {
		t.Run(engine, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "expressions.md")
			content := fmt.Sprintf(`---
on: workflow_dispatch
strict: false
permissions:
  contents: read
engine: %s
steps:
  - id: setup
    run: echo "port=8765" >> "$GITHUB_OUTPUT"
mcp-servers:
  legacy:
    type: http
    url: "http://host.docker.internal:$GH_AW_MCP_SCRIPTS_PORT"
    headers:
      X-Key: '\${GH_AW_MCP_SCRIPTS_API_KEY}'
  remote:
    type: http
    url: "http://localhost:${{ steps.setup.outputs.port }}/mcp"
    headers:
      X-Ref: "${{ github.ref }}"
      X-Computed: "${{ format('{0}: {1}', github.ref, steps.setup.outputs.port) }}"
      X-Mixed: "${{ secrets.MCP_TOKEN }}:${{ github.ref }}"
      X-Runner: "${{ secrets.MCP_TOKEN }}:$GITHUB_RUN_ID"
  container:
    container: example/mcp:latest
    args:
      - "--ref=${{ github.ref }}"
      - "${{ steps.setup.outputs.port }}"
      - "${GITHUB_WORKSPACE}"
      - '\$TOKEN'
    entrypointArgs:
      - "${{ github.event.repository.description }}"
    env:
      DESCRIPTION: "${{ github.event.repository.description }}"
      WORKSPACE: "$GITHUB_WORKSPACE"
      CACHE: "${{ github.workspace }}/cache-${{ github.run_id }}"
      MIXED: "${{ secrets.MCP_TOKEN }}:${{ github.ref }}"
      RUNNER: "${{ secrets.MCP_TOKEN }}:$GITHUB_RUN_ID"
    mounts:
      - "${{ steps.setup.outputs.path }}:/data:ro"
      - "${{ github.workspace }}/cache-${{ github.run_id }}:/cache:ro"
---
Inspect configured tools.
`, engine)
			require.NoError(t, os.WriteFile(path, []byte(content), 0600))
			compiler := NewCompiler()
			require.NoError(t, compiler.CompileWorkflow(path))
			compiled, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
			require.NoError(t, err)
			var workflow map[string]any
			require.NoError(t, yaml.Unmarshal(compiled, &workflow))
			jobs := workflow["jobs"].(map[string]any)
			var gateway map[string]any
			for _, job := range jobs {
				for _, step := range job.(map[string]any)["steps"].([]any) {
					if candidate := step.(map[string]any); candidate["id"] == "start-mcp-gateway" {
						gateway = candidate
					}
				}
			}
			require.NotNil(t, gateway)
			run := gateway["run"].(string)
			assert.NotContains(t, run, "${{", "MCP expressions must not be shell source")
			assert.Contains(t, run, `http://host.docker.internal:\${GH_AW_MCP_ENV_GH_AW_MCP_SCRIPTS_PORT}`)
			assert.Contains(t, run, `\${GH_AW_MCP_ENV_GITHUB_WORKSPACE}`)
			assert.Contains(t, run, `\${GH_AW_MCP_SCRIPTS_API_KEY}`, "escaped references must still be resolved by the gateway")
			bindings := gateway["env"].(map[string]any)
			for _, expression := range []string{
				"${{ steps.setup.outputs.port }}",
				"${{ github.ref }}",
				"${{ format('{0}: {1}', github.ref, steps.setup.outputs.port) }}",
				"${{ github.event.repository.description }}",
				"${{ steps.setup.outputs.path }}",
				"${{ github.workspace }}",
				"${{ github.run_id }}",
				"${{ secrets.MCP_TOKEN }}",
			} {
				placeholder, env := replaceMCPExpressions(expression, false)
				assert.Contains(t, run, placeholder)
				for name, value := range env {
					assert.Equal(t, value, bindings[name])
					assert.Contains(t, run, " -e "+name, "gateway container must receive binding")
				}
			}
			_, heredoc, found := strings.Cut(run, "cat << ")
			require.True(t, found)
			header, body, found := strings.Cut(heredoc, "\n")
			require.True(t, found)
			body, _, found = strings.Cut(body, "\n"+strings.Fields(header)[0])
			require.True(t, found)
			command := exec.Command("bash", "-c", "cat <<EOF\n"+body+"\nEOF")
			command.Env = append(os.Environ(), "MCP_GATEWAY_PORT=8080")
			output, err := command.Output()
			require.NoError(t, err)
			var config map[string]any
			require.NoError(t, json.Unmarshal(output, &config), "heredoc must preserve valid JSON")
			servers := config["mcpServers"].(map[string]any)
			assert.Contains(t, servers["container"].(map[string]any)["args"].([]any), "$TOKEN")
		})
	}
}

func TestMCPNormalizeLegacyShellReferences(t *testing.T) {
	assert.Equal(t, `http://host.docker.internal:\${GH_AW_MCP_ENV_GH_AW_MCP_SCRIPTS_PORT}`,
		normalizeMCPShellReferences("http://host.docker.internal:$GH_AW_MCP_SCRIPTS_PORT"))
	assert.Equal(t, `\${GH_AW_MCP_ENV_GITHUB_WORKSPACE}/\${GH_AW_MCP_ENV_RUNNER_TEMP}`,
		normalizeMCPShellReferences("${GITHUB_WORKSPACE}/$RUNNER_TEMP"))
	assert.Equal(t, `\${TOKEN}`, normalizeMCPShellReferences(`\${TOKEN}`))
	assert.Equal(t, `$TOKEN`, normalizeMCPShellReferences(`\$TOKEN`))
	command := exec.Command("bash", "-c", "cat <<EOF\n"+marshalMCPHeredocString(normalizeMCPShellReferences(`\$TOKEN`))+"\nEOF")
	command.Env = append(os.Environ(), "TOKEN=must-not-expand")
	output, err := command.Output()
	require.NoError(t, err)
	var decoded string
	require.NoError(t, json.Unmarshal(output, &decoded))
	assert.Equal(t, "$TOKEN", decoded)
	placeholder := `\${GH_AW_MCP_EXPR_` + strings.Repeat("A", 64) + "}"
	assert.Equal(t, placeholder, normalizeMCPShellReferences(placeholder))
}

func TestMCPExpressionBindingNormalization(t *testing.T) {
	config := &parser.RegistryMCPServerConfig{
		Headers: map[string]string{"X-Spaced": "${{ github.ref }}", "X-Compact": "${{github.ref}}"},
		Env:     map[string]string{"SPACED": "${{  github.ref  }}", "COMPACT": "${{github.ref}}"},
	}
	placeholder, expected := replaceMCPExpressions("${{ github.ref }}", false)
	for range 100 {
		assert.Equal(t, expected, collectMCPConfigExpressionBindings(config))
	}
	for _, expression := range []string{"${{github.ref}}", "${{  github.ref  }}", "${{\tgithub.ref\t}}"} {
		actualPlaceholder, actual := replaceMCPExpressions(expression, false)
		assert.Equal(t, placeholder, actualPlaceholder)
		assert.Equal(t, expected, actual)
	}
}

func TestMCPExpressionMountAllowlistUsesTransport(t *testing.T) {
	expression := "${{ steps.setup.outputs.path }}"
	roots := buildMCPGatewayAllowedMountRoots(map[string]any{
		"container": map[string]any{
			"container": "example/mcp:latest",
			"mounts":    []any{expression + ":/data:ro"},
		},
	}, nil)
	assert.NotContains(t, roots, "${{")
	command := exec.Command("bash", "-c", `printf '%s' "`+roots+`"`)
	command.Env = os.Environ()
	value := "/srv/\"$(printf executed)`printf also-executed`"
	_, bindings := replaceMCPExpressions(expression, false)
	for name := range bindings {
		command.Env = append(command.Env, name+"="+value)
	}
	output, err := command.Output()
	require.NoError(t, err)
	assert.Contains(t, string(output), value+":ro")
}

func TestMCPMixedLegacyExpressions(t *testing.T) {
	for _, test := range []struct {
		value string
		want  string
	}{
		{"${{ github.workspace }}/cache-${{ github.run_id }}", "/workspace/cache-123"},
		{"${{ secrets.MCP_TOKEN }}:${{ github.ref }}", "token:refs/heads/main"},
		{"${{ env.MCP_TOKEN }}:${{ github.ref }}", "token:refs/heads/main"},
		{"${{ secrets.MCP_TOKEN }}:$GITHUB_RUN_ID", "token:123"},
		{"${{ env.MCP_TOKEN }}:${GITHUB_RUN_ID}", "token:123"},
	} {
		t.Run(test.value, func(t *testing.T) {
			rendered, bindings := replaceMCPExpressions(test.value, true)
			command := exec.Command("bash", "-c", "cat <<EOF\n"+marshalMCPHeredocString(normalizeMCPShellReferences(rendered))+"\nEOF")
			output, err := command.Output()
			require.NoError(t, err)
			command = exec.Command("node", "-e", `
const fs = require("fs");
const {resolveMCPConfigExpressions} = require("../../actions/setup/js/start_mcp_gateway.cjs");
process.stdout.write(JSON.stringify(resolveMCPConfigExpressions(JSON.parse(fs.readFileSync(0, "utf8")))));
`)
			command.Stdin = strings.NewReader(string(output))
			command.Env = append(os.Environ(), "GITHUB_RUN_ID=123")
			values := map[string]string{
				"${{ github.workspace }}":  "/workspace",
				"${{ github.run_id }}":     "123",
				"${{ secrets.MCP_TOKEN }}": "token",
				"${{ env.MCP_TOKEN }}":     "token",
				"${{ github.ref }}":        "refs/heads/main",
			}
			for name, expression := range bindings {
				value, ok := values[expression]
				require.True(t, ok, "unexpected expression %s", expression)
				command.Env = append(command.Env, name+"="+value)
			}
			resolved, err := command.CombinedOutput()
			require.NoError(t, err, "%s", resolved)
			var decoded string
			require.NoError(t, json.Unmarshal(resolved, &decoded))
			assert.Equal(t, test.want, decoded)
		})
	}
}

func TestMCPExpressionBindingsUseFullDigest(t *testing.T) {
	for _, expression := range []string{"github.ref", "steps.setup.outputs.port", "format('{0}: {1}', github.ref, steps.setup.outputs.port)"} {
		full := "${{ " + expression + " }}"
		placeholder, bindings := replaceMCPExpressions(full, false)
		name := fmt.Sprintf("%s%X", mcpExpressionEnvPrefix, sha256.Sum256([]byte(expression)))
		require.Len(t, bindings, 1)
		assert.Equal(t, full, bindings[name])
		assert.Equal(t, `\${`+name+"}", placeholder)
		assert.Len(t, name, len(mcpExpressionEnvPrefix)+64)
	}
}

func TestMCPExistingAgyConformanceShellURLCompile(t *testing.T) {
	shared, err := os.ReadFile("../../.github/workflows/shared/agy-conformance.md")
	require.NoError(t, err)
	frontmatter, _, found := strings.Cut(strings.TrimPrefix(string(shared), "---\n"), "\n---\n")
	require.True(t, found)
	var sharedConfig map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(frontmatter), &sharedConfig))
	mcpConfig, err := yaml.Marshal(map[string]any{
		"mcp-servers": sharedConfig["mcp-servers"],
		"mcp-scripts": sharedConfig["mcp-scripts"],
	})
	require.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, "conformance.md")
	content := `---
on: workflow_dispatch
strict: false
permissions:
  contents: read
engine: agy
safe-outputs:
  noop:
` + string(mcpConfig) + "\n---\nInspect conformance tools.\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	require.NoError(t, NewCompiler().CompileWorkflow(path))
	compiled, err := os.ReadFile(filepath.Join(dir, "conformance.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(compiled), `"url": "http://host.docker.internal:\${GH_AW_MCP_ENV_GH_AW_MCP_SCRIPTS_PORT}"`)
	assert.Contains(t, string(compiled), `GH_AW_MCP_SCRIPTS_PORT: ${{ steps.mcp-scripts-start.outputs.port }}`)
}

func TestMCPHeredocStringPreservesJSONBytes(t *testing.T) {
	value := "\"\\\n\r\t`literal` $(literal) ${LITERAL} 日本語"
	encoded := marshalMCPHeredocString(value)
	command := exec.Command("bash", "-c", "cat <<EOF\n"+encoded+"\nEOF")
	output, err := command.Output()
	require.NoError(t, err)
	var decoded string
	require.NoError(t, json.Unmarshal(output, &decoded))
	assert.Equal(t, value, decoded)
}
