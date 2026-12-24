// Custom-job execution configuration handles reusable workflows and step rendering.
package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/goccy/go-yaml"
)

func configureCustomReusableWorkflow(job *Job, jobName string, usesStr string, configMap map[string]any) error {
	compilerJobsLog.Printf("Custom job '%s' is a reusable workflow call: %s", jobName, usesStr)

	// restore-memory cannot inject steps into reusable-workflow call jobs (no steps block).
	if rm, ok := configMap["restore-memory"]; ok && rm != nil && rm != false {
		return fmt.Errorf("jobs.%s.restore-memory: not supported for reusable workflow call jobs (uses: %s)", jobName, usesStr)
	}

	job.Uses = usesStr

	// Extract with parameters for reusable workflow
	if with, hasWith := configMap["with"]; hasWith {
		if withMap, ok := with.(map[string]any); ok {
			job.With = withMap
		}
	}

	// Extract secrets for reusable workflow
	if secrets, hasSecrets := configMap["secrets"]; hasSecrets {
		switch sv := secrets.(type) {
		case string:
			if sv == "inherit" {
				job.SecretsInherit = true
			}
		case map[string]any:
			job.Secrets = make(map[string]string)
			for key, val := range sv {
				if valStr, ok := val.(string); ok {
					// Validate that the secret value is a proper GitHub Actions expression
					// Note: We don't pass the key to validateSecretsExpression to prevent
					// CodeQL from detecting sensitive data flow to error messages/logs
					if err := validateSecretsExpression(valStr); err != nil {
						return err
					}
					job.Secrets[key] = valStr
				}
			}
		}
	}

	return nil
}

type customJobSteps struct {
	appTokens appTokenOrigins
	preparedJobSteps
	storage storageRequirements
	cacheID string
}

func finishCustomJob(job *Job, runsOn string, prepared customJobSteps) {
	if job.RunsOn == "" {
		job.RunsOn = runsOn
		if job.RunsOn == "" {
			job.RunsOn = "runs-on: ubuntu-latest"
		}
	}
	// When cache-memory restore is requested, inject GH_AW_WORKFLOW_ID_SANITIZED so that
	// restore keys match those used by the agent job.  Only set it when the user has not
	// already provided the variable in their job's env: block.
	if prepared.cacheID != "" {

		if job.Env == nil {
			job.Env = make(map[string]string)
		}
		if _, alreadySet := job.Env["GH_AW_WORKFLOW_ID_SANITIZED"]; !alreadySet {
			job.Env["GH_AW_WORKFLOW_ID_SANITIZED"] = prepared.cacheID
		}
	}

	job.setup = prepared.setup
	job.appTokens = prepared.appTokens
	job.storage = prepared.storage
	job.steps.Append(jobsteps.LegacyText(prepared.steps, &jobsteps.Legacy{Slots: prepared.stepSlots}))
}

func (c *compilation) prepareCustomJobSteps(jobName string, configMap map[string]any, data *WorkflowData, container, defaults bool) (customJobSteps, error) {
	var result customJobSteps
	// Add basic steps if specified (only for non-reusable workflow jobs).
	// `setup-steps` and `pre-steps` stay distinct so setup-steps can remain the
	// first injected steps in the job, followed by compiler scaffolding,
	// `pre-steps`, and the regular `steps` list.
	var setupSteps []string
	var preSteps []string
	var regularSteps []string
	_, hasSetupStepsField := configMap["setup-steps"]
	_, hasPreStepsField := configMap["pre-steps"]
	_, hasStepsField := configMap["steps"]

	configMap, hasSandboxedRunSteps, err := c.compileState.sandboxedSteps.expandCustomJobSandboxedRunSteps(jobName, configMap, data, c.settings.actionCache)
	if err != nil {
		return customJobSteps{}, err
	}

	if hasSetupStepsField {
		var err error
		setupSteps, err = c.extractPinnedJobSteps("setup-steps", jobName, configMap, data)
		if err != nil {
			return customJobSteps{}, fmt.Errorf("setup-steps for job '%s' could not be processed: %w. Check that setup-steps is an array of valid step objects", jobName, err)
		}
	}
	if hasPreStepsField {
		var err error
		preSteps, err = c.extractPinnedJobSteps("pre-steps", jobName, configMap, data)
		if err != nil {
			return customJobSteps{}, fmt.Errorf("pre-steps for job '%s' could not be processed: %w. Check that pre-steps is an array of valid step objects", jobName, err)
		}
	}
	if hasStepsField {
		var err error
		regularSteps, err = c.extractPinnedJobSteps("steps", jobName, configMap, data)
		if err != nil {
			return customJobSteps{}, fmt.Errorf("steps for job '%s' could not be processed: %w. Check that steps is an array of valid step objects", jobName, err)
		}
	}

	// Parse restore-memory configuration.
	// restore-memory injects read-only memory restore steps into the custom job.
	// No write-back or commit steps are ever emitted for memory in custom jobs.
	restoreMemCfg, err := extractRestoreMemoryConfig(configMap, jobName, data)
	if err != nil {
		return customJobSteps{}, err
	}

	hasRestoreMemory := restoreMemCfg != nil

	if hasRestoreMemory && restoreMemCfg.CacheMemory && data.WorkflowID != "" {
		result.cacheID = SanitizeWorkflowIDForCacheKey(data.WorkflowID)
	}
	if hasSetupStepsField || hasPreStepsField || hasStepsField || hasRestoreMemory {
		result.steps = append(result.steps, setupSteps...)
		// Prepend GH_HOST configuration step for GHES/GHEC compatibility.
		// Custom frontmatter jobs run as independent GitHub Actions jobs that
		// don't inherit GITHUB_ENV from the agent job, so the gh CLI won't
		// know which host to target without this step.
		host := generateGHESHostConfigurationStep(container)
		result.stepSlots = []jobsteps.Slot{{Before: len(result.steps), Steps: []actions.Step{host}}}
		var scaffold []string
		addScaffold := func(setup setupResult, lines []string) {
			if len(setup.stepSlots) > 0 {
				result.stepSlots = append(result.stepSlots, setup.slotsAt(len(result.steps)+len(scaffold))...)
				result.setup = setup.requirements
				result.stepSlots = append(result.stepSlots, setup.slotsAt(len(result.steps)+len(scaffold))...)
				scaffold = append(scaffold, setup.steps...)
			}
			scaffold = append(scaffold, lines...)
		}

		// Inject gh-aw setup + memory restore steps when restore-memory is requested.
		// Setup lines come first (they install scripts needed by repo/comment memory).
		// Memory lines follow immediately after (restore/clone/prepare steps).
		hasSetupAction := false
		if hasRestoreMemory {
			memorySetup, memoryRestoreLines := c.buildRestoreMemorySteps(&result.stepSlots, len(result.steps)+len(scaffold), &result.appTokens, restoreMemCfg, jobName, data)
			hasSetupAction = len(memorySetup.stepSlots) > 0
			addScaffold(memorySetup, memoryRestoreLines)
			if restoreMemCfg.DriveMemory {
				result.storage.drive = PermissionRead
			}
		}

		// Sandboxed run steps need AWF, whose installer ships with the gh-aw setup action.
		if hasSandboxedRunSteps {
			installSetup, installLines := c.buildCustomJobAWFInstallSteps(jobName, data, !hasSetupAction)
			addScaffold(installSetup, installLines)
		}

		if defaults {
			// Only the scaffold builders above reserve slots. Their positions start
			// after setupSteps and end at or before the current scaffold boundary.
			scaffold = isolateCustomScaffold(scaffold, result.stepSlots, len(result.steps), container)
		}
		result.steps = append(result.steps, scaffold...)
		result.steps = append(result.steps, preSteps...)
		result.steps = append(result.steps, regularSteps...)
	}

	return result, nil
}

// Isolate between insertion points so added lines never move a mint past its consumer.
func isolateCustomScaffold(chunks []string, slots []jobsteps.Slot, start int, container bool) []string {
	offsets := make([]int, len(chunks)+1)
	for i, chunk := range chunks {
		offsets[i+1] = offsets[i] + len(chunk)
	}
	for i := range slots {
		slot := &slots[i]
		slot.Offset += offsets[slot.Before-start]
		for j, step := range slot.Steps {
			run, ok := step.(actions.RunStep)
			if !ok {
				continue
			}
			if run.Shell == "" {
				run.Shell = "bash"
				if container {
					run.Shell = "sh"
				}
			}
			if run.WorkingDirectory == "" {
				run.WorkingDirectory = "${{ github.workspace }}"
			}
			slot.Steps[j] = run
		}
	}
	slices.SortStableFunc(slots, func(a, b jobsteps.Slot) int { return a.Offset - b.Offset })
	source := strings.Join(chunks, "")
	var result []string
	last := 0
	for i := range slots {
		slot := &slots[i]
		result = append(result, isolateCustomJobRunSteps([]string{source[last:slot.Offset]}, nil, container)...)
		last = slot.Offset
		slot.Before, slot.Offset = start+len(result), 0
	}
	return append(result, isolateCustomJobRunSteps([]string{source[last:]}, slots, container)...)
}

// isolateCustomJobRunSteps keeps compiler scaffolding independent of authored run defaults.
func isolateCustomJobRunSteps(chunks []string, slots []jobsteps.Slot, container bool) []string {
	lines := strings.SplitAfter(strings.Join(chunks, ""), "\n")
	shell := "bash"
	if container {
		shell = "sh"
	}
	for _, slot := range slots {
		for i, step := range slot.Steps {
			run, ok := step.(actions.RunStep)
			if !ok {
				continue
			}
			if run.Shell == "" {
				run.Shell = shell
			}
			if run.WorkingDirectory == "" {
				run.WorkingDirectory = "${{ github.workspace }}"
			}
			slot.Steps[i] = run
		}
	}
	var result []string
	for start := 0; start < len(lines); {
		end := start + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "      - ") {
			end++
		}
		step := lines[start:end]
		hasRun, hasShell, hasDirectory := false, false, false
		for _, line := range step {
			hasRun = hasRun || strings.HasPrefix(line, "        run:")
			hasShell = hasShell || strings.HasPrefix(line, "        shell:")
			hasDirectory = hasDirectory || strings.HasPrefix(line, "        working-directory:")
		}
		for _, line := range step {
			if hasRun && strings.HasPrefix(line, "        run:") {
				if !hasShell {
					result = append(result, "        shell: "+shell+"\n")
				}
				if !hasDirectory {
					result = append(result, "        working-directory: ${{ github.workspace }}\n")
				}
			}
			result = append(result, line)
		}
		start = end
	}
	return result
}

// expandCustomJobSandboxedRunSteps rewrites sandboxed run steps in a custom
// job's pre-steps and steps. It returns a shallow copy of configMap so the
// frontmatter job definition is left untouched.
func (s *sandboxedStepExpansion) expandCustomJobSandboxedRunSteps(jobName string, configMap map[string]any, data *WorkflowData, cache *actioncache.ActionCache) (map[string]any, bool, error) {
	if setupSteps, ok := configMap["setup-steps"].([]any); ok {
		for i, raw := range setupSteps {
			step, isMap := raw.(map[string]any)
			if isMap && (isSandboxedRunStep(step) || containsSandboxedRunStep(step["parallel"])) {
				return nil, false, fmt.Errorf("jobs.%s.setup-steps[%d]: %w", jobName, i, NewValidationError("network", "setup-steps",
					"sandboxed run steps are not supported in 'setup-steps' because they run before AWF is installed",
					"Move the step with 'network'/'sandbox' to 'pre-steps' or 'steps'."))
			}
		}
	}

	defaults, _ := configMap["defaults"].(map[string]any)
	runDefaults, _ := defaults["run"].(map[string]any)

	var expandedConfig map[string]any
	hasSandboxed := false
	for _, field := range []string{"pre-steps", "steps"} {
		steps, ok := configMap[field].([]any)
		if !ok || !slices.ContainsFunc(steps, func(raw any) bool {
			step, isMap := raw.(map[string]any)
			return isMap && (isSandboxedRunStep(step) || containsSandboxedRunStep(step["parallel"]))
		}) {
			continue
		}
		expanded, err := s.expandSandboxedRunSteps(withSandboxedRunDefaults(steps, runDefaults), fmt.Sprintf("jobs.%s.%s", jobName, field), data, cache)
		if err != nil {
			return nil, false, err
		}
		if _, ok := runDefaults["working-directory"]; ok {
			// The step now changes directory inside AWF, so its host wrapper must not.
			for i, raw := range steps {
				step, isMap := raw.(map[string]any)
				if !isMap || !isSandboxedRunStep(step) {
					continue
				}
				if wrapper, ok := expanded[i].(map[string]any); ok {
					wrapper["working-directory"] = "${{ github.workspace }}"
				}
			}
		}
		if expandedConfig == nil {
			expandedConfig = maps.Clone(configMap)
		}
		expandedConfig[field] = expanded
		hasSandboxed = true
	}
	if expandedConfig == nil {
		return configMap, false, nil
	}
	compilerJobsLog.Printf("Custom job '%s' contains sandboxed run steps", jobName)
	return expandedConfig, hasSandboxed, nil
}

// withSandboxedRunDefaults copies the job's run defaults onto sandboxed steps.
// Expansion replaces their shell and directory, so Actions cannot apply them.
func withSandboxedRunDefaults(steps []any, runDefaults map[string]any) []any {
	if len(runDefaults) == 0 {
		return steps
	}
	result := slices.Clone(steps)
	for i, raw := range steps {
		step, ok := raw.(map[string]any)
		if !ok || !isSandboxedRunStep(step) {
			continue
		}
		merged := maps.Clone(runDefaults)
		maps.Copy(merged, step)
		result[i] = merged
	}
	return result
}

// buildCustomJobAWFInstallSteps returns the steps that install AWF in a custom
// job, reusing the install step of the agent job's sandboxed run steps.
func (c *compilation) buildCustomJobAWFInstallSteps(jobName string, data *WorkflowData, includeSetup bool) (setupResult, []string) {
	var setup setupResult
	var lines []string
	if includeSetup {
		setup = c.workflowSetup(c.engines, data, jobSetup{jobName: jobName})
	}
	for _, line := range sandboxedRunAWFInstallStep(data) {
		lines = append(lines, line+"\n")
	}
	return setup, lines
}

func formatIndentedYAMLField(fieldName string, value any, trimTrailingNewline bool) (string, error) {
	// IndentSequence ensures list items (e.g. strategy.matrix arrays, runs-on
	// lists, services ports) are indented under their parent key rather than
	// aligned with it, satisfying yamllint's default indentation rule.
	marshalOptions := append(append([]yaml.EncodeOption{}, DefaultMarshalOptions...), yaml.IndentSequence(true))
	yamlBytes, err := marshalYAMLWithOptions(map[string]any{fieldName: value}, marshalOptions...)
	if err != nil {
		return "", err
	}

	lines := strings.Split(strings.TrimSuffix(string(yamlBytes), "\n"), "\n")
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteString("    ")
		}
		b.WriteString(line + "\n")
	}

	formatted := b.String()
	if trimTrailingNewline {
		return strings.TrimSuffix(formatted, "\n"), nil
	}
	return formatted, nil
}
