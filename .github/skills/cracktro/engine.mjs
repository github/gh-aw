import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { loadLayout } from "./build/layout.js";

// https://github.com/githubnext/cracktro/releases/tag/v0.0.3
const REVISION = "817bda5d2aeb5ce9aee9b37075e7140180c19058";
const SHA256 = "3a58289c4919b9d958ad7ed8ee6a99843b6005d7caed6cec9f752c5488ee0c80";
const ARCHIVE = `https://codeload.github.com/githubnext/cracktro/tar.gz/${REVISION}`;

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

const copy = (from, to, files) => {
  for (const file of files) {
    const dest = join(to, file);
    mkdirSync(dirname(dest), { recursive: true });
    copyFileSync(join(from, file), dest);
  }
};

export function ensureEngine() {
  const stamp = join(ENGINE_DIR, `.release-${REVISION}`);
  const files = [...ENGINE, "brand-grid.js"];
  if (existsSync(stamp) && files.every(file => existsSync(join(ENGINE_DIR, file)))) return;

  const scratch = mkdtempSync(join(tmpdir(), "cracktro-engine-"));
  try {
    const archive = join(scratch, "cracktro.tar.gz");
    execFileSync("curl", ["--disable", "--fail", "--silent", "--show-error", "--location", "--proto", "=https", "--max-time", "120", "--output", archive, ARCHIVE]);
    if (createHash("sha256").update(readFileSync(archive)).digest("hex") !== SHA256) {
      throw new Error(`Cracktro archive checksum mismatch: ${ARCHIVE}`);
    }

    const root = `cracktro-${REVISION}/skills/cracktro`;
    const license = "cracktro-LICENSE.txt";
    execFileSync("tar", ["-xzf", archive, "-C", scratch, "--strip-components=4", ...files.filter(file => file !== license).map(file => `${root}/engine/${file}`)]);
    writeFileSync(join(scratch, license), execFileSync("tar", ["-xOzf", archive, `${root}/LICENSE`]));
    // Invalidate any stale stamp before replacing files; only mark a complete install.
    rmSync(stamp, { force: true });
    copy(scratch, ENGINE_DIR, files);
    writeFileSync(stamp, "");
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
}

export function installEngine(deck, { sharedMonaSans = false } = {}) {
  ensureEngine();
  const files = sharedMonaSans ? ENGINE.filter(file => !file.startsWith("fonts/MonaSans")) : ENGINE;
  copy(ENGINE_DIR, deck, files);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const { deck } = loadLayout();
  installEngine(deck, { sharedMonaSans: true });
}
