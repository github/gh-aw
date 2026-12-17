package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Individual builder tests bypass buildJobs, which normally starts tracking.
func (c *Compiler) startJobTracking() {
	c.jobManager, c.stepOrderTracker = NewJobManager(), NewStepOrderTracker()
}

func newJobBuilderCompiler(opts ...CompilerOption) *Compiler {
	c := NewCompiler(opts...)
	c.startJobTracking()
	return c
}

func (c *Compiler) builderInputs() jobInputs {
	return jobInputs{c.engineBinding, c.markdownPath}
}

func (c *Compiler) buildActivationJob(data *WorkflowData, preActivation bool, safety, lock string) (*Job, []*ExpressionMapping, error) {
	return c.builderInputs().buildActivationJob(c, data, preActivation, safety, lock)
}

func (c *Compiler) buildMainJob(data *WorkflowData, activation activationResult) (*Job, *WorkflowData, error) {
	return c.builderInputs().buildMainJob(c, c.stepOrderTracker, data, activation)
}

func (c *Compiler) collectPromptSections(data *WorkflowData) []PromptSection {
	return c.collectBoundPromptSections(c.engineCatalog, data)
}

// Builder fixtures skip validation and need the generation binding immediately.
func (c *Compiler) resetForCompile(data *WorkflowData, file fileInputs) error {
	engines, err := c.startCompile(data, file)
	if err == nil {
		c.engineBinding = engines
	}
	return err
}

// Direct lint fixtures have no rendered safe outputs.
func (c *Compiler) lintCompiledWorkflow(data *WorkflowData, content, sourcePath string) error {
	if !c.lint {
		return nil
	}
	return c.lintFinalWorkflow(data, content, sourcePath, c.compilerGeneratedActionRefs(data, nil))
}

// Generation-only fixtures can omit host validation, unlike production callers.
func (c *Compiler) generateYAML(data *WorkflowData, markdownPath string) (string, []string, []string, error) {
	defer c.finishRun(c.engineCatalog)
	if err := c.resetForCompile(data, c.inputsFor(markdownPath)); err != nil {
		return "", nil, nil, err
	}
	doc, err := c.prepareWorkflowYAML(data, jobInputs{c.engineBinding, markdownPath})
	if err != nil {
		return "", nil, nil, err
	}
	return doc.finalize(markdownPath, func(string) error { return nil })
}

func containsInNonCommentLines(content, search string) bool {
	lines := strings.SplitSeq(content, "\n")
	for line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		// Skip comment lines
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(line, search) {
			return true
		}
	}
	return false
}

// indexInNonCommentLines returns the index (relative to the original content) of the first
// occurrence of search that appears in a non-comment line. This is used for order comparisons
// where we need to verify step ordering while ignoring matches in comment lines (such as
// frontmatter embedded as comments). Returns -1 if not found.
func indexInNonCommentLines(content, search string) int {
	lines := strings.Split(content, "\n")
	offset := 0
	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		// Skip comment lines
		if strings.HasPrefix(trimmed, "#") {
			offset += len(line) + 1 // +1 for newline
			continue
		}
		if idx := strings.Index(line, search); idx != -1 {
			return offset + idx
		}
		offset += len(line) + 1 // +1 for newline
	}
	return -1
}

func extractJobSection(yamlContent, jobName string) string {
	lines := strings.Split(yamlContent, "\n")
	var jobLines []string
	inJob := false
	jobPrefix := "  " + jobName + ":"

	for i, line := range lines {
		if strings.HasPrefix(line, jobPrefix) {
			inJob = true
			jobLines = append(jobLines, line)
			continue
		}

		if inJob {
			// If we hit another job at the same level (starts with "  " and ends with ":"), stop
			if strings.HasPrefix(line, "  ") && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "    ") {
				break
			}
			// If we hit the end of jobs section, stop
			if strings.HasPrefix(line, "jobs:") && i > 0 {
				break
			}
			jobLines = append(jobLines, line)
		}
	}

	return strings.Join(jobLines, "\n")
}

// TestExtractJobSection exercises the job-boundary parsing helper used throughout the
// test suite to isolate a single job's YAML from a full compiled lock file.
func TestExtractJobSection(t *testing.T) {
	t.Run("job at end of file", func(t *testing.T) {
		yamlContent := "jobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n"
		got := extractJobSection(yamlContent, "build")
		assert.Equal(t, "  build:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n", got)
	})

	t.Run("job followed by another job", func(t *testing.T) {
		yamlContent := "jobs:\n  activation:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo activation\n  agent:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "activation")
		assert.Equal(t, "  activation:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo activation", got)
		assert.NotContains(t, got, "agent:")
	})

	t.Run("job with nested multi-level indentation", func(t *testing.T) {
		yamlContent := "jobs:\n  activation:\n    steps:\n      - name: Check\n        with:\n          nested:\n            deeply: true\n  agent:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "activation")
		assert.Contains(t, got, "deeply: true")
		assert.NotContains(t, got, "agent:")
	})

	t.Run("job not present returns empty string", func(t *testing.T) {
		yamlContent := "jobs:\n  build:\n    runs-on: ubuntu-latest\n"
		got := extractJobSection(yamlContent, "missing")
		assert.Empty(t, got)
	})
}
