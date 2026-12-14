// @ts-check
"use strict";

/**
 * Host-side staging for routed inline sub-agents (`model: router`, `router/economy`,
 * `router/balanced`, `router/robust`, and unshadowed size aliases or `auto` when
 * their filename stem was admitted by the compiler).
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
const { isReservedRouterModelName, isValidRoutingSubagentRole, parseAutomaticModelSelector, parseRouterModelSelector, ROUTING_SUBAGENT_PROVIDERS, sizeAliasObjective } = require("./awf_model_routing.cjs");

const MAX_SUBAGENTS_FILE_BYTES = 1_048_576;
const MAX_SUBAGENT_ROLES = 16;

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
 *   autoStems?: readonly string[],
 *   githubEnv?: string,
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
  if (!ROUTING_SUBAGENT_PROVIDERS.has(provider)) {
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
  const autoStems = new Set(options.autoStems);

  let entries;
  try {
    entries = fs.readdirSync(srcDir, { withFileTypes: true });
  } catch (error) {
    throw new Error(`Cannot read staged inline sub-agents directory ${srcDir}: ${getErrorMessage(error)}`, { cause: error });
  }

  /** @type {Array<{ filePath: string, role: string, rawModel: string, description: unknown, body: string, explicit: boolean }>} */
  const explicitAgents = [];
  /** @type {Array<{ filePath: string, role: string, rawModel: string, description: unknown, body: string, explicit: boolean }>} */
  const autoAgents = [];
  /** @type {typeof autoAgents} */
  const sizeAgents = [];
  /** @type {Map<string, number>} */
  const roleCounts = new Map();

  // Sort by codepoint order on filename stem to match Go's deterministic cap order.
  const sortedEntries = entries
    .filter(entry => entry.isFile() && entry.name.endsWith(ext))
    .map(({ name }) => ({ name, stem: name.slice(0, -ext.length) }))
    .sort((a, b) => (a.stem < b.stem ? -1 : a.stem > b.stem ? 1 : 0));
  for (const { name, stem } of sortedEntries) {
    const filePath = path.join(srcDir, name);
    const content = fs.readFileSync(filePath, "utf8");
    const frontmatter = readMarkdownMetadata("agent", content).value;
    if (!frontmatter || typeof frontmatter !== "object" || Array.isArray(frontmatter)) {
      throw new Error(`Inline sub-agent ${filePath} frontmatter must be a mapping`);
    }
    const rawModel = typeof frontmatter.model === "string" ? frontmatter.model.trim() : "";
    const role = engineId === "codex" ? stem : typeof frontmatter.name === "string" && frontmatter.name.trim() ? frontmatter.name.trim() : stem;
    roleCounts.set(role, (roleCounts.get(role) || 0) + 1);
    if (!rawModel) continue;
    const body = extractFrontmatterAndBody(content).markdown;
    if (isReservedRouterModelName(rawModel)) {
      explicitAgents.push({ filePath, role, rawModel, description: frontmatter.description, body, explicit: true });
    } else if (autoStems.has(stem)) {
      const autoMatch = parseAutomaticModelSelector(rawModel, { engineProvider: provider, allowEmpty: false });
      const agent = { filePath, role, rawModel, description: frontmatter.description, body, explicit: false };
      if (sizeAliasObjective(rawModel)) {
        sizeAgents.push(agent);
      } else if (autoMatch && (!autoMatch.providerPrefix || autoMatch.providerPrefix === provider)) {
        autoAgents.push(agent);
      }
    }
  }

  /** @type {Record<string, { provider: string, conversation: Array<{ role: "user", parts: Array<{ text: string }> }> }>} */
  const payload = Object.create(null);
  const sizeAliases = [];
  let roleCount = 0;
  let payloadBytes = 2; // JSON object braces.
  const needsBody = engineId !== "pi";

  // Size aliases must not displace explicit or auto prompts under either cap.
  for (const agent of [...explicitAgents, ...autoAgents, ...sizeAgents]) {
    if (agent.explicit && !parseRouterModelSelector(agent.rawModel)) {
      throw new Error(`Inline sub-agent ${agent.filePath} declares invalid router value ${JSON.stringify(agent.rawModel)}`);
    }
    if (!isValidRoutingSubagentRole(agent.role)) {
      if (agent.explicit) throw new Error(`Invalid routed sub-agent role name ${JSON.stringify(agent.role)} in ${agent.filePath}`);
      continue;
    }
    if ((roleCounts.get(agent.role) || 0) > 1) {
      if (agent.explicit) throw new Error(`Duplicate routed sub-agent role ${JSON.stringify(agent.role)} in ${agent.filePath}`);
      continue;
    }
    if (roleCount >= MAX_SUBAGENT_ROLES) {
      if (agent.explicit) throw new Error(`Too many routed inline sub-agents (maximum is ${MAX_SUBAGENT_ROLES})`);
      break;
    }
    if (!agent.explicit && needsBody && !String(agent.body || "").trim()) continue;
    const text = buildSubagentPromptText(agent.role, agent.description, agent.body);
    if (!text) {
      if (agent.explicit) throw new Error(`Routed inline sub-agent ${JSON.stringify(agent.role)} has no description or instructions for startup classification`);
      continue;
    }
    /** @satisfies {{ provider: string, conversation: Array<{ role: "user", parts: Array<{ text: string }> }> }} */
    const entry = {
      provider,
      conversation: [{ role: "user", parts: [{ text }] }],
    };
    const entryBytes = Buffer.byteLength(`${JSON.stringify(agent.role)}:${JSON.stringify(entry)}`, "utf8") + (roleCount > 0 ? 1 : 0);
    if (payloadBytes + entryBytes > MAX_SUBAGENTS_FILE_BYTES) {
      if (agent.explicit) throw new Error(`Staged routing sub-agents payload exceeds ${MAX_SUBAGENTS_FILE_BYTES} bytes`);
      process.stderr.write(`[stage-routing-subagents] skipping automatic role ${agent.role}: prompt exceeds remaining staging capacity\n`);
      continue;
    }
    roleCount++;
    payloadBytes += entryBytes;
    payload[agent.role] = entry;
    if (sizeAliasObjective(agent.rawModel)) sizeAliases.push(`${agent.role}=${agent.rawModel}`);
  }

  if (roleCount === 0) {
    if (autoStems.size > 0 && explicitAgents.length === 0) {
      fs.rmSync(outputFile, { force: true });
      process.stderr.write("[stage-routing-subagents] no eligible automatic prompts remain after activation\n");
      return payload;
    }
    throw new Error(`No routed inline sub-agents found in ${srcDir}`);
  }

  const serialized = JSON.stringify(payload);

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
  // Only the host knows which compiler-admitted prompts fit after interpolation.
  // Validated role names cannot contain commas, equals signs or newlines.
  if (sizeAliases.length && options.githubEnv) {
    try {
      fs.appendFileSync(options.githubEnv, `GH_AW_ROUTED_SIZE_ALIASES=${sizeAliases.join(",")}\n`);
    } catch (error) {
      throw new Error(`Cannot publish staged size aliases: ${getErrorMessage(error)}`, { cause: error });
    }
  }
  return payload;
}

// Released AWF versions reject both missing and empty subagentsFile payloads.
/** @param {string} configPath */
function dropUnstagedAuto(configPath) {
  const config = JSON.parse(fs.readFileSync(configPath, "utf8"));
  const routing = config.apiProxy?.routing;
  if (!routing?.subagentsFile) return;
  delete routing.subagentsFile;
  if (!routing.task) {
    delete config.apiProxy.routing;
    delete config.experimental.modelRouting;
    if (Object.keys(config.experimental).length === 0) delete config.experimental;
    if (config.container?.images) delete config.container.images.router;
  }
  fs.writeFileSync(configPath, `${JSON.stringify(config)}\n`);
}

if (require.main === module) {
  try {
    if (process.argv[2] === "--drop-unstaged-auto") {
      dropUnstagedAuto(process.argv[3]);
    } else {
      const staged = stageRoutingSubagents({
        srcDir: process.env.GH_AW_SUB_AGENT_SRC_DIR || "",
        ext: process.env.GH_AW_SUB_AGENT_EXT || ".agent.md",
        outputFile: process.env.GH_AW_ROUTING_SUBAGENTS_FILE || "",
        provider: process.env.GH_AW_ROUTING_SUBAGENTS_PROVIDER || "",
        engineId: process.env.GH_AW_ENGINE_ID || "",
        autoStems: process.env.GH_AW_ROUTING_SUBAGENTS_AUTO?.split(",").filter(Boolean),
        githubEnv: process.env.GITHUB_ENV,
      });
      const roles = Object.keys(staged);
      process.stdout.write(`[stage-routing-subagents] staged ${roles.length} routed sub-agent(s): ${roles.join(", ")}\n`);
    }
  } catch (error) {
    process.stderr.write(`[stage-routing-subagents] ${getErrorMessage(error)}\n`);
    process.exit(1);
  }
}

module.exports = {
  buildSubagentPromptText,
  dropUnstagedAuto,
  stageRoutingSubagents,
};
