package workflow

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/typeutil"
	"github.com/github/gh-aw/pkg/workflow/taint"
	"github.com/goccy/go-yaml"
	"github.com/rhysd/actionlint"
)

var workflowImportMergeLog = logger.New("workflow:workflow_import_merge")

// visitImportsInEncounterOrder invokes onMarkdown and onYAML in the shared
// breadth-first encounter order recorded by pkg/parser. When Sequence values
// are omitted (all zero, as in minimal unit tests), Markdown frontmatters are
// visited in slice order followed by YAML workflow imports.
func visitImportsInEncounterOrder(
	importsResult *parser.ImportsResult,
	onMarkdown func(parser.ImportedFrontmatter),
	onYAML func(parser.ImportedYAMLWorkflow),
) {
	if importsResult == nil {
		return
	}
	mds := importsResult.Frontmatters
	yamls := importsResult.YAMLWorkflowImports
	i, j := 0, 0
	for i < len(mds) && j < len(yamls) {
		if mds[i].Sequence <= yamls[j].Sequence {
			onMarkdown(mds[i])
			i++
		} else {
			onYAML(yamls[j])
			j++
		}
	}
	for ; i < len(mds); i++ {
		onMarkdown(mds[i])
	}
	for ; j < len(yamls); j++ {
		onYAML(yamls[j])
	}
}

func collectImportedServices(importsResult *parser.ImportsResult) map[string]any {
	var importedServices map[string]any
	duplicate := false
	addServices := func(services map[string]any) {
		if duplicate || len(services) == 0 {
			return
		}
		if importedServices == nil {
			importedServices = make(map[string]any, len(services))
		}
		for key, value := range services {
			if _, exists := importedServices[key]; exists {
				// Preserve legacy concatenated-YAML conflict handling: duplicate
				// service IDs across imports failed YAML unmarshaling and skipped
				// imported services rather than silently overriding.
				workflowImportMergeLog.Printf("Duplicate imported service %q; skipping imported services", key)
				duplicate = true
				importedServices = nil
				return
			}
			importedServices[key] = value
		}
	}
	visitImportsInEncounterOrder(
		importsResult,
		func(md parser.ImportedFrontmatter) {
			if services, ok := md.Frontmatter["services"].(map[string]any); ok {
				addServices(services)
			}
		},
		func(y parser.ImportedYAMLWorkflow) {
			addServices(y.Services)
		},
	)
	return importedServices
}

// processAndMergeServices handles the merging of imported services with main workflow services
func (c *Compiler) processAndMergeServices(frontmatter map[string]any, workflowData *WorkflowData, importsResult *parser.ImportsResult) {
	workflowImportMergeLog.Print("Processing and merging services")

	workflowData.Services = c.extractTopLevelYAMLSection(frontmatter, "services")

	if importedServices := collectImportedServices(importsResult); len(importedServices) > 0 {
		target := importedServices
		if workflowData.Services != "" {
			if mainServices, ok := frontmatter["services"].(map[string]any); ok {
				// Main workflow services take precedence over imported services.
				maps.Copy(target, mainServices)
			} else {
				target = nil
			}
		}
		if target != nil {
			// Wrap with "services:" and indent sequence items (e.g. ports: lists)
			// under their parent so the output matches yamllint's indent-sequences
			// expectation, consistent with the non-imported extraction path.
			servicesWrapper := map[string]any{"services": target}
			servicesYAML, err := marshalYAMLWithOptions(servicesWrapper, append(append([]yaml.EncodeOption{}, DefaultMarshalOptions...), yaml.IndentSequence(true))...)
			if err == nil {
				workflowData.Services = string(servicesYAML)
			}
		}
	}

	// Extract service port expressions for AWF --allow-host-service-ports
	if workflowData.Services != "" {
		expressions, warnings := ExtractServicePortExpressions(workflowData.Services)
		workflowData.ServicePortExpressions = expressions
		for _, w := range warnings {
			workflowImportMergeLog.Printf("Warning: %s", w)
			c.emitCountedWarning(console.FormatWarningMessage(w))
		}
		if expressions != "" {
			workflowImportMergeLog.Printf("Extracted service port expressions: %s", expressions)
		}
	}
}

// mergeJobsFromImports merges jobs from Markdown and YAML workflow imports with main workflow jobs.
// Main workflow jobs take precedence, with outputs and injected steps merged in shared encounter order.
func (c *Compiler) mergeJobsFromImports(mainJobs map[string]any, importsResult *parser.ImportsResult) (map[string]any, error) {
	// Accumulate imported jobs separately, in shared breadth-first encounter
	// order across Markdown and YAML workflow imports, before merging with the
	// main workflow. This ensures that when multiple imports define the same
	// built-in job (e.g. jobs.activation), their injected step fields are
	// concatenated in encounter order (import1, import2, ..., main) rather than
	// being reversed by repeated "imported-first" merges against an
	// already-merged accumulator.
	importedAccum, regularStepIDs := accumulateImportedJobsFromImports(importsResult)
	if len(importedAccum) == 0 {
		workflowImportMergeLog.Print("No imported jobs to merge")
		return mainJobs, nil
	}

	// Initialize result with main jobs or create empty map
	result := make(map[string]any)
	maps.Copy(result, mainJobs)

	// Merge accumulated imported jobs into the main workflow jobs. Main
	// workflow jobs take precedence (don't override), except for setup/pre/
	// regular step fields (imported steps first, then main workflow steps) and
	// outputs (union by name, with main workflow values taking precedence).
	for jobName, jobConfig := range importedAccum {
		if _, exists := result[jobName]; !exists {
			workflowImportMergeLog.Printf("Adding imported job: %s", jobName)
			result[jobName] = jobConfig
		} else {
			mergedJob, merged := mergeJobImportFields(jobName, result[jobName], jobConfig)
			if merged {
				workflowImportMergeLog.Printf("Merged outputs and injected steps for conflicting job %s (main output values take precedence)", jobName)
				result[jobName] = mergedJob
				continue
			}

			workflowImportMergeLog.Printf("Skipping imported job %s (already defined in main workflow)", jobName)
		}
	}

	if err := validateMergedJobOutputSteps(result, regularStepIDs); err != nil {
		return nil, err
	}
	mergePreActivationAliasHooks(result, mainJobs, importsResult)
	workflowImportMergeLog.Printf("Successfully merged jobs: total=%d, imported=%d", len(result), len(result)-len(mainJobs))
	return result, nil
}

// Both spellings can contribute pre-steps. Preserve encounter order across
// them without coalescing their regular steps, outputs or protected fields.
func mergePreActivationAliasHooks(result, main map[string]any, imports *parser.ImportsResult) {
	const hyphen = string(constants.PreActivationHyphenJobName)
	const canonical = string(constants.PreActivationJobName)
	left, _ := result[hyphen].(map[string]any)
	right, _ := result[canonical].(map[string]any)
	if _, ok := left["pre-steps"].([]any); !ok {
		return
	}
	if _, ok := right["pre-steps"].([]any); !ok {
		return
	}
	var ordered []any
	collect := func(jobs map[string]any) {
		for _, name := range []string{hyphen, canonical} {
			job, _ := jobs[name].(map[string]any)
			steps, _ := extractJobStepField(job, "pre-steps")
			ordered = append(ordered, steps...)
		}
	}
	visitImportedJobs(imports, collect)
	collect(main)
	left, right = maps.Clone(left), maps.Clone(right)
	delete(left, "pre-steps")
	right["pre-steps"] = ordered
	result[hyphen], result[canonical] = left, right
}

func accumulateImportedJobsFromImports(importsResult *parser.ImportsResult) (map[string]any, map[string]map[string]struct{}) {
	accumulated := make(map[string]any)
	regularStepIDs := make(map[string]map[string]struct{})
	visitImportedJobs(importsResult, func(importedJobs map[string]any) {
		if len(importedJobs) == 0 {
			return
		}
		for jobName, jobConfig := range importedJobs {
			if regularStepIDs[jobName] == nil {
				regularStepIDs[jobName] = make(map[string]struct{})
			}
			maps.Copy(regularStepIDs[jobName], importedJobStepIDs(jobConfig, "steps"))
		}
		accumulateImportedJobs(accumulated, importedJobs)
	})
	return accumulated, regularStepIDs
}

func visitImportedJobs(importsResult *parser.ImportsResult, addJobs func(map[string]any)) {
	visitImportsInEncounterOrder(
		importsResult,
		func(md parser.ImportedFrontmatter) {
			if jobs, ok := md.Frontmatter["jobs"].(map[string]any); ok {
				addJobs(jobs)
			}
		},
		func(y parser.ImportedYAMLWorkflow) {
			addJobs(y.Jobs)
		},
	)
}

func accumulateImportedJobs(accumulated map[string]any, importedJobs map[string]any) {
	for jobName, jobConfig := range importedJobs {
		existing, exists := accumulated[jobName]
		if !exists {
			accumulated[jobName] = jobConfig
			continue
		}

		// Keep injected steps in encounter order and retain the existing job
		// definition when a later import only contributes output mappings.
		mergedJob, merged := mergeJobInjectedSteps(jobName, jobConfig, existing)
		if outputs, ok := mergeJobOutputField(jobConfig, existing); ok {
			laterMap, ok := jobConfig.(map[string]any)
			if !ok {
				continue
			}
			_, hasLaterOutputs := laterMap["outputs"]
			if existingMap, ok := existing.(map[string]any); ok && (!merged || hasLaterOutputs && len(laterMap) == 1) {
				mergedJob = maps.Clone(existingMap)
			}
			mergedJob["outputs"] = outputs
			merged = true
		}
		if merged {
			workflowImportMergeLog.Printf("Merged outputs and injected steps across imports for job %s (encounter order)", jobName)
			accumulated[jobName] = mergedJob
			continue
		}

		workflowImportMergeLog.Printf("Skipping duplicate imported job %s (no mergeable fields)", jobName)
	}
}

func importedJobStepIDs(job any, fields ...string) map[string]struct{} {
	ids := make(map[string]struct{})
	jobMap, ok := job.(map[string]any)
	if !ok {
		return ids
	}
	for _, field := range fields {
		steps, _ := extractJobStepField(jobMap, field)
		for _, step := range steps {
			stepMap, ok := step.(map[string]any)
			if !ok {
				continue
			}
			if id, ok := stepMap["id"].(string); ok {
				ids[strings.ToLower(id)] = struct{}{}
			}
		}
	}
	return ids
}

// Check the final outputs after main-workflow overrides, not intermediate
// imports: a main output or an injected step may resolve an earlier conflict.
func validateMergedJobOutputSteps(jobs map[string]any, regularStepIDs map[string]map[string]struct{}) error {
	for _, jobName := range slices.Sorted(maps.Keys(regularStepIDs)) {
		retained := importedJobStepIDs(jobs[jobName], "steps", "setup-steps", "pre-steps")
		discarded := maps.Clone(regularStepIDs[jobName])
		for id := range retained {
			delete(discarded, id)
		}
		if len(discarded) == 0 {
			continue
		}
		jobMap, ok := jobs[jobName].(map[string]any)
		if !ok {
			continue
		}
		outputs, ok := jobMap["outputs"].(map[string]any)
		if !ok {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(outputs)) {
			text, ok := outputs[name].(string)
			if !ok {
				continue
			}
			path := "jobs." + jobName + ".outputs." + name
			err := taint.VisitInterpolations(context.Background(), text, path, func(_, _, _ int, node actionlint.ExprNode) error {
				discardedID := discardedOutputStepID(node, discarded)
				if discardedID != "" {
					return fmt.Errorf("%s references discarded regular step %q. Keep the producer in the retained job or use pre-steps to share it across imports", path, discardedID)
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func discardedOutputStepID(node actionlint.ExprNode, discarded map[string]struct{}) string {
	var discardedID string
	actionlint.VisitExprNode(node, func(child, _ actionlint.ExprNode, entering bool) {
		if !entering || discardedID != "" {
			return
		}
		var receiver actionlint.ExprNode
		var id string
		switch access := child.(type) {
		case *actionlint.ObjectDerefNode:
			receiver, id = access.Receiver, access.Property
		case *actionlint.IndexAccessNode:
			if key, ok := access.Index.(*actionlint.StringNode); ok {
				receiver, id = access.Operand, key.Value
			}
		}
		if variable, ok := receiver.(*actionlint.VariableNode); ok && strings.EqualFold(variable.Name, "steps") {
			if _, missing := discarded[strings.ToLower(id)]; missing {
				discardedID = id
			}
		}
	})
	return discardedID
}

func mergeJobImportFields(jobName string, mainJob any, importedJob any) (map[string]any, bool) {
	merged, mergedAny := mergeJobInjectedSteps(jobName, mainJob, importedJob)
	if outputs, ok := mergeJobOutputField(mainJob, importedJob); ok {
		if mainMap, ok := mainJob.(map[string]any); ok && !mergedAny {
			merged = maps.Clone(mainMap)
		}
		merged["outputs"] = outputs
		mergedAny = true
	}
	return merged, mergedAny
}

func mergeJobOutputField(mainJob any, importedJob any) (map[string]any, bool) {
	mainMap, mainOK := mainJob.(map[string]any)
	importedMap, importedOK := importedJob.(map[string]any)
	if !mainOK || !importedOK {
		return nil, false
	}
	mainOutputs, hasMainOutputs := mainMap["outputs"]
	importedOutputs, hasImportedOutputs := importedMap["outputs"]
	mainOutputMap, validMainOutputs := mainOutputs.(map[string]any)
	importedOutputMap, validImportedOutputs := importedOutputs.(map[string]any)
	if (mainOutputs != nil && !validMainOutputs) || (importedOutputs != nil && !validImportedOutputs) || (!hasMainOutputs && !hasImportedOutputs) {
		return nil, false
	}
	outputs := make(map[string]any)
	maps.Copy(outputs, importedOutputMap)
	maps.Copy(outputs, mainOutputMap)
	return outputs, true
}

func mergeJobInjectedSteps(jobName string, mainJob any, importedJob any) (map[string]any, bool) {
	mainMap, ok := mainJob.(map[string]any)
	if !ok {
		return nil, false
	}
	importedMap, ok := importedJob.(map[string]any)
	if !ok {
		return nil, false
	}

	merged := make(map[string]any, len(mainMap))
	// Merged slices and output maps are allocated separately, so a shallow copy
	// preserves the input job configurations.
	maps.Copy(merged, mainMap)

	mergedAny := false
	fieldNames := []string{"setup-steps", "pre-steps"}
	if jobName == string(constants.ActivationJobName) {
		fieldNames = append(fieldNames, "steps")
	}
	for _, fieldName := range fieldNames {
		mergedSteps, ok := mergeJobStepField(mainMap, importedMap, fieldName)
		if !ok {
			continue
		}
		merged[fieldName] = mergedSteps
		mergedAny = true
	}

	// continue-on-error is a scalar built-in job augmentation: the main workflow's value
	// always wins when present, but an imported value should still apply when the main
	// workflow leaves the field unset entirely (rather than being silently dropped just
	// because the job is also declared in the main workflow for other fields, e.g. needs).
	if _, hasMain := mainMap["continue-on-error"]; !hasMain {
		if importedValue, hasImported := importedMap["continue-on-error"]; hasImported {
			merged["continue-on-error"] = importedValue
			mergedAny = true
		}
	}

	return merged, mergedAny
}

func mergeJobStepField(mainJob map[string]any, importedJob map[string]any, fieldName string) ([]any, bool) {
	mainSteps, hasMain := extractJobStepField(mainJob, fieldName)
	importedSteps, hasImported := extractJobStepField(importedJob, fieldName)
	if !hasMain && !hasImported {
		return nil, false
	}
	if !hasMain {
		return append([]any(nil), importedSteps...), true
	}
	if !hasImported {
		return append([]any(nil), mainSteps...), true
	}

	mergedSteps := make([]any, 0, typeutil.SafeAllocationCapacity(len(importedSteps), len(mainSteps)))
	mergedSteps = append(mergedSteps, importedSteps...)
	mergedSteps = append(mergedSteps, mainSteps...)
	return mergedSteps, true
}

func extractJobStepField(jobConfig map[string]any, fieldName string) ([]any, bool) {
	raw, exists := jobConfig[fieldName]
	if !exists {
		return nil, false
	}
	steps, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	return steps, true
}
