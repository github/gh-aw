import { execFileSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const RELEASE = "v0.6.0";
const REVISION = "0ea45e8d8022d235ef9dbf2a74920e9613e4cac3";
const SHA256 = "fdbc9d68715073bc12e6389d975195a980f4286d8b14bdda36665eeca57a86d7";
const ARCHIVE = `https://codeload.github.com/githubnext/cracktro/tar.gz/${REVISION}`;
const ROOT = fileURLToPath(new URL("../../", import.meta.url));
const require = createRequire(import.meta.url);
const WORKFLOW_SKILL = join(ROOT, ".pi/skills/cracktro");
const RUNTIME = [
  "runtime.js",
  "runtime.d.ts",
  "sim.js",
  "pipeline.js",
  "plot.js",
  "knobs.js",
  "pdf.js",
  "debug.js",
  "diagnose.js",
  "fonts/MonaspaceNeonVF.woff",
  "fonts/Monaspace-LICENSE.txt",
  "assets/avatars/mona.jpg",
  "assets/avatars/ducky.jpg",
];
const REQUIRED = [
  "SKILL.md",
  "LICENSE",
  "release.mjs",
  "sim.mjs",
  ...RUNTIME.map(file => `engine/${file}`),
  "build/integration.js",
  "build/slides.js",
  "build/voiceFingerprint.js",
  "split-deck.mjs",
  "tts/voice.json",
  "refresh/repo.mjs",
  "refresh/repo.sh",
];

// Publish only complete directories. Use immutable paths rather than a mutable symlink,
// so concurrent readers and builds on different pins cannot select each other's files.
export function stageRelease(cache, revision, fill, files = REQUIRED) {
  const release = join(cache, revision);
  const complete = () => existsSync(join(release, ".complete")) && files.every(file => existsSync(join(release, file)));
  if (!existsSync(release)) {
    mkdirSync(cache, { recursive: true });
    const staging = mkdtempSync(join(cache, ".staging-"));
    try {
      fill(staging);
      if (!files.every(file => existsSync(join(staging, file)))) throw new Error(`Cracktro ${revision} did not stage all required files`);
      writeFileSync(join(staging, ".complete"), "");
      try {
        renameSync(staging, release);
      } catch (error) {
        if (!complete()) throw error;
      }
    } finally {
      rmSync(staging, { recursive: true, force: true });
    }
  }
  if (!complete()) throw new Error(`Cracktro cache is incomplete; remove ${release} and rerun preparation`);
  return release;
}

export function ensureCracktro() {
  return stageRelease(join(ROOT, ".cracktro"), REVISION, staging => {
    const archive = join(staging, "cracktro.tar.gz");
    execFileSync("curl", ["--disable", "--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--max-time", "120", "--output", archive, ARCHIVE]);
    if (createHash("sha256").update(readFileSync(archive)).digest("hex") !== SHA256) throw new Error(`Cracktro archive checksum mismatch: ${ARCHIVE}`);
    execFileSync("tar", ["-xzf", archive, "-C", staging, "--strip-components=3", `cracktro-${REVISION}/skills/cracktro`]);
    rmSync(archive);
  });
}

export async function loadCracktroMetadata() {
  const build = pathToFileURL(join(ensureCracktro(), "build") + "/");
  const [slides, voice] = await Promise.all([import(new URL("slides.js", build).href), import(new URL("voiceFingerprint.js", build).href)]);
  return { slides, readVoiceFingerprint: voice.readVoiceFingerprint };
}

export function refreshSkill() {
  if (!process.env.GH_AW_WORKFLOW_ID_SANITIZED) return ensureCracktro();
  if (!existsSync(join(WORKFLOW_SKILL, "SKILL.md"))) throw new Error(`The workflow did not restore Cracktro to ${WORKFLOW_SKILL}`);
  return WORKFLOW_SKILL;
}

export function prepareCracktro(skill = ensureCracktro(), deck = join(ROOT, "docs/public/cracktro")) {
  const { stampRuntime } = require(join(skill, "release.mjs"));
  for (const [source, target] of [...RUNTIME.map(file => [`engine/${file}`, file]), ["LICENSE", "cracktro-LICENSE.txt"]]) {
    const dest = join(deck, target);
    mkdirSync(dirname(dest), { recursive: true });
    const partial = `${dest}.${process.pid}-${randomBytes(6).toString("hex")}.partial`;
    try {
      if (target === "runtime.js") writeFileSync(partial, stampRuntime(readFileSync(join(skill, source), "utf8"), RELEASE));
      else copyFileSync(join(skill, source), partial);
      renameSync(partial, dest);
    } finally {
      rmSync(partial, { force: true });
    }
  }
}

if (process.argv[1] && existsSync(process.argv[1]) && import.meta.url === pathToFileURL(realpathSync(process.argv[1])).href) {
  const [command, ...args] = process.argv.slice(2);
  if (command === undefined) prepareCracktro();
  else if (command === "--workflow-runtime" && !args.length) prepareCracktro(WORKFLOW_SKILL);
  else if (command === "--refresh-skill" && !args.length) console.log(refreshSkill());
  else if (command === "--tool" && args[0]) {
    const tools = new Map([
      ["perf", "perf/perf.mjs"],
      ["test-perf", "perf/perf.test.mjs"],
      ["voice", "tts/voice.mjs"],
      ["story", "story/check.mjs"],
      ["evidence", "refresh/evidence.mjs"],
      ["verify", "verify/ci.mjs"],
      ["split", "split-deck.mjs"],
    ]);
    const entry = tools.get(args[0]);
    if (!entry) throw new Error(`Unknown Cracktro tool: ${args[0]}`);
    const skill = refreshSkill();
    if (args[0] === "perf" || args[0] === "test-perf") prepareCracktro(skill);
    const nodeArgs = args[0] === "test-perf" ? ["--test"] : [];
    execFileSync(process.execPath, [...nodeArgs, join(skill, entry), ...args.slice(1)], { cwd: ROOT, stdio: "inherit" });
  } else throw new Error("Use prepare_cracktro.mjs [--workflow-runtime | --refresh-skill | --tool TOOL [ARGS...]]");
}
