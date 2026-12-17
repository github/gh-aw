//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

const connectorGoldenWorkflowDirectory = "pkg/cli/workflows"

func TestConnectorGoldenWorkflows(t *testing.T) {
	declarations, err := filepath.Glob("../../.github/workflows/connectors/*.md")
	require.NoError(t, err)
	require.Len(t, declarations, len(connectorCompilerScenarios))
	var expected []string
	for _, scenario := range connectorCompilerScenarios {
		expected = append(expected, filepath.Join("../..", connectorGoldenWorkflowDirectory, scenario.provider+"-golden.md"))
	}
	goldens, err := filepath.Glob(filepath.Join("../..", connectorGoldenWorkflowDirectory, "*-golden.md"))
	require.NoError(t, err)
	require.ElementsMatch(t, expected, goldens, "every golden fixture must have a compilation scenario")
	for _, scenario := range connectorCompilerScenarios {
		provider := scenario.provider
		t.Run(provider, func(t *testing.T) {
			sourcePath := filepath.Join("../..", connectorGoldenWorkflowDirectory, provider+"-golden.md")
			require.NoFileExists(t, filepath.Join("../../.github/workflows", provider+"-golden.md"))
			require.NoFileExists(t, filepath.Join("../../.github/workflows", provider+"-golden.lock.yml"))
			source, err := os.ReadFile(sourcePath)
			require.NoError(t, err)
			document, err := parser.ExtractFrontmatterFromContent(string(source))
			require.NoError(t, err)
			validateGoldenWorkflowSource(t, scenario, document.Frontmatter)
			compiler, path := prepareConnectorScenario(t, scenario, false, nil)
			fixture, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, source, fixture, "compile the unmodified golden source in its deployment layout")
			compiler.noEmit = true
			compiler.readOnly = true
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			assertConnectorScenarioAuthority(t, data, scenario)
			connector := data.Connectors.Resolved[provider]
			if connector.Agent != nil {
				encoded, err := connector.Agent.Encode()
				require.NoError(t, err)
				checkMinimalConnectorAdvertisement(t, encoded, scenario.readers)
			}
			output, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			require.Contains(t, output, "workflow_dispatch:")
			if connector.Agent != nil {
				require.Contains(t, output, "connector_runtime.cjs")
			} else {
				require.NotContains(t, output, "GH_AW_CONNECTOR_PLAN")
			}
			require.NotContains(t, output, "repository_dispatch:")
			assertConnectorScenarioEmission(t, compiler, data, scenario, output)
			if scenario.kind == connectorNoop {
				var compiled struct {
					Jobs map[string]struct {
						Permissions map[string]string `yaml:"permissions"`
					} `yaml:"jobs"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(output), &compiled))
				conclusion, ok := compiled.Jobs["conclusion"]
				require.True(t, ok)
				require.NotEqual(t, "write", conclusion.Permissions["issues"])
			}
			require.NoFileExists(t, strings.TrimSuffix(sourcePath, ".md")+".lock.yml", "fixtures have no checked-in generated locks")
			require.NoFileExists(t, strings.TrimSuffix(path, ".md")+".lock.yml", "fixture compilation must not emit locks")
		})
	}
}

func TestConnectorShortNameGoldenWorkflows(t *testing.T) {
	var embedded, scenarios []string
	for id := range builtinConnectorSources {
		embedded = append(embedded, id)
	}
	for _, scenario := range connectorCompilerScenarios {
		scenarios = append(scenarios, scenario.provider)
	}
	require.ElementsMatch(t, embedded, scenarios, "every bundled connector needs a workflow scenario")

	for _, scenario := range connectorCompilerScenarios {
		t.Run(scenario.provider, func(t *testing.T) {
			sourcePath := filepath.Join("../..", connectorGoldenWorkflowDirectory, scenario.provider+"-golden.md")
			source, err := os.ReadFile(sourcePath)
			require.NoError(t, err)
			localImport := ".github/workflows/connectors/" + scenario.provider + ".md"
			text := string(source)
			bundledImport := "uses: connector:" + scenario.provider
			quotedBundledImport := `uses: "connector:` + scenario.provider + `"`
			if strings.Contains(text, bundledImport) || strings.Contains(text, quotedBundledImport) {
				require.Equal(t, 1, strings.Count(text, bundledImport)+strings.Count(text, quotedBundledImport))
			} else {
				matches := 0
				for _, quote := range []string{"", `"`} {
					old := "uses: " + quote + localImport
					matches += strings.Count(text, old)
					text = strings.Replace(text, old, "uses: "+quote+"connector:"+scenario.provider, 1)
				}
				require.Equal(t, 1, matches)
			}
			source = []byte(text)

			root := t.TempDir()
			path := filepath.Join(root, ".github", "workflows", scenario.provider+"-golden.md")
			require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
			require.NoError(t, os.WriteFile(path, source, 0600))
			require.NoFileExists(t, filepath.Join(root, localImport))

			compiler := NewCompiler(WithVersion("v0.0.0"))
			compiler.gitRoot = root
			compiler.actionMode = ActionModeDev
			compiler.noEmit = true
			compiler.readOnly = true
			require.NoError(t, compiler.CompileWorkflow(path))
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			assertConnectorScenarioAuthority(t, data, scenario)
			output, err := compiler.CompileToYAML(data, path)
			require.NoError(t, err)
			require.Contains(t, output, "workflow_dispatch:")
			assertConnectorScenarioEmission(t, compiler, data, scenario, output)
			require.NoFileExists(t, strings.TrimSuffix(path, ".md")+".lock.yml")
		})
	}
}

func validateGoldenWorkflowSource(t *testing.T, scenario connectorCompilerScenario, frontmatter map[string]any) {
	t.Helper()
	provider := scenario.provider
	require.NotEmpty(t, frontmatter["name"], "golden workflows name their concrete scenario")
	switch on := frontmatter["on"].(type) {
	case string:
		require.Equal(t, "workflow_dispatch", on)
	case map[string]any:
		require.Len(t, on, 1)
		require.Contains(t, on, "workflow_dispatch")
	default:
		t.Fatal("golden workflows must be manually triggered")
	}
	tools, ok := frontmatter["tools"].(map[string]any)
	require.True(t, ok)
	if provider == "azure-ai-gateway" {
		require.NotContains(t, tools, provider, "inference is not selected through tools")
	} else {
		require.Contains(t, tools, provider)
	}
	for _, control := range []string{"bash", "edit", "cli-proxy"} {
		require.Equal(t, false, tools[control])
	}
	if provider != "confluence" {
		require.Equal(t, false, tools["github"], "unselected GitHub tools must remain disabled")
	}
	for name, value := range tools {
		if name != provider {
			if name == "github" && value != false {
				github, ok := value.(map[string]any)
				require.True(t, ok)
				require.Equal(t, []any{"issues"}, github["toolsets"])
				require.Equal(t, []any{"search_issues", "issue_read"}, github["allowed"])
				continue
			}
			require.Equal(t, false, value, "other tool entries may only disable built-ins")
		}
	}
	outputs, ok := frontmatter["safe-outputs"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, outputs["staged"], "examples must not perform live writes by default")
	effects := 0
	if scenario.kind == connectorNoop {
		noop, ok := outputs["noop"].(map[string]any)
		require.True(t, ok)
		require.EqualValues(t, 1, noop["max"])
		require.Equal(t, false, outputs["report-issues"])
	}
	for name, value := range outputs {
		if name == "create-issue" && value == false {
			continue
		}
		switch name {
		case "noop", "report-missing-tool", "report-missing-data", "report-incomplete", "threat-detection":
			continue
		}
		if _, known := getSafeOutputHandlerByKey(name); known || strings.HasPrefix(name, provider+"-") {
			effects++
			config, ok := value.(map[string]any)
			require.True(t, ok)
			require.EqualValues(t, 1, config["max"], "golden effects are capped at one proposal")
		}
	}
	if scenario.kind == connectorNoop {
		require.Zero(t, effects, "the status reader has no write effect")
	} else {
		require.Equal(t, 1, effects, "select one effect, excluding publication policy fields")
	}
	require.NotContains(t, frontmatter, "steps")
	require.NotContains(t, frontmatter, "jobs")
}
