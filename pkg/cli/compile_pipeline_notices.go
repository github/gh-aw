package cli

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow"
)

func (stage *compilePipelineStage) reportDirectoryNotices() (workflow.BatchReport, error) {
	displayCentralizedSlashCommandRecommendation(stage.compiler, stage.workflows, stage.config.JSONOutput)
	warnings, err := appendDuplicateWorkflowNameWarnings(stage.workflows, stage.resultIndexes, stage.results)
	if err != nil {
		return workflow.BatchReport{}, err
	}
	if !stage.config.JSONOutput {
		for _, warning := range warnings {
			fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(warning.Message))
		}
	}
	report := stage.compiler.BatchReport()
	stage.stats.Warnings = report.WarningCount + len(warnings)
	displayBatchCompilationNotices(report, stage.config)
	displayScheduleWarnings(report, stage.config.JSONOutput)
	displaySafeUpdateWarnings(report, stage.config.JSONOutput)
	return report, nil
}

func writeMCPCompileProgress(progressPath string, results []ValidationResult) {
	if progressPath == "" {
		return
	}
	sanitizedResults := make([]ValidationResult, 0, len(results))
	for _, result := range results {
		sanitizedErrors := make([]ValidationIssue, 0, len(result.Errors))
		for _, issue := range result.Errors {
			issue.Message = boundMCPCompileDiagnostic(issue.Message)
			sanitizedErrors = append(sanitizedErrors, issue)
		}
		result.Errors = sanitizedErrors
		sanitizedWarnings := make([]ValidationIssue, 0, len(result.Warnings))
		for _, issue := range result.Warnings {
			issue.Message = boundMCPCompileDiagnostic(issue.Message)
			sanitizedWarnings = append(sanitizedWarnings, issue)
		}
		result.Warnings = sanitizedWarnings
		sanitizedResults = append(sanitizedResults, result)
	}
	output, err := formatValidationOutput(sanitizedResults)
	if err != nil {
		compileOrchestrationLog.Printf("Failed to format MCP compile progress: %v", err)
		return
	}
	if err := writeSensitiveFile(progressPath, []byte(output)); err != nil {
		compileOrchestrationLog.Printf("Failed to publish MCP compile progress: %v", err)
	}
}

func appendDuplicateWorkflowNameWarnings(workflowDataList []*workflow.WorkflowData, validationResultIndexes []int, validationResults *[]ValidationResult) ([]ValidationIssue, error) {
	workflowIDsByName := make(map[string][]string)
	for _, workflowData := range workflowDataList {
		if workflowData != nil && workflowData.DisplayName != "" {
			workflowIDsByName[workflowData.DisplayName] = append(workflowIDsByName[workflowData.DisplayName], workflowData.WorkflowID)
		}
	}

	warningsByName := make(map[string]ValidationIssue)
	for name, workflowIDs := range workflowIDsByName {
		if len(workflowIDs) > 1 {
			slices.Sort(workflowIDs)
			warningsByName[name] = ValidationIssue{
				Type:    "duplicate_workflow_name",
				Message: fmt.Sprintf("Duplicate workflow name %q in %s; GitHub displays them as the same agentic workflow", name, strings.Join(workflowIDs, ", ")),
			}
		}
	}

	var warnings []ValidationIssue
	reportedNames := make(map[string]struct{})
	for workflowIndex, workflowData := range workflowDataList {
		if workflowData == nil || workflowData.DisplayName == "" {
			continue
		}

		warning, duplicate := warningsByName[workflowData.DisplayName]
		if !duplicate {
			continue
		}

		if _, reported := reportedNames[workflowData.DisplayName]; !reported {
			warnings = append(warnings, warning)
			reportedNames[workflowData.DisplayName] = struct{}{}
		}

		if workflowIndex < 0 || workflowIndex >= len(validationResultIndexes) {
			return nil, fmt.Errorf("missing validation result index for workflow %q", workflowData.WorkflowID)
		}
		resultIndex := validationResultIndexes[workflowIndex]
		results := *validationResults
		if resultIndex < 0 || resultIndex >= len(results) {
			return nil, fmt.Errorf("validation result index %d for workflow %q is out of range", resultIndex, workflowData.WorkflowID)
		}
		result := &results[resultIndex]
		result.Warnings = append(result.Warnings, warning)
	}

	return warnings, nil
}

func displayBatchCompilationNotices(report workflow.BatchReport, config CompileConfig) {
	featureUsage := maps.Clone(report.FeatureUsage)
	if count := featureUsage[workflow.DetectionFlagDeprecationWarning]; count > 0 {
		// Keep deprecation diagnostics on stderr even with JSON output, matching
		// individual compilation and preserving MCP compiler diagnostics.
		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(fmt.Sprintf("%s (%s)", workflow.DetectionFlagDeprecationWarning, formatWorkflowCount(count))))
		delete(featureUsage, workflow.DetectionFlagDeprecationWarning)
	}
	if config.JSONOutput || config.Verbose {
		return
	}

	if len(featureUsage) > 0 {
		type featureCount struct {
			name  string
			count int
		}
		features := make([]featureCount, 0, len(featureUsage))
		for message, count := range featureUsage {
			features = append(features, featureCount{
				name:  strings.TrimPrefix(message, "Using experimental feature: "),
				count: count,
			})
		}
		slices.SortFunc(features, func(a, b featureCount) int {
			if a.count != b.count {
				return cmp.Compare(b.count, a.count)
			}
			return cmp.Compare(a.name, b.name)
		})

		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr("Experimental features in use:"))
		for _, feature := range features {
			fmt.Fprintln(os.Stderr, console.FormatListItemStderr(fmt.Sprintf("%s: %s", feature.name, formatWorkflowCount(feature.count))))
		}
	}

	if count := report.DefaultRoutingCount; count > 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(workflow.DefaultModelRoutingBatchNotice(count)))
	}

	if report.CopilotTipNeeded {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(
			"Copilot token-based inference may be available: add permissions.copilot-requests: write. "+
				"To suppress this tip when using a PAT, set permissions.copilot-requests: none. "+
				"See https://github.github.com/gh-aw/reference/billing/",
		))
	}
}
