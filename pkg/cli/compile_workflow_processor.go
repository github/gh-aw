// This file provides workflow file processing functions for compilation.
//
// This file contains functions that process individual workflow files.
//
// # Organization Rationale
//
// These workflow processing functions are grouped here because they:
//   - Handle per-file processing logic
//   - Process workflow files with compilation and validation
//   - Have a clear domain focus (workflow file processing)
//   - Keep the main orchestrator focused on batch operations
//
// # Key Functions
//
// Workflow Processing:
//   - processWorkflowFile() - Process a single workflow markdown file
//   - collectLockFilesForLinting() - Collect lock files for batch linting
//
// These functions abstract per-file processing, allowing the main compile
// orchestrator to focus on coordination while these handle file processing.

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow"
)

var compileWorkflowProcessorLog = logger.New("cli:compile_workflow_processor")

func appendValidationErrors(dst []ValidationIssue, errorType string, err error) []ValidationIssue {
	if payloads := workflow.ConnectorRemediationPayloads(err); len(payloads) != 0 {
		return appendConnectorRemediationIssues(dst, errorType, err, payloads)
	}
	for _, message := range workflow.ExpandErrorMessages(err) {
		if slices.ContainsFunc(dst, func(issue ValidationIssue) bool {
			return issue.Type == errorType && issue.Message == message
		}) {
			continue
		}
		dst = append(dst, ValidationIssue{
			Type:    errorType,
			Message: message,
		})
	}
	return dst
}

// appendConnectorRemediationIssues emits one located issue per schema
// violation so JSON consumers need not parse the rendered message.
func appendConnectorRemediationIssues(dst []ValidationIssue, errorType string, err error, payloads []workflow.ConnectorRemediationMetadata) []ValidationIssue {
	var configErr *workflow.ConnectorTriggerConfigError
	file := ""
	if errors.As(err, &configErr) {
		file = configErr.File
	}
	for _, payload := range payloads {
		for _, failure := range payload.Failures {
			location := ""
			if failure.Line > 0 {
				location = fmt.Sprintf(" (line %d, col %d)", failure.Line, failure.Column)
			}
			dst = append(dst, ValidationIssue{
				Type:    errorType,
				Message: fmt.Sprintf("connector %q trigger %q: %s%s: %s [%s %s; %s]", payload.Connector.Alias, payload.Trigger, failure.Path, location, failure.Message, failure.Keyword, failure.SchemaPath, failure.ID),
				RuleID:  workflow.ConnectorTriggerConfigRuleID,
				Line:    failure.Line,
				Column:  failure.Column,
				File:    file,
			})
		}
	}
	return dst
}

// compileWorkflowFileResult represents the result of compiling a single workflow file
type compileWorkflowFileResult struct {
	workflowData     *workflow.WorkflowData
	lockFile         string
	validationResult ValidationResult
	skipMessage      string
	success          bool
}

// compileWorkflowFileOptions holds flags for compileWorkflowFile.
type compileWorkflowFileOptions struct {
	verbose        bool
	jsonOutput     bool
	noEmit         bool
	zizmor         bool
	poutine        bool
	strict         bool
	validate       bool
	failOnWarnings bool
	validateSBOM   bool
	raiAssessment  bool
}

// compileWorkflowFile compiles a single workflow file (not a campaign spec)
// Returns the workflow data, lock file path, validation result, and success status
func compileWorkflowFile(
	ctx context.Context,
	compiler *workflow.Compiler,
	resolvedFile string,
	opts compileWorkflowFileOptions,
) compileWorkflowFileResult {
	result := prepareWorkflowFile(resolvedFile, opts.validateSBOM)
	if result.validationResult.Valid {
		result.compile(ctx, compiler, resolvedFile)
		result.finish(ctx, compiler, resolvedFile, opts)
	}
	return result
}

func prepareWorkflowFile(resolvedFile string, validateSBOM bool) compileWorkflowFileResult {
	compileWorkflowProcessorLog.Printf("Processing workflow file: %s", resolvedFile)

	result := compileWorkflowFileResult{
		validationResult: ValidationResult{
			Workflow: filepath.Base(resolvedFile),
			Valid:    true,
			Errors:   []ValidationIssue{},
			Warnings: []ValidationIssue{},
		},
		success: false,
	}

	// Generate lock file name
	lockFile := stringutil.MarkdownToLockFile(resolvedFile)
	result.lockFile = lockFile
	if validateSBOM {
		if err := validateCompileSBOM(lockFile); err != nil {
			result.fail("sbom_error", err)
		}
	}
	return result
}

func (result *compileWorkflowFileResult) fail(kind string, err error) {
	result.validationResult.Valid = false
	result.validationResult.Errors = appendValidationErrors(result.validationResult.Errors, kind, err)
	result.validationResult.ConnectorRemediation = workflow.ConnectorRemediationPayloads(err)
}

func (result *compileWorkflowFileResult) compile(ctx context.Context, compiler *workflow.Compiler, resolvedFile string) {
	compileWorkflowProcessorLog.Printf("Parsing workflow file: %s", resolvedFile)
	setWorkflowFileContext(compiler, resolvedFile)
	compiler.SetContext(ctx)

	// Parse the workflow
	workflowData, err := compiler.ParseWorkflowFile(resolvedFile)
	if err != nil {
		var sharedErr *workflow.SharedWorkflowError
		var redirectErr *workflow.RedirectOnlyWorkflowError
		switch {
		case errors.As(err, &sharedErr):
			result.skipMessage = sharedErr.Error()
			result.validationResult.Warnings = append(result.validationResult.Warnings, ValidationIssue{
				Type:    "shared_workflow",
				Message: "Skipped: Shared workflow component (missing 'on' field)",
			})
		case errors.As(err, &redirectErr):
			result.skipMessage = redirectErr.Error()
			result.validationResult.Warnings = append(result.validationResult.Warnings, ValidationIssue{
				Type:    "redirect_only_workflow",
				Message: "Skipped: Redirect-only workflow (missing 'on' field, has redirect)",
			})
		default:
			result.fail("parse_error", err)
		}
		return
	}
	result.workflowData = workflowData

	compileWorkflowProcessorLog.Printf("Starting compilation of %s", resolvedFile)
	result.validationResult.compileResult, err = compiler.CompileWorkflowDataWithResult(workflowData, resolvedFile)
	if err != nil {
		result.fail("compilation_error", err)
	}
}

// finish runs only after the accepted output is on disk, including for worker results.
func (result *compileWorkflowFileResult) finish(ctx context.Context, compiler *workflow.Compiler, resolvedFile string, opts compileWorkflowFileOptions) {
	if !result.validationResult.Valid {
		return
	}
	if result.skipMessage != "" {
		if !opts.jsonOutput {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(result.skipMessage))
		}
		result.success = true
		return
	}
	err := validateCompiledWorkflow(ctx, compiler, resolvedFile, CompileValidationOptions{
		Verbose:              opts.verbose && !opts.jsonOutput,
		NoEmit:               opts.noEmit,
		RunZizmorPerFile:     opts.zizmor && !opts.noEmit,
		RunPoutinePerFile:    opts.poutine && !opts.noEmit,
		Strict:               opts.strict,
		ValidateActionSHAs:   opts.validate && !opts.noEmit,
		deferActionCacheSave: true,
		FailOnWarnings:       opts.failOnWarnings,
	})
	if err != nil {
		result.fail("compilation_error", err)
		return
	}

	workflowData := result.workflowData
	if opts.validateSBOM && opts.noEmit {
		if err := validateCompileSBOMSource(result.lockFile, result.validationResult.compileResult); err != nil {
			result.fail("sbom_error", err)
			return
		}
	}
	result.success = true
	result.validationResult.workflowData = workflowData
	if !opts.noEmit {
		result.validationResult.CompiledFile = result.lockFile
	}

	// Collect labels for JSON output (used by create-labels maintenance operation)
	result.validationResult.Labels = extractSafeOutputLabels(workflowData)
	result.validationResult.WebhookSubscriptions = workflowData.Connectors.WebhookSubscriptions
	if opts.raiAssessment {
		result.validationResult.RAIAssessment = buildRAIAssessment(filepath.Base(resolvedFile), result.validationResult.compileResult.CompiledYAMLSHA256, workflowData)
		if !opts.jsonOutput {
			printRAIAssessment(result.validationResult.RAIAssessment)
		}
	}

	// Emit a compile-time guard-policy dry-run report in --strict mode.
	if !opts.jsonOutput {
		printGuardPolicyDryRunReport(filepath.Base(resolvedFile), workflowData, opts.strict)
	}

	compileWorkflowProcessorLog.Printf("Successfully processed workflow file: %s", resolvedFile)
}

// extractSafeOutputLabels collects all unique labels referenced by workflow configuration
// that should exist in the repository for the workflow to function correctly.
// Scans: safe-outputs labels (create-issue/create-discussion/create-pull-request/add-labels)
// and on.label_command trigger labels.
func extractSafeOutputLabels(data *workflow.WorkflowData) []string {
	if data == nil {
		return nil
	}

	seen := make(map[string]struct {
	})
	var labels []string

	addLabel := func(label string) {
		if label != "" && !setutil.Contains(seen, label) {
			seen[label] = struct {
			}{}
			labels = append(labels, label)
		}
	}

	so := data.SafeOutputs
	if so != nil {
		if so.CreateIssues != nil {
			for _, l := range so.CreateIssues.Labels {
				addLabel(l)
			}
			for _, l := range so.CreateIssues.AllowedLabels {
				addLabel(l)
			}
		}

		if so.CreateDiscussions != nil {
			for _, l := range so.CreateDiscussions.Labels {
				addLabel(l)
			}
			for _, l := range so.CreateDiscussions.AllowedLabels {
				addLabel(l)
			}
		}

		if so.CreatePullRequests != nil {
			for _, l := range so.CreatePullRequests.Labels {
				addLabel(l)
			}
			for _, l := range so.CreatePullRequests.AllowedLabels {
				addLabel(l)
			}
		}

		if so.AddLabels != nil {
			for _, l := range so.AddLabels.Allowed {
				addLabel(l)
			}
		}
	}

	for _, l := range data.Triggers.Commands.Label.Names {
		addLabel(l)
	}

	return labels
}
