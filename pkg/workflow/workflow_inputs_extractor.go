package workflow

import (
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var workflowInputsExtractorLog = logger.New("workflow:workflow_inputs_extractor")

func extractInputsFromYAML(workflowPath, trigger string) (map[string]any, error) {
	workflowInputsExtractorLog.Printf("Extracting inputs from YAML: path=%s, trigger=%s", workflowPath, trigger)
	workflow, err := readWorkflowYAML(workflowPath)
	if err != nil {
		workflowInputsExtractorLog.Printf("Failed to read workflow YAML: %v", err)
		return nil, err
	}

	return extractInputsFromParsedWorkflow(workflow, trigger), nil
}

func extractInputsFromMarkdown(mdPath, trigger string, caches ...*parser.ImportCache) (map[string]any, error) {
	workflowInputsExtractorLog.Printf("Extracting inputs from markdown: path=%s, trigger=%s", mdPath, trigger)
	content, err := os.ReadFile(mdPath) // #nosec G304 -- mdPath is validated via isPathWithinDir in findWorkflowFile
	if err != nil {
		workflowInputsExtractorLog.Printf("Failed to read markdown file: %v", err)
		return nil, err
	}

	result, err := parser.ExtractFrontmatterFromContent(string(content), parser.WithFrontmatterImports(filepath.Dir(mdPath), optionalImportCache(caches)))
	if err != nil {
		return nil, err
	}
	if result == nil {
		workflowInputsExtractorLog.Printf("No frontmatter extracted (err=%v), returning empty inputs", err)
		return make(map[string]any), nil
	}

	return extractInputsFromParsedWorkflow(result.Frontmatter, trigger), nil
}

func extractInputsFromParsedWorkflow(workflow map[string]any, trigger string) map[string]any {
	onSection, hasOn := workflow["on"]
	if !hasOn {
		return make(map[string]any)
	}

	onMap, ok := onSection.(map[string]any)
	if !ok {
		return make(map[string]any)
	}

	triggerConfig, hasTriggerConfig := onMap[trigger]
	if !hasTriggerConfig {
		return make(map[string]any)
	}

	triggerMap, ok := triggerConfig.(map[string]any)
	if !ok {
		return make(map[string]any)
	}

	inputs, hasInputs := triggerMap["inputs"]
	if !hasInputs {
		return make(map[string]any)
	}

	inputsMap, ok := inputs.(map[string]any)
	if !ok {
		return make(map[string]any)
	}

	workflowInputsExtractorLog.Printf("Found %d inputs for trigger %s", len(inputsMap), trigger)
	return inputsMap
}
