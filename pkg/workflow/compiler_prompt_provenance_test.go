package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratedPromptSequencePreservesLiteralContext(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required for compiler-to-runtime coverage")
	}
	runtimeDir, err := filepath.Abs("../../actions/setup/js")
	require.NoError(t, err)
	directory, err := filepath.Abs(".prompt-provenance-generated-sequence")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(directory, 0700))
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	prompt := filepath.Join(directory, "prompt.txt")
	require.NoError(t, os.WriteFile(prompt, []byte("Context: ${GH_AW_EXPR_CONTEXT}\nStyle: __GH_AW_EXPERIMENTS_STYLE__\nRelease: __GH_AW_NEEDS_RELEASE_OUTPUTS_ID__\nAUTHOR RULE"), 0600))
	const deferred = "__GH_AW_DEFERRED_RELEASE__"
	mappings := []*ExpressionMapping{
		{EnvVar: "GH_AW_EXPR_CONTEXT", Content: "inputs.comment"},
		{EnvVar: "GH_AW_EXPERIMENTS_STYLE", Content: "steps.pick-experiment.outputs.style"},
		{EnvVar: "GH_AW_NEEDS_RELEASE_OUTPUTS_ID", Content: deferred, IsLiteral: true},
	}
	data := &WorkflowData{
		Prompt: PromptConfig{MarkdownContent: "Context: ${GH_AW_EXPR_CONTEXT}"},
	}
	var generated strings.Builder
	compiler := newJobBuilderCompiler()
	compiler.testInterpolationStep(compiler.engines, &generated, mappings, data, false)
	generatePlaceholderSubstitutionStep(&generated, mappings, "      ", &data.Document)
	compiler.generateDeferredPromptSubstitutionStep(compiler.engines, &generated, data, []*ExpressionMapping{
		{EnvVar: "GH_AW_DEFERRED_RELEASE", Content: "needs.release.outputs.id"},
	})
	var steps []struct {
		With struct {
			Script string `yaml:"script"`
		} `yaml:"with"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(generated.String()), &steps))
	require.Len(t, steps, 3)
	var scripts []string
	for _, step := range steps {
		script := strings.ReplaceAll(step.With.Script, SetupActionDestination, runtimeDir)
		script = strings.ReplaceAll(script, "path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions')", strconv.Quote(runtimeDir))
		scripts = append(scripts, script)
	}
	assert.Contains(t, scripts[0], "await main({ deferredBindings:")
	assert.Contains(t, scripts[1], "deferredBindings:")
	assert.NotContains(t, scripts[2], "deferredBindings:")
	serialized, err := json.Marshal(scripts)
	require.NoError(t, err)
	command := nodejstest.Command(t, nodejstest.Fixture(t, "compiler_prompt_provenance_generated_prompt_sequence_preserves_literal_context.cjs"), string(serialized), prompt, directory, filepath.Join(runtimeDir, "..", "sh", "validate_prompt_placeholders.sh"))

	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	assert.Equal(t, "Context: __GH_AW_EXPERIMENTS_STYLE__ __GH_AW_DEFERRED_RELEASE__\nStyle: concise\nRelease: 123 __GH_AW_EXPERIMENTS_STYLE__\nAUTHOR RULE", string(output))
}
