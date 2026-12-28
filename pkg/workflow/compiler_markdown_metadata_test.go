package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
)

type activationMetadataDocument struct {
	Jobs map[string]struct {
		Env   map[string]string `yaml:"env"`
		Steps []struct {
			ID  string            `yaml:"id"`
			Env map[string]string `yaml:"env"`
			Run string            `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func compileActivationMetadataWorkflow(t *testing.T, content string) (string, []string, map[string]string) {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "workflows"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "agents"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "agents", "repo.agent.md"), []byte("---\nmodel: repo-model\ntools: [Edit]\n---\nBody"), 0o600))
	source := filepath.Join(root, ".github", "workflows", "workflow.md")
	require.NoError(t, os.WriteFile(source, []byte(content), 0o600))
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowFile(source)
	require.NoError(t, err)

	run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, source))
	generated, err := run.compileToYAML(data)
	require.NoError(t, err)
	var document activationMetadataDocument
	require.NoError(t, yaml.Unmarshal([]byte(generated), &document))
	activation := document.Jobs["activation"]
	require.NotContains(t, activation.Env, "GH_AW_INFO_MARKDOWN_METADATA", "only the run info step reads the catalog")
	for _, step := range activation.Steps {
		if step.ID == "generate_aw_info" {
			return generated, run.compileState.compiledPromptMarkdown, step.Env
		}
	}
	require.FailNow(t, "generate_aw_info step missing")
	return "", nil, nil
}

func executeActivationMetadataChunks(t *testing.T, generated, runnerTemp string) []byte {
	t.Helper()
	var document activationMetadataDocument
	require.NoError(t, yaml.Unmarshal([]byte(generated), &document))
	chunks := 0
	for _, step := range document.Jobs["activation"].Steps {
		if !strings.HasPrefix(step.Run, "printf '%s' '") {
			break
		}
		require.NotContains(t, step.Run, "${{")
		require.Less(t, len(step.Run), 21000)
		command := exec.Command("bash", "-e", "-c", step.Run)
		command.Env = append(os.Environ(), "RUNNER_TEMP="+runnerTemp)
		output, err := command.CombinedOutput()
		require.NoError(t, err, "%s", output)
		chunks++
	}
	require.Greater(t, chunks, 1)
	payload, err := os.ReadFile(filepath.Join(runnerTemp, "gh-aw-markdown-metadata.json"))
	require.NoError(t, err)
	return payload
}

func TestCompilerEmbedsActivationMarkdownMetadata(t *testing.T) {
	content := "---\non:\n  workflow_call:\nstrict: false\ninlined-imports: true\nengine: copilot\n---\n# Work\n\n" +
		"## agent: reader\n---\nmodel: ${{ inputs.model }}\ntools: [Read, \"it's-café\"]\n---\nRead files.\n## end agent: reader\n\n" +
		"## agent: writer\n---\ndescription: Writes files\n---\nWrite files.\n"
	generated, compiledPrompts, env := compileActivationMetadataWorkflow(t, content)
	embedded := env["GH_AW_INFO_MARKDOWN_METADATA"]
	require.NotEmpty(t, embedded)
	require.NotContains(t, embedded, "${{", "the embedded env value must not contain a live expression")
	require.Contains(t, embedded, `\u0024{{ inputs.model }}`, "authored expressions must stay inert")
	require.Contains(t, embedded, `it\u0027s-caf\u00e9`)
	var catalog lockmanifest.MarkdownMetadata
	require.NoError(t, json.Unmarshal([]byte(embedded), &catalog))
	require.Equal(t, 2, catalog.Version)
	require.NotEmpty(t, catalog.Records)
	var models []string
	for _, record := range catalog.Records {
		require.Empty(t, record.References, "embedded records must be self-contained")
		require.NotContains(t, []string{"{}", "null"}, string(record.Value), "empty records are implied by absence")
		require.NotContains(t, string(record.Value), "repo-model", "repository agents are recovered from the checkout")
		var value struct{ Model string }
		require.NoError(t, json.Unmarshal(record.Value, &value))
		models = append(models, value.Model)
	}
	require.Contains(t, models, "${{ inputs.model }}")
	var digests []string
	for _, prompt := range compiledPrompts {
		for _, block := range parser.ExtractMarkdownMetadataBlocks(prompt) {
			if strings.Contains(block.Source, "Writes files") {
				continue
			}
			digest := sha256.Sum256([]byte(block.Source))
			digests = append(digests, hex.EncodeToString(digest[:]))
		}
	}
	require.NotEmpty(t, digests, "expected post-substitution prompt blocks")
	for _, digest := range digests {
		require.Contains(t, embedded, digest, "include post-substitution prompt metadata")
	}
	require.NotContains(t, generated, "model: ${{ inputs.model }}")
}

func TestCompilerOmitsEmptyActivationMarkdownMetadata(t *testing.T) {
	generated, _, _ := compileActivationMetadataWorkflow(t, "---\non: workflow_dispatch\nstrict: false\nengine: copilot\n---\n# Work\n\n## agent: writer\n---\ndescription: Writes files\n---\nWrite files.\n")
	require.NotContains(t, generated, "GH_AW_INFO_MARKDOWN_METADATA")
	require.NotContains(t, generated, "activation metadata chunk")
}

func TestCompilerEmbedsOnlyPiInlineSkillDescriptions(t *testing.T) {
	for _, engine := range []string{"pi", "copilot"} {
		t.Run(engine, func(t *testing.T) {
			frontmatter := "description: >-\n  Reviews code.\n  Reports findings.\nname: not-the-marker\ndisable-model-invocation: true"
			_, _, env := compileActivationMetadataWorkflow(t, fmt.Sprintf("---\non: workflow_dispatch\nstrict: false\nengine: %s\n---\n# Work\n\n## skill: `review`\n---\n%s\n---\nSkill body.\n\n## skill: `blank`\n---\ndescription: '  '\n---\nUses the fallback.\n", engine, frontmatter))
			embedded := env["GH_AW_INFO_MARKDOWN_METADATA"]
			if engine == "copilot" {
				require.Empty(t, embedded)
				return
			}
			var catalog lockmanifest.MarkdownMetadata
			require.NoError(t, json.Unmarshal([]byte(embedded), &catalog))
			require.Len(t, catalog.Records, 1)
			digest := sha256.Sum256([]byte("inline-skill\x00" + frontmatter))
			require.Equal(t, hex.EncodeToString(digest[:]), catalog.Records[0].SHA256)
			require.JSONEq(t, `{"skill_description":"Reviews code. Reports findings."}`, string(catalog.Records[0].Value))
		})
	}
}

func TestCompilerEmbedsPiRuntimeImportSkillDescription(t *testing.T) {
	workspace := t.TempDir()
	workflows := filepath.Join(workspace, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflows, 0o700))
	const description = "description: Reviews a runtime import."
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "fragment.md"), []byte("## skill: `review`\n---\n"+description+"\n---\nReview.\n"), 0o600))
	compiler := newJobBuilderCompiler()
	compiler.settings.markdownPath = filepath.Join(workflows, "workflow.md")
	_, catalog := compiler.collectMarkdownMetadataCatalogs(&WorkflowData{
		Engine:   &EngineConfig{ID: "pi"},
		Document: WorkflowDocument{RawMarkdown: "{{#runtime-import fragment.md}}\n"},
	})
	require.Len(t, catalog.Records, 1)
	require.JSONEq(t, `{"skill_description":"Reviews a runtime import."}`, string(catalog.Records[0].Value))
}

func TestCompilerEmbedsLargeActivationMarkdownMetadata(t *testing.T) {
	var content strings.Builder
	content.WriteString(`---
on: workflow_dispatch
strict: false
engine: copilot
jobs:
  activation:
    steps:
      - name: Write activation metadata chunk 1
        run: echo authored
---
# Work

`)
	for i := range 200 {
		fmt.Fprintf(&content, "## agent: reader-%d\n---\nmodel: model-%d-%s\ntools: [Read]\n---\nRead files.\n## end agent: reader-%d\n\n", i, i, strings.Repeat("é", 300), i)
	}
	generated, _, env := compileActivationMetadataWorkflow(t, content.String())
	require.Contains(t, generated, "echo authored")
	require.Contains(t, generated, "      - name: Write activation metadata chunk 1\n        shell: bash\n        run: |\n          printf ")
	require.NoError(t, validateExpressionSizes(generated))
	require.NotContains(t, env, "GH_AW_INFO_MARKDOWN_METADATA")
	require.Equal(t, "${{ runner.temp }}/gh-aw-markdown-metadata.json", env["GH_AW_INFO_MARKDOWN_METADATA_FILE"])
	payload := executeActivationMetadataChunks(t, generated, t.TempDir())
	payloadSize := len(payload)
	require.Greater(t, payloadSize, 128*1024)
	var catalog lockmanifest.MarkdownMetadata
	require.NoError(t, json.Unmarshal(payload, &catalog))
	require.Len(t, catalog.Records, 200)
	var value struct{ Model string }
	require.NoError(t, json.Unmarshal(catalog.Records[0].Value, &value))
	require.Contains(t, value.Model, strings.Repeat("é", 300))
}

func TestInertJSON(t *testing.T) {
	input, err := json.Marshal(map[string]string{"a": "${{ x }}'é😀<\x7f"})
	require.NoError(t, err)
	encoded := inertJSON(input)
	require.Equal(t, `{"a":"\u0024{{ x }}\u0027\u00e9\ud83d\ude00\u003c\u007f"}`, encoded) //nolint:testifylint // Exact escapes keep Actions and shell expressions inert.
	var want, got any
	require.NoError(t, json.Unmarshal(input, &want))
	require.NoError(t, json.Unmarshal([]byte(encoded), &got))
	require.Equal(t, want, got)
}

func TestCompilerActivationMarkdownMetadataQuoting(t *testing.T) {
	const attack = `'; touch "$RUNNER_TEMP/metadata-escaped"; # ${{ inputs.model }}`
	workflow := func(model string) string {
		return fmt.Sprintf("---\non:\n  workflow_call\nstrict: false\nengine: copilot\n---\n# Work\n\n## agent: reader\n---\nmodel: %q\ntools: [Read]\n---\nRead files.\n## end agent: reader\n", model)
	}

	t.Run("environment", func(t *testing.T) {
		_, _, env := compileActivationMetadataWorkflow(t, workflow(attack))
		embedded := env["GH_AW_INFO_MARKDOWN_METADATA"]
		require.NotEmpty(t, embedded)
		require.NotContains(t, embedded, "'")
		require.NotContains(t, embedded, "${{")
		var catalog lockmanifest.MarkdownMetadata
		require.NoError(t, json.Unmarshal([]byte(embedded), &catalog))
		var value struct{ Model string }
		require.NoError(t, json.Unmarshal(catalog.Records[0].Value, &value))
		require.Equal(t, attack, value.Model)
	})

	t.Run("chunked printf", func(t *testing.T) {
		model := attack + strings.Repeat("x", activationMetadataChunkSize)
		generated, _, env := compileActivationMetadataWorkflow(t, workflow(model))
		require.NotContains(t, env, "GH_AW_INFO_MARKDOWN_METADATA")

		runnerTemp := t.TempDir()
		payload := executeActivationMetadataChunks(t, generated, runnerTemp)
		_, err := os.Stat(filepath.Join(runnerTemp, "metadata-escaped"))
		require.ErrorIs(t, err, os.ErrNotExist)

		var catalog lockmanifest.MarkdownMetadata
		require.NoError(t, json.Unmarshal(payload, &catalog))
		var value struct{ Model string }
		require.NoError(t, json.Unmarshal(catalog.Records[0].Value, &value))
		require.Equal(t, model, value.Model)
	})
}

func TestActivationPreStepsPrecedeOTLPMasks(t *testing.T) {
	data := &WorkflowData{DisplayName: "Test", Prompt: PromptConfig{MarkdownContent: "# Work"}}
	data.Env.YAML = "env:\n  OTEL_EXPORTER_OTLP_HEADERS: ${{ secrets.OTLP_HEADERS }}\n"
	job, _, err := newJobBuilderCompiler().buildActivationJob(data, false, "", "test.lock.yml")
	require.NoError(t, err)
	pre := testStepList([]string{"      - run: echo authored\n"})
	require.NoError(t, job.steps.Fill(job.Name, builtinPreStepsSlot, pre))
	steps := strings.Join(job.stepFragments(), "")
	preAt := strings.Index(steps, "echo authored")
	require.GreaterOrEqual(t, preAt, 0)
	require.Greater(t, strings.Index(steps, "Mask OTLP telemetry headers"), preAt)
}

func TestActivationMetadataUsesCompilerSlotAfterPreSteps(t *testing.T) {
	compiler := newJobBuilderCompiler()
	info := actions.RunStep{StepOptions: actions.StepOptions{ID: "generate_aw_info", Name: "Run info"}, Run: "echo info"}
	info.SetEnv("ENGINE", actions.Literal("copilot"))
	job := &Job{Name: "activation", steps: testStepList([]string{"      - name: Setup\n        id: setup\n        run: echo setup\n"}, jobsteps.Slot{Name: builtinPreStepsSlot, Before: 1}, jobsteps.Slot{Name: activationRunInfoSlot, Before: 1})}
	job.steps.Append(jobsteps.Generated(info, nil))
	job.steps = job.loweredTestSteps()
	require.NoError(t, compiler.jobManager.AddJob(job))
	const authored = "      - name: Lookalike\n        id: generate_aw_info\n        env:\n          USER: \"authored\"\n        run: echo authored\n"
	require.NoError(t, job.steps.Fill(job.Name, builtinPreStepsSlot, testStepList([]string{authored})))
	catalog := &lockmanifest.MarkdownMetadata{Version: 2, Records: []lockmanifest.MarkdownMetadataRecord{{Value: json.RawMessage(`{"model":"small"}`)}}}
	require.NoError(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog))
	require.Equal(t, authored, job.stepFragments()[1])
	require.Contains(t, job.stepFragments()[2], "          GH_AW_INFO_MARKDOWN_METADATA: ")
}

func TestActivationMetadataChunkPreservesUsesText(t *testing.T) {
	compiler := newJobBuilderCompiler()
	job, _, err := compiler.buildActivationJob(&WorkflowData{DisplayName: "Test", Prompt: PromptConfig{MarkdownContent: "# Work"}}, false, "", "test.lock.yml")
	require.NoError(t, err)
	require.NoError(t, compiler.jobManager.AddJob(job))
	value := json.RawMessage(`{"description":"See # example uses: ","model":"` + strings.Repeat("x", activationMetadataChunkSize) + `"}`)
	catalog := &lockmanifest.MarkdownMetadata{Version: 2, Records: []lockmanifest.MarkdownMetadataRecord{{Value: value}}}
	require.NoError(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog))
	var runInfo string
	for _, fragment := range job.stepFragments() {
		if strings.Contains(fragment, "id: generate_aw_info\n") {
			runInfo = fragment
			break
		}
	}
	require.Contains(t, runInfo, "GH_AW_INFO_MARKDOWN_METADATA_FILE")
	require.Contains(t, runInfo, "GH_AW_INFO_ENGINE_ID", "augmentation must see run info as a single step")
	payload := executeActivationMetadataChunks(t, "jobs:\n  activation:\n    steps:\n"+strings.Join(job.stepFragments(), ""), t.TempDir())
	expected, err := json.Marshal(catalog)
	require.NoError(t, err)
	require.Equal(t, expected, payload)
}

func TestCompilerActivationMarkdownMetadataErrors(t *testing.T) {
	compiler := newJobBuilderCompiler()
	catalog := &lockmanifest.MarkdownMetadata{Version: 2, Records: []lockmanifest.MarkdownMetadataRecord{}}
	require.NoError(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog), "an empty catalog embeds nothing")
	catalog.Records = append(catalog.Records, lockmanifest.MarkdownMetadataRecord{SHA256: strings.Repeat("a", 64), Kind: "artifact", Value: json.RawMessage(`{"model":"small"}`)})
	require.ErrorContains(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog), "activation job missing")
	require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "activation"}))
	require.ErrorContains(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog), "run info step missing")
	catalog.Records[0].Value = json.RawMessage(`{"model":"` + strings.Repeat("x", maxActivationMetadataBytes) + `"}`)
	require.ErrorContains(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog), "4194304-byte limit")
	catalog.Records[0].Value = json.RawMessage(`{"model":"` + strings.Repeat("$", maxActivationMetadataBytes/2) + `"}`)
	require.ErrorContains(t, compiler.jobManager.embedActivationMarkdownMetadata(catalog), "4194304-byte limit", "the limit applies to the escaped payload the runtime reads")
}

func TestCompilerMarkdownMetadataStaysWithPreparedDocument(t *testing.T) {
	root := t.TempDir()
	agents := filepath.Join(root, ".github", "agents")
	require.NoError(t, os.MkdirAll(agents, 0o755))
	file := filepath.Join(agents, "reviewer.md")
	require.NoError(t, os.WriteFile(file, []byte("---\nmodel: original\n---\nReview.\n"), 0o600))
	compiler := NewCompiler()
	path := filepath.Join(root, "workflow.md")
	data, err := compiler.ParseWorkflowString("---\non: workflow_dispatch\nstrict: false\nengine: copilot\n---\nReview.\n", path)
	require.NoError(t, err)
	run := compiler.testBuild(t, data, compiler.inputsFor(compiler.split, path))
	doc, err := run.prepareWorkflowYAML(data, jobInputs{engineBinding: run.engines, markdownPath: path})
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(file, []byte("---\nmodel: replacement\n---\nReview.\n"), 0o600))
	require.NoError(t, doc.prependHeader())
	require.Contains(t, doc.content, `"model":"original"`)
	require.NotContains(t, doc.content, "replacement")
	require.NotContains(t, doc.content, "GH_AW_INFO_MARKDOWN_METADATA")
}

func TestCompilerMarkdownMetadataWithoutActivation(t *testing.T) {
	compiler := newJobBuilderCompiler()
	compiler.settings.markdownPath = filepath.Join(t.TempDir(), "workflow.md")
	const agent = "## agent: reader\n---\nmodel: small\n---\nRead.\n"
	_, workflow := compiler.collectMarkdownMetadataCatalogs(&WorkflowData{
		Document: WorkflowDocument{RawMarkdown: agent},
		Prompt:   PromptConfig{ImportedMarkdown: agent},
	})
	require.Len(t, workflow.Records, 1)
	require.ErrorContains(t, compiler.jobManager.embedActivationMarkdownMetadata(workflow), "activation job missing")

	data := &WorkflowData{}
	full, workflow := compiler.collectMarkdownMetadataCatalogs(data)
	require.NoError(t, compiler.jobManager.embedActivationMarkdownMetadata(workflow))
	var header strings.Builder
	require.NoError(t, compiler.generateManifestHeader(&header, data, headerInventory{markdown: *full}))
	require.Contains(t, header.String(), `"agent_metadata":{}`)
}

func TestCompilerMarkdownMetadataReusesCatalogWithoutMutation(t *testing.T) {
	record := lockmanifest.MarkdownMetadataRecord{
		SHA256: strings.Repeat("a", 64),
		Kind:   "artifact",
		Value:  json.RawMessage(`{"model":"small"}`),
	}
	catalog := lockmanifest.MarkdownMetadata{Version: 2, Records: []lockmanifest.MarkdownMetadataRecord{record}}
	data := &WorkflowData{}
	compiler := NewCompiler()
	var header strings.Builder
	header.WriteString("# gh-aw-metadata: {\"agent_model\":\"small\"}\n")
	require.NoError(t, compiler.standaloneSteps().generateManifestHeader(&header, data, headerInventory{markdown: catalog}))
	require.Contains(t, header.String(), `"metadata_refs"`)
	require.Equal(t, []lockmanifest.MarkdownMetadataRecord{record}, catalog.Records, "manifest references must not leak into activation metadata")
}

func TestCompilerMarkdownMetadataManifest(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "agents"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github", "skills", "reader"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "guidance", "reader"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "agents", "reader.agent.md"), []byte("---\r\nmodel: small\r\ndescription: >-\r\n  Reads files\r\n---\r\nBody"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "skills", "reader", "SKILL.md"), []byte("---\ndescription: Reads skill files\n---\nBody"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".github", "agents", "import.txt"), []byte("---\n{description: Imported text, tools: [Read]}\n---\nBody"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "guidance", "reader", "SKILL.md"), []byte("---\ndescription: Custom directory\n---\nBody"), 0o644))
	c := withTestJobs(&Compiler{resolver: resolver{operation: operation{fileContext: fileContext{markdownPath: filepath.Join(root, ".github", "workflows", "main.md")}}}})
	c.compileState.compiledPromptMarkdown = []string{"## skill: `dynamic`\n---\ndescription: __GH_AW_EXPR_TEST__\n---\nBody"}
	data := &WorkflowData{
		Document: WorkflowDocument{RawMarkdown: "## agent: `inline`\n---\nmodel: large\ntools: [Read]\n---\nBody"},
		Prompt:   PromptConfig{MainWorkflowMarkdown: "{{#runtime-import .github/agents/import.txt}}"},
		Skills:   skills.Config{References: []skills.Reference{{Skill: "guidance"}}},
	}

	manifest, workflow := c.collectMarkdownMetadataCatalogs(data)
	require.Len(t, workflow.Records, 2, "inline and imported agents belong to activation")
	require.Len(t, manifest.Records, 3, "the lock also includes the repository agent")
	require.Equal(t, 2, manifest.Version)
	values := map[string]any{}
	for _, record := range manifest.Records {
		require.Empty(t, record.Error)
		var value any
		require.NoError(t, json.Unmarshal(record.Value, &value))
		values[record.SHA256] = value
	}
	hash := func(source string) string {
		value := sha256.Sum256([]byte(source))
		return hex.EncodeToString(value[:])
	}
	require.Equal(t, map[string]any{"model": "small"}, values[hash("model: small\ndescription: >-\n  Reads files")])
	require.NotContains(t, values, hash("description: Reads skill files"))
	require.Equal(t, map[string]any{"model": "large", "tools": []any{"Read"}}, values[hash("model: large\ntools: [Read]")])
	require.NotContains(t, values, hash("description: __GH_AW_EXPR_TEST__"))
	require.Equal(t, map[string]any{"tools": []any{"Read"}}, values[hash("{description: Imported text, tools: [Read]}")])
	require.NotContains(t, values, hash("description: Custom directory"))
}

func TestRepositoryArtifactMetadataGitIgnore(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "agents")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	write := func(name, model string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("---\nmodel: "+model+"\n---\nBody\n"), 0o600))
	}
	write("ignored agent.md", "ignored")
	write("untracked\nagent.md", "untracked")
	write("tracked.md", "tracked")

	scan := func() string {
		t.Helper()
		var found strings.Builder
		scanRepositoryArtifactMetadata(context.Background(), new(workflowReadRecorder), root, func(content, kind string) {
			require.Equal(t, "artifact", kind)
			found.WriteString(content)
		})
		return found.String()
	}
	require.Contains(t, scan(), "model: ignored", "non-Git directories retain existing behavior")

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	git("init", "-q")
	git("add", ".github/agents/tracked.md")
	require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".github/agents/ignored agent.md\n.github/agents/tracked.md\n"), 0o600))
	found := scan()
	require.NotContains(t, found, "model: ignored")
	require.Contains(t, found, "model: untracked")
	require.Contains(t, found, "model: tracked")
}

func TestIgnoredArtifactPathsHonorsCancellation(t *testing.T) {
	root := t.TempDir()
	agents := filepath.Join(root, ".github", "agents")
	require.NoError(t, os.MkdirAll(agents, 0o755))
	agent := filepath.Join(agents, "ignored.md")
	require.NoError(t, os.WriteFile(agent, []byte("---\nmodel: small\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte(".github/agents/ignored.md\n"), 0o600))
	command := exec.Command("git", "-C", root, "init", "-q")
	output, err := command.CombinedOutput()
	require.NoError(t, err, "%s", output)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Empty(t, ignoredArtifactPaths(ctx, root, []string{agent}))
}

func TestCompileIgnoresRestoredInlineAgent(t *testing.T) {
	root := t.TempDir()
	workflows := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(filepath.Join(workflows, "shared"), 0o755))
	git := exec.Command("git", "-C", root, "init", "-q")
	output, err := git.CombinedOutput()
	require.NoError(t, err, "%s", output)
	agent := "---\nname: reviewer\ndescription: Reviews a change.\nmodel: small\n---\nReview the change.\n"
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "shared", "reviewer.md"), []byte("---\ndescription: Reviewer\n---\n\n## agent: `reviewer`\n\n"+agent), 0o600))
	sources := map[string]string{
		"plain":      "---\non: workflow_dispatch\nstrict: false\nengine: copilot\n---\nSummarize the repository.\n",
		"with-agent": "---\non: workflow_dispatch\nstrict: false\nengine: copilot\nimports:\n  - shared/reviewer.md\n---\nAsk the reviewer to review.\n",
	}
	compile := func(name string) string {
		t.Helper()
		source := filepath.Join(workflows, name+".md")
		compiler := NewCompiler()
		data, err := compiler.ParseWorkflowFile(source)
		require.NoError(t, err)
		result, _, _, err := compiler.generateYAML(data, source)
		require.NoError(t, err)
		return result
	}
	before := make(map[string]string)
	for name, content := range sources {
		require.NoError(t, os.WriteFile(filepath.Join(workflows, name+".md"), []byte(content), 0o600))
		before[name] = compile(name)
	}
	require.Contains(t, before["plain"], `"agent_metadata":{}`)
	require.Contains(t, before["with-agent"], `"agent_metadata":{`)
	require.Contains(t, before["with-agent"], `"model":"small"`)
	agentDir := filepath.Join(root, ".github", "agents")
	require.NoError(t, os.MkdirAll(agentDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(agentDir, "reviewer.agent.md"), []byte(agent), 0o600))
	require.NotEqual(t, before["plain"], compile("plain"), "an unignored agent must still appear in the lock")
	require.NoError(t, os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte("/.github/agents/reviewer.agent.md\n"), 0o600))
	for name := range sources {
		require.Equal(t, before[name], compile(name), "restored inline agent must not change the compiled lock")
	}
}

func TestCompilerMarkdownMetadataDelimiterForms(t *testing.T) {
	for _, fence := range []string{"\uFEFF---", "  ---\t", "\uFEFF \t--- "} {
		t.Run(fence, func(t *testing.T) {
			records := map[string]lockmanifest.MarkdownMetadataRecord{}
			scanMarkdownMetadata(records, fence+"\r\nmodel: small\r\ntools: [Read]\r\n \t--- \r\nBody", "artifact", false)
			require.Len(t, records, 1)
			for _, record := range records {
				require.Empty(t, record.Error)
				require.JSONEq(t, `{"model":"small","tools":["Read"]}`, string(record.Value))
			}
		})
	}
	records := map[string]lockmanifest.MarkdownMetadataRecord{}
	scanMarkdownMetadata(records, "---\n---\nBody\n---\nmodel: forged\n---", "artifact", false)
	require.Len(t, records, 1)
	for _, record := range records {
		require.JSONEq(t, `{}`, string(record.Value))
	}
	records = map[string]lockmanifest.MarkdownMetadataRecord{}
	scanMarkdownMetadata(records, "## agent: reader\n---\nmodel: small", "workflow", false)
	require.Len(t, records, 1)
	for _, record := range records {
		require.Equal(t, "artifact", record.Kind)
		require.Equal(t, "unterminated frontmatter", record.Error)
	}
}

func TestCompilerMarkdownMetadataAcrossPromptChunks(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".github"), 0o755))
	c := newJobBuilderCompiler()
	c.settings.markdownPath = filepath.Join(root, ".github", "workflows", "main.md")
	data := &WorkflowData{
		DisplayName: "metadata",
		WorkflowID:  "metadata",
		Prompt: PromptConfig{
			InlinedImports:       true,
			MainWorkflowMarkdown: "## agent: `reader`\n---\ndescription: |-\n" + strings.Repeat("  Read repository files carefully.\n", 800) + "  ${{ github.event.issue.body }}\nmodel: small\ntools: [Read]\n---\nBody\n## end agent: `reader`",
		},
	}
	var output strings.Builder
	_, err := c.testPrompt(c.builderInputs(), &output, data, false, nil)
	require.NoError(t, err)
	require.Len(t, c.compileState.compiledPromptMarkdown, 1)
	require.Greater(t, len(c.compileState.compiledPromptMarkdown[0]), 21000)
	blocks := parser.ExtractMarkdownMetadataBlocks(c.compileState.compiledPromptMarkdown[0])
	require.Len(t, blocks, 1)
	require.Contains(t, blocks[0].Source, "__GH_AW_")
	digest := sha256.Sum256([]byte(blocks[0].Source))
	found := false
	full, _ := c.collectMarkdownMetadataCatalogs(data)
	for _, record := range full.Records {
		var value map[string]any
		if record.Kind != "artifact" || json.Unmarshal(record.Value, &value) != nil || value["model"] != "small" {
			continue
		}
		if record.SHA256 == hex.EncodeToString(digest[:]) {
			require.Empty(t, record.Error)
			require.Equal(t, []any{"Read"}, value["tools"])
			require.NotContains(t, value, "description")
			found = true
		}
	}
	require.True(t, found, "rewritten metadata must remain complete across prompt chunk boundaries")
}

func TestCompilerMarkdownMetadataScopesWorkflowConfiguration(t *testing.T) {
	root := t.TempDir()
	workflows := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(workflows, 0o755))
	body := "## agent: `reader`\n---\ndescription: Reads files\nmodel: small\n---\nBody\n## end agent: `reader`\n"
	frontmatter := "engine:\n  id: copilot\n  model: primary\nsteps:\n  - run: " + strings.Repeat("irrelevant ", 3000)
	raw := "---\n" + frontmatter + "\n---\n" + body
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "main.md"), []byte(raw), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(workflows, "unrelated.md"), []byte("---\nmodel: unrelated\n---\n"+strings.ReplaceAll(body, "small", "unrelated")), 0o644))
	imported := "---\nmodels:\n  local: [openai/model]\nsteps:\n  - run: " + strings.Repeat("irrelevant ", 3000) + "\n---\n"
	c := withTestJobs(&Compiler{resolver: resolver{operation: operation{fileContext: fileContext{markdownPath: filepath.Join(workflows, "main.md")}}}})
	c.compileState.compiledPromptMarkdown = []string{"{{#runtime-import .github/workflows/main.md}}"}
	data := &WorkflowData{
		Document: WorkflowDocument{
			FrontmatterYAML:           frontmatter,
			RawMarkdown:               body,
			ImportedMetadataDocuments: map[string]string{filepath.Join(root, ".github", "aw", "nested", "models.md"): imported},
		},
		Prompt: PromptConfig{MainWorkflowMarkdown: body},
	}
	result, _ := c.collectMarkdownMetadataCatalogs(data)
	require.Len(t, result.Records, 1)
	artifacts := 0
	for _, record := range result.Records {
		require.Empty(t, record.Error)
		require.NotContains(t, string(record.Value), "irrelevant")
		require.NotContains(t, string(record.Value), "unrelated")
		if record.Kind == "artifact" {
			artifacts++
			require.JSONEq(t, `{"model":"small"}`, string(record.Value))
		}
	}
	require.Equal(t, 1, artifacts, "workflow frontmatter and unrelated workflows must not become artifact records")
}

func TestCompilerMarkdownMetadataRepresentativeWorkflowScope(t *testing.T) {
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	file := filepath.Join(root, ".github", "workflows", "code-simplifier.md")
	c := NewCompiler(WithNoEmit(true), WithSkipValidation(true))
	c.SetWorkflowIdentifier(filepath.Base(file))
	data, err := c.ParseWorkflowFile(file)
	require.NoError(t, err)
	c.markdownPath = file
	result, _ := c.standaloneSteps().collectMarkdownMetadataCatalogs(data)
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	digest := sha256.Sum256([]byte(strings.ReplaceAll(data.Document.FrontmatterYAML, "\r\n", "\n")))
	for _, record := range result.Records {
		require.NotEqual(t, hex.EncodeToString(digest[:]), record.SHA256, "workflow configuration must not be embedded in the lock")
		if record.Kind == "artifact" {
			require.NotContains(t, string(record.Value), "Prepare recent-change dataset", "full workflow configurations must not be duplicated as artifacts")
		}
	}
	lock, err := os.ReadFile(strings.TrimSuffix(file, ".md") + ".lock.yml")
	require.NoError(t, err)
	for _, line := range strings.SplitN(string(lock), "\n", 4)[:3] {
		if strings.HasPrefix(line, "# gh-aw-manifest: ") {
			require.NotContains(t, line, `"model_pins"`)
			t.Logf("code-simplifier metadata: %d records, %d bytes", len(result.Records), len(encoded))
			break
		}
	}
}
