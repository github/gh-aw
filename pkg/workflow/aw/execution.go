package aw

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
)

// ExecutionBlock is an authored AW execution scope, not a compiled Actions job.
// Fields and step nodes are read-only views of the parsed document.
type ExecutionBlock struct {
	Path   string
	Fields map[string]any
	Steps  []ExecutionStep
}

type ExecutionStep struct {
	Path string
	// Section is the authored step-list key, such as "pre-steps" or "setup-steps".
	Section string
	Fields  map[string]any
	Post    bool
}

// WithParallel visits this step and its nested parallel steps in source order.
func (step ExecutionStep) WithParallel() iter.Seq[ExecutionStep] {
	return func(yield func(ExecutionStep) bool) {
		step.visitParallel(yield)
	}
}

func (step ExecutionStep) visitParallel(yield func(ExecutionStep) bool) bool {
	if !yield(step) {
		return false
	}
	children, _ := step.Fields["parallel"].([]any)
	for i, raw := range children {
		if fields, ok := raw.(map[string]any); ok {
			child := ExecutionStep{Path: fmt.Sprintf("%s.parallel[%d]", step.Path, i), Section: step.Section, Fields: fields, Post: step.Post}
			if !child.visitParallel(yield) {
				return false
			}
		}
	}
	return true
}

// Step-list keys in the order the compiler emits them within each scope.
var (
	rootStepSections = []string{"pre-steps", "steps", "pre-agent-steps", "post-steps"}
	jobStepSections  = []string{"setup-steps", "pre-steps", "steps", "post-steps"}
	safeStepSections = []string{"steps", "post-steps"}
)

// StepSections lists every authored step-list key ExecutionBlocks can visit.
var StepSections = []string{"setup-steps", "pre-steps", "steps", "pre-agent-steps", "post-steps"}

// AgentStepSections yields authored agent-job lists before the compiler rewrites steps.
func AgentStepSections(frontmatter map[string]any) iter.Seq2[string, []any] {
	return func(yield func(string, []any) bool) {
		jobs, _ := frontmatter["jobs"].(map[string]any)
		agent, _ := jobs["agent"].(map[string]any)
		for _, key := range []string{"setup-steps", "pre-steps"} {
			if steps, ok := agent[key].([]any); ok && !yield("jobs.agent."+key, steps) {
				return
			}
		}
		for _, key := range rootStepSections {
			if steps, ok := frontmatter[key].([]any); ok && !yield(key, steps) {
				return
			}
		}
	}
}

func (block ExecutionBlock) FieldPath(field string) string {
	if block.Path == "" {
		return field
	}
	return block.Path + "." + field
}

// ExecutionBlocks visits only explicit execution nodes. Imports, generated
// steps, engine configuration and compiler defaults are not reconstructed.
func ExecutionBlocks(ctx context.Context, document *Document) ([]ExecutionBlock, error) {
	if document == nil {
		return nil, errors.New("AW execution traversal requires a document")
	}
	root, err := executionBlock(ctx, "", document.Frontmatter, rootStepSections)
	blocks := []ExecutionBlock{root}
	failures := []error{err}
	if outputs, ok := document.Frontmatter["safe-outputs"].(map[string]any); ok {
		if outputs["steps"] != nil || outputs["post-steps"] != nil {
			block, err := executionBlock(ctx, "safe-outputs", outputs, safeStepSections)
			blocks = append(blocks, block)
			failures = append(failures, err)
		}
	}
	for _, section := range []string{"jobs", "safe-jobs", "safe-outputs.jobs"} {
		if err := ctx.Err(); err != nil {
			return blocks, errors.Join(append(failures, err)...)
		}
		raw := document.Frontmatter[section]
		if section == "safe-outputs.jobs" {
			raw = nil
			if outputs, ok := document.Frontmatter["safe-outputs"].(map[string]any); ok {
				raw = outputs["jobs"]
			}
		}
		if raw == nil {
			continue
		}
		jobs, ok := raw.(map[string]any)
		if !ok {
			failures = append(failures, fmt.Errorf("AW execution traversal requires a mapping at %s", section))
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(jobs)) {
			if err := ctx.Err(); err != nil {
				return blocks, errors.Join(append(failures, err)...)
			}
			path := section + "." + id
			fields, ok := jobs[id].(map[string]any)
			if !ok {
				failures = append(failures, fmt.Errorf("AW execution traversal requires a mapping at %s", path))
				continue
			}
			sections := safeStepSections
			if section == "jobs" {
				sections = jobStepSections
			}
			block, err := executionBlock(ctx, path, fields, sections)
			blocks = append(blocks, block)
			failures = append(failures, err)
		}
	}
	return blocks, errors.Join(failures...)
}

func executionBlock(ctx context.Context, path string, fields map[string]any, sections []string) (ExecutionBlock, error) {
	block := ExecutionBlock{Path: path, Fields: fields}
	var failures []error
	for _, key := range sections {
		raw := fields[key]
		if raw == nil {
			continue
		}
		fieldPath := key
		if path != "" {
			fieldPath = path + "." + key
		}
		steps, ok := raw.([]any)
		if !ok {
			failures = append(failures, fmt.Errorf("AW execution traversal requires a step list at %s", fieldPath))
			continue
		}
		for index, rawStep := range steps {
			if err := ctx.Err(); err != nil {
				return block, errors.Join(append(failures, err)...)
			}
			stepPath := fmt.Sprintf("%s[%d]", fieldPath, index)
			step, ok := rawStep.(map[string]any)
			if !ok {
				failures = append(failures, fmt.Errorf("AW execution traversal requires a step mapping at %s", stepPath))
				continue
			}
			entry := ExecutionStep{Path: stepPath, Section: key, Fields: step, Post: key == "post-steps"}
			block.Steps = slices.AppendSeq(block.Steps, entry.WithParallel())
		}
	}
	return block, errors.Join(failures...)
}
