# constants Package

> Shared semantic types, runtime defaults, and named constants used throughout `gh-aw`.

## Overview

The `constants` package centralizes stable identifiers and configuration defaults that are referenced across workflow compilation, runtime setup, engine integration, sandboxing, artifact handling, and validation. It defines semantic string and integer wrapper types such as `EngineName`, `FeatureFlag`, `JobName`, `StepID`, `Version`, and `DocURL` so call sites can express intent more clearly than with untyped primitives alone.

The package also acts as the authoritative source for the generated workflow contract: built-in job names, artifact names, environment variable names, file-system layout, AWF paths, MCP defaults, supported engines, default tool allowlists, and pinned dependency versions. Most values are plain exported constants or variables because they are consumed from many packages and are expected to remain compile-time visible.

## Public API

### Types

| Type | Kind | Description |
|------|------|-------------|
| `ArtifactName` | alias | Semantic string type for GitHub Actions artifact names (`actions/upload-artifact`/`download-artifact`), distinct from filenames or file paths. |
| `CommandPrefix` | alias | Semantic string type for user-facing CLI command prefixes. |
| `DocURL` | alias | Semantic string type for documentation URLs used in validation and help messages. |
| `EngineName` | alias | Semantic string type for AI engine identifiers such as `copilot` and `claude`. |
| `EngineOption` | struct | Display and secret metadata for a selectable engine. |
| `FeatureFlag` | alias | Semantic string type for workflow feature flag identifiers. |
| `Filename` | alias | Semantic string type for a file's base name (without a directory path), distinct from `FilePath` and `ArtifactName`. |
| `FilePath` | alias | Semantic string type for a filesystem (or GitHub Actions expression) path to a file or directory, distinct from `Filename`. |
| `JobName` | alias | Semantic string type for built-in GitHub Actions job names. |
| `LineLength` | alias | Semantic integer type for formatting thresholds. |
| `MCPServerID` | alias | Semantic string type for built-in MCP server identifiers. |
| `ModelName` | alias | Semantic string type for AI model identifiers. |
| `StepID` | alias | Semantic string type for GitHub Actions step identifiers. |
| `SystemSecretSpec` | struct | Metadata describing a non-engine-specific secret. |
| `URL` | alias | Semantic string type for general URLs. |
| `Version` | alias | Semantic string type for version pins and minimum-version gates. |
| `WorkflowID` | alias | Semantic string type for workflow basenames without the `.md` suffix. |

### Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `GetAllEngineSecretNames` | `func GetAllEngineSecretNames() []string` | Returns the deduplicated union of engine primary secrets, alternative secrets, and system secrets. |
| `GetEngineOption` | `func GetEngineOption(engineValue string) *EngineOption` | Returns the configured engine option for an engine value, or `nil` when none exists. |
| `GetWorkflowDir` | `func GetWorkflowDir() string` | Returns the workflow directory, honoring `GH_AW_WORKFLOWS_DIR` and normalizing path separators to `/`. |
| `EngineExecutionStepName` | `func EngineExecutionStepName(name string) string` | Returns `name` unchanged when it follows the engine execution-step naming contract; otherwise adds the required prefix. |
| `IsCompilerOwnedJobName` | `func IsCompilerOwnedJobName(name string) bool` | Reports whether a job name is owned by the compiler, including generated maintenance jobs. |
| `IsEngineExecutionStepName` | `func IsEngineExecutionStepName(name string) bool` | Reports whether a name follows the evals or detection engine execution-step naming contract. |

### Constants

| Constant | Type | Value | Description |
|----------|------|-------|-------------|
| `CLIExtensionPrefix` | `CommandPrefix` | `"gh aw"` | Canonical user-facing CLI prefix. |
| `ExpressionBreakThreshold` | `LineLength` | `100` | Preferred break point for wrapping long expressions. |
| `MaxExpressionLineLength` | `LineLength` | `120` | Maximum single-line expression length before wrapping. |
| `DefaultEngine` | `EngineName` | `CopilotEngine` | Default engine when workflows do not specify one. |
| `DefaultCopilotVersion` | `Version` | `"1.0.115"` | Default pinned version of the GitHub Copilot CLI. |
| `CopilotEngine` | `EngineName` | `"copilot"` | GitHub Copilot engine identifier. |
| `ClaudeEngine` | `EngineName` | `"claude"` | Claude engine identifier. |
| `CodexEngine` | `EngineName` | `"codex"` | Codex engine identifier. |
| `GeminiEngine` | `EngineName` | `"gemini"` | Gemini engine identifier. |
| `PiEngine` | `EngineName` | `"pi"` | Pi engine identifier. |
| `MCPScriptsFeatureFlag` | `FeatureFlag` | `"mcp-scripts"` | Enables mcp-scripts workflow support. |
| `MCPGatewayFeatureFlag` | `FeatureFlag` | `"mcp-gateway"` | Enables MCP gateway workflow support. |
| `DisableXPIAPromptFeatureFlag` | `FeatureFlag` | `"disable-xpia-prompt"` | Disables the XPIA prompt path. |
| `DIFCProxyFeatureFlag` | `FeatureFlag` | `"difc-proxy"` | Deprecated integrity proxy flag kept for compatibility. |
| `AwfDiagnosticLogsFeatureFlag` | `FeatureFlag` | `"awf-diagnostic-logs"` | Enables AWF failure diagnostics capture. |
| `ByokCopilotFeatureFlag` | `FeatureFlag` | `"byok-copilot"` | Deprecated legacy Copilot BYOK flag. |
| `IntegrityReactionsFeatureFlag` | `FeatureFlag` | `"integrity-reactions"` | Enables reaction-based integrity promotion and demotion. |
| `GroupConcurrencyQueueFeatureFlag` | `FeatureFlag` | `"group-concurrency-queue"` | Controls whether generated group concurrency uses `queue: max`. |
| `DangerouslyDisableSandboxAgentFeatureFlag` | `FeatureFlag` | `"dangerously-disable-sandbox-agent"` | Required to allow `sandbox.agent: false`. |
| `DangerouslyAllowRolesReadAndPullRequestTargetFeatureFlag` | `FeatureFlag` | `"dangerously-allow-roles-read-and-pull-request-target"` | Suppresses the non-strict warning for `pull_request_target` with `on.roles` containing `read` or `all`. |
| `DangerouslyAllowPullRequestTargetForksAllFeatureFlag` | `FeatureFlag` | `"dangerously-allow-pull-request-target-forks-all"` | Allows unrestricted `pull_request_target` fork admission in strict mode; the warning remains. |
| `GHAWDetectionFeatureFlag` | `FeatureFlag` | `"gh-aw-detection"` | Deprecated no-op; newly compiled workflows always use bundled threat detection. |
| `AgentJobName` | `JobName` | `"agent"` | Built-in agent job identifier. |
| `ActivationJobName` | `JobName` | `"activation"` | Built-in activation job identifier. |
| `PreActivationJobName` | `JobName` | `"pre_activation"` | Built-in pre-activation job identifier. |
| `PreActivationHyphenJobName` | `JobName` | `"pre-activation"` | Hyphenated compatibility alias for the pre-activation job. |
| `CheckMembershipStepID` | `StepID` | `"check_membership"` | Step identifier for checking workflow membership during pre-activation. |
| `DetectionJobName` | `JobName` | `"detection"` | Built-in detection job identifier. |
| `EvalsJobName` | `JobName` | `"evals"` | Built-in evals job identifier. |
| `SafeOutputsJobName` | `JobName` | `"safe_outputs"` | Built-in safe-outputs job identifier. |
| `SafeOutputsHyphenJobName` | `JobName` | `"safe-outputs"` | Hyphenated compatibility alias for the safe-outputs job. |
| `UploadAssetsJobName` | `JobName` | `"upload_assets"` | Built-in asset-upload job identifier. |
| `UploadCodeScanningJobName` | `JobName` | `"upload_code_scanning_sarif"` | Built-in SARIF upload job identifier. |
| `UploadCodeCoverageJobName` | `JobName` | `"upload_code_coverage"` | Built-in code-coverage upload job identifier. |
| `ConclusionJobName` | `JobName` | `"conclusion"` | Built-in conclusion job identifier. |
| `ConclusionAdmissionJobName` | `JobName` | `"conclusion_admission"` | Isolated conclusion-admission callback job identifier. |
| `UnlockJobName` | `JobName` | `"unlock"` | Built-in unlock job identifier. |
| `GitHubMCPServerID` | `MCPServerID` | `"github"` | Built-in GitHub MCP server identifier. |
| `SafeOutputsMCPServerID` | `MCPServerID` | `"safeoutputs"` | Built-in safe-outputs MCP server identifier. |
| `MCPScriptsMCPServerID` | `MCPServerID` | `"mcpscripts"` | Built-in mcp-scripts MCP server identifier. |
| `AgenticWorkflowsMCPServerID` | `MCPServerID` | `"agenticworkflows"` | Built-in agentic-workflows MCP server identifier. |
| `MCPScriptsMCPVersion` | untyped `string` | `"1.0.0"` | Version identifier for the mcp-scripts MCP server. |
| `DefaultMCPRegistryURL` | `URL` | `"https://api.mcp.github.com/v0.1"` | Default MCP registry endpoint. |
| `PublicGitHubHost` | `URL` | `"https://github.com"` | Canonical public GitHub host. |
| `GitHubCopilotMCPDomain` | untyped `string` | `"api.githubcopilot.com"` | Hosted GitHub MCP server domain used by remote mode. |
| `OtelMetricsJsonlFilename` | `Filename` | `"otel-metrics.jsonl"` | Filename of the OTLP metrics mirror written to `/tmp/gh-aw/`. |
| `DocsEnginesURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/engines.md"` | Engines reference documentation URL. |
| `DocsToolsURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/tools.md"` | Tools reference documentation URL. |
| `DocsGitHubToolsURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/tools.md#github-tools-github"` | GitHub tools subsection URL. |
| `DocsPermissionsURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/permissions.md"` | Permissions reference URL. |
| `DocsNetworkURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/network.md"` | Network reference URL. |
| `DocsSandboxURL` | `DocURL` | `"https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/sandbox.md"` | Sandbox reference URL. |
| `AWFHomeMinVersion` | `Version` | `"v0.29.15"` | Minimum AWF version supporting the `--home` flag. |
| `AWFSteeringWithoutBudgetMinVersion` | `Version` | `"v0.29.12"` | First AWF version enabling credit and timeout notices when no per-run credit budget is set. |
| `StructuralDiffsJobName` | `JobName` | `"structural_diffs"` | Built-in structural-diffs job identifier. |
| `UnifiedSessionArtifactName` | `ArtifactName` | `"uas.jsonl"` | Unarchived unified session artifact downloaded by the conclusion job. |
| `WorkQueueScheduleJobName` | `JobName` | `"work_queue_schedule"` | Built-in work queue schedule job identifier. |

### Additional exported constant families

The `AWF*` constants define the AWF runtime contract: version gates, runtime
commands, and paths or expressions for configuration, audit, prompts, proxy
logs, and reflected resources. The family is kept here as a compatibility
surface; consumers should use the named values rather than duplicate paths.

`AWFAPIProxyCACertMinVersion`, `AWFAPIProxyContainerIP`, `AWFAPIProxyHostname`,
`AWFAPIProxyProvidersMinVersion`, `AWFAgentTimeoutSteeringMinVersion`,
`AWFAllowHostPortsMinVersion`, `AWFArcDindMinVersion`, `AWFAuditDir`,
`AWFAuditDirExpr`, `AWFAuditDirShell`, `AWFChrootConfigMinVersion`,
`AWFCliProxyGHListMinVersion`, `AWFCliProxyMinVersion`,
`AWFCloudHypervisorCommand`, `AWFCloudHypervisorFilesystemAllowWriteMinVersion`,
`AWFCloudHypervisorMinVersion`, `AWFCloudHypervisorModelRoutingMinVersion`,
`AWFCloudHypervisorPrimaryEnclaveMinVersion`,
`AWFClaudeAzureOIDCMinVersion`, `AWFDatabricksOIDCMinVersion`, `AWFModelRoutingFallbackMinVersion`,
`AWFPrivateHostSocketDirsMinVersion`, `AWFRoutingSupportedEffortsMinVersion`,
`AWFCopilotProviderHostAllowlistMinVersion`,
`AWFConfigFilePath`,
`AWFConfigFilePathExpr`, `AWFContainerImagesMinVersion`,
`AWFDefaultAiCreditsPricingMinVersion`, `AWFDefaultCommand`,
`AWFDefaultLogLevel`, `AWFDockerEnclaveSetupMinVersion`,
`AWFDockerHostPathPrefixMinVersion`, `AWFDynamicRepositoryEnclaveMinVersion`,
`AWFEnclaveAgentToolsMinVersion`, `AWFEnclaveCloudHypervisorMinVersion`,
`AWFEnclaveGitHubIssuesMinVersion`, `AWFEnclaveTrustedSensitivityMinVersion`,
`AWFExcludeEnvMinVersion`, `AWFFallbackModelsMinVersion`,
`AWFFilesystemAllowWriteMinVersion`, `AWFHTTPAPITargetMinVersion`,
`AWFHostedWebMinVersion`, `AWFLegacySecurityCommand`,
`AWFLegacySecurityMinVersion`, `AWFModelRoutingMinVersion`, `AWFNVXCommand`,
`AWFNVXMinVersion`, `AWFNoProxyHosts`, `AWFOpenAIWIFMinVersion`,
`AWFPrivilegedCommand`, `AWFProtectedCommandOutputMinVersion`,
`AWFProxyLogsDir`, `AWFProxyLogsDirExpr`, `AWFProxyLogsDirShell`,
`AWFReflectFilePath`, `AWFReflectFilePathExpr`, `AWFResolvedConfigFilePath`,
`AWFResolvedConfigFilePathExpr`, `AWFRouterImageRoleMinVersion`,
`AWFRouterReleaseImageMinVersion`, `AWFRoutingCandidateModelsMinVersion`,
`AWFSessionStateDirMinVersion`, and `AWFTokenSteeringMinVersion`.

| Version gate | Value | Contract |
|--------------|-------|----------|
| `AWFPrivateHostSocketDirsMinVersion` | `v0.29.21` | First AWF release that verifies private host socket isolation. |
| `AWFDatabricksOIDCMinVersion` | `v0.29.21` | First AWF release supporting Databricks OIDC and static authentication schemes. |
| `AWFClaudeAzureOIDCMinVersion` | `v0.29.26` | First AWF release supporting Claude Azure OIDC routing. |
| `AWFModelRoutingFallbackMinVersion` | `v0.29.21` | First AWF release supporting deterministic eligible-model fallback and routing endpoint filtering. |
| `AWFRoutingSupportedEffortsMinVersion` | `v0.29.22` | First AWF release accepting `apiProxy.routing.supportedEfforts` and `allowNoEffort`. |
| `AWFAdaptiveRoutingMinVersion` | `v0.29.24` | First AWF release running the simplified adaptive selector with the `last_ok` incumbent guard and minimal `v: 2` summaries. |
| `AWFSubagentModelRoutingMinVersion` | `v0.29.25` | First AWF release supporting host-staged sub-agent startup classification (`apiProxy.routing.subagentsFile`) and role-aware router-backed `POST /select-model`. |

The `Default*` constants supply compiler and runtime defaults for engines,
images, dependency pins, timeouts, MCP and router settings, resource limits,
and workspace mounts:

`DefaultActivationJobRunnerImage`, `DefaultAgentJobTimeout`,
`DefaultAgenticWorkflowTimeout`, `DefaultAgyVersion`, `DefaultAlpineImage`,
`DefaultBunVersion`, `DefaultClaudeCodeVersion`, `DefaultCopilotVersion`,
`DefaultCloudHypervisorMemoryMiB`, `DefaultCloudHypervisorVCPUs`,
`DefaultCodexVersion`, `DefaultCopilotChecksumsSHA256`,
`DefaultCopilotSDKPort`, `DefaultCopilotSDKVersion`, `DefaultCopilotSDKNPMVersion`,
`DefaultCopilotSDKNPMCLIVersion`, `DefaultCopilotSDKNPMCLIChecksumsSHA256`,
`DefaultDenoVersion`,
`DefaultDetectionJobTimeout`, `DefaultDetectionMaxAICredits`,
`DefaultDotNetVersion`, `DefaultElixirVersion`, `DefaultFirewallRegistry`,
`DefaultFirewallVersion`, `DefaultGeminiVersion`, `DefaultGhAwMount`,
`DefaultGhAwNodeImage`, `DefaultGhBinaryMount`, `DefaultGitHubLockdown`,
`DefaultGitHubMCPServerVersion`, `DefaultGitHubScriptVersion`,
`DefaultGoVersion`, `DefaultHTTPClientTimeout`, `DefaultHaskellVersion`,
`DefaultJavaVersion`, `DefaultMCPGatewayContainer`, `DefaultMCPGatewayPayloadDir`,
`DefaultMCPGatewayPayloadSizeThreshold`, `DefaultMCPGatewayPort`,
`DefaultMCPGatewayVersion`, `DefaultMCPInspectorPort`, `DefaultMCPSDKVersion`,
`DefaultMCPServerPort`, `DefaultMCPStartupTimeout`, `DefaultMaxAICredits`,
`DefaultMaxDailyAICredits`, `DefaultMaxRuns`, `DefaultMaxToolDenials`,
`DefaultMaxTurnCacheMisses`, `DefaultNVXMemoryMaxBytes`, `DefaultNVXMemoryMiB`,
`DefaultNVXPidsMax`, `DefaultNodeAlpineLTSImage`, `DefaultNodeVersion`,
`DefaultPiVersion`, `DefaultPlaywrightCLIVersion`, `DefaultPythonAlpineLTSImage`,
`DefaultPythonVersion`, `DefaultRateLimitMax`, `DefaultRateLimitWindow`,
`DefaultRouterRegistry`, `DefaultRouterVersion`, `DefaultRubyVersion`,
`DefaultSafeOutputsMount`, `DefaultTmpGhAwMount`, `DefaultToolTimeout`,
and `DefaultWorkspaceMount`.

The `EnvVar*` constants name runtime settings and model selections; the
remaining groups identify engine credentials and provider configuration,
workflow paths, artifacts, built-in jobs and steps, output markers, file
permissions, and temporary runtime locations. These names are shared workflow
contract values and should remain stable:

`ActivatedOutput`, `ActivationArtifactName`, `ActivationStageAmbientFoldersStepName`,
`ActivationUploadArtifactStepName`, `AdmissionJobName`, `AgentArtifactName`, `AgentDefaultModel`,
`AgentFailureStepName`, `AgentOutputArtifactName`, `AgentOutputFallbackArtifactName`,
`AgentOutputFilename`, `AgentStdioLogPath`, `AgentsDir`, `AgyDefaultModel`,
`AgyEngine`,
`AnthropicAPIKey`, `ArtifactPrefixOutputName`, `AwPromptsFile`,
`AwPromptsFileExpr`, `AwPromptsFileShell`, `AwPromptsUserFile`,
`AwPromptsUserFileExpr`, `BashCompletionDir`, `BashCompletionGhAwPath`,
`CheckCommandPositionStepID`, `CheckCooldownStepID`, `CheckMembershipStepID`,
`CheckRateLimitStepID`,
`CheckSkipBotsStepID`, `CheckSkipIfCheckFailingStepID`, `CheckSkipIfMatchStepID`,
`CheckSkipIfNoMatchStepID`, `CheckSkipRolesStepID`, `CheckStopTimeStepID`,
`CheckWorkQueueBackoffStepID`,
`ClaudeCLIModelEnvVar`, `ClaudeLLMGatewayPort`, `CodexAPIKey`, `CodexDefaultModel`,
`CodexLLMGatewayPort`, `CodexMcpConfigTomlPath`, `CommandPositionOkOutput`,
`CooldownOkOutput`, `CopilotBYOKDefaultModel`, `CopilotBYOKDummyAPIKey`,
`CopilotBYOKDummyAPIKeyEnvVar`, `CopilotBinaryPath`, `CopilotCLIIntegrationIDEnvVar`,
`CopilotCLIIntegrationIDValue`, `CopilotCLIModelEnvVar`, `CopilotGitHubToken`,
`CopilotLLMGatewayPort`, `CopilotNoAskUserMinVersion`, `CopilotProviderAPIKey`,
`CopilotProviderBaseURL`, `CopilotProviderBearerToken`, `CopilotProviderWireAPI`,
`CopilotSDKDriverEnvVar`, `CopilotSDKServerArgsEnvVar`, `CopilotSDKToolConfigEnvVar`,
`CopilotSDKURIEnvVar`, `CopilotSessionIDMinVersion`, `DetectionArtifactName`,
`DeferredPromptStepID`, `DeferredPromptStepName`, `DetectAgentErrorsStepID`,
`DevModeGhAwImage`, `DirPermOwnerOnly`, `DirPermPublic`, `DirPermSensitive`,
`EngineExecutionStepNamePrefix`, `EnvVarGitHubApprovalLabels`,
`EnvVarGitHubBlockedUsers`, `EnvVarGitHubMCPServerToken`, `EnvVarGitHubToken`,
`EnvVarGitHubTrustedUsers`, `EnvVarMCPConfig`, `EnvVarMaxToolDenials`,
`EnvVarMaxTurns`, `EnvVarModelAgentClaude`, `EnvVarModelAgentCodex`,
`EnvVarModelAgentCopilot`, `EnvVarModelAgentCustom`, `EnvVarModelAgentGemini`,
`EnvVarModelAgentPi`, `EnvVarModelDetectionClaude`, `EnvVarModelDetectionCodex`,
`EnvVarModelDetectionCopilot`, `EnvVarModelDetectionGemini`,
`EnvVarModelEvalsClaude`, `EnvVarModelEvalsCodex`, `EnvVarModelEvalsCopilot`,
`EnvVarModelEvalsGemini`, `EnvVarModelEvalsPi`, `EnvVarModelFallback`,
`EnvVarPrompt`, `EnvVarSafeOutputs`, `EnvVarStartupTimeout`, `EnvVarToolTimeout`,
`EvalsArtifactName`, `EvalsBranchPrefix`, `EvalsResultFilename`,
`EvalsStatusFilename`, `ExperimentArtifactName`, `FilePermExecutable`,
`FilePermOwnerReadOnly`,
`FilePermPublic`, `FilePermSensitive`, `FirewallAuditArtifactName`,
`GeminiAPIKey`, `GeminiCLIModelEnvVar`, `GeminiLLMGatewayPort`,
`GetTriggerLabelStepID`, `GhAwRootDir`, `GhAwRootDirShell`,
`GhAwRootDirShellSlash`, `GhAwRootDirSlash`, `GhCLIPath`, `GhSkillsMinVersion`,
`GithubDir`, `GithubRateLimitsFilename`, `GraderManifestFilename`,
`GraderResultsFilename`, `GradersArtifactName`, `GradersDir`, `GradersDirName`,
`GradersDirSlash`, `GradersJobName`, `HomebrewPrefix`, `InfoArtifactName`,
`IsTeamMemberOutput`, `LegacyDetectionArtifactName`,
`MCPGAzureOIDCMinVersion`, `MCPGDynamicRepositoryDelegationMinVersion`,
`MCPGEnclaveAgentToolsMinVersion`,
`MCPGEnclaveGitHubIssuesMinVersion`, `MCPGIntegrityReactionsMinVersion`,
`MCPSessionTimeoutMin`, `MCPToolTimeoutMax`, `MCPToolTimeoutMin`,
`MatchedCommandOutput`, `MaxNetworkPort`, `MaxSymlinkDepth`,
`McpServersJsonPathExpr`, `MinNetworkPort`, `OTELSentryEndpointSecretName`,
`OpenAIAPIKey`, `OtelJsonlFilename`, `OtlpExportErrorsFilename`,
`ParseMCPGatewayStepID`, `ParseTokenUsageStepID`, `PiCLIModelEnvVar`,
`PreActivationAppTokenStepID`, `PreAgentAuditFilePath`,
`PushEvalsStateJobName`, `PushExperimentsStateJobName`, `ReportExperimentsJobName`,
`PushLedgerChangesJobName`,
`PushRepoMemoryJobName`, `PushRoutingHistoryJobName`, `RateLimitOkOutput`,
`RemoveTriggerLabelStepID`,
`SafeOutputArtifactName`, `SafeOutputErrorsFilename`, `SafeOutputItemsArtifactName`,
`SafeOutputsFilename`, `SarifArtifactDownloadPath`, `SarifArtifactName`,
`SarifFileName`, `ShellMcpConfigDir`, `ShellMcpServersJsonPath`,
`SkipBotsOkOutput`, `SkipCheckOkOutput`, `SkipIfCheckFailingOkOutput`,
`SkipNoMatchCheckOkOutput`, `SkipRolesOkOutput`, `SonnetDefaultModel`,
`StopTimeOkOutput`, `TemporaryIdMapFilename`, `ThreatDetectionDir`,
`ThreatDetectionExecutionStepName`, `ThreatDetectionInputDir`,
`ThreatDetectionLogPath`, `ThreatDetectionResultPath`,
`TmpAwBundleGlob`, `TmpAwMcpLogsDir`,
`TmpAwPatchGlob`, `TmpCommentMemoryDir`, `TmpDIFCProxyTLSCACert`,
`TmpGeminiClientErrorGlob`, `TmpGhAwAgentDir`, `TmpGhAwAssetsDir`,
`TmpGhAwAssetsDirSlash`, `TmpGhAwDir`, `TmpGhAwDirSlash`, `TmpMcpConfigDir`,
`TmpMcpConfigLogsDir`, `TmpMcpLogsDir`, `TmpMcpLogsMount`,
`TmpMcpLogsSafeOutputsDir`, `TmpMcpScriptsLogsDir`, `TmpMcpServersJsonPath`,
`TmpPiAgentDir`, `TmpProxyLogsDir`, `TmpProxyTLSCACert`, `TmpProxyTLSDir`,
`TmpRepoMemoryDir`, `TmpSandboxAgentLogsDir`, `TokenUsageFilename`,
`UpdateCacheMemoryJobName`, `UpdateDriveMemoryJobName`, `UsageArtifactName`,
`UsrLocalPrefix`, `WorkQueueBackoffOkOutput`, `WorkQueueClaimArtifactsPath`, `WorkQueueEffectsPath`,
`WorkQueueFinishIntentDir`,
`WorkQueueFinishIntentMount`, `WorkQueueFinishIntentPath`, `WorkQueueIntentPath`,
`WorkQueueSnapshotMount`, `WorkQueueSnapshotPath`, `WorkflowsDir`,
`WorkflowsDirSlash`, `WorkflowsLockYmlGitAttributesEntry`,
`WorkflowsLockYmlGitAttributesEntryLegacy`, and `WorkflowsLockYmlGlob`.

Exported configuration variables provide shared allowlists, lookup sets,
dependency ordering, and field priorities. Callers should treat these values as
read-only as described in [Thread Safety](#thread-safety):
`AllowedExpressionsSet`, `CopilotBotNames`, `DangerousPropertyNames`,
`DangerousPropertyNamesSet`, `DefaultAllowedDomains`,
`DefaultAllowedMemoryExtensions`, `DefaultBashTools`, `DefaultGitHubToolsRemote`,
`IgnoredFrontmatterFields`, `KnownBuiltInJobNames`,
`MaintenanceJobDependencies`, `PriorityJobFields`, `PriorityStepFields`,
`PriorityWorkflowFields`, `SafeWorkflowEvents`, and `SharedWorkflowForbiddenFields`.

## Usage Examples

```go
engine := constants.CopilotEngine
fmt.Println(string(engine))

opt := constants.GetEngineOption("copilot")
fmt.Println(opt.Label)
fmt.Println(opt.SecretName)
```

```go
dir := constants.GetWorkflowDir()
fmt.Println(dir) // ".github/workflows" unless GH_AW_WORKFLOWS_DIR is set
```

```go
fmt.Println(constants.AgentJobName.String())
fmt.Println(constants.CheckMembershipStepID.String())
fmt.Println(constants.DefaultCopilotVersion.String())
```

## Design Decisions

The package intentionally uses many named string and integer types instead of raw primitives. Types such as `CommandPrefix`, `JobName`, `StepID`, `Version`, and `DocURL` implement `String()` and, where appropriate, `IsValid()` so callers can keep signatures expressive without introducing complex wrappers.

Constants in this package SHOULD be treated as the single source of truth for generated workflow identifiers, pinned tool versions, filesystem paths, and engine environment variables. Functions such as `GetAllEngineSecretNames` MUST return deduplicated values because callers use the result for validation and secret wiring.

`GetWorkflowDir` reads `GH_AW_WORKFLOWS_DIR` at call time and normalizes it with `filepath.ToSlash`. Callers MAY override the default in tests or CI, but code that persists GitHub paths SHOULD expect forward slashes in the returned value.

The package preserves compatibility aliases where workflow history requires them. For example, `AgenticEngines` is deprecated in favor of the workflow engine catalog, and `DefaultGitHubTools` is a deprecated alias for `DefaultGitHubToolsLocal`, but both remain exported for older callers.

## Dependencies

Internal dependencies include `pkg/setutil` for deduplicating engine secret names. External dependencies are limited to the Go standard library, including `io/fs`, `os`, `path/filepath`, and `time`.

## Thread Safety

The package exports immutable constants plus package-level slices, maps, and structs that are initialized once and then read by callers. Read-only access is safe for concurrent use. Callers SHOULD treat exported variables such as `EngineOptions`, `SystemSecrets`, `AllowedExpressions`, `DefaultReadOnlyGitHubTools`, and `CopilotStemCommands` as shared configuration data and SHOULD NOT mutate them concurrently.

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
