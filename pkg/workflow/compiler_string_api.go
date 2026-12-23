package workflow

import (
	"path/filepath"

	"github.com/github/gh-aw/pkg/stringutil"
)

// CompileToYAML compiles workflow data and returns the YAML as a string
// without writing to disk. This is useful for Wasm builds and programmatic usage.
func (c *Compiler) CompileToYAML(workflowData *WorkflowData, markdownPath string) (string, error) {
	workflowData = workflowForCompile(workflowData)
	build, err := c.beginCompilation(workflowData, c.inputsFor(markdownPath))
	if err != nil {
		return "", err
	}
	defer c.finishOperation(&build.settings)
	return build.compileToYAML(workflowData)
}

func (c *compilation) compileToYAML(workflowData *WorkflowData) (string, error) {
	if workflowData.EngineDefinitions.ByID == nil {
		workflowData.EngineDefinitions.ByID = c.engines.engineCatalog.definitions
	}
	// Split callers verify the contract in the callee's lock header.
	c.settings.skipHeader = !c.settings.split
	lock := stringutil.MarkdownToLockFile(c.settings.markdownPath)
	content, _, _, err := c.renderWorkflow(workflowData, lock, &memoryWorkflowOutput{})
	if err != nil {
		return "", err
	}
	c.settings.reportAutoModelRouting(workflowData.ModelPolicy.AutoRouting, c.settings.markdownPath)
	return content, nil
}

// ParseWorkflowString parses workflow markdown content from a string rather than a file.
// The virtualPath anchors relative imports and diagnostics.
func (c *Compiler) ParseWorkflowString(content string, virtualPath string) (*WorkflowData, error) {
	return c.parseSource(c.inputsFor(filepath.Clean(virtualPath)), &content)
}
