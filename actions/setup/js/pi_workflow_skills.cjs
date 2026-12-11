// @ts-check
"use strict";

// pi_workflow_skills.cjs
//
// Derives the explicit skill load list for bare Pi runs from the inline skills
// that activation actually extracted and staged (see extract_inline_skills.cjs).
// Bare mode disables ambient skill discovery, so only these workflow-owned skills
// are loaded, through one list shared by the CLI, sub-agents, and SDK/RPC drivers.

const fs = require("node:fs");
const path = require("node:path");
const { assertProtectedMount, nativeSkillPaths, protectedDirectory, PI_NATIVE_SKILLS_ISOLATION } = require("./system_prompt_skills.cjs");

// Written by activation next to the extracted skills; listed in extraction order.
const INLINE_SKILL_MANIFEST = ".gh-aw-inline-skills.json";
// Legacy/eager runtime list consumed by the CLI and the sub-agent extension.
const WORKFLOW_SKILL_ARGS_FILE = "workflow-skill-args";
const DEFAULT_STAGING_DIR = "/tmp/gh-aw/.pi";
const SKILL_NAME_RE = /^[a-z][a-z0-9_-]*$/;
// Paths are word-split by the shell command line, so only allow characters that are inert there.
const UNSAFE_PATH_RE = /[^A-Za-z0-9._/-]/;

/** @param {string} name @param {NodeJS.ProcessEnv} env */
function assertUnreservedSkillName(name, env) {
  if (env.GH_AW_SYSTEM_PROMPT_OPT_IN === "true" && name.startsWith("aw-")) throw new Error("Inline skill names beginning with aw- are reserved for AW");
}

/**
 * @param {string} skillsDir
 * @param {NodeJS.ProcessEnv} env
 * @param {boolean} [required]
 */
function readWorkflowSkillNames(skillsDir, env, required = false) {
  const manifestPath = path.join(skillsDir, INLINE_SKILL_MANIFEST);
  let names;
  try {
    if (!fs.lstatSync(manifestPath).isFile()) throw new Error("Not a regular file");
    names = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  } catch (error) {
    if (!required && error instanceof Error && "code" in error && error.code === "ENOENT") return [];
    throw new Error(`Invalid Pi inline skill manifest ${manifestPath}`, { cause: error });
  }
  if (!Array.isArray(names)) throw new Error(`Invalid Pi inline skill manifest ${manifestPath}`);
  const unique = new Set(names);
  for (const name of unique) {
    if (typeof name !== "string" || !SKILL_NAME_RE.test(name)) throw new Error(`Invalid Pi inline skill name in manifest: ${JSON.stringify(name)}`);
    assertUnreservedSkillName(name, env);
  }
  return [...unique];
}

/**
 * @param {string} agentDir
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string[]}
 */
function resolveWorkflowSkillPaths(agentDir, env = process.env) {
  if (env.GH_AW_SYSTEM_PROMPT_MODE === "lazy") return protectedWorkflowSkillPaths(env);
  const names = readWorkflowSkillNames(path.join(env.GH_AW_PI_STAGING_DIR || DEFAULT_STAGING_DIR, "skills"), env);
  return names.flatMap(name => {
    const skillPath = path.join(agentDir, "skills", name, "SKILL.md");
    if (UNSAFE_PATH_RE.test(skillPath)) throw new Error(`Unsafe Pi skill path: ${skillPath}`);
    try {
      return fs.lstatSync(skillPath).isFile() ? [skillPath] : [];
    } catch {
      return [];
    }
  });
}

/** @param {NodeJS.ProcessEnv} env */
function protectedWorkflowSkillsDirectory(env) {
  if (env.GH_AW_SYSTEM_PROMPT_OPT_IN !== "true") throw new Error("Lazy Pi workflow skills require the system prompt opt-in");
  return path.join(path.dirname(protectedDirectory(env)), "trusted-pi-workflow-skills");
}

/** @param {string} skillsDir @param {string} name */
function regularSkillPath(skillsDir, name) {
  const folder = path.join(skillsDir, name);
  const file = path.join(folder, "SKILL.md");
  if (UNSAFE_PATH_RE.test(file)) throw new Error(`Unsafe Pi skill path: ${file}`);
  if (!fs.lstatSync(folder).isDirectory() || !fs.lstatSync(file).isFile()) throw new Error(`Invalid Pi inline skill file: ${file}`);
  return file;
}

/**
 * Install only activation-listed workflow skills on the host, after deferred substitutions
 * and before AWF launches. The empty manifest is required even when there are no inline skills.
 * @param {NodeJS.ProcessEnv} env
 * @param {string} [stagingDir]
 */
function installWorkflowSkills(env, stagingDir = DEFAULT_STAGING_DIR) {
  const destination = protectedWorkflowSkillsDirectory(env);
  const source = path.join(stagingDir, "skills");
  const names = readWorkflowSkillNames(source, env);
  if (names.length && fs.realpathSync(source) !== source) throw new Error("Pi inline skill staging has a symlinked parent");
  fs.mkdirSync(destination, { mode: 0o700 });
  for (const name of names) {
    const file = regularSkillPath(source, name);
    const folder = path.join(destination, name);
    fs.mkdirSync(folder, { mode: 0o700 });
    fs.copyFileSync(file, path.join(folder, "SKILL.md"), fs.constants.COPYFILE_EXCL);
  }
  fs.writeFileSync(path.join(destination, INLINE_SKILL_MANIFEST), JSON.stringify(names) + "\n", { flag: "wx", mode: 0o444 });
}

/** @param {NodeJS.ProcessEnv} env */
function protectedWorkflowSkillPaths(env) {
  const directory = protectedWorkflowSkillsDirectory(env);
  // Neither /tmp/gh-aw nor the managed agent directory is trusted in lazy mode.
  // The host-installed snapshot needs the same verified read-only mount as AW skills.
  assertProtectedMount(directory);
  if (fs.realpathSync(directory) !== directory) throw new Error("Pi workflow skill storage has a symlinked parent");
  return readWorkflowSkillNames(directory, env, true).map(name => regularSkillPath(directory, name));
}

/** @param {NodeJS.ProcessEnv} env */
function removeProtectedWorkflowSkills(env) {
  fs.rmSync(protectedWorkflowSkillsDirectory(env), { recursive: true });
}

/** @param {string[]} paths @returns {string[]} */
function skillArgs(paths) {
  return paths.flatMap(skillPath => ["--skill", skillPath]);
}

/** @param {NodeJS.ProcessEnv} env */
function resolveLazyPiSkillPaths(env) {
  const fileRoutes = env.GH_AW_SYSTEM_PROMPT_ISOLATION === PI_NATIVE_SKILLS_ISOLATION;
  if (!fileRoutes && env.GH_AW_PI_BARE !== "true") throw new Error("Lazy system prompts require Pi bare mode or managed native-skill isolation");
  const trustedSkills = nativeSkillPaths(env);
  // File routes do not register AW skills in the name-based Pi catalog.
  return [...(fileRoutes ? [] : trustedSkills), ...protectedWorkflowSkillPaths(env)];
}

/**
 * Writes eager --skill arguments, one token per line, for the CLI and sub-agents.
 * @param {string} agentDir
 * @param {string[]} paths
 */
function writeWorkflowSkillArgs(agentDir, paths) {
  fs.mkdirSync(agentDir, { recursive: true });
  const args = skillArgs(paths);
  fs.writeFileSync(path.join(agentDir, WORKFLOW_SKILL_ARGS_FILE), args.length ? args.join("\n") + "\n" : "", { mode: 0o600 });
}

/**
 * Reads the explicit --skill arguments written by {@link writeWorkflowSkillArgs}.
 * Lazy mode never reads the model-writable args, manifest, or skill files.
 * @param {string} [agentDir]
 * @returns {string[]}
 */
function readWorkflowSkillArgs(agentDir = process.env.PI_CODING_AGENT_DIR || "/tmp/gh-aw/pi-agent-dir") {
  if (process.env.GH_AW_SYSTEM_PROMPT_MODE === "lazy") return skillArgs(resolveLazyPiSkillPaths(process.env));
  let raw;
  try {
    raw = fs.readFileSync(path.join(agentDir, WORKFLOW_SKILL_ARGS_FILE), "utf8");
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return [];
    throw error;
  }
  const tokens = raw.split("\n").filter(Boolean);
  const skillsDir = path.join(agentDir, "skills");
  for (let i = 0; i < tokens.length; i += 2) {
    const skillPath = tokens[i + 1] || "";
    const name = path.relative(skillsDir, path.dirname(skillPath));
    if (tokens[i] !== "--skill" || path.join(skillsDir, name, "SKILL.md") !== skillPath || !SKILL_NAME_RE.test(name)) {
      throw new Error("Invalid Pi workflow skill arguments");
    }
    assertUnreservedSkillName(name, process.env);
  }
  return tokens;
}

module.exports = { INLINE_SKILL_MANIFEST, WORKFLOW_SKILL_ARGS_FILE, resolveWorkflowSkillPaths, resolveLazyPiSkillPaths, skillArgs, writeWorkflowSkillArgs, readWorkflowSkillArgs, installWorkflowSkills, removeProtectedWorkflowSkills };
