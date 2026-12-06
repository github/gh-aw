// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { execFileSync } = require("node:child_process");
const { canonicalProviderName } = require("./provider_names.cjs");
const { writeSecureOutput } = require("./convert_gateway_config_shared.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { INLINE_SKILL_MANIFEST, resolveWorkflowSkillPaths, writeWorkflowSkillArgs } = require("./pi_workflow_skills.cjs");
const { protectedPiSkillPaths, usesProtectedPiSkills, resolveInstalledMode, verifySystemPrompt } = require("./system_prompt_skills.cjs");
const { openPiDurableSession } = require("./durable_native_session.cjs");
const PI_MAX_EFFORT_MIN_VERSION = require("./model_routing_engines.json").engines.pi.effort_min_versions.max;

const DEFAULT_AGENT_DIR = "/tmp/gh-aw/pi-agent-dir";
const DEFAULT_SESSION_DIR = "/tmp/gh-aw/agent/pi-sessions";
// Pi 1.6.0 CLI options and short aliases that unconditionally consume the next token
// as a value (even if it is `--` or starts with `-`), matching dist/cli/args.js.
const PI_VALUE_FLAGS = new Set([
  "--provider",
  "--model",
  "--api-key",
  "--system-prompt",
  "--append-system-prompt",
  "--name",
  "-n",
  "--session",
  "--session-id",
  "--fork",
  "--session-dir",
  "--models",
  "--tools",
  "-t",
  "--exclude-tools",
  "-xt",
  "--thinking",
  "--export",
  "--extension",
  "-e",
  "--skill",
  "--prompt-template",
  "--theme",
]);

/**
 * Find the end-of-options `--` separator while skipping values consumed by Pi's
 * value-taking options (such as `--name --` or `-n --`).
 * @param {string[]} args
 * @returns {number}
 */
function findPiDoubleDash(args) {
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--") return i;
    if (PI_VALUE_FLAGS.has(args[i]) && i + 1 < args.length) i++;
  }
  return -1;
}

/** @param {string} [command] @param {typeof execFileSync} [execute] @param {string} [minimumVersion] */
function verifyPiVersion(command = process.env.GH_AW_PI_COMMAND || "pi", execute = execFileSync, minimumVersion = "1.0.0") {
  const executable = resolvePiExecutable(command);
  let version;
  try {
    version = execute(executable, ["--version"], { encoding: "utf8", timeout: 10000, maxBuffer: 4096 }).trim();
  } catch (error) {
    throw new Error(`Cannot verify installed Pi version: ${getErrorMessage(error)}`, { cause: error });
  }
  const match = /^(?:pi\s+)?v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$/i.exec(version);
  const minimum = minimumVersion.split(".").map(Number);
  const comparison = match ? [1, 2, 3].map((index, i) => Number(match[index]) - minimum[i]).find(value => value !== 0) || 0 : -1;
  if (!match || comparison < 0 || (comparison === 0 && match[4])) {
    throw new Error(`Pi v${minimumVersion} or newer is required${minimumVersion === PI_MAX_EFFORT_MIN_VERSION ? " for effort=max" : ""}; installed version is ${version}`);
  }
  return executable;
}

/** @param {string|null|undefined} effort */
function verifyPiThinkingEffort(effort) {
  if (effort === "max") verifyPiVersion(undefined, undefined, PI_MAX_EFFORT_MIN_VERSION);
}

/**
 * Whether the installed Pi CLI supports `max` thinking effort (Pi v1.3.0+).
 * Returns false only when an installed Pi binary explicitly reports < 1.3.0.
 * @param {string} [command]
 * @param {typeof execFileSync} [execute]
 * @returns {boolean}
 */
function piSupportsMaxThinkingLevel(command = process.env.GH_AW_PI_COMMAND || "pi", execute = execFileSync) {
  try {
    verifyPiVersion(command, execute, PI_MAX_EFFORT_MIN_VERSION);
    return true;
  } catch (error) {
    return !/for effort=max/.test(getErrorMessage(error));
  }
}

/** @param {string} [command] */
function resolvePiExecutable(command = process.env.GH_AW_PI_COMMAND || "pi") {
  const candidates =
    path.isAbsolute(command) || command.includes(path.sep)
      ? [path.resolve(command)]
      : (process.env.PATH || "")
          .split(path.delimiter)
          .filter(Boolean)
          .map(directory => path.join(directory, command));
  for (const candidate of candidates) {
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      return fs.realpathSync(candidate);
    } catch (error) {
      const code = error instanceof Error && "code" in error ? String(error.code) : "";
      if (!["EACCES", "ELOOP", "ENOENT", "ENOTDIR", "EPERM"].includes(code)) throw error;
    }
  }
  throw new Error(`Cannot resolve Pi executable "${command}"`);
}

/** @param {string} [raw] @returns {Record<string, any>} */
function parsePiConfig(raw = process.env.GH_AW_PI_CONFIG || "{}") {
  let config;
  try {
    config = JSON.parse(raw);
  } catch (error) {
    throw new Error(`Invalid Pi engine.config JSON: ${getErrorMessage(error)}`, { cause: error });
  }
  if (!config || typeof config !== "object" || Array.isArray(config)) throw new Error("Pi engine.config must be a JSON object");
  for (const [key, value] of Object.entries(config)) {
    if (!["settings", "model", "mcp", "session"].includes(key)) throw new Error(`Unknown Pi engine.config field: ${key}`);
    if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error(`Pi engine.config.${key} must be an object`);
  }
  if (config.mcp?.exposure !== undefined && !["direct", "deferred", "codemode", "hidden"].includes(config.mcp.exposure)) {
    throw new Error("Pi MCP exposure must be direct, deferred, codemode, or hidden");
  }
  return config;
}

/** @param {string} relativePath @returns {string} */
function resolvePiPackageFile(relativePath) {
  const roots = [
    ...(process.env.RUNNER_TEMP ? [path.join(process.env.RUNNER_TEMP, "gh-aw/engine-cli/node_modules")] : []),
    ...(require.resolve.paths("@earendil-works/pi-coding-agent") || []),
    ...(process.env.NODE_PATH || "").split(path.delimiter).filter(Boolean),
  ];
  const packageRoots = roots.map(root => path.join(root, "@earendil-works/pi-coding-agent"));
  if (process.env.GH_AW_PI_PACKAGE_ROOT) packageRoots.unshift(process.env.GH_AW_PI_PACKAGE_ROOT);
  for (const bin of (process.env.PATH || "").split(path.delimiter)) {
    if (!bin) continue;
    const executable = path.join(bin, "pi");
    if (!fs.existsSync(executable)) continue;
    let root = path.dirname(fs.realpathSync(executable));
    for (let depth = 0; depth < 4; depth++) {
      const manifest = path.join(root, "package.json");
      if (fs.existsSync(manifest)) {
        const pkg = JSON.parse(fs.readFileSync(manifest, "utf8"));
        if (pkg.name === "@earendil-works/pi-coding-agent") {
          packageRoots.push(root);
          break;
        }
      }
      root = path.dirname(root);
    }
  }
  for (const root of new Set(packageRoots)) {
    const entry = path.join(root, relativePath);
    if (fs.existsSync(entry)) return entry;
  }
  throw new Error("Pi coding-agent SDK is missing; install @earendil-works/pi-coding-agent@1.0.0 or newer");
}

/** @returns {Promise<any>} */
async function loadPiSDK() {
  return import(pathToFileURL(resolvePiPackageFile("dist/index.js")).href);
}

/** @param {string} provider @returns {string} */
function nativePiProvider(provider) {
  const canonical = canonicalProviderName(provider);
  if (!canonical) return "github-copilot";
  return { copilot: "github-copilot", gemini: "google" }[canonical] || canonical;
}

/** @param {Record<string, any>} config */
/**
 * Point GH_AW_PI_MODEL at the main model chosen by the shared "resolve configured model"
 * step in pi_models_json.cjs, so the SDK and RPC drivers launch the resolved model
 * rather than the configured alias. The configured provider prefix is kept.
 */
function applyResolvedPiModel() {
  if (process.env.GH_AW_PI_SUBAGENT_CHILD === "1" || !process.env.GH_AW_PI_MODEL) return;
  let resolved = "";
  try {
    resolved = fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE || "/tmp/gh-aw/pi-model", "utf8").trim();
  } catch {
    return;
  }
  if (!resolved) return;
  const configured = process.env.GH_AW_PI_MODEL;
  const slash = configured.indexOf("/");
  process.env.GH_AW_PI_MODEL = slash > 0 ? `${configured.slice(0, slash)}/${resolved}` : resolved;
}

/** @param {string} agentDir @returns {Record<string, any>} */
function readPiSettings(agentDir) {
  try {
    return JSON.parse(fs.readFileSync(path.join(agentDir, "settings.json"), "utf8"));
  } catch (error) {
    if (!(error instanceof Error) || !("code" in error) || error.code !== "ENOENT") throw error;
    return {};
  }
}

/**
 * @param {Record<string, any>} settings
 * @param {Record<string, any> | undefined} configured
 * @param {{mapped_effort: string | null} | null} routingSelection
 * @param {{mapped_effort: string | null} | null} tierSelection
 */
function applyPiThinkingSelection(settings, configured, routingSelection, tierSelection) {
  if (routingSelection) {
    if (routingSelection.mapped_effort) settings.defaultThinkingLevel = routingSelection.mapped_effort;
    else delete settings.defaultThinkingLevel;
  } else if (tierSelection && !configured?.defaultThinkingLevel) {
    if (tierSelection.mapped_effort) settings.defaultThinkingLevel = tierSelection.mapped_effort;
    else delete settings.defaultThinkingLevel;
  }
}

/**
 * @param {{
 *   resumedSDK: boolean,
 *   routingSelection?: {mapped_effort: string | null} | null,
 *   tierSelection?: {mapped_effort: string | null} | null,
 *   configuredThinking?: string | null,
 *   defaultThinking?: string | null,
 * }} options
 */
function resolvePiMainThinkingLevel(options) {
  const selected = options.resumedSDK ? (options.routingSelection?.mapped_effort ?? options.tierSelection?.mapped_effort) : undefined;
  return selected ?? options.configuredThinking ?? options.defaultThinking ?? "medium";
}

function preparePiRuntime(config = parsePiConfig()) {
  const bare = process.env.GH_AW_PI_BARE === "true";
  const lazy = process.env.GH_AW_SYSTEM_PROMPT_MODE !== undefined && resolveInstalledMode(process.env) === "lazy";
  const protectedSkillsEnabled = usesProtectedPiSkills(process.env);
  if (protectedSkillsEnabled && !bare) throw new Error("Protected Pi skills require Pi bare mode");
  const protectedSkills = protectedSkillsEnabled ? protectedPiSkillPaths(process.env) : null;
  if (lazy) verifySystemPrompt(process.env);
  const durableSession = openPiDurableSession();
  const agentDir = process.env.PI_CODING_AGENT_DIR || DEFAULT_AGENT_DIR;
  const routed = process.env.GH_AW_MODEL_ROUTING === "1";
  const persistedSelection = readPiModelRoutingSelection(agentDir, routed);
  const routingSelection = routed ? persistedSelection : null;
  if (!routingSelection) applyResolvedPiModel();
  const settingsPath = path.join(agentDir, "settings.json");
  const installedSettings = readPiSettings(agentDir);
  const settings = {
    ...installedSettings,
    defaultTools: [...new Set([...(Array.isArray(installedSettings.defaultTools) ? installedSettings.defaultTools : []), "+codemode", "+tool_search"])],
    sessionDir: durableSession?.directory || DEFAULT_SESSION_DIR,
    enableInstallTelemetry: false,
    ...config.settings,
    ...(durableSession ? { sessionDir: durableSession.directory } : {}),
    retry: {
      enabled: true,
      maxRetries: 2,
      baseDelayMs: 1000,
      maxAgentDelayMs: 30000,
      ...installedSettings.retry,
      ...config.settings?.retry,
    },
    defaultProjectTrust: "never",
  };
  applyPiThinkingSelection(settings, config.settings, routingSelection, persistedSelection);
  verifyPiThinkingEffort(settings.defaultThinkingLevel);
  for (const rawArgs of [process.env.GH_AW_PI_ARGS, process.env.GH_AW_PI_SUBAGENT_ARGS]) {
    if (!rawArgs) continue;
    const args = JSON.parse(rawArgs);
    if (Array.isArray(args)) {
      const limit = findPiDoubleDash(args);
      const end = limit >= 0 ? limit : args.length;
      for (let i = 0; i < end; i++) {
        if (args[i] === "--thinking" && i + 1 < end) verifyPiThinkingEffort(args[++i]);
        else if (args[i] === "--thinking=max") verifyPiThinkingEffort("max");
        else if (PI_VALUE_FLAGS.has(args[i]) && i + 1 < end) i++;
      }
    }
  }
  writeSecureOutput(settingsPath, JSON.stringify(settings, null, 2));

  const gatewayPath = path.join(process.env.RUNNER_TEMP || "/tmp", "gh-aw/mcp-config/mcp-servers.json");
  let gateway = { mcpServers: {} };
  try {
    gateway = JSON.parse(fs.readFileSync(gatewayPath, "utf8"));
  } catch (error) {
    if (!(error instanceof Error) || !("code" in error) || error.code !== "ENOENT") throw error;
  }
  for (const [name, server] of Object.entries(gateway.mcpServers || {})) {
    server.exposure = config.mcp?.exposure || server.exposure || "deferred";
    if (config.mcp?.toolExposure?.[name]) server.toolExposure = config.mcp.toolExposure[name];
  }
  writeSecureOutput(path.join(agentDir, "mcp.json"), JSON.stringify(gateway, null, 2));

  stagePiArtifacts(agentDir, protectedSkillsEnabled);
  // Bare mode disables discovery; load only explicitly selected skills.
  const skillPaths = protectedSkills ?? (bare ? resolveWorkflowSkillPaths(agentDir) : []);
  writeWorkflowSkillArgs(agentDir, skillPaths);
  return { agentDir, settings, config, routingSelection, tierSelection: routed ? null : persistedSelection, skillPaths, durableSession };
}

/** @param {string} agentDir @param {boolean} [protectedSkills] */
function stagePiArtifacts(agentDir, protectedSkills = false) {
  for (const kind of protectedSkills ? ["agents"] : ["skills", "agents"]) {
    const source = path.join(process.env.GH_AW_PI_STAGING_DIR || "/tmp/gh-aw/.pi", kind);
    if (fs.existsSync(source)) fs.cpSync(source, path.join(agentDir, kind), { recursive: true, dereference: false, filter: src => path.basename(src) !== INLINE_SKILL_MANIFEST });
  }
}

/**
 * Read the AWF model selection written by pi_models_json.cjs (`model-routing-selection.json`).
 * Mandatory and fail-closed when routed (`required === true`); optional for non-routed tier runs.
 * @param {string} agentDir
 * @param {boolean} [required]
 * @returns {{wire_model: string, mapped_effort: string|null}|null}
 */
function readPiModelRoutingSelection(agentDir, required = process.env.GH_AW_MODEL_ROUTING === "1") {
  const selectionPath = path.join(agentDir, "model-routing-selection.json");
  let selection;
  try {
    selection = JSON.parse(fs.readFileSync(selectionPath, "utf8"));
  } catch (error) {
    if (!required) return null;
    const message = error instanceof Error ? error.message : String(error);
    throw new Error(`AWF model routing selection is unavailable to Pi: ${message}`);
  }
  if (typeof selection?.wire_model !== "string" || !selection.wire_model) {
    if (!required) return null;
    throw new Error("AWF model routing selection has no wire model; refusing to start Pi");
  }
  return { wire_model: selection.wire_model, mapped_effort: typeof selection.mapped_effort === "string" ? selection.mapped_effort : null };
}

/**
 * Run the shared "resolve configured model" step for the main model when AWF is disabled.
 * Without AWF there is no live /reflect catalogue: exact ids, and alias names that are
 * bundled model ids (gpt-5-mini), pass through; other aliases fail with catalog_unavailable.
 * @param {NodeJS.ProcessEnv} [env]
 */
async function resolvePiModelWithoutAWF(env = process.env) {
  if (env.AWF_REFLECT_ENABLED === "1" || !env.GH_AW_PI_MODEL) return null;
  const { loadModelAliasMap, resolveEngineModel } = require("./resolve_model_alias.cjs");
  return resolveEngineModel({
    engine: "pi",
    role: "main",
    configuredModel: env.GH_AW_PI_MODEL,
    aliasMap: loadModelAliasMap({ envVar: "GH_AW_PI_MODEL_ALIASES", env }),
    reflectData: null,
    preserveAuto: true,
    env,
    logger: message => process.stderr.write(`[gh-aw/pi-runtime] ${message}\n`),
  });
}

async function main() {
  verifyPiVersion();
  const { agentDir } = preparePiRuntime();
  await resolvePiModelWithoutAWF();
  if (process.env.AWF_REFLECT_ENABLED !== "1" && fs.existsSync(path.join(agentDir, "agents"))) {
    const sdk = await loadPiSDK();
    const provider = process.env.GH_AW_PI_NATIVE_PROVIDER || nativePiProvider("copilot");
    const { preparePiSubagents } = require("./pi_subagent_config.cjs");
    await preparePiSubagents({
      agentDir,
      sdk,
      provider,
      reflectData: null,
      noCatalog: true,
      gateway: false,
      parentModel: process.env.GH_AW_PI_MODEL || "",
      logger: message => process.stderr.write(`[gh-aw/pi-subagent] ${message}\n`),
    });
  }
}

if (require.main === module) {
  main().catch(error => {
    process.stderr.write(`[gh-aw/pi-runtime] ${getErrorMessage(error)}\n`);
    process.exitCode = 1;
  });
}

module.exports = {
  parsePiConfig,
  loadPiSDK,
  resolvePiModelWithoutAWF,
  resolvePiExecutable,
  resolvePiPackageFile,
  nativePiProvider,
  preparePiRuntime,
  readPiSettings,
  applyPiThinkingSelection,
  resolvePiMainThinkingLevel,
  stagePiArtifacts,
  readPiModelRoutingSelection,
  verifyPiVersion,
  verifyPiThinkingEffort,
  piSupportsMaxThinkingLevel,
  PI_VALUE_FLAGS,
  findPiDoubleDash,
  DEFAULT_AGENT_DIR,
  DEFAULT_SESSION_DIR,
};
