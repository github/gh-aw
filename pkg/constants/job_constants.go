package constants

import "strings"

// JobName represents a GitHub Actions job identifier.
// This semantic type distinguishes job names from arbitrary strings,
// preventing mixing of job identifiers with other string types.
//
// Example usage:
//
//	const AgentJobName JobName = "agent"
//	func GetJob(name JobName) (*Job, error) { ... }
type JobName string

// String returns the string representation of the job name
func (j JobName) String() string {
	return string(j)
}

// IsValid returns true if the job name is non-empty
func (j JobName) IsValid() bool {
	return j != ""
}

// StepID represents a GitHub Actions step identifier.
// This semantic type distinguishes step IDs from arbitrary strings,
// preventing mixing of step identifiers with job names or other strings.
//
// Example usage:
//
//	const CheckMembershipStepID StepID = "check_membership"
//	func GetStep(id StepID) (*Step, error) { ... }
type StepID string

// String returns the string representation of the step ID
func (s StepID) String() string {
	return string(s)
}

// IsValid returns true if the step ID is non-empty
func (s StepID) IsValid() bool {
	return s != ""
}

// MCPServerID represents a built-in MCP server identifier.
// This semantic type distinguishes MCP server IDs from arbitrary strings,
// preventing accidental mixing of server identifiers with other string types.
//
// Example usage:
//
//	const SafeOutputsMCPServerID MCPServerID = "safeoutputs"
//	func GetServer(id MCPServerID) (*Server, error) { ... }
type MCPServerID string

// String returns the string representation of the MCP server ID
func (m MCPServerID) String() string {
	return string(m)
}

// Job name constants for GitHub Actions workflow jobs
const AgentJobName JobName = "agent"
const AdmissionJobName JobName = "admission"
const ActivationJobName JobName = "activation"
const PreActivationJobName JobName = "pre_activation"
const PreActivationHyphenJobName JobName = "pre-activation"
const DetectionJobName JobName = "detection"
const EvalsJobName JobName = "evals"
const SafeOutputsJobName JobName = "safe_outputs"
const SafeOutputsHyphenJobName JobName = "safe-outputs"
const UploadAssetsJobName JobName = "upload_assets"
const UploadCodeScanningJobName JobName = "upload_code_scanning_sarif"
const UploadCodeCoverageJobName JobName = "upload_code_coverage"
const ConclusionJobName JobName = "conclusion"
const ConclusionAdmissionJobName JobName = "conclusion_admission"
const GradersJobName JobName = "graders"
const StructuralDiffsJobName JobName = "structural_diffs"
const UnlockJobName JobName = "unlock"
const PushExperimentsStateJobName JobName = "push_experiments_state"
const ReportExperimentsJobName JobName = "report_experiments"
const PushEvalsStateJobName JobName = "push_evals_state"
const PushRepoMemoryJobName JobName = "push_repo_memory"
const PushRoutingHistoryJobName JobName = "push_routing_history"
const PushLedgerChangesJobName JobName = "push_ledger_changes"
const UpdateCacheMemoryJobName JobName = "update_cache_memory"
const UpdateDriveMemoryJobName JobName = "update_drive_memory"
const WorkQueueScheduleJobName JobName = "work_queue_schedule"

// AgentFailureStepName is the generated conclusion step that reports agent failures.
const AgentFailureStepName = "Handle agent failure"

// ThreatDetectionExecutionStepName is the external threat-detect engine step in the detection job.
const ThreatDetectionExecutionStepName = "Execute threat detection with AWF"

// EngineExecutionStepNamePrefix starts the name of every engine execution step that
// the compiler emits in the evals and detection jobs. The jobs API does not expose
// step ids, so gh aw audit identifies those steps by this prefix; the compiler
// enforces it through EngineExecutionStepName.
const EngineExecutionStepNamePrefix = "Execute "

// IsEngineExecutionStepName reports whether name follows the evals and detection
// engine execution step naming contract.
func IsEngineExecutionStepName(name string) bool {
	rest, found := strings.CutPrefix(name, EngineExecutionStepNamePrefix)
	return found && strings.TrimSpace(rest) != ""
}

// EngineExecutionStepName returns name unchanged when it follows the engine execution
// step naming contract, and otherwise prefixes it with EngineExecutionStepNamePrefix.
func EngineExecutionStepName(name string) string {
	if IsEngineExecutionStepName(name) {
		return name
	}
	return EngineExecutionStepNamePrefix + name
}

// DeferredPromptStepName identifies the generated agent step resolving deferred prompt bindings.
const DeferredPromptStepName = "Resolve deferred prompt expressions"

// DeferredPromptStepID anchors the compiler/linter contract for GH_AW_DEFERRED_* bindings.
const DeferredPromptStepID StepID = "resolve_deferred_prompt"

// KnownBuiltInJobNames contains all known built-in workflow job names (including aliases).
// It is used for O(1) membership checks when validating or filtering user-defined job
// names to avoid collisions with framework-generated jobs. For example, workflow code
// can check this map before treating a frontmatter jobs.<name> entry as a custom job.
var KnownBuiltInJobNames = map[string]struct{}{
	string(AgentJobName):               {},
	string(AdmissionJobName):           {},
	string(ActivationJobName):          {},
	string(PreActivationJobName):       {},
	string(PreActivationHyphenJobName): {},
	string(DetectionJobName):           {},
	string(EvalsJobName):               {},
	string(SafeOutputsJobName):         {},
	string(SafeOutputsHyphenJobName):   {},
	string(UploadAssetsJobName):        {},
	string(UploadCodeScanningJobName):  {},
	string(UploadCodeCoverageJobName):  {},
	string(ConclusionJobName):          {},
	string(ConclusionAdmissionJobName): {},
	string(GradersJobName):             {},
	string(StructuralDiffsJobName):     {},
	string(UnlockJobName):              {},
}

// MaintenanceJobDependencies contains generated maintenance jobs and their
// prerequisite jobs. Maintenance jobs are not built-in customization targets.
var MaintenanceJobDependencies = map[string]JobName{
	string(PushRepoMemoryJobName):       AgentJobName,
	string(UpdateCacheMemoryJobName):    AgentJobName,
	string(UpdateDriveMemoryJobName):    AgentJobName,
	string(PushLedgerChangesJobName):    AgentJobName,
	string(PushEvalsStateJobName):       AgentJobName,
	string(PushExperimentsStateJobName): ActivationJobName,
	string(ReportExperimentsJobName):    ConclusionJobName,
	string(PushRoutingHistoryJobName):   ConclusionJobName,
	string(WorkQueueScheduleJobName):    PreActivationJobName,
}

// IsCompilerOwnedJobName includes generated maintenance jobs, which are not
// built-in customization targets. Source-backed checks must distinguish authored
// jobs from these generated jobs rather than exempting maintenance names alone.
func IsCompilerOwnedJobName(name string) bool {
	if _, builtin := KnownBuiltInJobNames[name]; builtin {
		return true
	}
	_, maintenance := MaintenanceJobDependencies[name]
	return maintenance
}

// Artifact name constants
const SafeOutputArtifactName ArtifactName = "safe-output"
const AgentOutputArtifactName ArtifactName = "agent-output"

// AgentArtifactName is the name of the unified agent artifact that contains all agent job outputs,
// including safe outputs, agent output, engine logs, and other agent-related files.
const AgentArtifactName ArtifactName = "agent"

// AgentOutputFallbackArtifactName is the name of a small, dedicated artifact that contains
// only the processed agent output JSON and the raw safe-output NDJSON. Those files are also
// part of the large "agent" artifact, but that upload is best-effort (continue-on-error) and
// occasionally times out against blob storage. When it does, every safe output is silently
// dropped, so downstream jobs fall back to this tiny artifact instead.
const AgentOutputFallbackArtifactName ArtifactName = "agent-output-fallback"

// DetectionArtifactName is the artifact name for the threat detection log.
const DetectionArtifactName ArtifactName = "detection"

// EvalsArtifactName is the artifact name for the BinEval evaluation results.
const EvalsArtifactName ArtifactName = "evals"

// GradersArtifactName contains combined results from the isolated custom graders job.
const GradersArtifactName ArtifactName = "graders"

// EvalsResultFilename is the filename of the evaluation results JSONL file.
const EvalsResultFilename Filename = "evals.jsonl"

// EvalsStatusFilename is the filename of the run-level BinEval marker written instead of
// evals.jsonl when the evals judge did not start, failed, or produced no assistant response.
const EvalsStatusFilename Filename = "evals_status.json"

// EvalsBranchPrefix is the branch prefix used for durable eval result storage.
const EvalsBranchPrefix = "evals"

// RoutingJudgeQualityID and RoutingJudgeEnvironmentID are the built-in routing judge question IDs.
const (
	RoutingJudgeQualityID     = "routing_quality"
	RoutingJudgeEnvironmentID = "routing_environment"
)

// LegacyDetectionArtifactName is the old artifact name used before the rename.
// Kept for backward compatibility when downloading artifacts from older workflow runs.
const LegacyDetectionArtifactName ArtifactName = "threat-detection.log"

// AgentOutputFilename is the filename of the agent output JSON file
const AgentOutputFilename Filename = "agent_output.json"

// SafeOutputsFilename is the filename of the raw safe outputs NDJSON file copied to /tmp/gh-aw/
const SafeOutputsFilename Filename = "safeoutputs.jsonl"

// TokenUsageFilename is the filename of the aggregated token usage JSON file written to /tmp/gh-aw/
// by parse_token_usage.cjs. It is included in the agent artifact so third-party tools can
// consume structured token data without parsing the step summary or GITHUB_OUTPUT.
const TokenUsageFilename Filename = "agent_usage.json"

// GradersDirName holds the manifest and results computed by the conclusion job.
const GradersDirName ArtifactName = "graders"

// GraderManifestFilename is the filename of the grader manifest in the usage artifact.
// by trace_graders.cjs. Lists which graders were configured and their enabled state.
const GraderManifestFilename Filename = "grader_manifest.json"

// GraderResultsFilename is the filename of the normalized grader results JSON written to /tmp/gh-aw/agent/graders/
// by trace_graders.cjs. Contains deterministic metric values computed from trace files.
const GraderResultsFilename Filename = "grader_results.json"

// GradersDir is the directory where conclusion writes grader output files.
const GradersDir = TmpGhAwDir + "/usage/graders"

// GradersDirSlash is GradersDir with a trailing slash.
const GradersDirSlash = GradersDir + "/"

// GithubRateLimitsFilename is the filename of the GitHub API rate-limit log written to /tmp/gh-aw/.
// Each line is a JSON object recording the x-ratelimit-* headers (or rate-limit API snapshot)
// captured during github.rest API calls, enabling post-run analysis of rate-limit consumption.
const GithubRateLimitsFilename Filename = "github_rate_limits.jsonl"

// OtelJsonlFilename is the filename of the OTLP span mirror written to /tmp/gh-aw/
// by send_otlp_span.cjs. Each line is a full OTLP/HTTP JSON traces payload.
// Included in the agent artifact so spans are available without a live collector.
const OtelJsonlFilename Filename = "otel.jsonl"

// OtelMetricsJsonlFilename is the filename of the OTLP metrics mirror written to /tmp/gh-aw/.
const OtelMetricsJsonlFilename Filename = "otel-metrics.jsonl"

// OtlpExportErrorsFilename is the filename of the OTLP per-endpoint export failure log
// written to /tmp/gh-aw/ by send_otlp_span.cjs. Each line is a JSON object containing the
// collector host, optional status, and sanitized failure reason for one terminal export failure.
const OtlpExportErrorsFilename Filename = "otlp-export-errors.jsonl"

// ArtifactPrefixOutputName is the job output name that exposes the artifact name prefix.
// In workflow_call context, the prefix is a stable hash derived from the workflow inputs,
// ensuring artifact names are unique when the same workflow is called multiple times in
// the same workflow run (e.g. multiple jobs each calling the same reusable workflow).
// Empty string in non-workflow_call context.
const ArtifactPrefixOutputName = "artifact_prefix"

// ActivationArtifactName is the artifact name for the activation job output
// (aw_info.json and prompt.txt).
const ActivationArtifactName ArtifactName = "activation"

// InfoArtifactName is the artifact name for the agentic workflow run information
// uploaded by the activation job.
const InfoArtifactName ArtifactName = "info"

// ActivationStageAmbientFoldersStepName is the step name used to stage ambient
// folders before the activation artifact is packaged. It is a stable anchor
// used to determine the insertion point for jobs.activation.steps injected
// via built-in job step merging; keep it in sync with any renames of that
// step.
const ActivationStageAmbientFoldersStepName = "Stage ambient folders for activation artifact"

// ActivationUploadArtifactStepName is the step name used to upload the
// activation artifact. It is a stable anchor used to determine the insertion
// point for jobs.activation.steps injected via built-in job step merging;
// keep it in sync with any renames of that step.
const ActivationUploadArtifactStepName = "Upload activation artifact"

// ExperimentArtifactName is the artifact name for A/B experiment state
// uploaded by the activation job when experiments are declared in the frontmatter.
const ExperimentArtifactName ArtifactName = "experiment"

// UsageArtifactName is the compact artifact produced by the conclusion job with
// workflow-run metadata and token-usage files used by lightweight reporting paths.
const UsageArtifactName ArtifactName = "usage"

// UnifiedSessionArtifactName is the conclusion job's unarchived session download.
const UnifiedSessionArtifactName ArtifactName = "uas.jsonl"

// SafeOutputItemsArtifactName is the artifact name for the safe output items manifest.
// This artifact contains the JSONL manifest of all items created by safe output handlers
// and is uploaded by the safe_outputs job to avoid conflicting with the "agent" artifact
// that is already uploaded by the agent job.
const SafeOutputItemsArtifactName ArtifactName = "safe-outputs-items"

// TemporaryIdMapFilename is the filename of the temporary ID map JSON file written to /tmp/gh-aw/.
// This file contains a JSON object mapping temporary IDs (e.g., aw_abc123) to their resolved
// GitHub resource references ({repo, number}) for review and audit purposes.
// It is uploaded alongside the safe-output-items.jsonl manifest in the safe-outputs-items artifact.
const TemporaryIdMapFilename Filename = "temporary-id-map.json"

// SafeOutputErrorsFilename is the filename of the structured safe-output failure report
// written to /tmp/gh-aw/ by the safe-output handler manager whenever the "Process Safe Outputs"
// step fails. It records the error code, the gh-aw generated error message and the failing
// safe-output types, so failures stay diagnosable after the job logs expire.
// It is uploaded alongside the safe-output-items.jsonl manifest in the safe-outputs-items artifact.
const SafeOutputErrorsFilename = "safe-output-errors.json"

// SarifArtifactName is the artifact name used to transfer the SARIF file generated by
// the create_code_scanning_alert handler from the safe_outputs job to the
// upload_code_scanning_sarif job.  The safe_outputs job uploads the file under this name;
// the upload job downloads it and passes it to github/codeql-action/upload-sarif.
const SarifArtifactName ArtifactName = "code-scanning-sarif"

// SarifArtifactDownloadPath is the local path where the upload_code_scanning_sarif job
// downloads the SARIF artifact.  The file will be available at this path + the SARIF
// filename ("code-scanning-alert.sarif") after actions/download-artifact completes.
const SarifArtifactDownloadPath FilePath = "/tmp/gh-aw/sarif/"

// SarifFileName is the name of the SARIF file generated by create_code_scanning_alert.cjs
// and uploaded / downloaded as part of the code-scanning-sarif artifact.
const SarifFileName Filename = "code-scanning-alert.sarif"

// MCP server ID constants

// GitHubMCPServerID is the identifier for the GitHub MCP server.
// Using this constant provides a single source of truth for the GitHub MCP server
// identifier and makes refactoring easier.
const GitHubMCPServerID MCPServerID = "github"

const SafeOutputsMCPServerID MCPServerID = "safeoutputs"

// MCPScriptsMCPServerID is the identifier for the mcp-scripts MCP server
const MCPScriptsMCPServerID MCPServerID = "mcpscripts"

// MCPScriptsMCPVersion is the version of the mcp-scripts MCP server
const MCPScriptsMCPVersion = "1.0.0"

// AgenticWorkflowsMCPServerID is the identifier for the agentic-workflows MCP server
const AgenticWorkflowsMCPServerID MCPServerID = "agenticworkflows"

// Step IDs for pre-activation job
const CheckMembershipStepID StepID = "check_membership"
const CheckStopTimeStepID StepID = "check_stop_time"
const CheckSkipIfMatchStepID StepID = "check_skip_if_match"
const CheckSkipIfNoMatchStepID StepID = "check_skip_if_no_match"
const CheckCommandPositionStepID StepID = "check_command_position"
const RemoveTriggerLabelStepID StepID = "remove_trigger_label"
const GetTriggerLabelStepID StepID = "get_trigger_label"
const CheckRateLimitStepID StepID = "check_rate_limit"
const CheckCooldownStepID StepID = "check_cooldown"
const CheckWorkQueueBackoffStepID StepID = "check_work_queue_backoff"
const CheckSkipRolesStepID StepID = "check_skip_roles"
const CheckSkipBotsStepID StepID = "check_skip_bots"
const CheckSkipIfCheckFailingStepID StepID = "check_skip_if_check_failing"

// PreActivationAppTokenStepID is the step ID for the unified GitHub App token mint step
// emitted in the pre-activation job when on.github-app is configured alongside skip-if checks.
const PreActivationAppTokenStepID StepID = "pre-activation-app-token"

// ParseMCPGatewayStepID is the step ID for the MCP gateway log parsing step in the agent job.
// Its aic output is exposed as an agent job output for downstream reporting.
const ParseMCPGatewayStepID StepID = "parse-mcp-gateway"

// ParseTokenUsageStepID is the step ID for the token usage summary step in the agent job.
const ParseTokenUsageStepID StepID = "parse-token-usage"

// DetectAgentErrorsStepID is the step ID for the post-execution error detection step in the
// agent job. It runs on the host runner (outside the AWF sandbox container) so that it can
// write to GITHUB_OUTPUT, which is not accessible from inside the container. Any engine that
// provides a detection script (via GetErrorDetectionScriptId) will emit this step.
const DetectAgentErrorsStepID StepID = "detect-agent-errors"

// Output names for pre-activation job steps
const IsTeamMemberOutput = "is_team_member"
const StopTimeOkOutput = "stop_time_ok"
const SkipCheckOkOutput = "skip_check_ok"
const SkipNoMatchCheckOkOutput = "skip_no_match_check_ok"
const CommandPositionOkOutput = "command_position_ok"
const MatchedCommandOutput = "matched_command"
const RateLimitOkOutput = "rate_limit_ok"
const CooldownOkOutput = "cooldown_ok"
const WorkQueueBackoffOkOutput = "work_queue_backoff_ok"
const SkipRolesOkOutput = "skip_roles_ok"
const SkipBotsOkOutput = "skip_bots_ok"
const SkipIfCheckFailingOkOutput = "skip_if_check_failing_ok"
const ActivatedOutput = "activated"

// Rate limit defaults
const DefaultRateLimitMax = 5     // Default maximum runs per time window
const DefaultRateLimitWindow = 60 // Default time window in minutes (1 hour)
