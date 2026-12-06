// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { digest, skillName } = require("./system_prompt.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { resolveWorkflowSkillPaths, SKILL_NAME_RE } = require("./pi_workflow_skills.cjs");
const { markdownMetadataBlocks } = require("./markdown_metadata.cjs");

const HANDOFF_DIR = "/tmp/gh-aw/system-prompt-handoff";
const PROTECTED_SUBDIR = "gh-aw/trusted-system-prompt";
const PI_STAGING_DIR = "/tmp/gh-aw/.pi";
const WORKFLOW_SKILLS_SUBDIR = "pi-lazy-workflow-skills";
const ISOLATION = "pi-bare-awf-docker";
const manifestFile = "manifest.json";

/** @param {string} root @param {string} candidate */
function inside(root, candidate) {
  return candidate === root || candidate.startsWith(root === path.sep ? root : root + path.sep);
}

/** @param {string} file @param {boolean} [directory] */
function assertPlain(file, directory = false) {
  const stat = fs.lstatSync(file);
  if (directory ? !stat.isDirectory() : !stat.isFile() || stat.nlink !== 1) throw new Error("Invalid AW system prompt bundle entry");
}

/** @param {string} directory @param {ReturnType<typeof import("./system_prompt.cjs").renderSystemPrompt>} rendered */
function writeBundle(directory, rendered) {
  fs.mkdirSync(directory, { mode: 0o700 });
  fs.mkdirSync(path.join(directory, "skills"), { mode: 0o700 });
  const skills = rendered.skills.map(skill => {
    if (!skillName.test(skill.name)) throw new Error("Invalid generated AW skill identity");
    const folder = path.join(directory, "skills", skill.name);
    fs.mkdirSync(folder, { mode: 0o700 });
    fs.writeFileSync(path.join(folder, "SKILL.md"), skill.content, { flag: "wx", mode: 0o444 });
    return { name: skill.name, sha256: digest(skill.content) };
  });
  fs.writeFileSync(path.join(directory, "system-prompt.md"), rendered.content, { flag: "wx", mode: 0o444 });
  const manifest = JSON.stringify({ version: 1, mode: rendered.mode, system: digest(rendered.content), skills }) + "\n";
  fs.writeFileSync(path.join(directory, manifestFile), manifest, { flag: "wx", mode: 0o444 });
  return digest(manifest);
}

/** @param {string} directory @param {string} [expectedDigest] */
function verifyBundle(directory, expectedDigest) {
  assertPlain(directory, true);
  if (fs.realpathSync(directory) !== directory) throw new Error("AW system prompt bundle has a symlinked parent");
  const manifestPath = path.join(directory, manifestFile);
  const system = path.join(directory, "system-prompt.md");
  assertPlain(manifestPath);
  assertPlain(system);
  const content = fs.readFileSync(manifestPath, "utf8");
  if (expectedDigest !== undefined && digest(content) !== expectedDigest) throw new Error("AW system prompt manifest does not match activation");
  const manifest = JSON.parse(content);
  if (manifest.version !== 1 || manifest.mode !== "lazy" || manifest.system !== digest(fs.readFileSync(system, "utf8")) || !Array.isArray(manifest.skills)) {
    throw new Error("Invalid AW system prompt integrity manifest");
  }
  const root = path.join(directory, "skills");
  assertPlain(root, true);
  const names = new Set();
  for (const skill of manifest.skills) {
    if (typeof skill?.name !== "string" || !skillName.test(skill.name) || names.has(skill.name)) throw new Error("Invalid AW system skill manifest identity");
    names.add(skill.name);
    const folder = path.join(root, skill.name);
    assertPlain(folder, true);
    if (fs.readdirSync(folder).join() !== "SKILL.md") throw new Error("Unexpected AW system skill files");
    const file = path.join(folder, "SKILL.md");
    assertPlain(file);
    const skillContent = fs.readFileSync(file, "utf8");
    if (!skillContent.startsWith(`---\nname: ${skill.name}\n`) || skill.sha256 !== digest(skillContent)) throw new Error("AW system skill integrity mismatch");
  }
  if (!names.has("aw-xpia") || fs.readdirSync(root).some(name => !names.has(name)) || fs.readdirSync(directory).sort().join() !== "manifest.json,skills,system-prompt.md") {
    throw new Error("AW system skill inventory mismatch");
  }
  return /** @type {{name: string, sha256: string}[]} */ manifest.skills;
}

/** @param {string} directory @param {string} mountInfo */
function assertReadOnlyMount(directory, mountInfo) {
  const mounts = mountInfo
    .trim()
    .split("\n")
    .map(line => line.split(" "));
  const matches = mounts.filter(fields => fields.length > 6 && inside(fields[4], directory)).sort((a, b) => b[4].length - a[4].length);
  const binding = matches[0];
  if (
    !binding ||
    !binding[5].split(",").includes("ro") ||
    binding[4] !== path.dirname(directory) ||
    matches.some(fields => fields !== binding && fields[4] === binding[4]) ||
    mounts.some(fields => fields[4] && inside(directory, fields[4]))
  ) {
    throw new Error("Lazy system prompts require the runner AW directory to be mounted read-only without nested mounts");
  }
  // The same backing subtree must not be reachable through any writable bind.
  if (mounts.some(fields => fields !== binding && fields[2] === binding[2] && fields[5]?.split(",").includes("rw") && (inside(fields[3], binding[3]) || inside(binding[3], fields[3])))) {
    throw new Error("Lazy system prompt storage has a writable mount alias");
  }
}

/** @param {NodeJS.ProcessEnv} env */
function protectedDirectory(env) {
  const temp = env.RUNNER_TEMP || "";
  if (!path.isAbsolute(temp) || !/^[A-Za-z0-9._/-]+$/.test(temp) || path.normalize(temp) !== temp || inside("/tmp", temp)) {
    throw new Error("Lazy system prompt setup requires a canonical runner temp path outside /tmp");
  }
  return path.join(temp, PROTECTED_SUBDIR);
}

/** @param {NodeJS.ProcessEnv} env */
function checkedInstallDirectory(env) {
  const directory = protectedDirectory(env);
  const parent = path.dirname(directory);
  if (!env.GITHUB_WORKSPACE) throw new Error("Lazy system prompt setup requires GITHUB_WORKSPACE");
  const workspace = fs.realpathSync(env.GITHUB_WORKSPACE);
  assertPlain(parent, true);
  if (fs.realpathSync(parent) !== parent || inside(workspace, parent) || inside("/tmp/gh-aw", parent)) {
    throw new Error("Lazy system prompt storage must be outside the worktree and writable runtime mounts");
  }
  return directory;
}

/** @param {NodeJS.ProcessEnv} env @param {string} [source] */
function installBundle(env, source = HANDOFF_DIR) {
  const directory = checkedInstallDirectory(env);
  const expected = env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "";
  if (!/^[a-f0-9]{64}$/.test(expected)) throw new Error("Missing or invalid activation system prompt manifest digest");
  verifyBundle(source, expected);
  fs.cpSync(source, directory, { recursive: true, force: false, errorOnExist: true });
  verifyBundle(directory, expected);
  fs.rmSync(source, { recursive: true });
}

/** @param {string} directory */
function installedWorkflowSkillPaths(directory) {
  assertPlain(directory, true);
  if (fs.realpathSync(directory) !== directory) throw new Error("Pi workflow skill storage has a symlinked parent");
  return fs
    .readdirSync(directory)
    .map(name => {
      if (!SKILL_NAME_RE.test(name) || name.startsWith("aw-")) throw new Error("Invalid lazy Pi workflow skill name");
      const folder = path.join(directory, name);
      assertPlain(folder, true);
      const file = path.join(folder, "SKILL.md");
      assertPlain(file);
      return file;
    })
    .sort();
}

/** @param {string} source @param {string} destination */
function copySkillPackage(source, destination) {
  assertPlain(source, true);
  fs.mkdirSync(destination, { mode: 0o700 });
  for (const entry of fs.readdirSync(source, { withFileTypes: true })) {
    const file = path.join(source, entry.name);
    const target = path.join(destination, entry.name);
    if (entry.isDirectory()) copySkillPackage(file, target);
    else {
      assertPlain(file);
      fs.copyFileSync(file, target, fs.constants.COPYFILE_EXCL);
    }
  }
}

/**
 * Accept only the supported scalar fields, then write an unambiguous Pi header
 * so the installed package cannot register under another skill's identity.
 * @param {string} name @param {string} content
 */
function pinnedSkillContent(name, content) {
  const header = markdownMetadataBlocks(content, true)[0];
  if (!header || header.start !== 0) throw new Error(`Missing frontmatter for pinned Pi skill: ${name}`);
  const fields = new Map();
  for (const line of header.source.split(/\r?\n/)) {
    const field = /^(name|description|disable-model-invocation): +([^\s].*)$/.exec(line);
    if (!field || fields.has(field[1])) throw new Error(`Unsupported frontmatter for pinned Pi skill: ${name}`);
    fields.set(field[1], field[2].trimEnd());
  }
  const description = fields.get("description");
  const disabled = fields.get("disable-model-invocation");
  if (fields.get("name") !== name || !description || (disabled !== undefined && disabled !== "true" && disabled !== "false")) {
    throw new Error(`Invalid name, description or invocation setting for pinned Pi skill: ${name}`);
  }
  return `---\n${JSON.stringify({ name, description, ...(disabled !== undefined ? { "disable-model-invocation": disabled === "true" } : {}) })}\n---${content.slice(header.end)}`;
}

/** @param {string | undefined} raw */
function pinnedSkillNames(raw) {
  if (raw === undefined) return [];
  const names = JSON.parse(raw);
  if (!Array.isArray(names) || names.some(name => typeof name !== "string" || !/^[a-z][a-z0-9-]{0,63}$/.test(name) || name.startsWith("aw-")) || new Set(names).size !== names.length) {
    throw new Error("Invalid pinned Pi skill names");
  }
  return /** @type {string[]} */ names;
}

/**
 * Snapshot only activation-declared skills, separately from AW guidance.
 * @param {string} directory
 * @param {string} [staging]
 * @param {string[]} [pinned]
 */
function installWorkflowSkills(directory, staging = PI_STAGING_DIR, pinned = []) {
  if (fs.realpathSync(path.dirname(directory)) !== path.dirname(directory)) throw new Error("Pi workflow skill storage has a symlinked parent");
  const inline = resolveWorkflowSkillPaths(staging, staging, true);
  fs.mkdirSync(directory, { mode: 0o700 });
  for (const source of inline) {
    const name = path.basename(path.dirname(source));
    if (name.startsWith("aw-")) throw new Error("Pi workflow skill names beginning with aw- are reserved for AW");
    if (pinned.includes(name)) throw new Error(`Inline Pi skill conflicts with pinned skill: ${name}`);
    if (fs.realpathSync(source) !== source) throw new Error("Staged Pi workflow skill has a symlinked parent");
    assertPlain(source);
    const folder = path.join(directory, name);
    fs.mkdirSync(folder, { mode: 0o700 });
    const metadata = { name, description: `Workflow instructions for ${name}. Use when directed by the workflow or delegated task.` };
    fs.writeFileSync(path.join(folder, "SKILL.md"), `---\n${JSON.stringify(metadata)}\n---\n${fs.readFileSync(source, "utf8")}`, { flag: "wx", mode: 0o444 });
  }
  for (const name of pinned) {
    const source = path.join(staging, "skills", name);
    const entry = path.join(source, "SKILL.md");
    if (!fs.lstatSync(entry, { throwIfNoEntry: false })?.isFile()) throw new Error(`Missing or invalid staged pinned Pi skill: ${name}`);
    if (fs.realpathSync(entry) !== entry) throw new Error(`Pinned Pi skill has a symlinked path: ${name}`);
    assertPlain(entry);
    const content = pinnedSkillContent(name, fs.readFileSync(entry, "utf8"));
    const folder = path.join(directory, name);
    copySkillPackage(source, folder);
    fs.writeFileSync(path.join(folder, "SKILL.md"), content);
  }
}

/** @param {NodeJS.ProcessEnv} env */
function protectedPiSkillPaths(env) {
  const directory = protectedDirectory(env);
  const workflowDirectory = path.join(path.dirname(directory), WORKFLOW_SKILLS_SUBDIR);
  const lazy = resolveInstalledMode(env) === "lazy";
  const mountInfo = fs.readFileSync("/proc/self/mountinfo", "utf8");
  // Both trees share the same checked parent, but neither may have nested mounts.
  assertReadOnlyMount(workflowDirectory, mountInfo);
  if (lazy) assertReadOnlyMount(directory, mountInfo);
  const capabilities = /^CapBnd:\s+([0-9a-f]+)$/m.exec(fs.readFileSync("/proc/self/status", "utf8"));
  if (!capabilities || BigInt("0x" + capabilities[1]) & (1n << 21n)) {
    throw new Error("Lazy system prompts require a sandbox without CAP_SYS_ADMIN");
  }
  // A read-only bind does not by itself protect the path to the mount.
  for (let ancestor = path.dirname(path.dirname(directory)); ; ancestor = path.dirname(ancestor)) {
    try {
      fs.accessSync(ancestor, fs.constants.W_OK);
    } catch (error) {
      if (error?.code !== "EACCES" && error?.code !== "EROFS") throw error;
      if (ancestor === "/") break;
      continue;
    }
    throw new Error("Lazy system prompt storage has a writable mount ancestor");
  }
  const trusted = lazy ? verifyBundle(directory, env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "").map(({ name }) => path.join(directory, "skills", name, "SKILL.md")) : [];
  return [...trusted, ...installedWorkflowSkillPaths(workflowDirectory)];
}

/** @param {NodeJS.ProcessEnv} env */
function usesProtectedPiSkills(env) {
  return env.GH_AW_SYSTEM_PROMPT_MODE === "lazy" || env.GH_AW_PI_PROTECTED_WORKFLOW_SKILLS === "true";
}

/** @param {NodeJS.ProcessEnv} env */
function verifySystemPrompt(env) {
  const file = path.join(protectedDirectory(env), "system-prompt.md");
  if (fs.readFileSync(file, "utf8") !== fs.readFileSync("/tmp/gh-aw/aw-prompts/system.txt", "utf8")) {
    throw new Error("Lazy system routing prompt does not match trusted activation");
  }
}

/** @param {"eager" | "lazy"} mode @param {string} [file] */
function recordSystemPrompt(mode, file = "/tmp/gh-aw/aw_info.json") {
  assertPlain(file);
  const info = JSON.parse(fs.readFileSync(file, "utf8"));
  info.system_prompt_mode = mode;
  fs.writeFileSync(file, JSON.stringify(info, null, 2));
}

/** @param {string} operation @param {NodeJS.ProcessEnv} env */
function main(operation, env = process.env) {
  const lazy = resolveInstalledMode(env) === "lazy";
  const pinned = pinnedSkillNames(env.GH_AW_PI_PINNED_SKILL_NAMES);
  if (!lazy && pinned.length === 0) return;
  const directory = checkedInstallDirectory(env);
  const workflowDirectory = path.join(path.dirname(directory), WORKFLOW_SKILLS_SUBDIR);
  if (operation === "install") {
    if (lazy) installBundle(env);
    installWorkflowSkills(workflowDirectory, PI_STAGING_DIR, pinned);
  } else if (operation === "verify-clean") {
    if (lazy) {
      verifyBundle(directory, env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "");
      fs.rmSync(directory, { recursive: true });
    }
    fs.rmSync(workflowDirectory, { recursive: true });
  } else {
    throw new Error("Unknown AW system prompt skill operation");
  }
}

/** @param {NodeJS.ProcessEnv} env */
function resolveInstalledMode(env) {
  const mode = env.GH_AW_SYSTEM_PROMPT_MODE;
  if (mode !== "eager" && mode !== "lazy") throw new Error("Missing or invalid activation system prompt mode");
  return mode;
}

if (require.main === module) {
  try {
    main(process.argv[2]);
  } catch (error) {
    console.error(getErrorMessage(error));
    process.exitCode = 1;
  }
}

module.exports = { HANDOFF_DIR, ISOLATION, writeBundle, verifyBundle, installBundle, installWorkflowSkills, protectedPiSkillPaths, usesProtectedPiSkills, resolveInstalledMode, verifySystemPrompt, assertReadOnlyMount, recordSystemPrompt };
