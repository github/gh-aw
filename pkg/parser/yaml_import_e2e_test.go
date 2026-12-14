//go:build !integration

package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestYAMLWorkflowE2EImport(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a YAML workflow with multiple jobs
	yamlWorkflow := `name: CI Workflow
on:
  push:
    branches: [main]
  pull_request:

jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Run linter
        run: npm run lint
  
  test:
    runs-on: ubuntu-latest
    needs: lint
    steps:
      - uses: actions/checkout@v3
      - name: Run tests
        run: npm test
  
  build:
    runs-on: ubuntu-latest
    needs: test
    steps:
      - uses: actions/checkout@v3
      - name: Build
        run: npm run build`

	yamlFile := filepath.Join(tmpDir, "ci-workflow.yml")
	err := os.WriteFile(yamlFile, []byte(yamlWorkflow), 0644)
	require.NoError(t, err, "Should create YAML workflow file")

	// Create a markdown workflow that imports the YAML workflow
	mdWorkflow := `---
name: Main Workflow
on: issue_comment
imports:
  - ci-workflow.yml
jobs:
  deploy:
    runs-on: ubuntu-latest
    needs: build
    steps:
      - name: Deploy
        run: echo "Deploying..."
---

# Main Workflow

This workflow imports a YAML workflow and adds additional jobs.`

	mdFile := filepath.Join(tmpDir, "main-workflow.md")
	err = os.WriteFile(mdFile, []byte(mdWorkflow), 0644)
	require.NoError(t, err, "Should create markdown workflow file")

	// Extract frontmatter and process imports
	result, err := ExtractFrontmatterFromContent(mdWorkflow)
	require.NoError(t, err, "Should extract frontmatter")

	importsResult, err := ProcessImportsFromFrontmatterWithSource(result.Frontmatter, tmpDir, nil, "", "")
	require.NoError(t, err, "Should process imports")

	// Verify that jobs were imported in structured YAMLWorkflowImports
	require.Len(t, importsResult.YAMLWorkflowImports, 1, "Should have one YAML workflow import")
	allJobs := importsResult.YAMLWorkflowImports[0].Jobs

	// Verify all three jobs from YAML workflow were imported
	assert.Contains(t, allJobs, "lint", "Should contain lint job from YAML workflow")
	assert.Contains(t, allJobs, "test", "Should contain test job from YAML workflow")
	assert.Contains(t, allJobs, "build", "Should contain build job from YAML workflow")

	// Verify job details
	lintJob, ok := allJobs["lint"].(map[string]any)
	require.True(t, ok, "lint job should be a map")
	assert.Equal(t, "ubuntu-latest", lintJob["runs-on"], "lint job should have correct runs-on")

	testJob, ok := allJobs["test"].(map[string]any)
	require.True(t, ok, "test job should be a map")
	assert.Equal(t, "ubuntu-latest", testJob["runs-on"], "test job should have correct runs-on")

	// Verify job dependencies
	if needs, ok := testJob["needs"].(string); ok {
		assert.Equal(t, "lint", needs, "test job should depend on lint")
	} else if needsArr, ok := testJob["needs"].([]any); ok {
		assert.Contains(t, needsArr, "lint", "test job should depend on lint")
	}
}

func TestYAMLWorkflowImportWithServices(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a YAML workflow with services
	yamlWorkflow := `name: Database Test Workflow
on: push

jobs:
  db-test:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:13
        env:
          POSTGRES_PASSWORD: password
        ports:
          - 5432:5432
      redis:
        image: redis:alpine
        ports:
          - 6379:6379
    steps:
      - uses: actions/checkout@v3
      - name: Run database tests
        run: npm run test:db`

	yamlFile := filepath.Join(tmpDir, "db-test.yml")
	err := os.WriteFile(yamlFile, []byte(yamlWorkflow), 0644)
	require.NoError(t, err, "Should create YAML workflow file")

	// Create a markdown workflow that imports the YAML workflow
	mdWorkflow := `---
name: Main Workflow
on: issue_comment
imports:
  - db-test.yml
---

# Main Workflow

This workflow imports a YAML workflow with services.`

	mdFile := filepath.Join(tmpDir, "main-workflow.md")
	err = os.WriteFile(mdFile, []byte(mdWorkflow), 0644)
	require.NoError(t, err, "Should create markdown workflow file")

	// Extract frontmatter and process imports
	result, err := ExtractFrontmatterFromContent(mdWorkflow)
	require.NoError(t, err, "Should extract frontmatter")

	importsResult, err := ProcessImportsFromFrontmatterWithSource(result.Frontmatter, tmpDir, nil, "", "")
	require.NoError(t, err, "Should process imports")

	// Verify that jobs and services were imported in structured YAMLWorkflowImports
	require.Len(t, importsResult.YAMLWorkflowImports, 1, "Should have one YAML workflow import")
	yamlImp := importsResult.YAMLWorkflowImports[0]
	assert.Equal(t, "db-test.yml", yamlImp.Path)
	assert.Contains(t, yamlImp.Jobs, "db-test", "Should contain db-test job from YAML workflow")
	assert.Contains(t, yamlImp.Services, "db-test_postgres", "Should contain prefixed postgres service")
	assert.Contains(t, yamlImp.Services, "db-test_redis", "Should contain prefixed redis service")
}

func TestSharedEncounterOrderAcrossMarkdownAndYAMLImports(t *testing.T) {
	tmpDir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "first.yml"), []byte(`name: First YAML
on: push
jobs:
  first:
    runs-on: ubuntu-latest
`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "nested.yml"), []byte(`name: Nested YAML
on: push
jobs:
  nested:
    runs-on: ubuntu-latest
`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "second.md"), []byte(`---
imports:
  - nested.yml
jobs:
  second:
    runs-on: ubuntu-latest
---
Second
`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "copilot-setup-steps.yml"), []byte(`name: Copilot Setup
on: workflow_dispatch
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - name: Setup
        run: echo setup
`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "third.md"), []byte(`---
jobs:
  third:
    runs-on: ubuntu-latest
---
Third
`), 0644))

	mainWorkflow := `---
name: Main
on: workflow_dispatch
imports:
  - first.yml
  - second.md
  - copilot-setup-steps.yml
  - third.md
---
Main
`
	result, err := ExtractFrontmatterFromContent(mainWorkflow)
	require.NoError(t, err)

	importsResult, err := ProcessImportsFromFrontmatterWithSource(result.Frontmatter, tmpDir, nil, "", "")
	require.NoError(t, err)

	// BFS order: first.yml (1), second.md (2), copilot-setup-steps.yml (3), third.md (4), nested.yml (5)
	require.Len(t, importsResult.Frontmatters, 2)
	assert.Equal(t, "second.md", importsResult.Frontmatters[0].Path)
	assert.Equal(t, 2, importsResult.Frontmatters[0].Sequence)
	assert.Equal(t, "third.md", importsResult.Frontmatters[1].Path)
	assert.Equal(t, 4, importsResult.Frontmatters[1].Sequence)

	require.Len(t, importsResult.YAMLWorkflowImports, 3)
	assert.Equal(t, "first.yml", importsResult.YAMLWorkflowImports[0].Path)
	assert.Equal(t, 1, importsResult.YAMLWorkflowImports[0].Sequence)
	assert.False(t, importsResult.YAMLWorkflowImports[0].IsCopilotSetupSteps)

	assert.Equal(t, "copilot-setup-steps.yml", importsResult.YAMLWorkflowImports[1].Path)
	assert.Equal(t, 3, importsResult.YAMLWorkflowImports[1].Sequence)
	assert.True(t, importsResult.YAMLWorkflowImports[1].IsCopilotSetupSteps)
	assert.Len(t, importsResult.YAMLWorkflowImports[1].SetupSteps, 1)

	assert.Equal(t, "nested.yml", importsResult.YAMLWorkflowImports[2].Path)
	assert.Equal(t, 5, importsResult.YAMLWorkflowImports[2].Sequence)
	assert.Contains(t, importsResult.YAMLWorkflowImports[2].Jobs, "nested")
}
