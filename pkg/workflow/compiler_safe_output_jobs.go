package workflow

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var compilerSafeOutputJobsLog = logger.New("workflow:compiler_safe_output_jobs")

type outputJobInputs struct {
	routes       connectorRoutes
	checkouts    []detectionCheckout
	jobs         *JobManager
	order        *StepOrderTracker
	engines      engineBinding
	markdownPath string
}

func (c *compilation) assembleOutputJobs(in outputJobInputs, data *WorkflowData, jobName string, activation activationResult) error {
	if err := c.addStructuralDiffJob(in.jobs, data, activation.hasActivation); err != nil {
		return err
	}
	if err := c.buildSafeOutputsJobs(in, data, jobName, activation); err != nil {
		return fmt.Errorf("safe outputs jobs could not be built: %w. Check the safe-outputs configuration for valid job types", err)
	}
	return nil
}

// buildSafeOutputsJobs builds all safe output jobs based on the configuration in data.SafeOutputs.
// It creates a separate detection job (if threat detection is enabled), a consolidated safe_outputs
// job containing all safe output operations as steps, plus custom safe-jobs and the conclusion job.
// When call-workflow is configured, it also generates conditional `uses:` fan-out jobs
// (one per allowed worker workflow) that run after safe_outputs.
func (c *compilation) buildSafeOutputsJobs(in outputJobInputs, data *WorkflowData, jobName string, prompt activationResult) error {
	if data.SafeOutputs == nil {
		if len(data.Graders.CustomGraderIDs()) > 0 {
			return errors.New("custom graders require a conclusion job publishing the unified session")
		}
		compilerSafeOutputJobsLog.Print("No safe outputs configured, skipping safe outputs jobs")
		return nil
	}
	compilerSafeOutputJobsLog.Print("Building safe outputs jobs")

	// Detection is always enabled for safe-outputs workflows unless threat-detection is explicitly
	// disabled (threat-detection: false) or the engine is disabled with no custom steps
	// (threat-detection: { engine: false } with no steps). ThreatDetection is nil only when
	// explicitly disabled. When engine is false with no custom steps, the detection job has
	// nothing to run so it is skipped entirely.
	threatDetectionEnabled := IsDetectionJobEnabled(data.SafeOutputs)
	if err := c.addSafeOutputDetectionJob(in, data, threatDetectionEnabled, prompt); err != nil {
		return err
	}
	safeOutputJobNames, err := c.buildPrimarySafeOutputJobs(in, data, jobName, threatDetectionEnabled)
	if err != nil {
		return err
	}
	uploadJobs, err := c.buildSafeOutputUploadJobs(in, data, jobName, threatDetectionEnabled)
	if err != nil {
		return err
	}
	safeOutputJobNames = append(safeOutputJobNames, uploadJobs...)
	callWorkflowJobNames, err := c.buildCallWorkflowJobs(in, data)
	if err != nil {
		return fmt.Errorf("failed to build call-workflow fan-out jobs: %w", err)
	}
	safeOutputJobNames = append(safeOutputJobNames, callWorkflowJobNames...)
	compilerSafeOutputJobsLog.Printf("Added %d call-workflow fan-out jobs", len(callWorkflowJobNames))
	return c.addSafeOutputConclusionJobs(in, data, jobName, safeOutputJobNames, threatDetectionEnabled)
}

func (c *compilation) addSafeOutputDetectionJob(in outputJobInputs, data *WorkflowData, enabled bool, prompt activationResult) error {
	// Build the separate detection job. Detection runs by default for all safe-outputs workflows
	// and is only skipped when ThreatDetection is nil (i.e. threat-detection: false was set).
	// The detection job runs after the agent job, downloads the agent artifact,
	// and outputs detection_success and detection_conclusion for downstream jobs.
	if enabled {
		detectionJob, err := c.assembleDetectionJob(in.engines, data, prompt, in.checkouts)
		if err != nil {
			return fmt.Errorf("failed to build detection job: %w", err)
		}
		if detectionJob != nil {
			if err := in.jobs.AddJob(detectionJob); err != nil {
				return fmt.Errorf("failed to add detection job: %w", err)
			}
			compilerSafeOutputJobsLog.Print("Added separate detection job")
		}
	}
	return nil
}

func (c *compilation) buildPrimarySafeOutputJobs(in outputJobInputs, data *WorkflowData, jobName string, threatDetectionEnabled bool) ([]string, error) {
	// Track safe output job names to establish dependencies for conclusion job
	var safeOutputJobNames []string
	var preparedJobs []string
	if isWorkQueueParticipant(data) {
		var err error
		preparedJobs, err = c.buildWorkQueuePreparedAdapterJobs(in, data, threatDetectionEnabled)
		if err != nil {
			return nil, fmt.Errorf("failed to build trusted Claim adapter preparation: %w", err)
		}
	}

	// Build consolidated safe outputs job containing all safe output operations as steps
	consolidatedJob, consolidatedStepNames, err := c.assembleConsolidatedSafeOutputsJob(in, data, jobName)
	if err != nil {
		return nil, fmt.Errorf("failed to build consolidated safe outputs job: %w", err)
	}
	if consolidatedJob != nil {
		addWorkQueuePreparedAdapterNeeds(consolidatedJob, preparedJobs)
		if err := in.jobs.AddJob(consolidatedJob); err != nil {
			return nil, fmt.Errorf("failed to add consolidated safe outputs job: %w", err)
		}
		safeOutputJobNames = append(safeOutputJobNames, consolidatedJob.Name)
		compilerSafeOutputJobsLog.Printf("Added consolidated safe outputs job with %d steps: %v", len(consolidatedStepNames), consolidatedStepNames)
	}

	// Build safe-jobs if configured
	// Safe-jobs should depend on agent job (always) AND detection job (if threat detection is enabled)
	// These custom safe-jobs should also be included in the conclusion job's dependencies
	safeJobNames := preparedJobs
	if !isWorkQueueParticipant(data) {
		safeJobNames, err = c.buildSafeJobs(in, data, threatDetectionEnabled)
		if err != nil {
			return nil, fmt.Errorf("failed to build safe-jobs: %w", err)
		}
	}
	// Add custom safe-job names to the list of safe output jobs
	safeOutputJobNames = append(safeOutputJobNames, safeJobNames...)
	compilerSafeOutputJobsLog.Printf("Added %d custom safe-job names to conclusion dependencies", len(safeJobNames))
	return safeOutputJobNames, nil
}

func (c *compilation) outputPlacement(data *WorkflowData) stateJobPlacement {
	return stateJobPlacement{runsOn: c.formatFrameworkJobRunsOn(data), environment: resolveSafeOutputsEnvironment(data)}
}

func (services *compilerServices) outputAuthorizationEnv(root string, report *diagnostics.Reporter, trial trialPolicy, installed string, data *WorkflowData, markdownPath string) map[string]string {
	if !safeoutputs.SafeOutputAuthorizationEnabled(data.SafeOutputs) {
		return nil
	}
	return services.buildJobLevelSafeOutputEnvVars(root, report, trial, installed, data, markdownPath)
}

func (c *compilation) buildSafeOutputUploadJobs(in outputJobInputs, data *WorkflowData, jobName string, threatDetectionEnabled bool) ([]string, error) {
	var safeOutputJobNames []string
	// Build upload_assets job as a separate job if configured
	// This needs to be separate from the consolidated safe_outputs job because it requires:
	// 1. Git configuration for pushing to orphaned branches
	// 2. Checkout with proper credentials
	// 3. Different permissions (contents: write)
	if data.SafeOutputs != nil && data.SafeOutputs.UploadAssets != nil && !isWorkQueueParticipant(data) {
		compilerSafeOutputJobsLog.Print("Building separate upload_assets job")
		uploadAssetsJob, err := c.assembleUploadAssetsJob(in, data, jobName, threatDetectionEnabled)
		if err != nil {
			return nil, fmt.Errorf("failed to build upload_assets job: %w", err)
		}
		if err := in.jobs.AddJob(uploadAssetsJob); err != nil {
			return nil, fmt.Errorf("failed to add upload_assets job: %w", err)
		}
		safeOutputJobNames = append(safeOutputJobNames, uploadAssetsJob.Name)
		compilerSafeOutputJobsLog.Printf("Added separate upload_assets job")
	}

	// Build upload_code_scanning_sarif job as a separate job if create-code-scanning-alert is configured.
	// This job runs after safe_outputs and only when the safe_outputs job exported a SARIF file.
	// It is separate to avoid the checkout step (needed to restore HEAD to github.sha) from
	// interfering with other safe-output operations in the consolidated safe_outputs job.
	if data.SafeOutputs != nil && data.SafeOutputs.CreateCodeScanningAlerts != nil &&
		!isWorkQueueParticipant(data) &&
		!safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), data.SafeOutputs.CreateCodeScanningAlerts.Staged) {
		compilerSafeOutputJobsLog.Print("Building separate upload_code_scanning_sarif job")
		codeScanningJob := c.assembleCodeScanningUploadJob(data)
		if err := in.jobs.AddJob(codeScanningJob); err != nil {
			return nil, fmt.Errorf("failed to add upload_code_scanning_sarif job: %w", err)
		}
		safeOutputJobNames = append(safeOutputJobNames, codeScanningJob.Name)
		compilerSafeOutputJobsLog.Printf("Added separate upload_code_scanning_sarif job")
	}

	// Build upload_code_coverage job as a separate job if upload-code-coverage is configured.
	// This job runs after safe_outputs and only when the safe_outputs job exported a coverage
	// file. It is separate so the real actions/upload-code-coverage action can be invoked with
	// its own dedicated permissions (code-quality: write) without affecting other safe-output
	// operations in the consolidated safe_outputs job.
	if data.SafeOutputs != nil && data.SafeOutputs.UploadCodeCoverage != nil &&
		!isWorkQueueParticipant(data) &&
		!safeoutputs.IsHandlerStaged(safeoutputs.TemplatableBoolIsTrue(data.SafeOutputs.Staged), data.SafeOutputs.UploadCodeCoverage.Staged) {
		compilerSafeOutputJobsLog.Print("Building separate upload_code_coverage job")
		codeCoverageJob, err := c.assembleUploadCodeCoverageJob(in, data, jobName)
		if err != nil {
			return nil, fmt.Errorf("failed to build upload_code_coverage job: %w", err)
		}
		if err := in.jobs.AddJob(codeCoverageJob); err != nil {
			return nil, fmt.Errorf("failed to add upload_code_coverage job: %w", err)
		}
		safeOutputJobNames = append(safeOutputJobNames, codeCoverageJob.Name)
		compilerSafeOutputJobsLog.Printf("Added separate upload_code_coverage job")
	}
	return safeOutputJobNames, nil
}

func (c *compilation) addSafeOutputConclusionJobs(in outputJobInputs, data *WorkflowData, jobName string, safeOutputJobNames []string, threatDetectionEnabled bool) error {
	// Build dedicated unlock job if lock-for-agent is enabled
	// This job is separate from conclusion to ensure it always runs, even if other jobs fail
	// It depends on agent and detection (if enabled) to run after workflow execution completes
	unlockJob, err := c.prepareUnlockJob(in.engines, data, threatDetectionEnabled)
	if err != nil {
		return fmt.Errorf("failed to build unlock job: %w", err)
	}
	if unlockJob != nil {
		if err := in.jobs.AddJob(unlockJob); err != nil {
			return fmt.Errorf("failed to add unlock job: %w", err)
		}
		compilerSafeOutputJobsLog.Print("Added dedicated unlock job")
	}

	conclusionJob, err := c.assembleConclusionJob(in, data, jobName, safeOutputJobNames)
	if err != nil {
		return fmt.Errorf("failed to build conclusion job: %w", err)
	}
	if conclusionJob != nil {
		// If unlock job exists, conclusion should depend on it to run after unlock completes
		if unlockJob != nil {
			conclusionJob.Needs = append(conclusionJob.Needs, "unlock")
			compilerSafeOutputJobsLog.Printf("Added unlock job dependency to conclusion job")
		}
		// If push_repo_memory job exists, conclusion should depend on it
		// Check if the job was already created (it's created in buildJobs)
		if _, exists := in.jobs.GetJob("push_repo_memory"); exists {
			conclusionJob.Needs = append(conclusionJob.Needs, "push_repo_memory")
			compilerSafeOutputJobsLog.Printf("Added push_repo_memory dependency to conclusion job")
		}
		if err := in.jobs.AddJob(conclusionJob); err != nil {
			return fmt.Errorf("failed to add conclusion job: %w", err)
		}
		graders, err := c.newGraderJobInput(data)
		if err != nil {
			return err
		}
		if graders != nil {
			if err := in.jobs.AddJob(buildCustomGradersJob(c.references().generated, c.prepareGraderSetup(graders), graders)); err != nil {
				return fmt.Errorf("failed to add custom graders job: %w", err)
			}
		}
	}

	return nil
}

// buildCallWorkflowJobs generates one conditional `uses:` job per workflow in the
// call-workflow allowlist. Each job:
//   - depends on safe_outputs
//   - has an `if:` that checks needs.safe_outputs.outputs.call_workflow_name
//   - uses: the relative path to the worker's .lock.yml (or .yml)
//   - forwards declared workflow_call inputs in `with:` so worker steps can reference inputs.<name> directly:
//   - non-payload inputs: `fromJSON(needs.safe_outputs.outputs.call_workflow_payload).<name>`
//   - `payload` is forwarded as the raw transport only when the worker declares it
//     (GitHub Actions rejects undeclared inputs)
//   - inherits all caller secrets via `secrets: inherit`
//   - includes a job-level `permissions:` block equal to the union of the
//     caller's declared permissions and the called worker's required permissions
//   - adds a help comment explaining why imported worker permissions appear on
//     the call job and where to review them in the worker workflow source
//
// Returns the names of all generated jobs so they can be added to the conclusion
// job's `needs` list.
func (c *compilation) buildCallWorkflowJobs(in outputJobInputs, data *WorkflowData) ([]string, error) {
	if data.SafeOutputs == nil || data.SafeOutputs.CallWorkflow == nil {
		return nil, nil
	}

	config := data.SafeOutputs.CallWorkflow
	if len(config.Workflows) == 0 {
		return nil, nil
	}

	compilerSafeOutputJobsLog.Printf("Building %d call-workflow fan-out jobs", len(config.Workflows))

	var jobNames []string

	for _, workflowName := range config.Workflows {
		callJob, err := c.buildCallWorkflowJob(in.jobs, data, workflowName, in.markdownPath)
		if err != nil {
			return nil, err
		}
		// Reusable calls render no steps; dry-run placeholders have one inert step.
		callJob.steps.Reserve(preStepsAt(callJob.steps.Len())...)
		authorizationJob, err := c.buildCallWorkflowLaunchAuthorization(in, data, workflowName, callJob)
		if err != nil {
			return nil, err
		}
		if authorizationJob != nil {
			if err := in.jobs.AddJob(authorizationJob); err != nil {
				return nil, err
			}
			jobNames = append(jobNames, authorizationJob.Name)
		}
		if err := in.jobs.AddJob(callJob); err != nil {
			return nil, fmt.Errorf("failed to add call-workflow job '%s': %w", callJob.Name, err)
		}
		jobNames = append(jobNames, callJob.Name)
		compilerSafeOutputJobsLog.Printf("Added call-workflow job: %s (uses: %s)", callJob.Name, callJob.Uses)
	}
	return jobNames, nil
}

func (c *compilation) buildCallWorkflowJob(jobs *JobManager, data *WorkflowData, workflowName, markdownPath string) (*Job, error) {
	// Build the job name: "call-{sanitized-workflow-name}"
	// sanitizeJobName normalizes underscores and periods to hyphens.
	sanitizedName := sanitizeJobName(workflowName)
	jobName := "call-" + sanitizedName

	// Determine the relative path to the worker workflow file
	workflowPath, ok := data.SafeOutputs.CallWorkflow.WorkflowFiles[workflowName]
	if !ok || workflowPath == "" {
		// Fallback: construct path from name
		workflowPath = fmt.Sprintf("./.github/workflows/%s.lock.yml", workflowName)
	}

	// Build the with: block. Forward one entry per declared workflow_call input
	// on the worker, derived from the payload, so that worker steps can reference
	// inputs.<name> directly without parsing JSON. The canonical `payload`
	// envelope is only forwarded when the worker explicitly declares a `payload`
	// input; GitHub Actions rejects a `uses:` step that passes an input the
	// called workflow does not declare, so it must not be added unconditionally.
	inputs, err := buildCallWorkflowInputs(&c.settings.workflowReads, workflowName, markdownPath, jobName, c.settings.getSharedImportCache())
	if err != nil {
		return nil, err
	}
	disabled := c.settings.dryRunEffects().DisableCustomJobs
	var access workerAccess
	if !disabled {
		access.secrets = callWorkflowSecrets(&c.settings.workflowReads, jobName, workflowName, markdownPath)
		if err := prepareCallWorkflowPermissions(&c.settings.workflowReads, c.settings.getSharedImportCache(), &access, data.Permissions, jobName, workflowName, markdownPath); err != nil {
			return nil, err
		}
	}
	callJob := newCallWorkflowJob(jobName, workflowName, workflowPath, inputs, access)
	if disabled {
		callJob.Needs = []string{"safe_outputs"}
		// Preserve dependency/output metadata before stripping the call. An inert
		// job invokes no worker, so importing its secrets or permissions is unsafe
		// and unnecessary; placeholders need neither credential postprocessing.
		callJob.Outputs = dryRunReferencedOutputs(data.Triggers.YAML, data.Jobs, jobs.GetAllJobs())[jobName]
		makeDryRunJobInert(callJob, c.dryRunPlaceholderRunsOn(data, callJob))
	}
	return callJob, nil
}

type workerAccess struct {
	secrets     map[string]string
	permissions *Permissions
	comment     string
}

func newCallWorkflowJob(jobName, workflowName, workflowPath string, inputs map[string]any, access workerAccess) *Job {
	return &Job{
		Name: jobName,
		Actions: &actions.Job{
			If: actions.Binary{
				Left: actions.OutputRef{
					Job:  "safe_outputs",
					Name: "call_workflow_name",
				},
				Operator: "==",
				Right:    actions.Literal(workflowName),
			},
		},
		Uses:               workflowPath,
		With:               inputs,
		Secrets:            access.secrets,
		SecretsInherit:     access.secrets == nil,
		Permissions:        access.permissions,
		PermissionsComment: access.comment,
	}
}

func buildCallWorkflowInputs(reads *workflowReadRecorder, workflowName, markdownPath, jobName string, caches ...*parser.ImportCache) (map[string]any, error) {
	with := make(map[string]any)
	if markdownPath != "" {
		fileResult, findErr := findWorkflowFile(reads, workflowName, markdownPath)
		if findErr != nil {
			return nil, fmt.Errorf("finding worker workflow %q: %w", workflowName, findErr)
		} else {
			var workflowInputs map[string]any
			var inputErr error
			switch {
			case fileResult.lockExists:
				workflowInputs, inputErr = extractWorkflowCallInputs(fileResult.lockPath)
			case fileResult.ymlExists:
				workflowInputs, inputErr = extractWorkflowCallInputs(fileResult.ymlPath)
			case fileResult.mdExists:
				workflowInputs, inputErr = extractMDWorkflowCallInputs(fileResult.mdPath, caches...)
			default:
				compilerSafeOutputJobsLog.Printf("Warning: no worker file found for '%s'; "+
					"typed inputs will not be forwarded in the with: block.", workflowName)
			}
			if inputErr != nil {
				return nil, fmt.Errorf("extracting workflow_call inputs for %q: %w", workflowName, inputErr)
			} else if workflowInputs != nil {
				typedInputCount := 0
				for inputName := range workflowInputs {
					if inputName == "payload" {
						// The worker explicitly declares the canonical payload
						// envelope input; forward the raw transport rather than a
						// fromJSON expression.
						with["payload"] = "${{ needs.safe_outputs.outputs.call_workflow_payload }}"
						continue
					}
					with[inputName] = buildCallWorkflowInputExpression(inputName)
					typedInputCount++
				}
				compilerSafeOutputJobsLog.Printf("Forwarding %d typed inputs for call-workflow job '%s'", typedInputCount, jobName)
			}

		}
	}

	return with, nil
}

func callWorkflowSecrets(reads *workflowReadRecorder, jobName, workflowName, markdownPath string) map[string]string {
	// Infer the minimal set of secrets required by the worker workflow so we can
	// pass them explicitly instead of using secrets: inherit. This requires the
	// worker to have been compiled with on.workflow_call.secrets declarations.
	// If the worker has not yet been compiled (no .lock.yml/.yml), or declares no
	// secrets, fall back to secrets: inherit for backward compatibility.
	if markdownPath != "" {
		workerSecrets, secretsErr := extractCallWorkflowSecrets(reads, workflowName, markdownPath)
		if secretsErr != nil {
			compilerSafeOutputJobsLog.Printf("Warning: could not extract secrets for call-workflow job '%s': %v. "+
				"Falling back to secrets: inherit.", jobName, secretsErr)
			return nil
		} else if len(workerSecrets) == 0 {
			// No secrets were extracted from the worker. This can mean either the
			// worker declares no workflow_call secrets or its compiled file was not
			// found yet. Fall back to secrets: inherit for backward compatibility.
			compilerSafeOutputJobsLog.Printf("No workflow_call secrets could be extracted for worker '%s' "+
				"(worker may declare none or its compiled file may not exist yet); using secrets: inherit", workflowName)
			return nil
		} else {
			// Map each declared secret explicitly.
			secrets := make(map[string]string, len(workerSecrets))
			for _, s := range workerSecrets {
				secrets[s] = fmt.Sprintf("${{ secrets.%s }}", s)
			}
			compilerSafeOutputJobsLog.Printf("Mapped %d explicit secrets for call-workflow job '%s'", len(workerSecrets), jobName)
			return secrets
		}
	} else {
		return nil
	}
}

func prepareCallWorkflowPermissions(reads *workflowReadRecorder, cache *parser.ImportCache, access *workerAccess, callerPerms *Permissions, jobName, workflowName, markdownPath string) error {
	// Compute the call-<worker> job's permission envelope as the union of:
	//   1. The caller's own declared permissions (the base scope the caller controls).
	//   2. The worker's job-level permissions (the minimum the worker needs to run).
	// GitHub validates reusable workflow calls against the caller job's declared
	// permissions and rejects the run at startup when the caller grants less than
	// the worker requires. Taking the union ensures the call job always holds a
	// sufficient grant without requiring the caller's markdown to enumerate every
	// permission the worker needs.

	effectivePerms := callerPerms.Clone()
	var importedPerms *callWorkflowPermissionImport
	var permErr error
	if markdownPath != "" {
		importedPerms, permErr = extractCallWorkflowPermissionImport(reads, workflowName, markdownPath, cache)
		if permErr != nil {
			return fmt.Errorf("extracting worker permissions for call-workflow job %q: %w", jobName, permErr)
		} else if importedPerms != nil && importedPerms.permissions != nil {
			// Compute the union by merging caller and worker permissions into a
			// fresh map-based Permissions. Starting from a blank slate (rather
			// than a clone of callerPerms) ensures shorthand values like
			// "read-all" are correctly expanded before the worker's explicit
			// scopes are merged on top — cloning a shorthand Permissions and then
			// merging a map into it would clear the shorthand field without first
			// expanding it, silently dropping the caller's baseline grant.
			merged := permissions.New()
			merged.Merge(callerPerms)
			merged.Merge(importedPerms.permissions)
			effectivePerms = merged
			compilerSafeOutputJobsLog.Printf("Merged caller and worker permissions for call-workflow job '%s'", jobName)
		}
	}

	if effectivePerms.HasJobPermissions() && !effectivePerms.IsExplicitEmpty() {
		access.comment = buildCallWorkflowPermissionsComment(workflowName, importedPerms)
		access.permissions = effectivePerms
	}

	return nil
}

func buildCallWorkflowInputExpression(inputName string) string {
	payloadExpr := "fromJSON(needs.safe_outputs.outputs.call_workflow_payload)"
	if isBareActionsIdentifier(inputName) {
		return fmt.Sprintf("${{ %s.%s }}", payloadExpr, inputName)
	}

	escapedInputName := escapeActionsSingleQuotedString(inputName)
	return fmt.Sprintf("${{ %s['%s'] }}", payloadExpr, escapedInputName)
}

// isBareActionsIdentifier reports whether a name can be safely referenced via
// dot access in GitHub Actions expressions (letters/underscore followed by
// letters, digits, or underscore).
func isBareActionsIdentifier(name string) bool {
	if name == "" {
		return false
	}

	for i, r := range name {
		if i == 0 {
			if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
				return false
			}
			continue
		}

		if r != '_' && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}

	return true
}
