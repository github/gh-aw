package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/stringutil"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/github/gh-aw/pkg/workqueue"
)

// WorkQueueMemoryConfig declares data preparation; installed Claim scope remains authoritative.
type WorkQueueMemoryConfig struct {
	Name         string         `json:"name"`
	Path         string         `json:"path"`
	TargetRepo   string         `json:"target-repo"`
	BaseRevision string         `json:"base-revision,omitempty"`
	BranchPrefix string         `json:"branch-prefix"`
	MaxBytes     int            `json:"max-bytes"`
	Schema       map[string]any `json:"schema"`
}

// workQueueMemoryPreparation is the configuration the generated script hands
// to prepareMemorySnapshot. Fields stay in JSON key order, which compiled
// lock files already use.
type workQueueMemoryPreparation struct {
	MaxBytes int            `json:"max_bytes"`
	Path     string         `json:"path"`
	Schema   map[string]any `json:"schema"`
}

func workQueueMemoryOutputs(data *WorkflowData) (*SafeOutputsConfig, error) {
	if !data.EffectiveTools().WorkQueue.Enabled() || !data.EffectiveTools().WorkQueue.Config.HasMemory {
		return data.SafeOutputs, nil
	}
	if !isWorkQueueWorker(data) {
		return nil, errors.New("tools.work-queue.memory requires a declared work-queue worker")
	}
	config, err := parseWorkQueueMemory(data.EffectiveTools().WorkQueue.Config.RawMemory)
	if err != nil {
		return nil, err
	}
	outputs := data.SafeOutputs
	if outputs == nil {
		outputs = &SafeOutputsConfig{WorkQueueEnabled: true}
	} else {
		// Preparation adds generated entries even for directly constructed workflows.
		outputs = new(*outputs)
		outputs.Scripts = maps.Clone(outputs.Scripts)
		outputs.ClaimAdapters = maps.Clone(outputs.ClaimAdapters)
	}
	if workqueueslice.IsReservedToolName(config.Name) || slices.Contains([]string{"noop", "request_continuation", "constructor", "prototype"}, config.Name) {
		return nil, fmt.Errorf("tools.work-queue.memory.name: %q is reserved", config.Name)
	}
	if safeoutputs.IsHandlerTool(config.Name) || config.Name == safeoutputs.ReportIncompleteIssueHandlerName {
		return nil, fmt.Errorf("tools.work-queue.memory.name: %q conflicts with a built-in output", config.Name)
	}
	script, adapter, err := buildWorkQueueMemoryPreparation(config)
	if err != nil {
		return nil, err
	}
	if err := validateWorkQueueMemoryConflicts(outputs, config.Name, script, adapter); err != nil {
		return nil, err
	}
	if outputs.Scripts == nil {
		outputs.Scripts = map[string]*SafeScriptConfig{}
	}
	if outputs.ClaimAdapters == nil {
		outputs.ClaimAdapters = map[string]*WorkQueueClaimAdapter{}
	}
	outputs.Scripts[config.Name] = script
	outputs.ClaimAdapters[config.Name] = adapter
	return outputs, nil
}

func buildWorkQueueMemoryPreparation(config *WorkQueueMemoryConfig) (*SafeScriptConfig, *WorkQueueClaimAdapter, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, nil, fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	preparation, err := json.Marshal(workQueueMemoryPreparation{MaxBytes: config.MaxBytes, Path: config.Path, Schema: config.Schema})

	if err != nil {
		return nil, nil, fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	literal, err := json.Marshal(string(preparation))
	if err != nil {
		return nil, nil, fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	script := &SafeScriptConfig{
		Description:      "Prepare one schema-validated immutable memory snapshot for this Claim",
		Inputs:           map[string]*InputDefinition{"memory": {Type: "object", Required: true, Description: "Structured memory data conforming to the configured schema"}},
		Script:           `return require("./work_queue_client.cjs").prepareMemorySnapshot(item, JSON.parse(` + string(literal) + `));`,
		MemorySchema:     config.Schema,
		MemoryDefinition: string(encoded),
		Max:              1,
	}
	return script, workQueueMemoryAdapter(config), nil
}

func workQueueMemoryAdapter(config *WorkQueueMemoryConfig) *WorkQueueClaimAdapter {
	tree := &WorkQueueGitTree{BaseRevision: config.BaseRevision, BranchPrefix: config.BranchPrefix}
	if config.BaseRevision == "" {
		tree.OrphanMemoryPath = config.Path
	}
	return &WorkQueueClaimAdapter{
		Mode: "script", EffectType: "git_tree", TargetRepo: config.TargetRepo,
		FieldMap: map[string]string{"files": "files"},
		GitTree:  tree,
	}
}

func validateWorkQueueMemoryConflicts(outputs *SafeOutputsConfig, name string, script *SafeScriptConfig, adapter *WorkQueueClaimAdapter) error {
	generated := outputs.Scripts[name] != nil && outputs.Scripts[name].MemoryDefinition == script.MemoryDefinition
	if generated {
		for _, pair := range [][2]any{{outputs.Scripts[name], script}, {outputs.ClaimAdapters[name], adapter}} {
			equal, err := workQueueMemoryDefinitionsEqual(pair[0], pair[1])
			if err != nil {
				return err
			}
			if !equal {
				return fmt.Errorf("tools.work-queue.memory.name: %q generated preparation or delivery configuration was modified", name)
			}
		}
	}
	for index, names := range []map[string]int{
		memoryConfiguredNames(outputs.Scripts), memoryConfiguredNames(outputs.ClaimAdapters),
		memoryConfiguredNames(outputs.Jobs), memoryConfiguredNames(outputs.Actions),
	} {
		allowed := 0
		if generated && index < 2 {
			allowed = 1
		}
		if names[name] > allowed {
			return fmt.Errorf("tools.work-queue.memory.name: %q conflicts with a configured output or adapter", name)
		}
	}
	return nil
}

func workQueueMemoryDefinitionsEqual(actual, expected any) (bool, error) {
	actualJSON, err := json.Marshal(actual)
	if err != nil {
		return false, fmt.Errorf("tools.work-queue.memory: invalid generated configuration: %w", err)
	}
	expectedJSON, err := json.Marshal(expected)
	if err != nil {
		return false, fmt.Errorf("tools.work-queue.memory: invalid expected configuration: %w", err)
	}
	return bytes.Equal(actualJSON, expectedJSON), nil
}

func memoryConfiguredNames[T any](values map[string]T) map[string]int {
	result := make(map[string]int, len(values))
	for name := range values {
		result[stringutil.NormalizeSafeOutputIdentifier(name)]++
	}
	return result
}

func parseWorkQueueMemory(raw any) (*WorkQueueMemoryConfig, error) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("tools.work-queue.memory requires an object")
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	config := &WorkQueueMemoryConfig{Name: "persist_work_queue_memory", MaxBytes: 262144}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(config); err != nil {
		return nil, fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("tools.work-queue.memory must be a single JSON object")
	}
	if _, exists := fields["base-revision"]; exists && !workqueue.GitRevisionPattern.MatchString(config.BaseRevision) {
		return nil, errors.New("tools.work-queue.memory.base-revision requires an immutable commit SHA; omit it for a parentless snapshot")
	}
	for _, field := range []string{"name", "max-bytes"} {
		if value, exists := fields[field]; exists && value == nil {
			return nil, fmt.Errorf("tools.work-queue.memory.%s cannot be null; omit the field to use its default", field)
		}
	}
	if strings.Contains(string(encoded), "${{") {
		return nil, errors.New("tools.work-queue.memory requires literal configuration without GitHub expressions")
	}
	if !workqueue.GraphQLNamePattern.MatchString(config.Name) || len(config.Name) > 64 {
		return nil, errors.New("tools.work-queue.memory.name requires a bounded tool identifier")
	}
	config.Name = stringutil.NormalizeSafeOutputIdentifier(config.Name)
	if err := validateWorkQueueMemoryTarget(config); err != nil {
		return nil, err
	}
	if err := validateWorkQueueMemorySnapshot(config); err != nil {
		return nil, err
	}
	return config, nil
}

func validateWorkQueueMemoryTarget(config *WorkQueueMemoryConfig) error {
	if config.Path == "" || path.IsAbs(config.Path) || path.Clean(config.Path) != config.Path || config.Path == "." || strings.Contains(config.Path, "\\") || strings.HasPrefix(config.Path, "../") || !strings.HasSuffix(config.Path, ".json") || len(config.Path) > 256 {
		return errors.New("tools.work-queue.memory.path requires a fixed relative .json path without traversal")
	}
	for component := range strings.SplitSeq(config.Path, "/") {
		if isDotGitComponent(component) {
			return errors.New("tools.work-queue.memory.path cannot address Git metadata")
		}
	}
	for _, char := range config.Path {
		if char < 32 || char == 127 {
			return errors.New("tools.work-queue.memory.path cannot contain control characters")
		}
	}
	if !repoSlugPattern.MatchString(config.TargetRepo) || strings.Contains(config.TargetRepo, "${{") {
		return errors.New("tools.work-queue.memory.target-repo requires a fixed repository")
	}
	if err := validateWorkQueueGitTreeAdapter(config.Name, workQueueMemoryAdapter(config)); err != nil {
		return fmt.Errorf("tools.work-queue.memory: %w", err)
	}
	return nil
}

// isDotGitComponent reports a path component a checkout can resolve to .git:
// any case, with Unicode format characters (ignored by HFS+, as git's
// protectHFS check knows), with trailing dots or spaces or an NTFS stream
// suffix (both dropped by Windows), or the 8.3 short name git~1, as git's
// protectNTFS check rejects. The runtime adapter
// (work_queue_adapter_files.cjs) applies the same rule.
func isDotGitComponent(component string) bool {
	component = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, component)
	name, _, _ := strings.Cut(component, ":")
	name = strings.ToLower(strings.TrimRight(name, ". "))
	return name == ".git" || name == "git~1"
}

func validateWorkQueueMemorySnapshot(config *WorkQueueMemoryConfig) error {
	if config.MaxBytes < 1 || config.MaxBytes > 262144 {
		return errors.New("tools.work-queue.memory.max-bytes must be between 1 and 262144")
	}
	schemaBytes, err := json.Marshal(config.Schema)
	if err == nil {
		err = workqueue.ValidateMemorySchema(schemaBytes)
	}
	if err != nil {
		return fmt.Errorf("tools.work-queue.memory.schema: %w", err)
	}
	return nil
}
