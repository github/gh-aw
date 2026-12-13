//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const connectorContextPath = "/tmp/gh-aw/connector-context.jsonl"

func connectorCompiler(t *testing.T) (*Compiler, string) {
	t.Helper()
	root := t.TempDir()
	spec, err := os.ReadFile("../connectors/testdata/example.yaml")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "spec.yaml"), spec, 0600))
	connection := `apiVersion: github.com/gh-aw/connectors/v1
kind: ConnectorConnection
connector: example.com/issues
credentials:
  reader: {secret: CONNECTOR_READ_TOKEN}
  writer: {secret: CONNECTOR_WRITE_TOKEN}
  context-reader: {secret: CONNECTOR_CONTEXT_TOKEN}
resources:
  issues: [ISSUE-1]
`
	require.NoError(t, os.WriteFile(filepath.Join(root, "connection.yaml"), []byte(connection), 0600))
	c := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	c.gitRoot = root
	c.SetActionMode(ActionModeDev)
	c.version = "v0.0.0-1-gabcdef0"
	return c, root
}

func connectorWorkflow(selections string) string {
	return "---\nname: connector-proof\non: workflow_dispatch\nengine: copilot\n" +
		"permissions:\n  contents: read\nconnectors:\n  tracker:\n    definition: spec.yaml\n    connection: connection.yaml\n" +
		selections + "\n---\nInvestigate the approved issue using only the selected capabilities.\n"
}

func TestConnectorIndependentFrontmatter(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, selection       string
		agent, context, write bool
	}{
		{"registration", "", false, false, false},
		{"tools", "    tools: [get-issue]\n", true, false, false},
		{"context", "    context:\n      issue-details: {issue: ISSUE-1}\n", false, true, false},
		{"safe-outputs", "    safe-outputs: [add-comment]\n", false, false, true},
		{"combined", "    tools: [get-issue]\n    context:\n      issue-details: {issue: ISSUE-1}\n    safe-outputs: [add-comment]\n", true, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, root := connectorCompiler(t)
			data, err := c.ParseWorkflowString(connectorWorkflow(test.selection), filepath.Join(root, "proof.md"))
			require.NoError(t, err)
			if test.name == "registration" {
				assert.Empty(t, data.Connectors.Resolved)
				assert.NotContains(t, data.Tools, "tracker")
				return
			}
			require.Contains(t, data.Connectors.Resolved, "tracker")
			config := data.Connectors.Resolved["tracker"]
			assert.Equal(t, test.agent, config.Agent != nil)
			assert.Equal(t, test.context, config.Context != nil)
			assert.Equal(t, test.write, config.SafeOutputs != nil)
			if test.agent {
				assert.Equal(t, []string{"CONNECTOR_READ_TOKEN"}, config.Agent.Secrets())
				assert.Contains(t, data.Tools, "tracker")
				tool, ok := data.Tools["tracker"].(map[string]any)
				require.True(t, ok)
				encoded, err := json.Marshal(tool)
				require.NoError(t, err)
				assert.Equal(t, "node", tool["entrypoint"])
				assert.Contains(t, string(encoded), `"entrypointArgs":["${RUNNER_TEMP}/gh-aw/actions/connector_runtime.cjs","serve"]`)
				assert.NotContains(t, data.Tools, "connector-tracker")
				assert.NotContains(t, string(encoded), "CONNECTOR_WRITE_TOKEN")
				assert.NotContains(t, string(encoded), "CONNECTOR_CONTEXT_TOKEN")
			}
			if test.context {
				assert.Equal(t, []string{"CONNECTOR_CONTEXT_TOKEN"}, config.Context.Secrets())
			}
			if test.write {
				assert.Equal(t, []string{"CONNECTOR_WRITE_TOKEN"}, config.SafeOutputs.Secrets())
				require.NotNil(t, data.SafeOutputs)
				assert.Contains(t, data.SafeOutputs.Scripts, "tracker-add-comment")
				script := data.SafeOutputs.Scripts["tracker-add-comment"]
				generated, err := generateSafeOutputsConfig(data)
				require.NoError(t, err)
				var handlerConfig map[string]any
				require.NoError(t, json.Unmarshal([]byte(generated), &handlerConfig))
				assert.Equal(t, "abort", handlerConfig["tracker_add_comment"].(map[string]any)["threat_warning_policy"])
				tool := generateCustomScriptToolDefinition("tracker-add-comment", script)
				schema, ok := tool["inputSchema"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, false, schema["additionalProperties"])
				properties, ok := schema["properties"].(map[string]any)
				require.True(t, ok)
				assert.Equal(t, map[string]any{"type": "string", "maxLength": 4000}, properties["text"])
			}
		})
	}
}

func TestConnectorOnlySelectedCredentialsAreRequired(t *testing.T) {
	t.Parallel()
	c, root := connectorCompiler(t)
	path := filepath.Join(root, "connection.yaml")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	connection := strings.ReplaceAll(string(data), "  reader: {secret: CONNECTOR_READ_TOKEN}\n", "")
	connection = strings.ReplaceAll(connection, "  context-reader: {secret: CONNECTOR_CONTEXT_TOKEN}\n", "")
	require.NoError(t, os.WriteFile(path, []byte(connection), 0600))
	_, err = c.ParseWorkflowString(connectorWorkflow("    safe-outputs: [add-comment]\n"), filepath.Join(root, "proof.md"))
	require.NoError(t, err)
	_, err = c.ParseWorkflowString(connectorWorkflow("    tools: [get-issue]\n"), filepath.Join(root, "proof.md"))
	require.ErrorContains(t, err, "no connection credential")
}

func TestConnectorCompilationStaysStaged(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"staged", "trial", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			c, root := awConnectorCompiler(t)
			c.forceStaged = mode == "staged"
			c.trialMode = mode == "trial"
			c.dryRun = mode == "dry-run"
			source := awConnectorHeader + awConnectorSource(t) + "safe-outputs:\n  tracker-add-comment:\n    staged: false\n---\nReview.\n"
			data, err := c.ParseWorkflowString(source, filepath.Join(root, "proof.md"))
			require.NoError(t, err)
			script := data.SafeOutputs.Scripts["tracker-add-comment"]
			assert.Contains(t, script.Script, "const staged = true || isStagedMode(typeof config === 'undefined' ? undefined : config);")
			assert.Contains(t, script.Script, "staged ? '--stage' : '--allow-writes'")
			if mode == "dry-run" {
				yaml, err := c.CompileToYAML(data, filepath.Join(root, "proof.md"))
				require.NoError(t, err)
				assert.Contains(t, yaml, `GH_AW_SAFE_OUTPUTS_STAGED: "true"`)
				assert.Contains(t, yaml, "tracker_add_comment")
				assert.NotContains(t, yaml, "secrets.EXAMPLE_WRITE_TOKEN")
				assert.NotContains(t, data.SafeOutputs.Env, connectorCredentialEnvPrefix("tracker")+"EXAMPLE_WRITE_TOKEN")
				data.SafeOutputs.Scripts["authored"] = &SafeScriptConfig{Script: "return { success: true };"}
				_, err = c.CompileToYAML(data, filepath.Join(root, "proof.md"))
				require.ErrorContains(t, err, "safe-outputs.scripts")
			}
		})
	}
}

func TestConnectorDryRunRejectsLiveParsedHandlers(t *testing.T) {
	t.Parallel()
	c, root := connectorCompiler(t)
	data, err := c.ParseWorkflowString(connectorWorkflow("    safe-outputs: [add-comment]\n"), filepath.Join(root, "proof.md"))
	require.NoError(t, err)
	c.SetDryRun(true)
	_, err = c.CompileToYAML(data, filepath.Join(root, "proof.md"))
	require.ErrorContains(t, err, "safe-outputs.scripts")
}

func TestConnectorPlanEnvironmentCollision(t *testing.T) {
	t.Parallel()
	compiler, root := connectorCompiler(t)
	_, err := compiler.ParseWorkflowString(connectorWorkflow(
		"    safe-outputs: [add-comment]\nsafe-outputs:\n  env:\n    GH_AW_CONNECTOR_7_TRACKER_PLAN: forged\n",
	), filepath.Join(root, "collision.md"))
	require.ErrorContains(t, err, "GH_AW_CONNECTOR_7_TRACKER_PLAN conflicts with a compiler-owned connector plan")
}

func TestConnectorGeneratedSafeOutputHost(t *testing.T) {
	t.Parallel()
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required to exercise the generated safe-output host")
	}
	for _, mode := range []struct {
		name              string
		compiled, runtime bool
	}{
		{"live", false, false},
		{"compile-staged", true, false},
		{"runtime-staged", false, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			source, err := json.Marshal(connectorSafeOutputScript("PLAN", "add-comment", "PREFIX_", []string{"WRITER"}, mode.compiled, false, nil))
			require.NoError(t, err)
			driver := fmt.Sprintf(`
const assert = require('node:assert/strict');
let call;
const adaptedRequire = name => {
  if (name === 'node:child_process') return {spawnSync: (binary, args, options) => {
    call = {binary, args, options};
    return {status: 0, stdout: '{"ok":true}'};
  }};
  if (name === './safe_output_helpers.cjs') return {isStagedMode: () => %t};
  if (name === './connector_effect_bindings.cjs') return {connectorEffectBindings: () => ({env: {BINDING: 'trusted'}, record: () => {}})};
  if (name === './connector_runtime.cjs') return {decodePlan: encoded => ({encoded})};
  if (name === './connector_content.cjs') return {formatConnectorArguments: (plan, operation, args) => {
    assert.equal(plan.encoded, 'frozen');
    assert.equal(operation, 'add-comment');
    return args;
  }};
  return require(name);
};
const result = new Function('item', 'require', 'process', 'temporaryIdMap', %s)(
  {type: 'connector_effect', issue: 'ISSUE-1', text: 'safe'},
  adaptedRequire,
  {execPath: process.execPath, env: {RUNNER_TEMP: '/trusted', PLAN:'frozen', PREFIX_WRITER: 'test-token', OTHER: 'not-inherited'}},
  new Map()
);
const staged = %t;
assert.deepEqual(result, {ok:true});
assert.equal(call.binary, process.execPath);
assert.deepEqual(call.args, [require('node:path').join('/trusted', 'gh-aw', 'actions', 'connector_runtime.cjs'),'invoke','safe-output','add-comment',staged ? '--stage' : '--allow-writes']);
assert.deepEqual(JSON.parse(call.options.input), {issue:'ISSUE-1',text:'safe'});
assert.deepEqual(call.options.env, staged ? {GH_AW_CONNECTOR_PLAN:'frozen'} : {GH_AW_CONNECTOR_PLAN:'frozen',BINDING:'trusted',GH_AW_CONNECTOR_SECRET_WRITER:'test-token'});
assert.equal(call.options.shell, undefined);
assert.equal(call.options.timeout, 25000);
assert.equal(call.options.maxBuffer, 2097152);
`, mode.runtime, source, mode.compiled || mode.runtime)
			output, err := nodejstest.Command(t, nodejstest.Inline(t, driver)).CombinedOutput()
			require.NoError(t, err, "%s", output)
		})
	}
}

func TestConnectorCompilerDiagnostics(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, selection, message string }{
		{"unknown-option", "    unknow: [get-issue]\n", ""},
		{"unknown-read", "    tools: [missing]\n", "must name exactly one"},
		{"write-in-tools", "    tools: [add-comment]\n", "must name exactly one"},
		{"unknown-write", "    safe-outputs: [missing]\n", "unknown safe-output"},
		{"unknown-context", "    context:\n      missing: {}\n", "unknown context"},
		{"missing-context-input", "    context:\n      issue-details: {}\n", "required connector argument"},
		{"unapproved-context", "    context:\n      issue-details: {issue: OTHER}\n", "outside approved resources"},
		{"unknown-context-input", "    context:\n      issue-details: {issue: ISSUE-1, extra: true}\n", "unknown connector argument"},
		{"mcp-collision", "    tools: [get-issue]\nmcp-servers:\n  tracker:\n    command: echo\n", "conflicts"},
		{"duplicate-read", "    tools: [get-issue, get-issue]\n", ""},
		{"empty-selection", "    tools: []\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, root := connectorCompiler(t)
			_, err := c.ParseWorkflowString(connectorWorkflow(test.selection), filepath.Join(root, "proof.md"))
			require.Error(t, err)
			if test.message != "" {
				assert.ErrorContains(t, err, test.message)
			}
		})
	}
	t.Run("trigger-ingress", func(t *testing.T) {
		c, root := connectorCompiler(t)
		content := strings.Replace(connectorWorkflow("    on: [issue-created]\n"), "on: workflow_dispatch\n", "", 1)
		_, err := c.ParseWorkflowString(content, filepath.Join(root, "proof.md"))
		require.ErrorContains(t, err, "gateway-dispatch")
		require.ErrorContains(t, err, "gateway-dispatch")
	})
}

func TestConnectorCompilesIntoRuntimeBoundaries(t *testing.T) {
	c, root := connectorCompiler(t)
	selections := "    tools: [get-issue]\n    context:\n      issue-details: {issue: ISSUE-1}\n    safe-outputs: [add-comment]\n"
	data, err := c.ParseWorkflowString(connectorWorkflow(selections), filepath.Join(root, "proof.md"))
	require.NoError(t, err)
	output, err := c.CompileToYAML(data, filepath.Join(root, "proof.md"))
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(output), &document))
	jobs, ok := document["jobs"].(map[string]any)
	require.True(t, ok)
	agent, err := json.Marshal(jobs["agent"])
	require.NoError(t, err)
	safe, err := json.Marshal(jobs["safe_outputs"])
	require.NoError(t, err)
	assert.NotContains(t, output, `node "${RUNNER_TEMP}/gh-aw/actions/connector_runtime.cjs" invoke context`)
	assert.NotContains(t, string(agent), "CONNECTOR_CONTEXT_TOKEN")
	assert.Contains(t, string(agent), "CONNECTOR_READ_TOKEN")
	assert.NotContains(t, string(agent), "${{ secrets.CONNECTOR_WRITE_TOKEN }}")
	assert.Contains(t, string(safe), "${{ secrets.CONNECTOR_WRITE_TOKEN }}")
	assert.NotContains(t, string(safe), "${{ secrets.CONNECTOR_CONTEXT_TOKEN }}")
	assert.NotContains(t, output, connectorContextPath)
	assert.Contains(t, output, "untrusted third-party data")
	assert.Contains(t, output, "tracker_add_comment")
	assert.Contains(t, string(agent), "connector_runtime.cjs")
	assert.Contains(t, string(agent), "serve")
	assert.NotContains(t, output, "Checkout trusted connector runtime")
	assert.NotContains(t, output, "Build trusted connector runtime")
	assert.NotContains(t, output, "gh extension install")
	assert.NotContains(t, output, "api.example.com/issues/{issue}")
}

func TestConnectorAgentJobDoesNotFetchContext(t *testing.T) {
	for _, selection := range []struct {
		name, fields string
	}{
		{"context-only", ""},
		{"with-reader", "    tools: [get-issue]\n"},
		{"with-effects", "    safe-outputs: [add-comment]\n"},
		{"combined", "    tools: [get-issue]\n    safe-outputs: [add-comment]\n"},
	} {
		t.Run(selection.name, func(t *testing.T) {
			c, root := connectorCompiler(t)
			path := filepath.Join(root, "proof.md")
			data, err := c.ParseWorkflowString(connectorWorkflow(selection.fields+"    context:\n      issue-details: {issue: ISSUE-1}\n"), path)
			require.NoError(t, err)
			require.NotNil(t, data.Connectors.Resolved["tracker"].Context)
			output, err := c.CompileToYAML(data, path)
			require.NoError(t, err)

			var workflow struct {
				Jobs map[string]struct {
					Steps []struct {
						Name string         `yaml:"name"`
						Run  string         `yaml:"run"`
						Env  map[string]any `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal([]byte(output), &workflow))
			agent, ok := workflow.Jobs["agent"]
			require.True(t, ok)
			require.NotEmpty(t, agent.Steps)
			assert.NotContains(t, output, connectorContextPath)
			assert.NotContains(t, output, "${{ secrets.CONNECTOR_CONTEXT_TOKEN }}")
			for _, step := range agent.Steps {
				assert.NotContains(t, step.Name, "connector context")
				assert.NotContains(t, step.Run, "invoke context")
				assert.NotContains(t, step.Env, "GH_AW_CONNECTOR_INPUTS")
				assert.NotContains(t, step.Env, "GH_AW_CONNECTOR_OPERATION")
			}
		})
	}
}

func TestConnectorLegacyContextInputValidation(t *testing.T) {
	for _, test := range []struct {
		name  string
		value any
	}{
		{"expression", "${{ github.event.issue.title }}"},
		{"unencodable", func() {}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, root := connectorCompiler(t)
			path := filepath.Join(root, "proof.md")
			data, err := c.ParseWorkflowString(connectorWorkflow("    context:\n      issue-details: {issue: ISSUE-1}\n"), path)
			require.NoError(t, err)
			data.Connectors.Resolved["tracker"].ContextArgs["issue-details"]["issue"] = test.value
			_, err = c.CompileToYAML(data, path)
			require.Error(t, err)
			if test.name == "expression" {
				assert.ErrorContains(t, err, "connector context inputs must be literal values")
			} else {
				assert.ErrorContains(t, err, "unsupported type")
			}
		})
	}
}

func TestConnectorFileAndStringCompilationAgree(t *testing.T) {
	c, root := connectorCompiler(t)
	path := filepath.Join(root, "proof.md")
	content := connectorWorkflow("    tools: [get-issue]\n")
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
	fromFile, err := c.ParseWorkflowFile(path)
	require.NoError(t, err)
	fromString, err := c.ParseWorkflowString(content, path)
	require.NoError(t, err)
	assert.Equal(t, fromFile.Connectors.Resolved["tracker"].Plan.Digest, fromString.Connectors.Resolved["tracker"].Plan.Digest)
	require.NotNil(t, fromFile.SourceDocument)
}

func TestConnectorPreSchemaBoundaryPreservesSourceDocumentAndConsumesRawFrontmatter(t *testing.T) {
	c, root := awConnectorCompiler(t)
	c.repoConfig = &RepoConfig{GatewayDispatch: true}
	c.repoConfigLoaded = true
	path := filepath.Join(root, ".github", "workflows", "connector-boundary.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0750))
	content := connectorGatewayWorkflow(t, "on:\n  tracker-issue-created:\ntools:\n  tracker: [get-issue]\n")
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))

	authored, err := aw.Parse(content)
	require.NoError(t, err)

	for _, tc := range []struct {
		name  string
		parse func() (*WorkflowData, error)
	}{
		{name: "file", parse: func() (*WorkflowData, error) { return c.ParseWorkflowFile(path) }},
		{name: "string", parse: func() (*WorkflowData, error) { return c.ParseWorkflowString(content, path) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := tc.parse()
			require.NoError(t, err)

			require.Contains(t, data.Connectors.Resolved, "tracker")
			require.NotNil(t, data.Connectors.Resolved["tracker"].Agent)
			require.Len(t, data.Connectors.WebhookSubscriptions, 1)
			assert.NotContains(t, data.RawFrontmatter, "connectors", "connectors must be consumed during pre-build expansion")
			require.NotNil(t, data.SourceDocument)
			assert.Equal(t, authored.Frontmatter, data.SourceDocument.Frontmatter, "SourceDocument must remain immutable across pre-schema connector preprocessing")
		})
	}
}

func TestConnectorImportAuthorityIsExplicit(t *testing.T) {
	t.Parallel()
	frontmatter := map[string]any{"connectors": map[string]any{"tracker": map[string]any{"definition": "spec.yaml", "connection": "connection.yaml"}}}
	require.NoError(t, parser.ValidateIncludedFileFrontmatterWithSchemaAndLocation(frontmatter, "shared.md"))
	frontmatter["connectors"].(map[string]any)["tracker"].(map[string]any)["tools"] = []any{"get-issue"}
	require.ErrorContains(t, parser.ValidateIncludedFileFrontmatterWithSchemaAndLocation(frontmatter, "shared.md"), "main workflow")
}
