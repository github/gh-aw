// @ts-check

const fs = require("fs");
const path = require("path");
const crypto = require("crypto");
const { HANDOFF_DIR, verifyBundle } = require("./system_prompt_skills.cjs");

const INVENTORY_PATH = "/tmp/gh-aw/skill_inventory.json";
const INSTALL_HISTORY_PATH = "/tmp/gh-aw/skill_install_history.json";

/**
 * Inventory only regular skill files in the staged engine directory and the
 * checked-out repository. Never follow links outside either tree.
 * @param {string} directory
 * @param {string} scope
 * @param {string} source
 */
function inventoryDirectory(directory, scope, source) {
  if (!fs.existsSync(directory) || fs.lstatSync(directory).isSymbolicLink()) return [];
  const skills = [];
  for (const entry of fs.readdirSync(directory, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))) {
    if (!entry.isDirectory()) continue;
    const file = path.join(directory, entry.name, "SKILL.md");
    if (!fs.existsSync(file) || !fs.lstatSync(file).isFile()) continue;
    const content = fs.readFileSync(file);
    skills.push({ name: entry.name, source: `${source}/${entry.name}`, scope, digest: `sha256:${crypto.createHash("sha256").update(content).digest("hex")}` });
  }
  return skills;
}

/** @param {Array<{name: string, source: string, scope: string, digest: string}>} skills */
function detectSkillConflicts(skills) {
  const groups = new Map();
  for (const skill of skills) groups.set(skill.name, [...(groups.get(skill.name) || []), skill]);
  return [...groups]
    .filter(([, entries]) => entries.length > 1 && (new Set(entries.map(entry => entry.digest)).size > 1 || new Set(entries.map(entry => entry.scope)).size > 1))
    .map(([name, entries]) => ({
      name,
      kind: new Set(entries.map(entry => entry.scope)).size > 1 ? "scope_collision" : "name_collision",
      sources: entries.map(entry => entry.source).sort(),
    }));
}

function main({ stagedRoot = "/tmp/gh-aw", inventoryPath = INVENTORY_PATH, historyPath = INSTALL_HISTORY_PATH } = {}) {
  const skillDir = process.env.GH_AW_SKILL_DIR || "";
  const workspace = process.env.GITHUB_WORKSPACE || "";
  const resolvedStagedRoot = path.resolve(stagedRoot);
  const staged = path.resolve(resolvedStagedRoot, skillDir);
  if (!skillDir || (staged !== resolvedStagedRoot && !staged.startsWith(resolvedStagedRoot + path.sep))) throw new Error("Invalid staged skill directory");
  const skills = inventoryDirectory(staged, "engine", `staged/${skillDir}`);
  if (workspace) {
    for (const directory of ["skills", ".github/skills"]) {
      skills.push(...inventoryDirectory(path.join(workspace, directory), "repository", directory));
    }
  }
  if (process.env.GH_AW_SYSTEM_PROMPT_MODE === "lazy") {
    const digest = process.env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "";
    const handoff = path.join(resolvedStagedRoot, path.basename(HANDOFF_DIR));
    for (const skill of verifyBundle(handoff, digest)) {
      skills.push({ name: skill.name, source: `aw-system/${skill.name}`, scope: "engine", digest: `sha256:${skill.sha256}` });
    }
  }
  skills.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0) || (a.source < b.source ? -1 : a.source > b.source ? 1 : 0));
  const conflicts = detectSkillConflicts(skills);
  const infoPath = path.join(resolvedStagedRoot, "aw_info.json");
  const specs = fs.existsSync(infoPath) ? (JSON.parse(fs.readFileSync(infoPath, "utf8")).skills ?? []) : [];
  const rawDecisions = process.env.GH_AW_SKILL_DECISIONS;
  const decisions = JSON.parse(rawDecisions || "{}");
  if (!Array.isArray(specs) || !specs.every(spec => typeof spec === "string")) throw new Error("Invalid frontmatter skill declarations");
  /** @type {{skill: string, enabled: boolean, names: string[]}[]} */
  const declarations = (rawDecisions === "" ? [] : specs).map((skill, i) => {
    const enabled = Object.hasOwn(decisions, i + 1) ? decisions[i + 1] : true;
    if (typeof enabled !== "boolean") throw new Error(`Invalid skills[${i}].enabled decision`);
    return { skill, enabled, names: [] };
  });
  if (fs.existsSync(historyPath)) {
    const history = JSON.parse(fs.readFileSync(historyPath, "utf8"));
    if (!Array.isArray(history)) throw new Error("Invalid skill installation history");
    const stagedDigests = new Map(skills.filter(skill => skill.source.startsWith("staged/")).map(skill => [skill.name, skill.digest]));
    for (const entry of history) {
      const index = /^frontmatter-(\d+)$/.exec(entry?.source)?.[1];
      const declaration = declarations[Number(index) - 1];
      if (declaration?.enabled && typeof entry.digest === "string" && stagedDigests.get(entry.name) === entry.digest) declaration.names.push(entry.name);
    }
    for (const conflict of detectSkillConflicts(history.filter(entry => entry && typeof entry.name === "string" && typeof entry.digest === "string" && typeof entry.source === "string").map(entry => ({ ...entry, scope: "engine" })))) {
      const existing = conflicts.find(item => item.name === conflict.name && item.kind === conflict.kind);
      if (existing) existing.sources = [...new Set([...existing.sources, ...conflict.sources])].sort();
      else conflicts.push(conflict);
    }
  }
  fs.mkdirSync(path.dirname(inventoryPath), { recursive: true });
  fs.writeFileSync(inventoryPath, JSON.stringify({ skills, conflicts, ...(declarations.length ? { declarations } : {}) }) + "\n");
  for (const conflict of conflicts) core.warning(`Skill conflict (${conflict.kind}): ${conflict.name} in ${conflict.sources.join(", ")}`);
  core.info(`Inventoried ${skills.length} skills; ${conflicts.length} conflict(s)`);
}

module.exports = { main, inventoryDirectory, detectSkillConflicts };
