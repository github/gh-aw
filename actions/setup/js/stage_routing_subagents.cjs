// @ts-check
"use strict";

/**
 * Host-side staging for routed inline sub-agents (`model: router`, `router/economy`,
 * `router/balanced`, `router/robust`).
 *
 * Invoked by `restore_inline_sub_agents.sh` after inline sub-agents are restored and
 * before AWF starts. Reads staged inline sub-agent files from the activation artifact,
 * extracts each routed sub-agent's static prompt conversation and trusted provider
 * binding, and writes one private JSON file (`0o600`) for `apiProxy.routing.subagentsFile`.
 */

const fs = require("node:fs");
const path = require("node:path");
const { getErrorMessage } = require("./error_helpers.cjs");
const { extractFrontmatterAndBody } = require("./frontmatter_hash_pure.cjs");
const { readMarkdownMetadata } = require("./markdown_metadata.cjs");
const { isReservedRouterModelName, parseRouterModelSelector } = require("./awf_model_routing.cjs");

const MAX_SUBAGENTS_FILE_BYTES = 1_048_576;
const MAX_SUBAGENT_ROLES = 16;
const MAX_SUBAGENT_ROLE_LENGTH = 128;
const SUBAGENT_ROLE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_.:/-]*$/;
const SUBAGENT_PROVIDERS = new Set(["copilot", "openai", "anthropic"]);

/**
 * Build the static user prompt text from a sub-agent's description and body.
 * Synthetic name-only descriptions inserted by activation identity normalization
 * are omitted when instructions are present so the classifier sees the real role prompt.
 *
 * @param {string} role
 * @param {unknown} rawDescription
 * @param {string} rawBody
 * @returns {string}
 */
function buildSubagentPromptText(role, rawDescription, rawBody) {
  const description = typeof rawDescription === "string" ? rawDescription.trim() : "";
  const body = String(rawBody || "").trim();
  if (description && body) {
    return description === role ? body : `${description}\n\n${body}`;
  }
  return body || description;
}

/**
 * Stage routed inline sub-agent conversations and trusted provider bindings into a
 * private host JSON file consumed by AWF (`apiProxy.routing.subagentsFile`).
 *
 * @param {{
 *   srcDir: string,
 *   ext?: string,
 *   outputFile: string,
 *   provider: string,
 *   engineId?: string,
 * }} options
 * @returns {Record<string, { provider: string, conversation: Array<{ role: "user", parts: Array<{ text: string }> }> }>}
 */
function stageRoutingSubagents(options) {
  const outputFile = String(options.outputFile || "").trim();
  if (!outputFile) {
    throw new Error("GH_AW_ROUTING_SUBAGENTS_FILE is required to stage routed sub-agents");
  }
  const provider = String(options.provider || "")
    .trim()
    .toLowerCase();
  if (!SUBAGENT_PROVIDERS.has(provider)) {
    throw new Error(`Unsupported routed sub-agent provider ${JSON.stringify(provider)}; expected copilot, openai, or anthropic`);
  }
  const ext = String(options.ext || ".agent.md");
  const srcDir = String(options.srcDir || "").trim();
  if (!srcDir) {
    throw new Error("GH_AW_SUB_AGENT_SRC_DIR is required to locate staged inline sub-agents");
  }
  const engineId = String(options.engineId || "")
    .trim()
    .toLowerCase();

  let entries;
  try {
    entries = fs.readdirSync(srcDir, { withFileTypes: true });
  } catch (error) {
    throw new Error(`Cannot read staged inline sub-agents directory ${srcDir}: ${getErrorMessage(error)}`, { cause: error });
  }

  /** @type {Record<string, { provider: string, conversation: Array<{ role: "user", parts: Array<{ text: string }> }> }>} */
  const payload = Object.create(null);
  let roleCount = 0;

  for (const entry of entries.sort((a, b) => a.name.localeCompare(b.name))) {
    if (!entry.isFile() || !entry.name.endsWith(ext)) continue;
    const filePath = path.join(srcDir, entry.name);
    const content = fs.readFileSync(filePath, "utf8");
    const frontmatter = readMarkdownMetadata("agent", content).value;
    if (!frontmatter || typeof frontmatter !== "object" || Array.isArray(frontmatter)) {
      throw new Error(`Inline sub-agent ${filePath} frontmatter must be a mapping`);
    }
    const rawModel = typeof frontmatter.model === "string" ? frontmatter.model.trim() : "";
    if (!rawModel || !isReservedRouterModelName(rawModel)) continue;
    if (!parseRouterModelSelector(rawModel)) {
      throw new Error(`Inline sub-agent ${filePath} declares invalid router value ${JSON.stringify(rawModel)}`);
    }

    const stem = entry.name.slice(0, -ext.length);
    const role = engineId === "codex" ? stem : typeof frontmatter.name === "string" && frontmatter.name.trim() ? frontmatter.name.trim() : stem;
    if (!role || role.length > MAX_SUBAGENT_ROLE_LENGTH || !SUBAGENT_ROLE_PATTERN.test(role) || role.toLowerCase() === "main") {
      throw new Error(`Invalid routed sub-agent role name ${JSON.stringify(role)} in ${filePath}`);
    }
    if (Object.prototype.hasOwnProperty.call(payload, role)) {
      throw new Error(`Duplicate routed sub-agent role ${JSON.stringify(role)} in ${filePath}`);
    }
    if (++roleCount > MAX_SUBAGENT_ROLES) {
      throw new Error(`Too many routed inline sub-agents (maximum is ${MAX_SUBAGENT_ROLES})`);
    }

    const body = extractFrontmatterAndBody(content).markdown;
    const text = buildSubagentPromptText(role, frontmatter.description, body);
    if (!text) {
      throw new Error(`Routed inline sub-agent ${JSON.stringify(role)} has no description or instructions for startup classification`);
    }

    payload[role] = {
      provider,
      conversation: [{ role: "user", parts: [{ text }] }],
    };
  }

  if (roleCount === 0) {
    throw new Error(`No routed inline sub-agents found in ${srcDir}`);
  }

  const serialized = JSON.stringify(payload);
  if (Buffer.byteLength(serialized, "utf8") > MAX_SUBAGENTS_FILE_BYTES) {
    throw new Error(`Staged routing sub-agents payload exceeds ${MAX_SUBAGENTS_FILE_BYTES} bytes`);
  }

  const parentDir = path.dirname(outputFile);
  fs.mkdirSync(parentDir, { recursive: true, mode: 0o700 });
  const tempFile = `${outputFile}.tmp.${process.pid}.${Date.now()}`;
  const openFlags = fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_EXCL | (fs.constants.O_NOFOLLOW ?? 0);
  const fd = fs.openSync(tempFile, openFlags, 0o600);
  try {
    fs.writeFileSync(fd, serialized, "utf8");
  } finally {
    fs.closeSync(fd);
  }
  try {
    fs.chmodSync(tempFile, 0o600);
    fs.renameSync(tempFile, outputFile);
  } catch (error) {
    try {
      fs.unlinkSync(tempFile);
    } catch {
      // Best-effort cleanup of temporary staging file.
    }
    throw error;
  }
  return payload;
}

if (require.main === module) {
  try {
    const staged = stageRoutingSubagents({
      srcDir: process.env.GH_AW_SUB_AGENT_SRC_DIR || "",
      ext: process.env.GH_AW_SUB_AGENT_EXT || ".agent.md",
      outputFile: process.env.GH_AW_ROUTING_SUBAGENTS_FILE || "",
      provider: process.env.GH_AW_ROUTING_SUBAGENTS_PROVIDER || "",
      engineId: process.env.GH_AW_ENGINE_ID || "",
    });
    const roles = Object.keys(staged);
    process.stdout.write(`[stage-routing-subagents] staged ${roles.length} routed sub-agent(s): ${roles.join(", ")}\n`);
  } catch (error) {
    process.stderr.write(`[stage-routing-subagents] ${getErrorMessage(error)}\n`);
    process.exit(1);
  }
}

module.exports = {
  buildSubagentPromptText,
  stageRoutingSubagents,
};
