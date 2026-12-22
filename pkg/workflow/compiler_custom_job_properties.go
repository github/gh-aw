// Custom-job property extraction maps frontmatter fields onto Job values.
package workflow

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func extractCustomJobProperties(job *Job, jobName string, configMap map[string]any) error {
	if err := extractCustomJobCoreProperties(job, jobName, configMap); err != nil {
		return err
	}
	extractCustomJobOutputs(job, jobName, configMap)
	return nil
}

func extractCustomJobCoreProperties(job *Job, jobName string, configMap map[string]any) error {
	if _, hasInputs := configMap["inputs"]; hasInputs {
		return fmt.Errorf("jobs.%s.inputs: inputs are not supported on jobs; use 'env' to pass values to job steps", jobName)
	}

	if err := extractCustomJobRunsOn(job, jobName, configMap); err != nil {
		return err
	}

	if ifCond, hasIf := configMap["if"]; hasIf {
		if ifStr, ok := ifCond.(string); ok {
			job.If = extractExpressionFromIfString(ifStr)
		}
	}

	if rawPermissions, hasPermissions := configMap["permissions"]; hasPermissions {
		job.Permissions = permissions.NewParserFromValue(rawPermissions).ToPermissions()
		job.AuthoredPermissions = job.Permissions.Clone()
	}

	if strategy, hasStrategy := configMap["strategy"]; hasStrategy {
		if strategyMap, ok := strategy.(map[string]any); ok {
			formattedStrategy, err := formatIndentedYAMLField("strategy", strategyMap, false)
			if err != nil {
				return fmt.Errorf("strategy field for job '%s' could not be converted to YAML: %w. Check that strategy is a valid object, for example: strategy:\n  matrix:\n    os: [ubuntu-latest]", jobName, err)
			}
			job.Strategy = formattedStrategy
		}
	}

	extractCustomJobDisplayName(job, configMap)

	if err := extractCustomJobTimeoutMinutes(job, jobName, configMap); err != nil {
		return err
	}

	if err := extractCustomJobConcurrency(job, jobName, configMap); err != nil {
		return err
	}

	extractCustomJobEnv(job, configMap)

	if err := extractCustomJobDefaults(job, jobName, configMap); err != nil {
		return err
	}
	if err := extractCustomJobContainer(job, jobName, configMap); err != nil {
		return err
	}
	if err := extractCustomJobServices(job, jobName, configMap); err != nil {
		return err
	}
	if err := extractCustomJobSnapshot(job, jobName, configMap); err != nil {
		return err
	}
	if err := extractCustomJobCancelTimeoutMinutes(job, jobName, configMap); err != nil {
		return err
	}
	if cacheMode, ok := configMap["cache-mode"].(string); ok {
		job.CacheMode = cacheMode
	}
	extractCustomJobContinueOnError(job, configMap)

	if err := extractCustomJobEnvironment(job, jobName, configMap); err != nil {
		return err
	}

	return nil
}

func extractCustomJobDisplayName(job *Job, configMap map[string]any) {
	if name, hasName := configMap["name"]; hasName {
		if nameStr, ok := name.(string); ok {
			job.DisplayName = nameStr
		}
	}
}

func extractCustomJobRunsOn(job *Job, jobName string, configMap map[string]any) error {
	runsOn, hasRunsOn := configMap["runs-on"]
	if !hasRunsOn {
		return nil
	}
	if err := validateRunsOnValue(runsOn); err != nil {
		return fmt.Errorf("runs-on field for job '%s' is invalid: %w", jobName, err)
	}
	if runsOnStr, ok := runsOn.(string); ok {
		job.RunsOn = "runs-on: " + authorYAMLString(runsOnStr)
		return nil
	}

	// Array or object form: marshal the value and build indented YAML snippet
	formattedRunsOn, err := formatIndentedYAMLField("runs-on", runsOn, true)
	if err != nil {
		return fmt.Errorf("runs-on field for job '%s' could not be converted to YAML: %w. Check that runs-on is a valid string, array, or object, for example: runs-on: ubuntu-latest", jobName, err)
	}
	job.RunsOn = formattedRunsOn
	return nil
}

func extractCustomJobTimeoutMinutes(job *Job, jobName string, configMap map[string]any) error {
	timeout, hasTimeout := configMap["timeout-minutes"]
	if !hasTimeout {
		return nil
	}

	isGeneratedJob := jobName == string(constants.AgentJobName) || jobName == string(constants.DetectionJobName)
	const maxLosslessIntFloat64 = float64(1 << 53)
	switch v := timeout.(type) {
	case int:
		if v <= 0 {
			return customJobTimeoutMinutesError(jobName, v)
		}
		job.TimeoutMinutes = v
		job.TimeoutMinutesExpression = ""
	case int64:
		if v <= 0 || int64(int(v)) != v {
			return customJobTimeoutMinutesError(jobName, v)
		}
		job.TimeoutMinutes = int(v)
		job.TimeoutMinutesExpression = ""
	case uint64:
		if v == 0 || v > uint64(math.MaxInt) {
			return customJobTimeoutMinutesError(jobName, v)
		}
		job.TimeoutMinutes = int(v)
		job.TimeoutMinutesExpression = ""
	case float64:
		if v <= 0 || math.Trunc(v) != v || v > maxLosslessIntFloat64 {
			return customJobTimeoutMinutesError(jobName, v)
		}
		minutes64 := int64(v)
		if minutes64 <= 0 || int64(int(minutes64)) != minutes64 {
			return customJobTimeoutMinutesError(jobName, v)
		}
		job.TimeoutMinutes = int(minutes64)
		job.TimeoutMinutesExpression = ""
	case string:
		if strings.TrimSpace(v) == "" {
			return customJobTimeoutMinutesError(jobName, v)
		}
		if isGeneratedJob {
			return fmt.Errorf("job '%s' timeout-minutes must be a positive integer; expressions are not supported", jobName)
		}
		// isExpression validates full GitHub Actions expression syntax (${{
		// ... }}) and is defined in the conditions package.
		if conditions.IsExpression(v) {
			job.TimeoutMinutes = 0
			job.TimeoutMinutesExpression = v
		} else {
			return fmt.Errorf(
				"job '%s' timeout-minutes must be an integer or a GitHub Actions expression, got %q. Example: timeout-minutes: 30 or ${{ inputs.timeout }}",
				jobName,
				v,
			)
		}
	default:
		return customJobTimeoutMinutesError(jobName, v)
	}

	return nil
}

func customJobTimeoutMinutesError(jobName string, got any) error {
	return fmt.Errorf("job '%s' timeout-minutes must be a positive integer, got %v", jobName, got)
}

func extractCustomJobConcurrency(job *Job, jobName string, configMap map[string]any) error {
	concurrency, hasConcurrency := configMap["concurrency"]
	if !hasConcurrency {
		return nil
	}

	switch v := concurrency.(type) {
	case string:
		job.Concurrency = "concurrency: " + authorYAMLString(v)
	case map[string]any:
		// Default cancel-in-progress to false for non-agent jobs if not explicitly set.
		// Clone before adding the default so parser-owned or cached frontmatter maps
		// are never mutated during compilation.
		concurrencyMap := v
		if _, hasCancelInProgress := v["cancel-in-progress"]; !hasCancelInProgress {
			concurrencyMap = maps.Clone(v)
			concurrencyMap["cancel-in-progress"] = false
		}

		formattedConcurrency, err := formatIndentedYAMLField("concurrency", concurrencyMap, false)
		if err != nil {
			return fmt.Errorf("concurrency field for job '%s' could not be converted to YAML: %w. Check that concurrency is a valid object, for example: concurrency:\n  group: my-group", jobName, err)
		}
		job.Concurrency = formattedConcurrency
	}

	return nil
}

func extractCustomJobEnv(job *Job, configMap map[string]any) {
	env, hasEnv := configMap["env"]
	if !hasEnv {
		return
	}
	envMap, ok := env.(map[string]any)
	if !ok {
		return
	}

	job.Env = make(map[string]string)
	for key, val := range envMap {
		if valStr, ok := val.(string); ok {
			job.Env[key] = authorYAMLString(valStr)
		} else if val != nil {
			// Arrays and maps are serialized as JSON so that shell consumers
			// (e.g. jq --argjson) receive valid JSON.
			job.Env[key] = marshalEnvValue(val)
		}
	}
}

func extractCustomJobContainer(job *Job, jobName string, configMap map[string]any) error {
	container, hasContainer := configMap["container"]
	if !hasContainer {
		return nil
	}
	if err := validateCustomJobInputExpressions(container, fmt.Sprintf("jobs.%s.container", jobName)); err != nil {
		return err
	}

	switch container.(type) {
	case string, map[string]any:
		_, shorthand := container.(string)
		formattedContainer, err := formatIndentedYAMLField("container", container, shorthand)
		if err != nil {
			return fmt.Errorf("container field for job '%s' could not be converted to YAML: %w. Check that container is a valid object, for example: container:\n  image: node:20", jobName, err)
		}
		job.Container = formattedContainer
	}

	return nil
}

func extractCustomJobServices(job *Job, jobName string, configMap map[string]any) error {
	services, hasServices := configMap["services"]
	if !hasServices {
		return nil
	}
	servicesMap, ok := services.(map[string]any)
	if !ok {
		return nil
	}

	// The lock-file validator expects each service to be a mapping.
	normalized := make(map[string]any, len(servicesMap))
	for name, service := range servicesMap {
		if err := validateCustomJobInputExpressions(service, fmt.Sprintf("jobs.%s.services.%s", jobName, name)); err != nil {
			return err
		}
		if image, ok := service.(string); ok {
			service = map[string]any{"image": image}
		}
		normalized[name] = service
	}
	formattedServices, err := formatIndentedYAMLField("services", normalized, false)
	if err != nil {
		return fmt.Errorf("services field for job '%s' could not be converted to YAML: %w. Check that services is a valid object, for example: services:\n  redis:\n    image: redis", jobName, err)
	}
	job.Services = formattedServices
	return nil
}

func extractCustomJobDefaults(job *Job, jobName string, configMap map[string]any) error {
	defaults, hasDefaults := configMap["defaults"]
	if !hasDefaults {
		return nil
	}
	if _, ok := defaults.(map[string]any); !ok {
		return fmt.Errorf("defaults field for job '%s' must be an object", jobName)
	}
	if err := validateCustomJobInputExpressions(defaults, fmt.Sprintf("jobs.%s.defaults", jobName)); err != nil {
		return err
	}
	formatted, err := formatIndentedYAMLField("defaults", defaults, false)
	if err != nil {
		return fmt.Errorf("defaults field for job '%s' could not be converted to YAML: %w", jobName, err)
	}
	job.Defaults = formatted
	return nil
}

func extractCustomJobSnapshot(job *Job, jobName string, configMap map[string]any) error {
	snapshot, hasSnapshot := configMap["snapshot"]
	if !hasSnapshot {
		return nil
	}
	switch snapshot.(type) {
	case string, map[string]any:
	default:
		return fmt.Errorf("snapshot field for job '%s' must be a string or object", jobName)
	}
	formatted, err := formatIndentedYAMLField("snapshot", snapshot, true)
	if err != nil {
		return fmt.Errorf("snapshot field for job '%s' could not be converted to YAML: %w", jobName, err)
	}
	job.Snapshot = formatted
	return nil
}

func extractCustomJobCancelTimeoutMinutes(job *Job, jobName string, configMap map[string]any) error {
	cancelTimeout, hasCancelTimeout := configMap["cancel-timeout-minutes"]
	if !hasCancelTimeout {
		return nil
	}
	formatted, err := formatIndentedYAMLField("cancel-timeout-minutes", cancelTimeout, true)
	if err != nil {
		return fmt.Errorf("cancel-timeout-minutes field for job '%s' could not be converted to YAML: %w", jobName, err)
	}
	job.CancelTimeoutMinutes = formatted
	return nil
}

func validateCustomJobInputExpressions(value any, fieldPath string) error {
	switch typed := value.(type) {
	case string:
		if conditions.UnsafeContextPattern.MatchString(typed) {
			return fmt.Errorf("%s contains an expression referencing an untrusted context", fieldPath)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if err := validateCustomJobInputExpressions(typed[key], fieldPath+"."+key); err != nil {
				return err
			}
		}
	case []any:
		for index, item := range typed {
			if err := validateCustomJobInputExpressions(item, fmt.Sprintf("%s[%d]", fieldPath, index)); err != nil {
				return err
			}
		}
	}
	return nil
}

func extractCustomJobContinueOnError(job *Job, configMap map[string]any) {
	continueOnError, hasCOE := configMap["continue-on-error"]
	if !hasCOE {
		return
	}
	if coeVal, ok := continueOnError.(bool); ok {
		job.ContinueOnError = &coeVal
	}
}

func extractCustomJobEnvironment(job *Job, jobName string, configMap map[string]any) error {
	environment, hasEnvironment := configMap["environment"]
	if !hasEnvironment {
		return nil
	}

	switch v := environment.(type) {
	case string:
		job.Environment = "environment: " + authorYAMLString(v)
	case map[string]any:
		formattedEnvironment, err := formatIndentedYAMLField("environment", v, true)
		if err != nil {
			return fmt.Errorf("environment field for job '%s' could not be converted to YAML: %w. Check that environment is a valid object, for example: environment:\n  name: production", jobName, err)
		}
		job.Environment = formattedEnvironment
	}

	return nil
}

func extractCustomJobOutputs(job *Job, jobName string, configMap map[string]any) {
	outputs, hasOutputs := configMap["outputs"]
	if !hasOutputs {
		return
	}
	outputsMap, ok := outputs.(map[string]any)
	if !ok {
		return
	}

	job.Outputs = make(map[string]string)
	for key, val := range outputsMap {
		if valStr, ok := val.(string); ok {
			job.Outputs[key] = fmt.Sprintf("%q", valStr)
		} else {
			compilerJobsLog.Printf("Warning: output '%s' in job '%s' has non-string value (type: %T), ignoring", key, jobName, val)
		}
	}
}
