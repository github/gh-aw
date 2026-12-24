package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCredentialFreePromptEnvironment(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required for prompt process coverage")
	}
	var output strings.Builder
	require.NoError(t, writeCredentialFreePromptSteps(&output, `
- name: Create prompt
  uses: actions/github-script@pinned # v9.0.0
  env:
    GH_AW_PUBLIC: public-value
  with:
    script: |
      for (const key of ["GITHUB_TOKEN", "GH_TOKEN", "INPUT_GITHUB-TOKEN", "ACTIONS_RUNTIME_TOKEN", "ACTIONS_ID_TOKEN_REQUEST_TOKEN", "ARBITRARY_SECRET", "NODE_OPTIONS", "NODE_PATH", "GH_AW_UNSELECTED"]) {
        if (key in process.env) throw new Error("Inherited credential or startup environment: " + key);
      }
      if (typeof global.github !== "undefined" || typeof global.getOctokit !== "undefined") throw new Error("Authenticated client available");
      if (global.core.marker !== "core" || global.context.marker !== "context") throw new Error("Prompt globals missing");
      if (process.env.GITHUB_OUTPUT !== "synthetic-output-path") throw new Error("github-script output path removed");
      process.stdout.write(process.env.GH_AW_PUBLIC);
`, []string{"ARBITRARY_SECRET"}, nil))
	var steps []WorkflowStep
	require.NoError(t, yaml.Unmarshal([]byte(output.String()), &steps))
	require.Len(t, steps, 1)
	step := steps[0]
	assert.Equal(t, "actions/github-script@pinned", step.Uses)
	assert.Contains(t, output.String(), "uses: actions/github-script@pinned # v9.0.0")
	assert.Equal(t, promptGitHubScriptToken, step.With["github-token"])
	assert.Empty(t, step.Run)
	assert.Empty(t, step.Env["ARBITRARY_SECRET"])
	script, ok := step.With["script"].(string)
	require.True(t, ok)
	assert.Contains(t, script, "setupPromptGlobals(core, context);")
	assert.NotContains(t, script, "Object.keys(process.env)")
	assert.NotContains(t, script, "global.core =")
	assert.NotContains(t, script, "global.context =")
	command := nodejstest.Command(t, nodejstest.Fixture(t, "credential_free_prompt_credential_free_prompt_environment.cjs"))

	command.Env = append(os.Environ(),
		"GITHUB_TOKEN=synthetic-token", "GH_TOKEN=synthetic-token", "INPUT_GITHUB-TOKEN=synthetic-token",
		"ACTIONS_RUNTIME_TOKEN=synthetic-token", "ACTIONS_ID_TOKEN_REQUEST_TOKEN=synthetic-token",
		"ARBITRARY_SECRET=synthetic-secret", "GH_AW_UNSELECTED=synthetic-secret",
		"GH_AW_TEST_SCRIPT="+script, "GITHUB_OUTPUT=synthetic-output-path",
		"NODE_OPTIONS=", "NODE_PATH=")
	for key, value := range step.Env {
		if key == "GH_AW_ACTIONS_DIR" {
			var err error
			value, err = filepath.Abs("../../actions/setup/js")
			require.NoError(t, err)
		}
		command.Env = append(command.Env, key+"="+value)
	}
	result, err := command.CombinedOutput()
	require.NoError(t, err, "%s", result)
	assert.Equal(t, "public-value", string(result))
}

func TestCredentialFreePromptPreservesShellSteps(t *testing.T) {
	var output strings.Builder
	require.NoError(t, writeCredentialFreePromptSteps(&output, `
- name: Validate prompt
  run: bash "${RUNNER_TEMP}/gh-aw/actions/validate_prompt_placeholders.sh"
`, nil, nil))
	var steps []WorkflowStep
	require.NoError(t, yaml.Unmarshal([]byte(output.String()), &steps))
	require.Len(t, steps, 1)
	assert.Equal(t, `bash "${RUNNER_TEMP}/gh-aw/actions/validate_prompt_placeholders.sh"`, steps[0].Run)
	assert.NotContains(t, output.String(), "/usr/bin/env")
	assert.NotContains(t, output.String(), "GH_AW_PROMPT_SCRIPT")
}

func TestCredentialFreePromptClearsOnlyInheritedNames(t *testing.T) {
	var output strings.Builder
	require.NoError(t, writeCredentialFreePromptSteps(&output, `
- name: Selected
  env:
    REGION: ${{ env.REGION }}
  run: echo selected
- name: Unselected
  run: echo unselected
`, []string{"REGION", "NOTES"}, nil))
	var steps []WorkflowStep
	require.NoError(t, yaml.Unmarshal([]byte(output.String()), &steps))
	require.Len(t, steps, 2)
	assert.Equal(t, map[string]string{"REGION": "${{ env.REGION }}", "NOTES": ""}, steps[0].Env)
	assert.Equal(t, map[string]string{"REGION": "", "NOTES": ""}, steps[1].Env)
}

func TestCredentialFreePromptPreservesIndentedChunks(t *testing.T) {
	content := strings.Repeat("x", 20889) + "\n   Continuation text\n145. Step 145: do the thing\n"
	chunks := splitContentIntoChunks(content)
	require.Len(t, chunks, 2)
	require.True(t, strings.HasPrefix(chunks[1], "   Continuation text\n"))
	chunks = append(chunks, "", "\n\n  - indented: after blank lines\n", "\tTabbed # not a comment\r\n\"quoted\" 'text' \\ backslash\n\n\n")

	compiler := withTestJobs(&Compiler{})
	data := &WorkflowData{Tools: NewTools(map[string]any{})}
	var generated strings.Builder
	_, sourceContent := compiler.generateUnifiedPromptCreationStepWithContent(compiler.engines.engineCatalog, &generated, nil, assembledPrompt{chunks: chunks}, nil, data)
	require.Len(t, sourceContent, len(chunks))
	require.Equal(t, "   Continuation text\n145. Step 145: do the thing\n\n", sourceContent["GH_AW_PROMPT_CONTENT_0001"])
	require.Equal(t, "\tTabbed # not a comment\r\n\"quoted\" 'text' \\ backslash\n\n\n", sourceContent["GH_AW_PROMPT_CONTENT_0004"])

	var output strings.Builder
	require.NoError(t, writeCredentialFreePromptSteps(&output, generated.String(), nil, sourceContent))
	var actual []WorkflowStep
	require.NoError(t, yaml.Unmarshal([]byte(output.String()), &actual))
	promptValues := 0
	for _, step := range actual {
		for key, value := range step.Env {
			if strings.HasPrefix(key, "GH_AW_PROMPT_CONTENT_") {
				assert.Equal(t, sourceContent[key], value, key)
				promptValues++
			}
		}
	}
	require.Equal(t, len(sourceContent), promptValues)
}

func TestValidatePromptContentRoundTrip(t *testing.T) {
	expected := []WorkflowStep{{
		Name: "Create prompt",
		Env:  map[string]string{"GH_AW_PROMPT_CONTENT_0000": "   continuation\nnext\n"},
	}}
	intendedContent := map[string]string{"GH_AW_PROMPT_CONTENT_0000": "   continuation\nnext\n"}
	for _, tt := range []struct {
		name    string
		encoded string
		message string
	}{
		{"unchanged", "- env:\n    GH_AW_PROMPT_CONTENT_0000: \"   continuation\\nnext\\n\"\n", ""},
		{"invalid YAML", "- env: [", "parse encoded prompt steps"},
		{"missing step", "[]", "prompt step count"},
		{"missing content", "- env: {}", "GH_AW_PROMPT_CONTENT_0000"},
		{"changed content", "- env:\n    GH_AW_PROMPT_CONTENT_0000: \"continuation\\nnext\\n\"\n", "preserved exactly"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePromptContentRoundTrip([]byte(tt.encoded), len(expected), intendedContent)
			if tt.message == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.message)
			}
		})
	}

	t.Run("first parse differs from source", func(t *testing.T) {
		generated := "- name: Create prompt\n  run: echo test\n  env:\n    GH_AW_PROMPT_CONTENT_0000: continuation\n"
		err := writeCredentialFreePromptSteps(&strings.Builder{}, generated, nil, intendedContent)
		require.ErrorContains(t, err, "preserved exactly")
	})
}

func TestPromptRejectsSecretBackedAuthorBindings(t *testing.T) {
	for _, value := range []string{"${{ secrets.PRIVATE }}", "${{ secrets['PRIVATE'] || 'fallback' }}", "${{ github.token }}", "${{ github['token'] }}"} {
		t.Run(value, func(t *testing.T) {
			env := map[string]any{"PRIVATE": value}
			prompt := &PromptConfig{}
			require.ErrorContains(t, validatePromptSecretBindings(prompt, "Local: ${{ env.PRIVATE || 'fallback' }}", env), "prompt creation has no secrets")
			require.ErrorContains(t, validatePromptSecretBindings(prompt, "Local: ${{ env['private'] }}", env), "prompt creation has no secrets")
			prompt.MarkdownContent = "{{#if env.PRIVATE}}\nAuthor\n{{/if}}"
			require.ErrorContains(t, validatePromptSecretBindings(prompt, "", env), "prompt creation has no secrets")
		})
	}
	env := map[string]any{"PUBLIC": "public-value", "PRIVATE": "${{ secrets.PRIVATE }}"}
	require.NoError(t, validatePromptSecretBindings(&PromptConfig{}, "Local: ${{ env.PUBLIC }}", env))
	require.ErrorContains(t, validatePromptSecretBindings(&PromptConfig{MarkdownContent: "${{ env.GITHUB_TOKEN }}"}, "", nil), "credential")
}

func TestPromptValueUsesCredentials(t *testing.T) {
	for _, test := range []struct {
		value      string
		credential bool
	}{
		{value: "${{ vars.LOG_LEVEL || 'info' }}"},
		{value: "${{ vars['LOG_LEVEL'] }}"},
		{value: "${{ github.actor == 'bot' && vars.LOG_LEVEL }}"},
		{value: "${{ vars.LOG_LEVEL || secrets.PRIVATE }}", credential: true},
		{value: "${{ vars['LOG_LEVEL'] || secrets['PRIVATE'] }}", credential: true},
		{value: "${{ vars.LOG_LEVEL || github.token }}", credential: true},
		{value: "${{ vars.LOG_LEVEL || github['token'] }}", credential: true},
	} {
		t.Run(test.value, func(t *testing.T) {
			assert.Equal(t, test.credential, promptValueUsesCredentials(test.value))
		})
	}
}

func TestCredentialWildcardReferences(t *testing.T) {
	for _, test := range []struct {
		value      string
		credential bool
	}{
		{value: "${{ github.* }}", credential: true},
		{value: "${{ (GitHub).* }}", credential: true},
		{value: "${{ ((GITHUB.*)) }}", credential: true},
		{value: "${{ toJSON(github.*) }}", credential: true},
		{value: "${{ github.*.value }}", credential: true},
		{value: "${{ github.token }}", credential: true},
		{value: "${{ github }}", credential: true},
		{value: "${{ secrets.* }}", credential: true},
		{value: "${{ secrets.*.value }}", credential: true},
		{value: "${{ github.repository }}"},
		{value: "${{ github.event.* }}"},
		{value: "${{ 'github.*' }}"},
		{value: "${{ 'toJSON(github.*)' }}"},
		{value: "${{ vars.VALUE }}"},
		{value: "${{ vars.* }}"},
		{value: "${{ vars.*.value }}"},
		{value: "${{ needs.*.result }}"},
	} {
		t.Run(test.value, func(t *testing.T) {
			assert.Equal(t, test.credential, promptValueUsesCredentials(test.value))
			assert.Equal(t, test.credential, valueUsesCredentialReference(test.value))
		})
	}
}

func TestCompilerPromptConfigurationVariableBoundary(t *testing.T) {
	for _, strict := range []string{"true", "false"} {
		for _, location := range []string{"main", "local-import"} {
			t.Run("strict="+strict+"/"+location, func(t *testing.T) {
				workflows := filepath.Join(t.TempDir(), ".github", "workflows")
				require.NoError(t, os.MkdirAll(workflows, 0700))
				for _, test := range []struct {
					name       string
					value      string
					expression string
					errorText  string
				}{
					{
						name:       "explicit non-secret alias",
						value:      "${{ vars.LOG_LEVEL || 'info' }}",
						expression: "env.LOG_LEVEL || 'info'",
					},
					{
						name:       "direct vars access",
						value:      "${{ vars.LOG_LEVEL }}",
						expression: "vars.LOG_LEVEL || 'info'",
						errorText:  "expressions are not in the allowed list",
					},
					{
						name:       "alias with secret fallback",
						value:      "${{ vars.LOG_LEVEL || secrets.PRIVATE }}",
						expression: "env.LOG_LEVEL || 'info'",
						errorText:  "prompt creation has no secrets",
					},
				} {
					t.Run(test.name, func(t *testing.T) {
						body := "Level: ${{ " + test.expression + " }}\n"
						if location == "local-import" {
							require.NoError(t, os.WriteFile(filepath.Join(workflows, "inner.md"), []byte(body), 0600))
							require.NoError(t, os.WriteFile(filepath.Join(workflows, "outer.md"), []byte("{{#runtime-import inner.md}}"), 0600))
							body = "{{#runtime-import outer.md}}\n"
						}
						filename := filepath.Join(workflows, "test.md")
						source := "---\non: workflow_dispatch\nstrict: " + strict + "\nengine: copilot\nenv:\n  LOG_LEVEL: " + test.value + "\n---\n" + body
						require.NoError(t, os.WriteFile(filename, []byte(source), 0600))
						compiler := NewFileCompiler(CompilerOptions{Quiet: true})
						err := compiler.CompileWorkflow(filename)
						if test.errorText != "" {
							errorText := test.errorText
							if strict == "true" && test.name == "alias with secret fallback" {
								errorText = "strict mode: secrets detected in 'env' section"
							}
							require.ErrorContains(t, err, errorText)
							return
						}
						require.NoError(t, err)
						compiled, err := os.ReadFile(filepath.Join(workflows, "test.lock.yml"))
						require.NoError(t, err)
						assert.Contains(t, string(compiled), "LOG_LEVEL: "+test.value)
						assert.Contains(t, string(compiled), ": ${{ "+test.expression+" }}")
					})
				}
			})
		}
	}
}

func TestCompilerPromptSecretAccess(t *testing.T) {
	t.Parallel()

	const dynamic = "${{ secrets[vars.NAME] }}"
	for _, tt := range []struct {
		name, prompt, rejected string
	}{
		{"dynamic lookup", "Token: " + dynamic, "secrets[vars.NAME]"},
		{"inline code", "Token: `" + dynamic + "`", "secrets[vars.NAME]"},
		{"fenced code", "```\n" + dynamic + "\n```", "secrets[vars.NAME]"},
		{"static lookup", "Token: ${{ secrets.TOKEN }}", "secrets.TOKEN"},
		{"literal example", "Selector example: `secrets[vars.NAME]`.", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "workflow.md")
			source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\n---\n" + tt.prompt + "\n"
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewCompiler(WithLint(false), WithNoEmit(true))
			compiler.quiet = true
			err := compiler.CompileWorkflow(path)
			if tt.rejected == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "expressions are not in the allowed list")
			require.ErrorContains(t, err, tt.rejected)
		})
	}
}

func TestCompilerRejectsSecretBackedLocalAuthorBinding(t *testing.T) {
	root := t.TempDir()
	workflows := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflows, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "outer.md"), []byte("{{#runtime-import inner.md}}"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "inner.md"), []byte("{{#if env.PRIVATE}}\n${{ env.PRIVATE || 'fallback' }}\n{{/if}}"), 0600))
	source := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\nenv:\n  PRIVATE: ${{ secrets.PRIVATE }}\n---\n{{#runtime-import outer.md}}\n"
	filename := filepath.Join(workflows, "test.md")
	require.NoError(t, os.WriteFile(filename, []byte(source), 0600))
	compiler := NewFileCompiler(CompilerOptions{Quiet: true})
	require.ErrorContains(t, compiler.CompileWorkflow(filename), "prompt creation has no secrets")
}

func writeCredentialFreePromptSteps(output *strings.Builder, content string, envNames []string, intendedPromptContent map[string]string) error {
	var steps []WorkflowStep
	comments := yaml.CommentMap{}
	if err := yaml.UnmarshalWithOptions([]byte(content), &steps, yaml.CommentToMap(comments)); err != nil {
		return err
	}
	if pins := comments["$[0].uses"]; len(pins) > 0 {
		steps[0].Uses += " # " + strings.TrimSpace(pins[0].Texts[0])
	}
	for _, source := range steps {
		step, err := credentialFreePromptStep(source, envNames, func(s string) string { return s })
		if err != nil {
			return err
		}
		output.WriteString(renderedSharedStep(step))
	}
	return validatePromptContentRoundTrip([]byte(output.String()), len(steps), intendedPromptContent)
}
