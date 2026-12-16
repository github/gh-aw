//go:build !integration

package workflow

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestNotionConnectorBundledNodeRuntime(t *testing.T) {
	_, err := nodejs.Executable()
	require.NoError(t, err, "Node.js is required to verify the bundled connector runtime")
	read, write := notionFrozenPlans(t)
	readEncoded, err := read.Encode()
	require.NoError(t, err)
	writeEncoded, err := write.Encode()
	require.NoError(t, err)
	input, err := json.Marshal(map[string]any{
		"read": readEncoded, "write": writeEncoded,
		"page": json.RawMessage(notionResponseFixture(t, "page")), "comment": json.RawMessage(notionResponseFixture(t, "comment")),
	})
	require.NoError(t, err)
	runtime, err := filepath.Abs("../../actions/setup/js/connector_runtime.cjs")
	require.NoError(t, err)
	command := nodejstest.Command(t, "testdata/notion/runtime.cjs", runtime)
	command.Stdin = bytes.NewReader(input)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)
	require.Contains(t, string(output), "passed bundled Node wire, MCP, staging and rejection checks")
}

func TestNotionConnectorGeneratedScriptSyntax(t *testing.T) {
	_, err := nodejs.Executable()
	require.NoError(t, err)
	source := strings.Replace(notionConsumerExample(t), "  staged: true\n", "", 1)
	compiler, data, path, err := parseNotionConsumer(t, source)
	require.NoError(t, err)
	output, err := compiler.CompileToYAML(data, path)
	require.NoError(t, err)
	var document struct {
		Jobs map[string]struct {
			Steps []struct {
				Name, Run string
			}
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte(output), &document))
	found := false
	for _, step := range document.Jobs["safe_outputs"].Steps {
		if step.Name != "Configure Safe Output Scripts" {
			continue
		}
		found = true
		first, rest, ok := strings.Cut(step.Run, "\n")
		require.True(t, ok)
		require.Contains(t, first, "safe_output_script_notion_add_comment.cjs")
		_, delimiter, ok := strings.Cut(first, "<< '")
		require.True(t, ok)
		code, _, ok := strings.Cut(rest, "\n"+strings.TrimSuffix(delimiter, "'")+"\n")
		require.True(t, ok)
		scriptPath := nodejstest.Script(t, "safe_output_script_notion_add_comment.cjs", code)
		command := nodejstest.Program(t, nodejs.Program{File: scriptPath, CheckOnly: true})
		result, err := command.CombinedOutput()
		require.NoError(t, err, "%s", result)
	}
	require.True(t, found, "the actual compiled wrapper must be syntax-checked")
}
