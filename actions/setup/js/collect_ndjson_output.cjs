// @ts-check
/// <reference types="@actions/github-script" />

const path = require("node:path");
const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { repairJson, sanitizePrototypePollution } = require("./json_repair_helpers.cjs");
const { normalizeRuntimeMessage, readClaimScopeContext, currentClaimHandle, currentClaimAssignment } = require("./work_queue_client.cjs");
const { parseStrictJSON } = require("./strict_json.cjs");
const { AGENT_OUTPUT_FILENAME, TMP_GH_AW_PATH } = require("./constants.cjs");
const { ERR_API, ERR_PARSE } = require("./error_codes.cjs");
const { parseIntTemplatable } = require("./templatable.cjs");
const { isProbingNoopMessage } = require("./intent_probe.cjs");
const { buildEmptyOutputOutcome, collectOutcomeSession, hasFailedFinalResult } = require("./empty_output_outcome.cjs");
const { normalizeSafeOutputName, normalizeSafeOutputConfig } = require("./safe_output_names.cjs");
const { isDependencyUnsupportedType, validateSubmissionMetadata } = require("./safe_output_submission.cjs");
const { routedRequestError } = require("./request_continuation_routes.cjs");
const { neutralizeWorkflowCommands, safeInfo, safeWarning, safeError } = require("./sanitized_logging.cjs");
const { validateCollectedArtifactOutput } = require("./safe_outputs_append.cjs");
const { hasPullRequestImageAttachments, verifiedPullRequestArtifactImages, clearRawPullRequestOutput } = require("./pull_request_artifact_image_staging.cjs");
const { readGuardedFile, replaceGuardedFile } = require("./symlink_guard.cjs");

const MENTION_AWARE_OUTPUT_TYPES = new Set(["add_comment", "close_discussion", "create_discussion", "create_issue", "create_pull_request", "create_pull_request_review_comment", "reply_to_pull_request_review_comment"]);
const PR_REVIEW_OUTPUT_TYPES = new Set(["create_pull_request_review_comment", "submit_pull_request_review"]);

/** @param {string[]} stagingTypes */
async function main(stagingTypes = []) {
  try {
    const fs = require("fs");
    const separateIssuePrArtifacts = stagingTypes.some(type => ["create_issue", "update_issue", "create_issue_artifact", "create_pull_request", "create_pull_request_artifact"].includes(type));
    const claimHandle = currentClaimHandle();
    const runtimeScope = claimHandle ? null : readClaimScopeContext();
    const queueScope = Boolean(claimHandle || runtimeScope);
    const assignment = currentClaimAssignment() || runtimeScope?.assignment;
    const { sanitizeContent } = require("./sanitize_content.cjs");
    const { validateItem, getMaxAllowedForType, getMinRequiredForType, hasValidationConfig, MAX_BODY_LENGTH: maxBodyLength, resetValidationConfigCache } = require("./safe_output_type_validator.cjs");
    // Load validation config from file and set it in environment for the validator to read
    const validationConfigPath = process.env.GH_AW_VALIDATION_CONFIG_PATH || `${process.env.RUNNER_TEMP}/gh-aw/safeoutputs/validation.json`;
    /** @type {any} */
    let validationConfig = null;
    try {
      if (fs.existsSync(validationConfigPath)) {
        const validationConfigContent = fs.readFileSync(validationConfigPath, "utf8");
        process.env.GH_AW_VALIDATION_CONFIG = validationConfigContent;
        validationConfig = JSON.parse(validationConfigContent);
        resetValidationConfigCache(); // Reset cache so it reloads from new env var
        safeInfo(`Loaded validation config from ${validationConfigPath}`);
      }
    } catch (error) {
      safeWarning(`Failed to read validation config from ${validationConfigPath}: ${getErrorMessage(error)}`);
    }

    // Extract mentions configuration from validation config
    const mentionsConfig = validationConfig?.mentions || null;
    const maxMentions = parseIntTemplatable(mentionsConfig?.max, 50);

    // Mention filtering happens in the trusted safe_outputs job. Preserve mentions
    // in these output types until their destination and allowlist can be resolved.
    let allowedMentions = [];
    let deferMentionFiltering = false;

    // maxBotMentions is populated after safeOutputsConfig is read below
    /** @type {number | undefined} */
    let maxBotMentions;

    function validateFieldWithInputSchema(value, fieldName, inputSchema, lineNum, allowedAliasesSeen) {
      if (inputSchema.required && (value === undefined || value === null)) {
        return {
          isValid: false,
          error: `Line ${lineNum}: ${fieldName} is required`,
        };
      }
      if (value === undefined || value === null) {
        return {
          isValid: true,
          normalizedValue: inputSchema.default ?? undefined,
        };
      }
      const inputType = inputSchema.type || "string";
      let normalizedValue = value;
      switch (inputType) {
        case "string":
          if (typeof value !== "string") {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} must be a string`,
            };
          }
          if (typeof inputSchema.maxLength === "number" && Array.from(value).length > inputSchema.maxLength) {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} exceeds maximum length of ${inputSchema.maxLength} characters`,
            };
          }
          normalizedValue = sanitizeContent(value, {
            allowedAliases: allowedMentions,
            maxMentions,
            maxBotMentions,
            allowedAliasesSeen,
            deferMentions: deferMentionFiltering,
            ...(typeof inputSchema.maxLength === "number" ? { maxLength: inputSchema.maxLength * 2, maxLines: inputSchema.maxLength + 1 } : {}),
          });
          break;
        case "boolean":
          if (typeof value !== "boolean") {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} must be a boolean`,
            };
          }
          break;
        case "number":
          if (typeof value !== "number") {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} must be a number`,
            };
          }
          break;
        case "choice":
          if (typeof value !== "string") {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} must be a string for choice type`,
            };
          }
          if (inputSchema.options && !inputSchema.options.includes(value)) {
            return {
              isValid: false,
              error: `Line ${lineNum}: ${fieldName} must be one of: ${inputSchema.options.join(", ")}`,
            };
          }
          normalizedValue = sanitizeContent(value, { allowedAliases: allowedMentions, maxMentions, maxBotMentions, allowedAliasesSeen, deferMentions: deferMentionFiltering });
          break;
        default:
          if (typeof value === "string") {
            normalizedValue = sanitizeContent(value, { allowedAliases: allowedMentions, maxMentions, maxBotMentions, allowedAliasesSeen, deferMentions: deferMentionFiltering });
          }
          break;
      }
      return {
        isValid: true,
        normalizedValue,
      };
    }
    function validateItemWithSafeJobConfig(item, jobConfig, lineNum) {
      const errors = [];
      const metadataError = validateSubmissionMetadata(item);
      if (metadataError) errors.push(`Line ${lineNum}: ${metadataError}`);
      const dependency = item["depends-on"] !== undefined ? item["depends-on"] : item.depends_on;
      const normalizedItem = { type: item.type };
      if (item.output_id !== undefined) normalizedItem.output_id = item.output_id;
      if (dependency !== undefined) normalizedItem["depends-on"] = dependency;
      if (!jobConfig || typeof jobConfig !== "object" || !jobConfig.inputs) {
        return {
          isValid: errors.length === 0,
          errors,
          normalizedItem,
        };
      }
      const allowedAliasesSeen = new Set();
      for (const [fieldName, inputSchema] of Object.entries(jobConfig.inputs)) {
        const fieldValue = item[fieldName];
        const validation = validateFieldWithInputSchema(fieldValue, fieldName, inputSchema, lineNum, allowedAliasesSeen);
        if (!validation.isValid && validation.error) {
          errors.push(validation.error);
        } else if (validation.normalizedValue !== undefined) {
          normalizedItem[fieldName] = validation.normalizedValue;
        }
      }
      return {
        isValid: errors.length === 0,
        errors,
        normalizedItem,
      };
    }
    function repairJsonRecord(jsonStr, originalError) {
      try {
        const repairedJson = repairJson(jsonStr);
        const parsed = JSON.parse(repairedJson);
        // Sanitize the parsed object to prevent prototype pollution
        return sanitizePrototypePollution(parsed);
      } catch (repairError) {
        if (separateIssuePrArtifacts) throw new Error(`${ERR_PARSE}: JSON parsing failed`);
        safeInfo(`invalid input json: ${jsonStr}`);
        const originalMsg = getErrorMessage(originalError);
        const repairMsg = getErrorMessage(repairError);
        throw new Error(`${ERR_PARSE}: JSON parsing failed. Original: ${originalMsg}. After attempted repair: ${repairMsg}`);
      }
    }
    const outputFile = process.env.GH_AW_SAFE_OUTPUTS;
    // Read config from file instead of environment variable
    const configPath = process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH || `${process.env.RUNNER_TEMP}/gh-aw/safeoutputs/config.json`;
    let safeOutputsConfig;
    safeInfo(`[INGESTION] Reading config from: ${configPath}`);
    try {
      if (fs.existsSync(configPath)) {
        const configFileContent = fs.readFileSync(configPath, "utf8");
        safeInfo(`[INGESTION] Raw config content: ${configFileContent}`);
        safeOutputsConfig = JSON.parse(configFileContent);
        safeInfo(`[INGESTION] Parsed config keys: ${JSON.stringify(Object.keys(safeOutputsConfig))}`);
      } else {
        safeInfo(`[INGESTION] Config file does not exist at: ${configPath}`);
      }
    } catch (error) {
      safeWarning(`Failed to read config file from ${configPath}: ${getErrorMessage(error)}`);
    }

    safeInfo(`[INGESTION] Output file path: ${outputFile}`);
    const collectionErrors = [];
    let collectorInfrastructureCause;
    let prArtifactImagesRequested = false;
    if (!outputFile || !fs.existsSync(outputFile)) {
      safeInfo(outputFile ? `Output file does not exist: ${outputFile}` : "GH_AW_SAFE_OUTPUTS not set, no output to collect");
      const runnerTemp = process.env.RUNNER_TEMP || "/home/runner/work/_temp";
      const gatewayEmptyFlagPath = `${runnerTemp}/gh-aw/safeoutputs/gateway_empty.flag`;
      if (fs.existsSync(gatewayEmptyFlagPath)) {
        const reason =
          `safeoutputs MCP gateway registered 0 tools during setup; the agent could not emit any safe outputs. ` +
          `This is a gateway infrastructure failure, not a normal no-op. ` +
          `Check the MCP gateway startup logs for ECONNRESET errors or delayed backend registration and re-run the workflow.`;
        collectionErrors.push(reason);
        collectorInfrastructureCause = "safeoutputs_gateway_empty";
        // eslint-disable-next-line gh-aw-custom/require-return-after-core-setfailed
        core.setFailed(reason);
      }
    }
    let outputContent = outputFile && fs.existsSync(outputFile) ? (separateIssuePrArtifacts ? readGuardedFile(outputFile, Number.MAX_SAFE_INTEGER).toString("utf8") : fs.readFileSync(outputFile, "utf8")) : "";
    if (outputContent.trim() === "") {
      core.info("Output file is empty");
    }
    core.info(`Raw output content length: ${outputContent.length}`);
    safeInfo(`[INGESTION] Output file size: ${Buffer.byteLength(outputContent, "utf8")} bytes`);
    /** @type {any} */
    let expectedOutputTypes = {};
    if (safeOutputsConfig) {
      try {
        // safeOutputsConfig is already a parsed object from the file
        // Normalize all config keys to use underscores instead of dashes
        core.info(`[INGESTION] Normalizing config keys (dash -> underscore)`);
        expectedOutputTypes = normalizeSafeOutputConfig(safeOutputsConfig);
        safeInfo(`[INGESTION] Expected output types after normalization: ${JSON.stringify(Object.keys(expectedOutputTypes))}`);
        safeInfo(`[INGESTION] Expected output types full config: ${JSON.stringify(expectedOutputTypes)}`);
        // Extract max-bot-mentions from config (defaults to undefined, using neutralizeBotTriggers default)
        const configuredMaxBotMentions = expectedOutputTypes.max_bot_mentions;
        if (configuredMaxBotMentions !== undefined && configuredMaxBotMentions !== null) {
          maxBotMentions = parseIntTemplatable(configuredMaxBotMentions, 0);
        }
        // Remove global config keys so they are not treated as valid output types
        delete expectedOutputTypes.max_bot_mentions;
      } catch (error) {
        const errorMsg = getErrorMessage(error);
        safeInfo(`Warning: Could not parse safe-outputs config: ${errorMsg}`);
      }
    }
    // Parse JSONL (JSON Lines) format: each line is a separate JSON object
    // CRITICAL: This expects one JSON object per line. If JSON is formatted with
    // indentation/pretty-printing, parsing will fail.
    const records = iterateJsonlEvents(outputContent.trim());

    const parsedItems = [];
    const errors = collectionErrors;
    const rejectedReviewOutputs = [];
    let unclassifiedOutputRejected = Boolean(collectorInfrastructureCause);
    for (const record of records) {
      const i = record.lineNumber - 1;
      const line = record.rawLine.trim();
      if (line === "") continue;
      safeInfo(`[INGESTION] Processing line ${i + 1}`);
      let item;
      const rejectItem = (message, code = "claim_scope_invalid") => {
        errors.push(message);
        const type = typeof item?.type === "string" ? item.type.replace(/-/g, "_") : "";
        if (PR_REVIEW_OUTPUT_TYPES.has(type)) {
          // Keep only target selectors, not rejected content or diagnostic text.
          const selectors = {};
          for (const field of ["repo", "pull_request_number", "pr_number", "pr", "pull_number"]) {
            const value = item[field];
            if (typeof value === "number" || (typeof value === "string" && value.length <= 256)) selectors[field] = value;
            else if (value != null) selectors[field] = null;
          }
          rejectedReviewOutputs.push({ type, ...selectors });
        } else if (!type) {
          unclassifiedOutputRejected = true;
        }
        if (queueScope)
          parsedItems.push({
            type: typeof item?.type === "string" ? item.type : "invalid",
            ...(item && Object.hasOwn(item, "claim_handle") ? { claim_handle: item.claim_handle } : {}),
            _claimScopeError: message,
            _claimScopeErrorCode: code,
          });
      };
      try {
        item = queueScope ? sanitizePrototypePollution(parseStrictJSON(line)) : record.type === "json" ? sanitizePrototypePollution(record.value) : repairJsonRecord(line, record.error);
        if (item === undefined) {
          rejectItem(`Line ${i + 1}: Invalid JSON - JSON parsing failed`);
          continue;
        }
        if (queueScope ? !item?.type || typeof item.type !== "string" : !item.type) {
          rejectItem(`Line ${i + 1}: ${queueScope ? "Missing or invalid" : "Missing"} required 'type' field`);
          continue;
        }
        // Normalize type to use underscores (convert any dashes to underscores for resilience)
        const originalType = item.type;
        const itemType = normalizeSafeOutputName(item.type.replace(/-/g, "_"));
        safeInfo(`[INGESTION] Line ${i + 1}: Original type='${originalType}', Normalized type='${itemType}'`);
        // Update item.type to normalized value
        item.type = itemType;
        if (queueScope) {
          try {
            item = normalizeRuntimeMessage(item);
          } catch (error) {
            const message = `Line ${i + 1}: ${getErrorMessage(error)}`;
            rejectItem(message, error.code);
            continue;
          }
        }
        deferMentionFiltering = MENTION_AWARE_OUTPUT_TYPES.has(itemType);
        if (!expectedOutputTypes[itemType]) {
          safeWarning(`[INGESTION] Line ${i + 1}: Type '${itemType}' not found in expected types: ${JSON.stringify(Object.keys(expectedOutputTypes))}`);
          rejectItem(`Line ${i + 1}: Unexpected output type '${itemType}'. Expected one of: ${Object.keys(expectedOutputTypes).join(", ")}`);
          continue;
        }
        if ((item["depends-on"] !== undefined || item.depends_on !== undefined) && isDependencyUnsupportedType(itemType)) {
          rejectItem(`Line ${i + 1}: depends-on is not supported for ${itemType}, which executes outside the safe-output handler manager.`);
          continue;
        }
        // A routed request is rejected, never truncated, before lossy sanitization; it
        // carries only its message (route, destination and budget are compiled).
        const routedContinuation = itemType === "request_continuation" && expectedOutputTypes[itemType]?.route !== undefined;
        if (routedContinuation) {
          const routedError = routedRequestError(item);
          if (routedError) {
            rejectItem(`Line ${i + 1}: ${routedError}`);
            continue;
          }
        }
        if (!queueScope && itemType === "noop" && isProbingNoopMessage(item.message)) {
          safeInfo(`[INGESTION] Line ${i + 1}: Ignoring probing noop message (does not count against the noop budget): ${JSON.stringify(item.message)}`);
          continue;
        }
        // Every accepted queue item belongs to the one assigned Claim; rejected records never count.
        const typeCount = parsedItems.filter(existing => existing.type === itemType && (!queueScope || !existing._claimScopeError)).length;
        const maxAllowed = getMaxAllowedForType(itemType, expectedOutputTypes);
        if (typeCount >= maxAllowed) {
          rejectItem(`Line ${i + 1}: Too many items of type '${itemType}'. Maximum allowed: ${maxAllowed}.`);
          continue;
        }
        safeInfo(`Line ${i + 1}: type '${itemType}'`);

        const typeConfig = expectedOutputTypes[itemType];
        if ((item["depends-on"] !== undefined || item.depends_on !== undefined) && typeConfig?.supports_dependencies === false) {
          rejectItem(`Line ${i + 1}: depends-on is not supported for custom safe jobs, which execute outside the safe-output handler manager.`);
          continue;
        }
        const normalizeIssueClosingKeywords = typeConfig !== null && typeof typeConfig === "object" && typeConfig.normalize_closing_keywords === true;
        if (itemType === "dispatch_workflow") {
          const hasWorkflowName = typeof item.workflow_name === "string" && item.workflow_name.trim().length > 0;
          if (!hasWorkflowName && typeConfig !== null && typeof typeConfig === "object" && Array.isArray(typeConfig.workflows)) {
            const { workflows: configuredWorkflows } = typeConfig;
            if (configuredWorkflows.length === 1 && typeof configuredWorkflows[0] === "string" && configuredWorkflows[0].trim().length > 0) {
              item.workflow_name = configuredWorkflows[0].trim();
              safeInfo(`[INGESTION] Line ${i + 1}: Inferred dispatch_workflow workflow_name='${item.workflow_name}' from safe-outputs config`);
            }
          }
        }

        // Use the validation engine to validate the item
        if (hasValidationConfig(itemType)) {
          const validationResult = validateItem(item, itemType, i + 1, {
            allowedAliases: allowedMentions,
            maxMentions,
            maxBotMentions,
            deferMentions: deferMentionFiltering,
            normalizeIssueClosingKeywords,
            dataEnabled: typeConfig !== null && typeof typeConfig === "object" && typeConfig.data_enabled === true,
            dataSchema: typeConfig !== null && typeof typeConfig === "object" ? typeConfig.data_schema : undefined,
            collapseData: typeConfig !== null && typeof typeConfig === "object" ? typeConfig.collapse_data : undefined,
          });
          if (!validationResult.isValid) {
            rejectItem(validationResult.error || `Line ${i + 1}: Invalid ${itemType} output`);
            continue;
          }
          // Use the normalized item (with sanitized/validated fields) rather
          // than the raw input, so downstream consumers see the canonical form.
          safeInfo(`Line ${i + 1}: Valid ${itemType} item`);
          const sanitizedRoutedError = routedContinuation ? routedRequestError(validationResult.normalizedItem) : null;
          if (sanitizedRoutedError) {
            rejectItem(`Line ${i + 1}: ${sanitizedRoutedError} after sanitization`);
            continue;
          }
          parsedItems.push(queueScope ? { ...validationResult.normalizedItem, ...(item.claim_handle ? { claim_handle: item.claim_handle } : {}) } : validationResult.normalizedItem);
        } else {
          // Fall back to validateItemWithSafeJobConfig for unknown types
          const jobOutputType = expectedOutputTypes[itemType];
          if (!jobOutputType) {
            rejectItem(`Line ${i + 1}: Unknown output type '${itemType}'`);
            continue;
          }
          const safeJobConfig = jobOutputType;
          const validation = validateItemWithSafeJobConfig(item, safeJobConfig, i + 1);
          if (!validation.isValid) {
            for (const error of validation.errors) rejectItem(error);
            continue;
          }
          safeInfo(`Line ${i + 1}: Valid ${itemType} item`);
          parsedItems.push(queueScope ? { ...validation.normalizedItem, ...(item.claim_handle ? { claim_handle: item.claim_handle } : {}) } : validation.normalizedItem);
        }
      } catch (error) {
        const errorMsg = separateIssuePrArtifacts && !item ? "JSON parsing failed" : getErrorMessage(error);
        rejectItem(`Line ${i + 1}: Invalid JSON - ${errorMsg}`);
      }
    }
    if (errors.length > 0) {
      core.warning("Validation errors found:");
      errors.forEach(error => safeWarning(`  - ${error}`));
    }
    const handle = claimHandle || assignment?.claims[0].handle;
    for (const itemType of Object.keys(expectedOutputTypes)) {
      const minRequired = getMinRequiredForType(itemType, expectedOutputTypes);
      if (minRequired > 0) {
        const actualCount = parsedItems.filter(item => item.type === itemType && (!queueScope || !item._claimScopeError)).length;
        if (actualCount < minRequired) {
          const message = `Too few items of type '${itemType}'. Minimum required: ${minRequired}, found: ${actualCount}.`;
          errors.push(handle ? `Claim '${handle}': ${message}` : message);
          if (PR_REVIEW_OUTPUT_TYPES.has(itemType)) unclassifiedOutputRejected = true;
          if (handle) {
            parsedItems.push({
              type: itemType,
              claim_handle: handle,
              _claimScopeError: message,
              _claimScopeErrorCode: "claim_scope_invalid",
            });
          }
        }
      }
    }
    core.info(`Successfully parsed ${parsedItems.length} valid output items`);
    let collectorEmptyOutputCause;
    let collectorFailureCause;
    let collectorDriverExitCode;
    let collectorRetryCount;
    let collectorEngineErrorType;
    const hasTerminalOutput = parsedItems.some(item => !["report_missing_tool", "report_missing_data", "request_continuation"].includes(item.type));
    let failedFinalResult = false;
    let session = process.env.GH_AW_PROTECTED_SESSION_CAPTURE === "1" ? collectOutcomeSession(TMP_GH_AW_PATH) : undefined;
    if (!queueScope && hasTerminalOutput) {
      try {
        session ??= collectOutcomeSession(TMP_GH_AW_PATH);
        failedFinalResult = hasFailedFinalResult(session.events);
      } catch {
        core.warning("Runtime diagnostics could not be collected.");
      }
    }
    if (!queueScope && (failedFinalResult || !hasTerminalOutput)) {
      const incompleteOutcome = buildEmptyOutputOutcome(errors, undefined, session);
      parsedItems.push(incompleteOutcome);
      collectorEmptyOutputCause = incompleteOutcome.reason;
      collectorFailureCause = incompleteOutcome.failureCause;
      collectorDriverExitCode = incompleteOutcome.driverExitCode;
      collectorRetryCount = incompleteOutcome.retryCount;
      collectorEngineErrorType = incompleteOutcome.engineErrorType;
    }
    for (const item of parsedItems) {
      if (item.type === "request_continuation") {
        item.timestamp = new Date().toISOString();
      }
    }
    if (separateIssuePrArtifacts) {
      prArtifactImagesRequested = hasPullRequestImageAttachments(parsedItems);
      if (prArtifactImagesRequested) verifiedPullRequestArtifactImages(parsedItems, process.env.GH_AW_PR_ARTIFACT_IMAGES_DIR || path.join(process.env.RUNNER_TEMP || "/tmp", "gh-aw", "safeoutputs", "pr-artifact-images"));
      core.setOutput("pr_artifact_images_requested", prArtifactImagesRequested ? "true" : "false");
      if (outputFile && fs.existsSync(outputFile)) {
        outputContent = parsedItems.map(item => JSON.stringify(item)).join("\n") + (parsedItems.length ? "\n" : "");
        replaceGuardedFile(outputFile, outputContent, { mode: 0o600, directoryMode: 0o700 });
      }
      if (prArtifactImagesRequested) {
        safeInfo("Moved PR image bytes to the dedicated Actions artifact");
      }
    } else {
      core.setOutput("pr_artifact_images_requested", "false");
    }
    const validatedOutput = {
      items: parsedItems,
      errors: errors,
      ...(errors.length ? { rejectedReviewOutputs } : {}),
      ...(unclassifiedOutputRejected ? { unclassifiedOutputRejected } : {}),
      ...(collectorEmptyOutputCause ? { collectorEmptyOutputCause } : {}),
      ...(collectorFailureCause ? { collectorFailureCause } : {}),
      ...(collectorDriverExitCode !== undefined ? { collectorDriverExitCode } : {}),
      ...(collectorRetryCount !== undefined ? { collectorRetryCount } : {}),
      ...(collectorEngineErrorType ? { collectorEngineErrorType } : {}),
      ...(collectorInfrastructureCause ? { collectorInfrastructureCause } : {}),
    };
    const agentOutputFile = path.join(TMP_GH_AW_PATH, AGENT_OUTPUT_FILENAME);
    const validatedOutputJson = JSON.stringify(validatedOutput);
    try {
      validateCollectedArtifactOutput(validatedOutput);
    } catch (error) {
      // Always-run artifact uploads must not preserve a previous executable batch.
      fs.rmSync(agentOutputFile, { force: true });
      throw error;
    }
    try {
      fs.mkdirSync(TMP_GH_AW_PATH, { recursive: true });
      fs.writeFileSync(agentOutputFile, validatedOutputJson, "utf8");
      core.info(`Stored validated output to: ${agentOutputFile}`);
      core.exportVariable("GH_AW_AGENT_OUTPUT", agentOutputFile);
    } catch (error) {
      const errorMsg = getErrorMessage(error);
      safeError(`Failed to write agent output file: ${errorMsg}`);
    }
    core.setOutput("output", JSON.stringify(validatedOutput));
    core.setOutput("raw_output", outputContent);
    const outputTypes = Array.from(new Set(parsedItems.map(item => item.type)));
    safeInfo(`output_types: ${outputTypes.join(", ")}`);
    core.setOutput("output_types", outputTypes.join(","));

    // Check if any patch or bundle files exist for detection job conditional
    // Patches are named aw-{branch}.patch (format-patch transport, one per branch)
    // Bundles are named aw-{branch}.bundle (git bundle transport, preserves merge topology)
    const patchDir = TMP_GH_AW_PATH;
    let hasPatch = false;
    const patchFiles = [];
    try {
      if ((!queueScope || outputContent.trim()) && fs.existsSync(patchDir)) {
        const dirEntries = fs.readdirSync(patchDir);
        for (const entry of dirEntries) {
          if (/^aw-.+\.(patch|bundle)$/.test(entry)) {
            patchFiles.push(entry);
            hasPatch = true;
          }
        }
        const claimsDir = path.join(patchDir, "claims");
        if (fs.existsSync(claimsDir) && !fs.lstatSync(claimsDir).isSymbolicLink()) {
          for (const claim of fs.readdirSync(claimsDir, { withFileTypes: true })) {
            if (!claim.isDirectory() || !/^[a-f0-9]{64}$/.test(claim.name)) continue;
            for (const entry of fs.readdirSync(path.join(claimsDir, claim.name), { withFileTypes: true })) {
              if (entry.isFile() && /^aw-.+\.(patch|bundle)$/.test(entry.name)) {
                patchFiles.push(`claims/${claim.name}/${entry.name}`);
                hasPatch = true;
              }
            }
          }
        }
      }
    } catch {
      // Directory cannot be read — ignored, assume no patch is present.
    }
    if (hasPatch) {
      safeInfo(`Found ${patchFiles.length} patch/bundle file(s): ${patchFiles.join(", ")}`);
    } else {
      core.info(`No patch or bundle files found in: ${patchDir}`);
    }

    // Check if allow-empty is enabled for create_pull_request (reuse already loaded config)
    let allowEmptyPR = false;
    if (safeOutputsConfig) {
      // Check if create-pull-request has allow-empty enabled
      if (safeOutputsConfig["create-pull-request"]?.["allow-empty"] === true || safeOutputsConfig["create_pull_request"]?.["allow_empty"] === true) {
        allowEmptyPR = true;
        core.info(`allow-empty is enabled for create-pull-request`);
      }
    }

    // If allow-empty is enabled for create_pull_request and there's no patch, that's OK
    // Set has_patch to true so the create_pull_request job will run
    if (allowEmptyPR && !hasPatch && outputTypes.includes("create_pull_request")) {
      core.info(`allow-empty is enabled and no patch exists - will create empty PR`);
      core.setOutput("has_patch", "true");
    } else {
      core.setOutput("has_patch", hasPatch ? "true" : "false");
    }
    // Actions string comparisons ignore case. Match exact names here without changing output_types for detection or download.
    const uploadArtifactStagingTypes = stagingTypes.filter(type => type !== "create_issue" && type !== "update_issue" && type !== "create_issue_artifact" && type !== "create_pull_request" && type !== "create_pull_request_artifact");
    return parsedItems.some(item => !Object.hasOwn(item, "_claimScopeError") && uploadArtifactStagingTypes.includes(item.type));
  } catch (error) {
    const errorMsg = getErrorMessage(error);
    try {
      clearRawPullRequestOutput(process.env.GH_AW_SAFE_OUTPUTS);
      clearRawPullRequestOutput(path.join(TMP_GH_AW_PATH, AGENT_OUTPUT_FILENAME));
    } catch (cleanupError) {
      safeError(`Failed to clear unsafe issue/PR raw output: ${getErrorMessage(cleanupError)}`);
    }
    safeError(`Failed to ingest agent output: ${errorMsg}`);
    if (error instanceof Error && error.stack) {
      safeError(`Stack trace: ${error.stack}`);
    }
    // Set outputs to empty/false even on error to ensure they are always defined
    core.setOutput("output", "");
    core.setOutput("output_types", "");
    core.setOutput("has_patch", "false");
    core.setOutput("pr_artifact_images_requested", "false");
    core.setFailed(neutralizeWorkflowCommands(`${ERR_API}: Agent output ingestion failed: ${errorMsg}`));
    throw error;
  }
}

module.exports = { main };
