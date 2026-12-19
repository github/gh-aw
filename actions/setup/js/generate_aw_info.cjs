// @ts-check
/// <reference types="@actions/github-script" />

const fs = require("fs");
const { TMP_GH_AW_PATH } = require("./constants.cjs");
const { generateWorkflowOverview } = require("./generate_workflow_overview.cjs");
const { logStagedPreviewInfo } = require("./staged_preview.cjs");
const { validateContextVariables } = require("./validate_context_variables.cjs");
const validateLockdownRequirements = require("./validate_lockdown_requirements.cjs");
const { writeMergedModelsJSON } = require("./merge_frontmatter_models.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { genAiServerAddress } = require("./genai_endpoint.cjs");
const { ERR_CONFIG, ERR_SYSTEM } = require("./error_codes.cjs");
const { buildWorkflowCallId, normalizeLegacyWorkQueueContext, normalizeWorkQueueContext, resolveWorkQueueRuntime, readInboundAwContext } = require("./aw_context.cjs");
const { normalizeWebhookContext } = require("./webhook_context.cjs");
const { projectGithubEvent } = require("./github_event_info.cjs");
const { isRouterModelValue, normalizeEngineHarness, parseCompiledModelConfig, ROUTER_MODEL_VALUES } = require("./routing_analytics.cjs");

function isIssueStatusRecord(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const entries = Object.entries(value);
  if (entries.length === 0) return false;
  const allowedKeys = new Set(["id", "name", "category"]);
  const categories = new Set(["backlog", "planned", "started", "completed", "not_planned", "duplicate"]);
  return entries.every(([key, field]) => {
    if (!allowedKeys.has(key)) return false;
    if (key === "id") return (typeof field === "number" && Number.isSafeInteger(field) && field > 0) || (typeof field === "string" && /^[1-9]\d*$/.test(field) && Number.isSafeInteger(Number(field)));
    if (key === "name") return typeof field === "string";
    return typeof field === "string" && categories.has(field);
  });
}

function isIssueStatusContext(value) {
  if (!value || typeof value !== "object" || Array.isArray(value) || !Object.hasOwn(value, "snapshot")) return false;
  const allowedKeys = new Set(["snapshot", "event", "previous"]);
  return Object.entries(value).every(([key, status]) => {
    if (!allowedKeys.has(key)) return false;
    return status === null || typeof status === "string" || isIssueStatusRecord(status);
  });
}

function readWorkflowInputs(core) {
  const raw = process.env.GH_AW_INFO_WORKFLOW_INPUTS;
  if (!raw) return {};
  try {
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return parsed;
  } catch {
    // The input map is only used as untrusted invocation metadata.
  }
  core.warning("GH_AW_INFO_WORKFLOW_INPUTS must be a JSON object; ignoring workflow inputs");
  return {};
}

/**
 * Generate aw_info.json with workflow run metadata.
 * Reads compile-time values from environment variables (GH_AW_INFO_*) and
 * runtime values from the GitHub Actions context. Validates required context
 * variables, writes to /tmp/gh-aw/aw_info.json, sets the model output, and
 * prints the agent overview in the step summary.
 *
 * SEC-005: The `target_repo` field written to aw_info.json is compile-time
 * metadata sourced from GH_AW_INFO_TARGET_REPO. It is not used for cross-repository
 * API calls in this handler; no validateTargetRepo allowlist check is required here.
 *
 * @param {typeof import('@actions/core')} core - GitHub Actions core library
 * @param {any} ctx - GitHub Actions context object
 * @param {any} [githubClient] - Authenticated GitHub client; falls back to global.github
 * @returns {Promise<void>}
 */
async function main(core, ctx, githubClient) {
  // Validate numeric context variables before processing run info.
  // This prevents malicious payloads from hiding special text or code in numeric fields.
  await validateContextVariables(core, ctx);

  // Validate lockdown mode requirements if lockdown is explicitly enabled.
  // This fails fast if lockdown: true is set but no custom GitHub token is configured.
  validateLockdownRequirements(core);

  // Validate required context variables
  const requiredContextFields = ["runId", "runNumber", "sha", "ref", "actor", "eventName", "repo"];
  for (const field of requiredContextFields) {
    if (ctx[field] == null) {
      core.warning(`GitHub Actions context.${field} is not set`);
    }
  }

  // Parse allowed domains from JSON env var
  let allowedDomains = [];
  const allowedDomainsEnv = process.env.GH_AW_INFO_ALLOWED_DOMAINS || "[]";
  try {
    allowedDomains = JSON.parse(allowedDomainsEnv);
  } catch {
    core.warning(`Failed to parse GH_AW_INFO_ALLOWED_DOMAINS: ${allowedDomainsEnv}`);
  }

  // Build awInfo from env vars (compile-time) + context (runtime)
  const model = process.env.GH_AW_INFO_MODEL || "";
  const workflowId = process.env.GH_AW_INFO_WORKFLOW_ID || process.env.GH_AW_SPLIT_CALLEE || "";
  if (!/^[^/]+\/[^/]+\/.+\.lock\.yml@.+$/.test(workflowId)) throw new Error("Run info requires the executing workflow identity");
  const { loadMarkdownMetadata, metadataManifestFields } = require("./markdown_metadata.cjs");
  const markdownMetadata = loadMarkdownMetadata(process.env.GITHUB_WORKSPACE || "", {
    embeddedMetadata: process.env.GH_AW_INFO_MARKDOWN_METADATA,
    embeddedMetadataFile: process.env.GH_AW_INFO_MARKDOWN_METADATA_FILE,
  });

  // Reject model names that contain an unresolved GitHub Actions expression.
  // This can happen when a vars.* expression was used for the model in the
  // workflow frontmatter but the variable is not defined in the repository,
  // causing GitHub Actions to pass the literal expression string at runtime.
  if (/\$\{\{/.test(model)) {
    const message = `${ERR_CONFIG}: GH_AW_INFO_MODEL contains an unresolved GitHub Actions expression: ${JSON.stringify(model)}`;
    core.setFailed(message);
    throw new Error(message);
  }

  const modelConfig = parseCompiledModelConfig(process.env.GH_AW_INFO_MODEL_CONFIG, process.env.GH_AW_INFO_MAX_AI_CREDITS, message => core.warning(message));

  // A router value (router, router/economy, ...) chooses model routing; it is not a
  // model name. Router values are accepted when written in the workflow, where the
  // compiler turns them into routing, and from a whole-model expression on a workflow
  // compiled for routing chosen at run time, where the activation job enables routing
  // first. When the main agent's model is not routed for this run and a variable or
  // expression resolves to a router value, stop before the agent starts instead of
  // passing it to the engine as a model. When the model expression resolves empty,
  // the harness uses the model-variable fallback (GH_AW_INFO_MODEL_FALLBACK mirrors
  // GH_AW_MODEL_FALLBACK), so check that value.
  const effectiveModel = model.trim() || (process.env.GH_AW_INFO_MODEL_FALLBACK || "").trim();
  if (isRouterModelValue(effectiveModel) && modelConfig?.routing?.enabled !== true) {
    const message =
      `${ERR_CONFIG}: the main agent's model resolved to the router value ${JSON.stringify(effectiveModel)} at run time. ` +
      `Router values (${[...ROUTER_MODEL_VALUES].join(", ")}) are routed only when written in the workflow's model or engine.model, or when that model is a single expression on a workflow that supports routing; they are not accepted from variables such as vars.GH_AW_MODEL_AGENT_<ENGINE> or vars.GH_AW_DEFAULT_MODEL_<ENGINE>. ` +
      "Set a model name in the variable or expression, or write the router value in the workflow and recompile. See https://github.github.com/gh-aw/reference/model-routing/";
    core.setFailed(message);
    throw new Error(message);
  }

  /** @type {Record<string, unknown>} */
  const awInfo = {
    engine_id: process.env.GH_AW_INFO_ENGINE_ID || "",
    engine_name: process.env.GH_AW_INFO_ENGINE_NAME || "",
    model,
    version: process.env.GH_AW_INFO_VERSION || "",
    agent_version: process.env.GH_AW_INFO_AGENT_VERSION || "",
    workflow_name: process.env.GH_AW_INFO_WORKFLOW_NAME || "",
    workflow_id: workflowId,
    ...metadataManifestFields(markdownMetadata),
    workflow_call_id: buildWorkflowCallId(ctx.runId, process.env.GITHUB_RUN_ATTEMPT, workflowId),
    // GITHUB_WORKFLOW_REF identifies the top-level caller for reusable workflows.
    caller_workflow_ref: process.env.GITHUB_WORKFLOW_REF || process.env.GH_AW_SPLIT_CALLER || "",
    experimental: process.env.GH_AW_INFO_EXPERIMENTAL === "true",
    supports_tools_allowlist: process.env.GH_AW_INFO_SUPPORTS_TOOLS_ALLOWLIST === "true",
    cache_memory: process.env.GH_AW_INFO_CACHE_MEMORY === "true",
    run_id: ctx.runId,
    run_number: ctx.runNumber,
    run_attempt: process.env.GITHUB_RUN_ATTEMPT,
    repository: ctx.repo ? ctx.repo.owner + "/" + ctx.repo.repo : "",
    ref: ctx.ref,
    sha: ctx.sha,
    actor: ctx.actor,
    event_name: ctx.eventName,
    target_repo: process.env.GH_AW_INFO_TARGET_REPO || "",
    staged: process.env.GH_AW_INFO_STAGED === "true",
    dry_run: process.env.GH_AW_INFO_DRY_RUN === "true",
    allowed_domains: allowedDomains,
    firewall_enabled: process.env.GH_AW_INFO_FIREWALL_ENABLED === "true",
    awf_version: process.env.GH_AW_INFO_AWF_VERSION || "",
    awmg_version: process.env.GH_AW_INFO_AWMG_VERSION || "",
    agent_runtime: process.env.GH_AW_INFO_AGENT_RUNTIME || "",
    steps: {
      firewall: process.env.GH_AW_INFO_FIREWALL_TYPE || "",
    },
    created_at: new Date().toISOString(),
  };
  if (process.env.GH_AW_INFO_MODEL_AUTHORED === "true") awInfo.model_authored = true;
  if (awInfo.dry_run) {
    core.warning("Dry-run disables compiler-managed GitHub mutations only. Custom scripts/jobs, agent shell commands, external MCP servers, and custom credentials are not verified read-only.");
  }

  if (process.env.GH_AW_INFO_FETCH_RUN_CREATED_AT === "true") {
    try {
      // @ts-ignore - global.github is set by setupGlobals() from github-script context
      const github = githubClient || global.github;
      const response = await github.rest.actions.getWorkflowRun({
        owner: ctx.repo.owner,
        repo: ctx.repo.repo,
        run_id: ctx.runId,
      });
      const runCreatedAt = response.data.created_at || "";
      core.setOutput("run_created_at", runCreatedAt);
    } catch (err) {
      core.warning(`Unable to load workflow-run creation time: ${getErrorMessage(err)}`);
      core.setOutput("run_created_at", "");
    }
  }

  // Compiler-resolved BYOK GenAI provider (e.g. azure.ai.openai); absent for GitHub-hosted inference.
  const genAiProvider = (process.env.GH_AW_INFO_GENAI_PROVIDER || "").trim();
  if (genAiProvider) {
    awInfo.genai_provider = genAiProvider;
    const serverAddress = genAiServerAddress(process.env.GH_AW_INFO_GENAI_ENDPOINT);
    if (serverAddress) awInfo.genai_server_address = serverAddress;
  }

  const frontmatterSource = process.env.GH_AW_INFO_FRONTMATTER_SOURCE || "";
  if (frontmatterSource) {
    awInfo.frontmatter_source = frontmatterSource;
  }

  const frontmatterEmoji = process.env.GH_AW_INFO_FRONTMATTER_EMOJI || "";
  if (frontmatterEmoji) {
    awInfo.frontmatter_emoji = frontmatterEmoji;
  }

  const bodyModified = process.env.GH_AW_INFO_BODY_MODIFIED;
  if (bodyModified === "true" || bodyModified === "false") {
    awInfo.body_modified = bodyModified === "true";
  }

  // Include cli_version only when set (released builds only)
  const cliVersion = process.env.GH_AW_INFO_CLI_VERSION;
  if (cliVersion) {
    awInfo.cli_version = cliVersion;
  }
  // The executing lock supplies the versions, not the caller or a later lookup of its ref.
  const signature = process.env.GH_AW_SPLIT_SIGNATURE;
  if (signature && /^sha256:[0-9a-f]{64}$/.test(signature)) {
    awInfo.split_signature = signature;
    const format = process.env.GH_AW_SPLIT_FORMAT_VERSION;
    const version = process.env.GH_AW_SPLIT_CALLEE_VERSION || cliVersion;
    if (format && /^[1-9]\d{0,8}$/.test(format)) awInfo.split_format_version = Number(format);
    if (version && /^[a-zA-Z0-9][a-zA-Z0-9_.:+-]{0,199}$/.test(version)) awInfo.split_callee_version = version;
  }

  // Include deployment_state when triggered by a deployment_status event.
  // This makes the deployment state available to the agent without requiring it to
  // read the raw event payload, and is propagated to child workflows via aw_context.
  const deploymentState = ctx.payload?.deployment_status?.state;
  if (deploymentState && typeof deploymentState === "string") {
    awInfo.deployment_state = deploymentState;
  }

  // Include workflow_run_conclusion when triggered by a workflow_run event.
  // This makes the triggering run conclusion available to the agent without requiring it
  // to read the raw event payload, and is propagated to child workflows via aw_context.
  const workflowRunConclusion = ctx.payload?.workflow_run?.conclusion;
  if (workflowRunConclusion && typeof workflowRunConclusion === "string") {
    awInfo.workflow_run_conclusion = workflowRunConclusion;
  }

  const features = parseFeaturesFromEnv(core);
  if (features) {
    awInfo.features = features;
  }

  const skills = parseSkillsFromEnv(core);
  if (skills) {
    awInfo.skills = skills;
    core.info(`Configured frontmatter skills (${skills.length}): ${skills.join(", ")}`);
  }
  if (process.env.GH_AW_INFO_SUB_AGENT_MODELS) {
    const models = JSON.parse(process.env.GH_AW_INFO_SUB_AGENT_MODELS);
    if (!Array.isArray(models)) throw new Error("GH_AW_INFO_SUB_AGENT_MODELS must be an array");
    awInfo.sub_agent_models = models;
  }

  // Harness identity comes from the compiled configuration, never from engine_id or model output.
  const engineHarness = normalizeEngineHarness(process.env.GH_AW_INFO_ENGINE_HARNESS);
  if (engineHarness) {
    awInfo.engine_harness = engineHarness;
  } else if (process.env.GH_AW_INFO_ENGINE_HARNESS) {
    core.warning(`Ignoring unsupported GH_AW_INFO_ENGINE_HARNESS: ${JSON.stringify(process.env.GH_AW_INFO_ENGINE_HARNESS)}`);
  }
  // workflow_ref is the executing workflow reference (job.workflow_ref), distinct from caller_workflow_ref.
  if (workflowId) {
    awInfo.workflow_ref = workflowId;
  }
  // job.workflow_sha identifies the executing workflow, unlike the caller's GITHUB_WORKFLOW_SHA.
  const workflowSha = process.env.GH_AW_INFO_WORKFLOW_SHA || process.env.GH_AW_SPLIT_CALLEE_SHA;
  if (workflowSha && [40, 64].includes(workflowSha.length) && /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(workflowSha)) {
    awInfo.workflow_sha = workflowSha;
  }
  const executionEnvironment = {};
  for (const [field, variable] of Object.entries({ os: "RUNNER_OS", architecture: "RUNNER_ARCH", imageOS: "ImageOS", imageVersion: "ImageVersion" })) {
    const value = process.env[variable];
    if (value) executionEnvironment[field] = value;
  }
  if (Object.keys(executionEnvironment).length) {
    awInfo.execution_environment = executionEnvironment;
  }
  const serverUrl = parseServerUrl(ctx.serverUrl || process.env.GITHUB_SERVER_URL);
  if (serverUrl) {
    awInfo.server_url = serverUrl;
  }
  // Configured routing, model policy and budget, published even when routing is disabled or later fails.
  if (modelConfig) {
    awInfo.model_config = modelConfig;
  }

  // Include aw_context when the workflow was triggered by a caller that relayed
  // orchestration context via workflow inputs or repository_dispatch client payload.
  // Validates JSON format and structure before populating the context key in aw_info.json.
  const workflowInputs = ctx.eventName === "workflow_call" ? readWorkflowInputs(core) : {};
  const inputPayload = ctx.eventName === "workflow_call" ? { inputs: workflowInputs } : ctx.payload;
  const queueRuntime = process.env.GH_AW_WORK_QUEUE_ENABLED === "true" ? resolveWorkQueueRuntime(inputPayload) : null;
  const webhookContext = normalizeWebhookContext(readInboundAwContext(inputPayload));
  const awContextRaw = inputPayload?.inputs?.aw_context ?? inputPayload?.client_payload?.aw_context;
  let expressionAwContext = "{}";
  if (awContextRaw != null) {
    try {
      let parsed = typeof awContextRaw === "string" ? JSON.parse(awContextRaw) : awContextRaw;
      if (webhookContext) parsed = { ...parsed, ...webhookContext, item_type: "", item_number: "", comment_id: "", comment_node_id: "" };

      // Validate: must be a plain non-null object (not an array or primitive)
      if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
        core.warning(`aw_context must be a JSON object, got: ${typeof parsed}`);
      } else {
        if (Object.hasOwn(parsed, "issue_status") && !isIssueStatusContext(parsed.issue_status)) {
          core.warning("aw_context contains an invalid issue_status value. Ignoring aw_context.");
          parsed = null;
        }
        try {
          if (parsed !== null && queueRuntime) {
            parsed = normalizeWorkQueueContext(parsed);
            if (queueRuntime.assignment && !Object.hasOwn(parsed, "work_queue_assignment")) parsed = { ...parsed, work_queue_assignment: queueRuntime.assignment };
          } else if (parsed !== null) {
            parsed = normalizeLegacyWorkQueueContext(parsed, inputPayload?.inputs?.work_queue_claim ?? inputPayload?.client_payload?.work_queue_claim);
          }
        } catch (error) {
          core.warning(`${getErrorMessage(error)}. Ignoring aw_context.`);
          parsed = null;
        }
        if (parsed !== null) {
          // Only validated batch context and queue assignments may contain nested data.
          const nestedKeys = Object.entries(parsed)
            .filter(([k, v]) => k !== (queueRuntime ? "work_queue_assignment" : "work_queue") && !["issue_status"].includes(k) && !(webhookContext && ["webhook", "items"].includes(k)) && v !== null && typeof v === "object")
            .map(([k]) => k);
          if (nestedKeys.length > 0) {
            core.warning(`aw_context contains nested objects for keys: ${nestedKeys.join(", ")}. Ignoring aw_context.`);
          } else {
            expressionAwContext = JSON.stringify(parsed);
            // Validate: required fields must be present
            const requiredFields = ["run_id", "repo", "workflow_id"];
            const missingFields = requiredFields.filter(f => !(f in parsed));
            if (missingFields.length > 0 && !webhookContext) {
              core.warning(`aw_context is missing required fields: ${missingFields.join(", ")}. Ignoring aw_context.`);
            } else {
              awInfo.context = parsed;
            }
          }
        }
      }
    } catch {
      core.warning("Failed to parse aw_context input as JSON.");
    }
  }
  core.setOutput("aw_context", expressionAwContext);

  // Shape-validated aw_context contributes caller-supplied metadata and webhook context.
  const githubEvent = projectGithubEvent(ctx.eventName, ctx.payload, awInfo.context, workflowInputs);
  if (githubEvent) {
    awInfo.github_event = githubEvent;
  }

  // Write to /tmp/gh-aw directory to avoid inclusion in PR
  try {
    fs.mkdirSync(TMP_GH_AW_PATH, { recursive: true });
  } catch (err) {
    throw new Error(`${ERR_SYSTEM}: Failed to create directory ${TMP_GH_AW_PATH}: ${getErrorMessage(err)}`, { cause: err });
  }
  writeMergedModelsJSON(core);
  const tmpPath = TMP_GH_AW_PATH + "/aw_info.json";
  try {
    fs.writeFileSync(tmpPath, JSON.stringify(awInfo, null, 2));
  } catch (err) {
    throw new Error(`${ERR_SYSTEM}: Failed to write file ${tmpPath}: ${getErrorMessage(err)}`, { cause: err });
  }

  if (awInfo.staged) {
    logStagedPreviewInfo("Generating workflow info in staged mode — no changes applied");
  }

  /**
   * Parse optional features map from GH_AW_INFO_FEATURES.
   * @param {typeof import('@actions/core')} core
   * @returns {Record<string, unknown> | null}
   */
  function parseFeaturesFromEnv(core) {
    const featuresEnv = process.env.GH_AW_INFO_FEATURES;
    if (!featuresEnv) {
      return null;
    }
    try {
      const parsed = JSON.parse(featuresEnv);
      if (parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)) {
        return Object.keys(parsed).length > 0 ? parsed : null;
      }
      core.warning("GH_AW_INFO_FEATURES must be a JSON object, ignoring");
      return null;
    } catch {
      core.warning(`Failed to parse GH_AW_INFO_FEATURES: ${featuresEnv}`);
      return null;
    }
  }

  /**
   * Parse optional skills list from GH_AW_INFO_SKILLS.
   * @param {typeof import('@actions/core')} core
   * @returns {string[] | null}
   */
  function parseSkillsFromEnv(core) {
    const skillsEnv = process.env.GH_AW_INFO_SKILLS;
    if (!skillsEnv) {
      return null;
    }
    try {
      const parsed = JSON.parse(skillsEnv);
      if (!Array.isArray(parsed)) {
        core.warning("GH_AW_INFO_SKILLS must be a JSON array, ignoring");
        return null;
      }
      const skills = [];
      for (const [index, value] of parsed.entries()) {
        if (typeof value === "string" && value.length > 0) {
          skills.push(value);
          continue;
        }
        core.warning(`Ignoring invalid GH_AW_INFO_SKILLS[${index}] value: ${JSON.stringify(value)}`);
      }
      return skills.length > 0 ? skills : null;
    } catch (err) {
      const message = getErrorMessage(err);
      core.warning(`Failed to parse GH_AW_INFO_SKILLS: ${skillsEnv} (${message})`);
      return null;
    }
  }

  /**
   * Keep only the origin of an http(s) server URL.
   * @param {unknown} value
   * @returns {string}
   */
  function parseServerUrl(value) {
    if (typeof value !== "string" || !value) return "";
    try {
      const url = new URL(value);
      return url.protocol === "https:" || url.protocol === "http:" ? url.origin : "";
    } catch {
      return "";
    }
  }

  core.info("Generated aw_info.json at: " + tmpPath);

  // Set model and engine_id as outputs for reuse in other steps/jobs
  core.setOutput("model", awInfo.model);
  core.setOutput("engine_id", awInfo.engine_id);

  // Generate workflow overview and write to step summary
  await generateWorkflowOverview(core);
}

module.exports = { main };
