package workflow

// ========================================
// Safe Output Configuration Extraction
// ========================================
//
// ## Schema Generation Architecture
//
// MCP tool schemas for Safe Outputs are managed through a hybrid approach:
//
// ### Static Schemas (30+ built-in safe output types)
// Defined in: actions/setup/js/safe_outputs_tools.json
// - Embedded at compile time as setup.SafeOutputsTools
// - Contains complete MCP tool definitions with inputSchema for all built-in types
// - Examples: create_issue, create_pull_request, add_comment, update_project, etc.
// - Accessed via GetSafeOutputsToolsJSON() function
//
// ### Dynamic Schema Generation (custom safe-jobs)
// Implemented in: pkg/workflow/safe_outputs_config_generation.go
// - generateCustomJobToolDefinition() builds MCP tool schemas from SafeJobConfig
// - Converts job input definitions to JSON Schema format
// - Supports type mapping (string, boolean, number, choice/enum)
// - Enforces required fields and additionalProperties: false
// - Custom job tools are merged with static tools at runtime
//
// ### Schema Filtering
// Implemented in: pkg/workflow/safe_outputs_config_generation.go
// - generateFilteredToolsJSON() filters tools based on enabled safe-outputs
// - Only includes tools that are configured in the workflow frontmatter
// - Reduces MCP gateway overhead by exposing only necessary tools
//
// ### Validation
// Implemented in: pkg/workflow/safe_outputs_tools_schema_test.go
// - TestSafeOutputsToolsJSONCompliesWithMCPSchema validates against MCP spec
// - TestEachToolHasRequiredMCPFields checks name, description, inputSchema
// - TestNoTopLevelOneOfAllOfAnyOf prevents unsupported schema constructs
//
// This architecture ensures schema consistency by:
// 1. Using embedded JSON for static schemas (single source of truth)
// 2. Programmatic generation for dynamic schemas (type-safe)
// 3. Automated validation in CI (regression prevention)
//

// extractSafeOutputsConfig extracts output configuration from frontmatter
func (c *Compiler) extractSafeOutputsConfig(frontmatter map[string]any) *SafeOutputsConfig {
	safeOutputsConfigLog.Print("Extracting safe-outputs configuration from frontmatter")

	var config *SafeOutputsConfig

	if output, exists := frontmatter["safe-outputs"]; exists {
		if outputMap, ok := output.(map[string]any); ok {
			authorizationAliasError := validateSafeOutputAuthorizationAliases(outputMap)
			outputMap = normalizeMissingReportKeys(outputMap)
			safeOutputsConfigLog.Printf("Processing safe-outputs configuration with %d top-level keys", len(outputMap))
			config = &SafeOutputsConfig{authored: captureSafeOutputMergePresence(outputMap)}
			config.Authorization, config.authorizationParseError = parseSafeOutputAuthorization(outputMap["authorization"])
			if err := validateRawSafeOutputAuthorizations(outputMap); err != nil {
				config.authorizationParseError = err
			}
			if authorizationAliasError != nil {
				config.authorizationParseError = authorizationAliasError
			}
			if adapters, supplied := outputMap["claim-adapters"]; supplied {
				config.ClaimAdapters, config.claimAdaptersParseError = parseWorkQueueClaimAdapters(adapters)
			}

			// Handle create-issue
			if enabled, ok := outputMap["create-issue"].(bool); ok {
				config.CreateIssuesDisabled = !enabled
			}
			c.decodeTypedSafeOutputs(config, outputMap,
				createIssueHandler, createIssueArtifactHandler, createAgentSessionHandler,
				updateProjectHandler, createProjectHandler, createProjectStatusUpdateHandler,
				createDiscussionHandler, closeDiscussionHandler, closeIssueHandler,
				closePullRequestHandler, markReadyHandler, createSecurityAdvisoryHandler,
				addSecurityAdvisoryCommentHandler, approveRunHandler, dismissPullRequestReviewHandler,
				addCommentHandler, createPullRequestHandler, createPullRequestReviewCommentHandler,
				submitPullRequestReviewHandler, replyToPullRequestReviewCommentHandler, resolvePullRequestReviewThreadHandler,
				createCodeScanningAlertHandler, autofixCodeScanningAlertHandler, createCheckRunHandler,
				addLabelsHandler, removeLabelsHandler, replaceLabelHandler,
				addReviewerHandler, assignMilestoneHandler, assignToAgentHandler,
				assignToUserHandler, unassignFromUserHandler, updateIssueHandler,
				updateDiscussionHandler, updatePullRequestHandler, mergePullRequestHandler,
				pushToPullRequestBranchHandler, uploadAssetHandler, uploadArtifactHandler,
				uploadCodeCoverageHandler, updateReleaseHandler, linkSubIssueHandler,
				hideCommentHandler, setIssueStatusHandler, setIssueTypeHandler,
				setIssueFieldHandler, dispatchWorkflowHandler, dispatchRepositoryHandler,
				callWorkflowHandler, reportMissingToolHandler, reportMissingDataHandler,
				noopHandler,
			)
			c.extractGlobalConfigFields(outputMap, config)
			// The implicit report-incomplete policy depends on connectors and routed continuations.
			c.decodeTypedSafeOutputs(config, outputMap, requestContinuationHandler, reportIncompleteHandler)
		}
	}

	// Apply default threat detection whenever safe-outputs are configured and threat-detection
	// is not explicitly disabled. Detection is always on unless threat-detection is false.
	if config != nil && config.ThreatDetection == nil {
		if output, exists := frontmatter["safe-outputs"]; exists {
			if outputMap, ok := output.(map[string]any); ok {
				if _, exists := outputMap["threat-detection"]; !exists {
					// Only apply default if threat-detection key doesn't exist
					safeOutputsConfigLog.Print("Applying default threat-detection configuration")
					config.ThreatDetection = &ThreatDetectionConfig{}
				}
			}
		}
	}

	// Force-disable threat detection when samples replay is active: the replay driver
	// emits synthetic outputs solely for deterministic end-to-end tests, and running
	// an LLM-backed detection pass would defeat that determinism.
	if config != nil && c.useSamples && config.ThreatDetection != nil {
		safeOutputsConfigLog.Print("Disabling threat-detection because samples replay is enabled")
		config.ThreatDetection = nil
	}

	if config != nil {
		safeOutputsConfigLog.Print("Successfully extracted safe-outputs configuration")
	} else {
		safeOutputsConfigLog.Print("No safe-outputs configuration found in frontmatter")
	}

	return config
}
