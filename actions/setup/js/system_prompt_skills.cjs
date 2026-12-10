// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { digest, skillName } = require("./system_prompt.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");

const HANDOFF_DIR = "/tmp/gh-aw/system-prompt-handoff";
const PROTECTED_SUBDIR = "gh-aw/trusted-system-prompt";
const ISOLATION = "pi-bare-awf-docker";
const PI_NATIVE_SKILLS_ISOLATION = "pi-native-skills-awf-docker";
const FILE_ISOLATION = "awf-docker-files";
const FILE_RUNTIME_DIR = "/gh-aw-runtime/trusted-system-prompt";
const manifestFile = "manifest.json";

/** @param {NodeJS.ProcessEnv} env */
function usesSystemPromptFileRoutes(env) {
  return env.GH_AW_SYSTEM_PROMPT_ISOLATION === FILE_ISOLATION || env.GH_AW_SYSTEM_PROMPT_ISOLATION === PI_NATIVE_SKILLS_ISOLATION;
}

/** @param {NodeJS.ProcessEnv} env */
function usesProtectedPiWorkflowSkills(env) {
  return env.GH_AW_SYSTEM_PROMPT_ISOLATION === ISOLATION || env.GH_AW_SYSTEM_PROMPT_ISOLATION === PI_NATIVE_SKILLS_ISOLATION;
}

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
    .map(line => line.split(" ").map(field => field.replace(/\\(040|011|012|134)/g, (_, octal) => String.fromCharCode(parseInt(octal, 8)))));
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
  // Check the bundle's backing subtree, not writable siblings of the bundle.
  const backingDirectory = path.join(binding[3], path.relative(binding[4], directory));
  if (mounts.some(fields => fields !== binding && fields[2] === binding[2] && fields[5]?.split(",").includes("rw") && (inside(fields[3], backingDirectory) || inside(backingDirectory, fields[3])))) {
    throw new Error("Lazy system prompt storage has a writable mount alias");
  }
}

/** @param {NodeJS.ProcessEnv} env */
function protectedDirectory(env) {
  const temp = env.RUNNER_TEMP || "";
  if (!path.isAbsolute(temp) || /[^A-Za-z0-9._/-]/.test(temp) || path.normalize(temp) !== temp || inside("/tmp", temp)) {
    throw new Error("Lazy system prompt setup requires a canonical runner temp path outside /tmp");
  }
  return path.join(temp, PROTECTED_SUBDIR);
}

/** @param {NodeJS.ProcessEnv} env @param {string} [source] */
function installBundle(env, source = HANDOFF_DIR) {
  const directory = protectedDirectory(env);
  const parent = path.dirname(directory);
  if (!env.GITHUB_WORKSPACE) throw new Error("Lazy system prompt setup requires GITHUB_WORKSPACE");
  const workspace = fs.realpathSync(env.GITHUB_WORKSPACE);
  assertPlain(parent, true);
  if (fs.realpathSync(parent) !== parent || inside(workspace, parent) || inside("/tmp/gh-aw", parent)) {
    throw new Error("Lazy system prompt storage must be outside the worktree and writable runtime mounts");
  }
  const expected = env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "";
  if (!/^[a-f0-9]{64}$/.test(expected)) throw new Error("Missing or invalid activation system prompt manifest digest");
  verifyBundle(source, expected);
  fs.cpSync(source, directory, { recursive: true, force: false, errorOnExist: true });
  verifyBundle(directory, expected);
  fs.rmSync(source, { recursive: true });
}

/** @param {NodeJS.ProcessEnv} env */
function nativeSkillPaths(env) {
  if (env.GH_AW_SYSTEM_PROMPT_MODE === undefined) return [];
  if (resolveInstalledMode(env) === "eager") return [];
  const directory = usesSystemPromptFileRoutes(env) ? FILE_RUNTIME_DIR : protectedDirectory(env);
  assertProtectedMount(directory);
  return verifyBundle(directory, env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "").map(({ name }) => path.join(directory, "skills", name, "SKILL.md"));
}

/** @param {string} directory */
function assertProtectedMount(directory) {
  assertReadOnlyMount(directory, fs.readFileSync("/proc/self/mountinfo", "utf8"));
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
}

/** @param {NodeJS.ProcessEnv} env @param {string} [promptDir] @param {boolean} [combined] */
function verifySystemPrompt(env, promptDir = "/tmp/gh-aw/aw-prompts", combined = false) {
  const directory = usesSystemPromptFileRoutes(env) ? FILE_RUNTIME_DIR : protectedDirectory(env);
  const file = path.join(directory, "system-prompt.md");
  const trusted = fs.readFileSync(file, "utf8");
  assertPlain(path.join(promptDir, "system.txt"));
  if (trusted !== fs.readFileSync(path.join(promptDir, "system.txt"), "utf8")) {
    throw new Error("Lazy system routing prompt does not match trusted activation");
  }
  if (combined) {
    const prompt = path.join(promptDir, "prompt.txt");
    assertPlain(prompt);
    if (!fs.readFileSync(prompt, "utf8").startsWith(trusted)) throw new Error("Lazy combined prompt does not match trusted activation");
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
  if (resolveInstalledMode(env) !== "lazy") return;
  const directory = protectedDirectory(env);
  if (operation === "install") {
    installBundle(env);
    if (usesProtectedPiWorkflowSkills(env)) require("./pi_workflow_skills.cjs").installWorkflowSkills(env);
  } else if (operation === "verify-execution") {
    if (env.GH_AW_SYSTEM_PROMPT_ISOLATION !== FILE_ISOLATION) throw new Error("Invalid file-based system prompt isolation");
    nativeSkillPaths(env);
    verifySystemPrompt(env, undefined, true);
  } else if (operation === "verify-clean") {
    verifyBundle(directory, env.GH_AW_SYSTEM_PROMPT_MANIFEST_SHA256 ?? "");
    if (usesProtectedPiWorkflowSkills(env)) require("./pi_workflow_skills.cjs").removeProtectedWorkflowSkills(env);
    fs.rmSync(directory, { recursive: true });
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

module.exports = {
  HANDOFF_DIR,
  ISOLATION,
  PI_NATIVE_SKILLS_ISOLATION,
  FILE_ISOLATION,
  FILE_RUNTIME_DIR,
  usesSystemPromptFileRoutes,
  writeBundle,
  verifyBundle,
  installBundle,
  resolveInstalledMode,
  nativeSkillPaths,
  verifySystemPrompt,
  assertReadOnlyMount,
  assertProtectedMount,
  protectedDirectory,
  recordSystemPrompt,
};

// Standalone operations load Pi workflow skills, which import these exports.
if (require.main === module) {
  try {
    main(process.argv[2]);
  } catch (error) {
    console.error(getErrorMessage(error));
    process.exitCode = 1;
  }
}
