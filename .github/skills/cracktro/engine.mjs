import { execFileSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { copyFileSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, renameSync, rmSync, symlinkSync, unlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { loadLayout } from "./build/layout.js";

// https://github.com/githubnext/cracktro/releases/tag/v0.0.3
const REVISION = "817bda5d2aeb5ce9aee9b37075e7140180c19058";
const SHA256 = "3a58289c4919b9d958ad7ed8ee6a99843b6005d7caed6cec9f752c5488ee0c80";
const ARCHIVE = `https://codeload.github.com/githubnext/cracktro/tar.gz/${REVISION}`;

const SKILL_DIR = fileURLToPath(new URL("./", import.meta.url));
export const ENGINE_DIR = fileURLToPath(new URL("./engine/", import.meta.url));
export const ENGINE = [
  "runtime.js",
  "runtime.d.ts",
  "pdf.js",
  "cracktro-LICENSE.txt",
  "fonts/MonaspaceNeonVF.woff",
  "fonts/Monaspace-LICENSE.txt",
  "fonts/MonaSansVF.woff2",
  "fonts/MonaSans-LICENSE.txt",
  "assets/avatars/mona.jpg",
  "assets/avatars/ducky.jpg",
];
const FILES = [...ENGINE, "brand-grid.js"];
const unique = () => `${process.pid}-${randomBytes(6).toString("hex")}`;
const realpath = path => {
  try {
    return realpathSync(path);
  } catch (err) {
    if (err.code !== "ENOENT") throw err;
    return null;
  }
};

// Replace each file by rename so a concurrent reader or server never sees a truncated copy.
const copy = (from, to, files) => {
  for (const file of files) {
    const dest = join(to, file);
    mkdirSync(dirname(dest), { recursive: true });
    const partial = `${dest}.${unique()}.partial`;
    try {
      copyFileSync(join(from, file), partial);
      renameSync(partial, dest);
    } finally {
      rmSync(partial, { force: true });
    }
  }
};

function download(dir) {
  const scratch = mkdtempSync(join(tmpdir(), "cracktro-engine-"));
  try {
    const archive = join(scratch, "cracktro.tar.gz");
    execFileSync("curl", ["--disable", "--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--max-time", "120", "--output", archive, ARCHIVE]);
    if (createHash("sha256").update(readFileSync(archive)).digest("hex") !== SHA256) {
      throw new Error(`Cracktro archive checksum mismatch: ${ARCHIVE}`);
    }
    const root = `cracktro-${REVISION}/skills/cracktro`;
    const license = "cracktro-LICENSE.txt";
    execFileSync("tar", ["-xzf", archive, "-C", dir, "--strip-components=4", ...FILES.filter(file => file !== license).map(file => `${root}/engine/${file}`)]);
    writeFileSync(join(dir, license), execFileSync("tar", ["-xOzf", archive, `${root}/LICENSE`]));
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
}

/**
 * Publish REVISION under ROOT/.engine-releases/REVISION and point ROOT/engine at it.
 * FILL(dir) writes the release files into a private staging directory. The complete directory
 * is renamed into place before updating the `engine` link. The returned path is immutable:
 * keep prior revisions so readers that already selected one can finish copying from it.
 */
export function stageEngine(root, revision, fill, files = FILES) {
  const link = join(root, "engine");
  const releases = join(root, ".engine-releases");
  const release = join(releases, revision);
  const stamp = `.release-${revision}`;
  const complete = dir => existsSync(join(dir, stamp)) && files.every(file => existsSync(join(dir, file)));
  if (realpath(link) === realpath(release) && complete(release)) return release;

  mkdirSync(releases, { recursive: true });
  if (!existsSync(release)) {
    const staging = mkdtempSync(join(releases, ".staging-"));
    try {
      fill(staging);
      writeFileSync(join(staging, stamp), "");
      if (!complete(staging)) throw new Error(`Cracktro engine ${revision} did not stage all required files`);
      try {
        renameSync(staging, release);
      } catch (err) {
        if (!complete(release)) throw err; // another process published the same revision first
      }
    } finally {
      rmSync(staging, { recursive: true, force: true });
    }
  }
  if (!complete(release)) throw new Error(`Cracktro engine cache is incomplete; remove ${release} and rerun preparation`);

  if (realpath(link) !== realpath(release)) {
    const next = join(root, `.engine-link-${unique()}`);
    if (process.platform === "win32") symlinkSync(release, next, "junction");
    else symlinkSync(join(".engine-releases", revision), next, "dir");
    let legacy;
    try {
      if (lstatSync(link, { throwIfNoEntry: false })?.isDirectory()) {
        // Pre-symlink layout: move the old directory aside once so the link can take its name.
        legacy = mkdtempSync(join(root, ".engine-legacy-"));
        try {
          renameSync(link, legacy);
        } catch (err) {
          if (err.code !== "ENOENT" && err.code !== "ENOTDIR" && err.code !== "EISDIR") throw err;
        }
      }
      if (process.platform === "win32" && lstatSync(link, { throwIfNoEntry: false })) unlinkSync(link);
      renameSync(next, link);
    } finally {
      rmSync(next, { force: true });
      if (legacy) rmSync(legacy, { recursive: true, force: true });
    }
  }
  return release;
}

export function ensureEngine() {
  return stageEngine(SKILL_DIR, REVISION, download);
}

export function installEngine(deck, { sharedMonaSans = false } = {}) {
  const engine = ensureEngine();
  const files = sharedMonaSans ? ENGINE.filter(file => !file.startsWith("fonts/MonaSans")) : ENGINE;
  copy(engine, deck, files);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { deck } = loadLayout();
  installEngine(deck, { sharedMonaSans: true });
}
